// Package runtime compiles stored YAML/Starlark scripts into executable engine
// runtimes. It is the only package that knows both scenario dialects.
package runtime

import (
	"context"
	"fmt"
	"os"
	"strings"

	"gostress/internal/engine"
	"gostress/internal/exec"
	"gostress/internal/model"
	"gostress/internal/scenario"
	"gostress/internal/script"
	"gostress/internal/store"
)

// Compiled is a validated scenario/script ready to run.
type Compiled struct {
	info            model.ScriptInfo
	summary         model.ValidationSummary
	content         string
	baseURL         string
	requiresBaseURL bool
	env             func(string) string
	scn             *scenario.Scenario
	program         *script.Program
	connections     map[string]exec.Connection
}

// Validate validates raw script content for the API/CLI. It never starts a run.
func Validate(scriptType model.ScriptType, content string) model.ValidationResult {
	switch scriptType {
	case model.ScriptTypeYAML:
		return scenario.Validate([]byte(content))
	case model.ScriptTypeStarlark:
		return script.Validate(content, script.Options{Filename: "script.star"})
	default:
		return model.ValidationResult{
			Valid:  false,
			Type:   scriptType,
			Errors: []model.ValidationError{{Message: fmt.Sprintf("unsupported script type %q", scriptType)}},
		}
	}
}

// Compile validates and compiles a stored script for a run.
func Compile(src model.Script, cfg model.RunConfig, env func(string) string) (*Compiled, error) {
	if env == nil {
		env = os.Getenv
	}
	if src.Content == "" {
		return nil, fmt.Errorf("empty script content")
	}
	info := model.ScriptInfo{ID: src.ID, Name: src.Name, Type: src.Type, Hash: src.Hash}
	if info.Hash == "" {
		info.Hash = store.HashContent(src.Content)
	}
	switch src.Type {
	case model.ScriptTypeYAML:
		scn, err := scenario.Parse([]byte(src.Content))
		if err != nil {
			return nil, err
		}
		baseURL, err := resolveYAMLBaseURL(scn, cfg, env)
		if err != nil {
			return nil, err
		}
		connections, err := scn.ResolveConnections(env)
		if err != nil {
			return nil, err
		}
		return &Compiled{
			info: info, summary: scn.Summary, content: src.Content,
			baseURL: baseURL, requiresBaseURL: scn.RequiresBaseURL, env: env, scn: scn,
			connections: connections,
		}, nil
	case model.ScriptTypeStarlark:
		baseURL, err := resolveStarlarkBaseURL(cfg, env)
		if err != nil {
			return nil, err
		}
		prog, err := script.Compile(src.Content, script.Options{
			Filename: src.Name, BaseURL: baseURL,
		})
		if err != nil {
			return nil, err
		}
		return &Compiled{
			info: info, summary: model.ValidationSummary{Tasks: len(prog.Tasks())},
			content: src.Content, baseURL: baseURL, requiresBaseURL: true, env: env, program: prog,
		}, nil
	default:
		return nil, fmt.Errorf("unsupported script type %q", src.Type)
	}
}

func resolveYAMLBaseURL(scn *scenario.Scenario, cfg model.RunConfig, env func(string) string) (string, error) {
	if strings.TrimSpace(cfg.BaseURL) != "" {
		return strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/"), nil
	}
	if !scn.RequiresBaseURL {
		return "", nil
	}
	if scn.BaseURL == nil {
		return "", fmt.Errorf("base_url is required (set it in the run config or scenario defaults)")
	}
	base, err := scn.BaseURL.Render(&scenario.RenderContext{Env: env})
	if err != nil {
		return "", fmt.Errorf("base_url: %w", err)
	}
	base = strings.TrimSpace(base)
	if base == "" {
		return "", fmt.Errorf("base_url is required")
	}
	return strings.TrimRight(base, "/"), nil
}

func resolveStarlarkBaseURL(cfg model.RunConfig, env func(string) string) (string, error) {
	if strings.TrimSpace(cfg.BaseURL) != "" {
		return strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/"), nil
	}
	return "", fmt.Errorf("base_url is required for Starlark scripts")
}

// Info returns the immutable script identity.
func (c *Compiled) Info() model.ScriptInfo { return c.info }

// Summary returns the structural summary for the UI.
func (c *Compiled) Summary() model.ValidationSummary { return c.summary }

// Content returns the source snapshot stored with the run.
func (c *Compiled) Content() string { return c.content }

// BaseURL returns the effective target base URL.
func (c *Compiled) BaseURL() string { return c.baseURL }

// RequiresBaseURL reports whether the compiled scenario needs a base URL.
func (c *Compiled) RequiresBaseURL() bool { return c.requiresBaseURL }

// NewFactory returns a per-run executor factory.
func (c *Compiled) NewFactory(cfg model.RunConfig, runID string) (engine.Factory, error) {
	if c.scn != nil {
		return engine.NewYAMLFactoryWithConnections(c.scn, c.connections, cfg, c.env, runID, c.baseURL), nil
	}
	if c.program != nil {
		return &starlarkFactory{program: c.program}, nil
	}
	return nil, fmt.Errorf("runtime is not compiled")
}

type starlarkFactory struct {
	program *script.Program
}

func (f *starlarkFactory) NewVU(vuID int, host exec.Host) (engine.Executor, error) {
	return &starlarkExecutor{vu: f.program.NewVU(host)}, nil
}

type starlarkExecutor struct {
	vu *script.VU
}

func (e *starlarkExecutor) Start(ctx context.Context) error   { return e.vu.Start(ctx) }
func (e *starlarkExecutor) Iterate(ctx context.Context) error { return e.vu.Iterate(ctx) }
func (e *starlarkExecutor) Stop(ctx context.Context)          { e.vu.Stop(ctx) }
