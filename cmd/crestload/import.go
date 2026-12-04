package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"crestload/internal/importer"
)

// stdinReader is injectable so tests can exercise read failures.
var stdinReader io.Reader = os.Stdin

// cmdImport converts HAR/OpenAPI/cURL input into scenario YAML.
func cmdImport(args []string) int {
	fs := flag.NewFlagSet("import", flag.ContinueOnError)
	from := fs.String("from", "", "source format: har|openapi|curl")
	file := fs.String("file", "", "source file ('-' for stdin)")
	outPath := fs.String("out", "-", "output YAML path ('-' for stdout)")
	fs.SetOutput(stderr)
	if err := fs.Parse(args); err != nil {
		return exitCodeUsage
	}
	if *from == "" || *file == "" {
		fmt.Fprintln(stderr, "error: --from and --file are required")
		return exitCodeUsage
	}
	source, err := readImportSource(*file)
	if err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return exitCodeFailure
	}
	data, err := importer.Import(*from, source)
	if err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return exitCodeFailure
	}
	if _, err := parseScenario(data); err != nil {
		fmt.Fprintln(stderr, "error: generated scenario is invalid:", err)
		return exitCodeFailure
	}
	if *outPath == "-" {
		if _, err := stdout.Write(data); err != nil {
			fmt.Fprintln(stderr, "error:", err)
			return exitCodeFailure
		}
		return exitCodeOK
	}
	if dir := filepath.Dir(*outPath); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			fmt.Fprintln(stderr, "error:", err)
			return exitCodeFailure
		}
	}
	if err := os.WriteFile(*outPath, data, 0o644); err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return exitCodeFailure
	}
	fmt.Fprintln(stdout, "scenario written to", *outPath)
	return exitCodeOK
}

func readImportSource(path string) ([]byte, error) {
	if path == "-" {
		return io.ReadAll(io.LimitReader(stdinReader, 16<<20))
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	return data, nil
}
