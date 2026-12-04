package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"crestload/internal/model"
)

func detectType(path string) (model.ScriptType, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".yaml", ".yml", ".json":
		return model.ScriptTypeYAML, nil
	case ".star", ".starlark":
		return model.ScriptTypeStarlark, nil
	default:
		return "", fmt.Errorf("cannot detect script type from extension %q (use .yaml/.json/.star)", filepath.Ext(path))
	}
}

func cmdValidate(args []string) int {
	fs := flag.NewFlagSet("validate", flag.ContinueOnError)
	file := fs.String("f", "", "scenario/script file")
	asJSON := fs.Bool("json", false, "print JSON result")
	printPlan := fs.Bool("print-plan", false, "print the compiled execution plan as JSON")
	baseURL := fs.String("base-url", "", "base URL used when compiling the plan")
	wsBaseURL := fs.String("ws-base-url", "", "WebSocket origin used when compiling the plan")
	fs.SetOutput(stderr)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *file == "" {
		fmt.Fprintln(stderr, "error: -f is required")
		return 2
	}
	data, err := os.ReadFile(*file)
	if err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	typ, err := detectType(*file)
	if err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	if *printPlan {
		return printCompiledPlan(typ, string(data), *baseURL, *wsBaseURL)
	}
	result := validateScript(typ, string(data))
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		_ = enc.Encode(result)
	} else {
		if result.Valid {
			fmt.Fprintf(stdout, "valid %s: flows=%d tasks=%d requests=%d transactions=%d\n",
				result.Type, result.Summary.Flows, result.Summary.Tasks, result.Summary.Requests, result.Summary.Transactions)
		}
		for _, warning := range result.Warnings {
			fmt.Fprintln(stdout, "warning:", warning)
		}
		for _, e := range result.Errors {
			if e.Line > 0 {
				fmt.Fprintf(stdout, "line %d: %s\n", e.Line, e.Message)
			} else {
				fmt.Fprintln(stdout, e.Message)
			}
		}
	}
	if !result.Valid {
		return 1
	}
	return 0
}

// planPrinter is implemented by compiled runtimes that can describe their plan.
type planPrinter interface{ Plan() any }

func printCompiledPlan(typ model.ScriptType, content, baseURL, wsBaseURL string) int {
	cfg := model.DefaultRunConfig()
	cfg.BaseURL = baseURL
	cfg.WSBaseURL = wsBaseURL
	cfg.Normalize()
	if err := cfg.Validate(); err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	rt, err := compile(model.Script{Name: "plan", Type: typ, Content: content}, cfg)
	if err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	printer, ok := rt.(planPrinter)
	if !ok {
		fmt.Fprintln(stderr, "error: print-plan is not supported for this script type")
		return 1
	}
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(printer.Plan()); err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return 1
	}
	return 0
}
