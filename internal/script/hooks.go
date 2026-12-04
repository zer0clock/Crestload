package script

import (
	"context"
	"fmt"
	"strings"

	"go.starlark.net/starlark"

	"crestload/internal/exec"
)

// MaxSummaryFiles/SummaryFileBytes bound add_summary output.
var (
	maxSummaryFiles     = 10
	maxSummaryFileBytes = 1 << 20
)

// RunSetup executes the registered setup hook once (before any VU starts).
func (p *Program) RunSetup(ctx context.Context, host exec.Host) error {
	return p.runHook(ctx, host, p.setup)
}

// RunTeardown executes the registered teardown hook once (after all VUs stop).
func (p *Program) RunTeardown(ctx context.Context, host exec.Host) error {
	return p.runHook(ctx, host, p.teardown)
}

func (p *Program) runHook(ctx context.Context, host exec.Host, fn starlark.Callable) error {
	if fn == nil {
		return nil
	}
	return p.runVU(ctx, host, func(vu *VU) error { return vu.callWithCtx(fn) })
}

// runVU creates a short-lived VU for a run-level hook.
func (p *Program) runVU(ctx context.Context, host exec.Host, run func(*VU) error) error {
	if ctx == nil {
		ctx = context.Background()
	}
	vu := p.NewVU(host)
	vu.ctx = ctx
	vu.started = true
	vu.startWatchdog()
	defer vu.stopWatchdog()
	if err := vu.runScriptOp(func() error { return run(vu) }); err != nil {
		return vu.failScript(err)
	}
	return nil
}

// RunSummary executes the registered summary hook and returns filename->content
// artifacts. It never contacts the network (host is nil).
func (p *Program) RunSummary() (map[string]string, error) {
	if p.summary == nil {
		return nil, nil
	}
	var result starlark.Value
	err := p.runVU(context.Background(), nil, func(vu *VU) error {
		value, callErr := starlark.Call(vu.thread, p.summary, nil, nil)
		result = value
		return callErr
	})
	if err != nil {
		return nil, err
	}
	dict, ok := result.(*starlark.Dict)
	if !ok {
		return nil, fmt.Errorf("summary hook must return a dict of filename->content, got %s", result.Type())
	}
	if dict.Len() > maxSummaryFiles {
		return nil, fmt.Errorf("summary hook returned %d files (max %d)", dict.Len(), maxSummaryFiles)
	}
	artifacts := make(map[string]string, dict.Len())
	for _, item := range dict.Items() {
		name, ok := starlark.AsString(item[0])
		if !ok {
			return nil, fmt.Errorf("summary hook filename must be a string, got %s", item[0].Type())
		}
		content, ok := starlark.AsString(item[1])
		if !ok {
			return nil, fmt.Errorf("summary hook content for %q must be a string", name)
		}
		if err := validateArtifactName(name); err != nil {
			return nil, err
		}
		if len(content) > maxSummaryFileBytes {
			return nil, fmt.Errorf("summary artifact %q exceeds %d bytes", name, maxSummaryFileBytes)
		}
		artifacts[name] = content
	}
	return artifacts, nil
}

// validateArtifactName keeps artifacts inside the run's artifact directory.
func validateArtifactName(name string) error {
	if name == "" || len(name) > 128 {
		return fmt.Errorf("invalid summary artifact name %q", name)
	}
	if strings.ContainsAny(name, "/\\") || name == "." || name == ".." {
		return fmt.Errorf("summary artifact name %q must be a plain file name", name)
	}
	return nil
}
