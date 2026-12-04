package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"crestload/internal/model"
	crestloadreport "crestload/internal/report"
)

// cmdCompare diffs two saved report JSON files and optionally fails the process
// when the new run regressed.
func cmdCompare(args []string) int {
	fs := flag.NewFlagSet("compare", flag.ContinueOnError)
	basePath := fs.String("base", "", "baseline report JSON")
	newPath := fs.String("new", "", "new report JSON")
	maxRegress := fs.Float64("max-regress-pct", 10, "tolerated regression percentage")
	failOnRegression := fs.Bool("fail-on-regression", false, "exit 99 when a metric regressed")
	asJSON := fs.Bool("json", false, "print the comparison as JSON")
	fs.SetOutput(stderr)
	if err := fs.Parse(args); err != nil {
		return exitCodeUsage
	}
	if *basePath == "" || *newPath == "" {
		fmt.Fprintln(stderr, "error: --base and --new are required")
		return exitCodeUsage
	}
	base, err := readReport(*basePath)
	if err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return exitCodeFailure
	}
	next, err := readReport(*newPath)
	if err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return exitCodeFailure
	}
	result := crestloadreport.Compare(base, next, crestloadreport.CompareOptions{
		MaxRegressPct:    *maxRegress,
		FailOnRegression: *failOnRegression,
	})
	if *asJSON {
		data, err := marshalIndent(result, "", "  ")
		if err != nil {
			fmt.Fprintln(stderr, "error:", err)
			return exitCodeFailure
		}
		if _, err := stdout.Write(data); err != nil {
			fmt.Fprintln(stderr, "error:", err)
			return exitCodeFailure
		}
	} else {
		fmt.Fprint(stdout, result.Text())
	}
	if result.Failed {
		return exitCodeThresholdFailed
	}
	return exitCodeOK
}

func readReport(path string) (model.Report, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return model.Report{}, fmt.Errorf("read %s: %w", path, err)
	}
	var report model.Report
	if err := json.Unmarshal(data, &report); err != nil {
		return model.Report{}, fmt.Errorf("decode %s: %w", path, err)
	}
	return report, nil
}
