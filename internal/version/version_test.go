package version

import (
	"runtime"
	"strings"
	"testing"
)

func TestGoVersion(t *testing.T) {
	got := GoVersion()
	if got != runtime.Version() {
		t.Fatalf("GoVersion() = %q, want runtime.Version() = %q", got, runtime.Version())
	}
	if got == "" {
		t.Fatal("GoVersion() is empty")
	}
}

func TestString(t *testing.T) {
	originalVersion, originalCommit, originalBuildDate := Version, Commit, BuildDate
	t.Cleanup(func() {
		Version, Commit, BuildDate = originalVersion, originalCommit, originalBuildDate
	})

	Version = "v1.2.3"
	Commit = "abc1234"
	BuildDate = "2026-01-02T03:04:05Z"
	want := "Crestload v1.2.3 (abc1234, 2026-01-02T03:04:05Z, " + runtime.Version() + ")"
	if got := String(); got != want {
		t.Fatalf("String() = %q, want %q", got, want)
	}
	if !strings.HasPrefix(String(), "Crestload ") {
		t.Fatalf("String() = %q, want a crestload prefix", String())
	}
	if strings.Count(String(), runtime.Version()) != 1 {
		t.Fatalf("String() = %q, want the Go version exactly once", String())
	}
}
