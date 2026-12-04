package script

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"crestload/internal/exec"
	"crestload/internal/model"
)

// TestExamplesRunAgainstFakeHost is a smoke test for the shipped examples: it
// compiles them, runs every task/hook against a fake host serving a superset of
// the JSON fields the examples read, and checks that no script error occurs.
// Validation alone only covers the registration phase; this test exercises the
// task bodies and the full builtin surface they use.
func TestExamplesRunAgainstFakeHost(t *testing.T) {
	matches, err := filepath.Glob(filepath.Join("..", "..", "examples", "*.star"))
	if err != nil {
		t.Fatalf("glob examples: %v", err)
	}
	if len(matches) == 0 {
		t.Fatal("no example scripts found")
	}
	handler := func(*exec.HTTPRequest) *exec.HTTPResponse {
		return &exec.HTTPResponse{
			Status:  200,
			Header:  http.Header{"X-Request-Id": {"req-1"}, "ETag": {"etag-1"}},
			Body:    []byte(`{"data":{"token":"tok","items":[],"order_id":7},"token":"tok","title":"demo"}`),
			Elapsed: time.Millisecond,
			Outcome: model.OutcomeSuccess,
		}
	}
	for _, path := range matches {
		t.Run(filepath.Base(path), func(t *testing.T) {
			src, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read %s: %v", path, err)
			}
			prog := compileOK(t, string(src), Options{Filename: filepath.Base(path), BaseURL: "http://example.test"})
			// Think time is irrelevant to this smoke test; zero it so the test
			// exercises 200 iterations of task bodies in milliseconds.
			for i := range prog.tasks {
				prog.tasks[i].WaitMinMS = 0
				prog.tasks[i].WaitMaxMS = 0
			}
			host := newFakeHost(1)
			host.handler = handler
			vu := prog.NewVU(host)
			if err := vu.Start(t.Context()); err != nil {
				t.Fatalf("Start: %v", err)
			}
			for i := 0; i < 200; i++ {
				if err := vu.Iterate(t.Context()); err != nil {
					t.Fatalf("iteration %d: %v", i, err)
				}
			}
			vu.Stop(t.Context())
			if errs := host.errors(); len(errs) != 0 {
				t.Fatalf("script errors: %+v", errs)
			}
			if host.requestCount() == 0 {
				t.Fatal("examples made no HTTP requests")
			}
			if len(host.autoTxns()) == 0 && len(host.begunTxns()) == 0 {
				t.Fatal("examples recorded no transactions")
			}
		})
	}
}
