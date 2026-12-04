// Package runtime compiles stored YAML/Starlark scripts into executable engine
// runtimes. It is the only package that knows both scenario dialects.
package runtime

import (
	"context"
	"fmt"
	"os"
	"strings"

	"crestload/internal/dataset"
	"crestload/internal/engine"
	"crestload/internal/exec"
	"crestload/internal/model"
	"crestload/internal/scenario"
	"crestload/internal/script"
	"crestload/internal/store"
)

// Compiled is a validated scenario/script ready to run.
type Compiled struct {
	info            model.ScriptInfo
	summary         model.ValidationSummary
	content         string
	baseURL         string
	wsBaseURL       string
	requiresBaseURL bool
	env             func(string) string
	scn             *scenario.Scenario
	program         *script.Program
	connections     map[string]exec.Connection
	thresholds      []model.Threshold
	datasets        []*dataset.Pool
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

// Compile validates and compiles a stored script for a run. Data-set paths are
// resolved against the process working directory.
func Compile(src model.Script, cfg model.RunConfig, env func(string) string) (*Compiled, error) {
	return CompileWithBase(src, cfg, env, "")
}

// CompileWithBase compiles a script resolving relative data-set paths against
// baseDir. An empty baseDir means the process working directory.
func CompileWithBase(src model.Script, cfg model.RunConfig, env func(string) string, baseDir string) (*Compiled, error) {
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
		pools, err := loadDatasets(scn.Datasets, baseDir)
		if err != nil {
			return nil, err
		}
		return &Compiled{
			info: info, summary: scn.Summary, content: src.Content,
			baseURL: baseURL, wsBaseURL: normalizeWSBaseURL(cfg.WSBaseURL), requiresBaseURL: scn.RequiresBaseURL, env: env, scn: scn,
			connections: connections, thresholds: scn.Thresholds, datasets: pools,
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
			content: src.Content, baseURL: baseURL, wsBaseURL: normalizeWSBaseURL(cfg.WSBaseURL), requiresBaseURL: true, env: env, program: prog,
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

func normalizeWSBaseURL(raw string) string {
	return strings.TrimRight(strings.TrimSpace(raw), "/")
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

// WSBaseURL returns the effective WebSocket origin override (empty = none).
func (c *Compiled) WSBaseURL() string { return c.wsBaseURL }

// RequiresBaseURL reports whether the compiled scenario needs a base URL.
func (c *Compiled) RequiresBaseURL() bool { return c.requiresBaseURL }

// Thresholds returns the scenario-level gate assertions (empty for Starlark).
func (c *Compiled) Thresholds() []model.Threshold { return c.thresholds }

// SocketDemand reports the per-VU socket footprint of the compiled scenario so
// preflight can size the ephemeral port budget. Starlark programs report zero
// (unknown) and preflight then assumes one socket per VU.
func (c *Compiled) SocketDemand() model.SocketDemand {
	if c.scn == nil {
		return model.SocketDemand{}
	}
	endpoints := map[string]struct{}{}
	maxReused := 0
	for _, flow := range c.scn.Flows {
		reused := map[string]struct{}{}
		collectWebSockets(flow.Steps, endpoints, reused)
		if len(reused) > maxReused {
			maxReused = len(reused)
		}
	}
	return model.SocketDemand{
		PerVU:              1 + maxReused,
		ReusedWebSockets:   maxReused,
		WebSocketEndpoints: len(endpoints),
	}
}

// collectWebSockets walks nested transactions and records the WebSocket
// endpoints of one flow. Reused endpoints are keyed by name (the executor's
// reuse key), so two steps of the same name share one connection.
func collectWebSockets(steps []scenario.Step, endpoints, reused map[string]struct{}) {
	for _, step := range steps {
		switch typed := step.(type) {
		case *scenario.TransactionStep:
			collectWebSockets(typed.Steps, endpoints, reused)
		case *scenario.ProtocolStep:
			if typed.Kind != exec.ProtocolWebSocket || typed.WebSocket == nil {
				continue
			}
			name := typed.Name
			if name == "" && typed.WebSocket.URL != nil {
				name = typed.WebSocket.URL.Raw()
			}
			endpoints[name] = struct{}{}
			if typed.WebSocket.Reuse {
				reused[name] = struct{}{}
			}
		}
	}
}

// RenderSummary runs the Starlark summary hook, if any (YAML scenarios have none).
func (c *Compiled) RenderSummary() (map[string]string, error) {
	if c.program == nil {
		return nil, nil
	}
	return c.program.RunSummary()
}

// NewFactory returns a per-run executor factory.
func (c *Compiled) NewFactory(cfg model.RunConfig, runID string) (engine.Factory, error) {
	if c.scn != nil {
		factory := engine.NewYAMLFactoryWithConnections(c.scn, c.connections, cfg, c.env, runID, c.baseURL)
		factory.SetWSBaseURL(cfg.WSBaseURL)
		factory.SetDatasets(c.datasets)
		return factory, nil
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

func (f *starlarkFactory) Setup(ctx context.Context, host exec.Host) error {
	return f.program.RunSetup(ctx, host)
}

func (f *starlarkFactory) Teardown(ctx context.Context, host exec.Host) error {
	return f.program.RunTeardown(ctx, host)
}

func (e *starlarkExecutor) Start(ctx context.Context) error   { return e.vu.Start(ctx) }
func (e *starlarkExecutor) Iterate(ctx context.Context) error { return e.vu.Iterate(ctx) }
func (e *starlarkExecutor) Stop(ctx context.Context)          { e.vu.Stop(ctx) }

// loadDatasets loads every declared CSV file. Errors surface before the run
// starts, never mid-load.
func loadDatasets(defs []scenario.DatasetDef, baseDir string) ([]*dataset.Pool, error) {
	if len(defs) == 0 {
		return nil, nil
	}
	pools := make([]*dataset.Pool, 0, len(defs))
	for _, def := range defs {
		columns, rows, err := dataset.LoadFile(baseDir, def.Path)
		if err != nil {
			return nil, fmt.Errorf("dataset %q: %w", def.Name, err)
		}
		pool, err := dataset.New(def.Name, columns, rows, def.Mode, def.Cycle)
		if err != nil {
			return nil, err
		}
		pools = append(pools, pool)
	}
	return pools, nil
}

// datasetPools exposes loaded pools to package tests.
func (c *Compiled) datasetPools() []*dataset.Pool { return c.datasets }
