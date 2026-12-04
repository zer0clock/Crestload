package health

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"crestload/internal/model"
)

func TestDNSWarningSkipsUnparseableURLs(t *testing.T) {
	withDNSLookup(t, func(ctx context.Context, host string) ([]string, error) {
		t.Fatalf("DNS lookup should not run for %q", host)
		return nil, nil
	})
	for _, baseURL := range []string{"http://[::1", "http:///path"} {
		warnings := Preflight(model.RunConfig{Users: 5, BaseURL: baseURL}, "")
		if hasCode(warnings, "dns_resolve_failed") {
			t.Fatalf("unexpected dns warning for base_url %q: %+v", baseURL, warnings)
		}
	}
}

type fakeTempFile struct {
	name string
	err  error
}

func (f fakeTempFile) Name() string { return f.name }
func (f fakeTempFile) Close() error { return f.err }

func TestPreflightTempFileCreateFailure(t *testing.T) {
	original := createTempFile
	createTempFile = func(dir, pattern string) (tempFile, error) {
		if !strings.Contains(pattern, ".crestload-preflight-") {
			t.Fatalf("temp pattern = %q, want the preflight prefix", pattern)
		}
		return nil, errors.New("create denied")
	}
	t.Cleanup(func() { createTempFile = original })

	dir := t.TempDir()
	warnings := Preflight(model.RunConfig{}, dir)
	warning := findWarning(warnings, "data_dir_unwritable")
	if warning == nil {
		t.Fatalf("missing data_dir_unwritable warning: %+v", warnings)
	}
	if warning.Level != "warn" {
		t.Fatalf("level = %q, want warn", warning.Level)
	}
	if !strings.Contains(warning.Message, dir) || !strings.Contains(warning.Message, "create denied") {
		t.Fatalf("message = %q, want the dir and create error", warning.Message)
	}
}

func TestPreflightTempFileCloseFailure(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, ".crestload-preflight-test")
	original := createTempFile
	createTempFile = func(string, string) (tempFile, error) {
		return fakeTempFile{name: name, err: errors.New("close denied")}, nil
	}
	t.Cleanup(func() { createTempFile = original })

	if err := verifyDataDir(dir); err == nil || !strings.Contains(err.Error(), "close denied") {
		t.Fatalf("verifyDataDir error = %v, want the close error", err)
	}
	warnings := Preflight(model.RunConfig{}, dir)
	warning := findWarning(warnings, "data_dir_unwritable")
	if warning == nil {
		t.Fatalf("missing data_dir_unwritable warning: %+v", warnings)
	}
	if !strings.Contains(warning.Message, "close denied") {
		t.Fatalf("message = %q, want the close error", warning.Message)
	}
}
