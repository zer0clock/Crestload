package engine

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"crestload/internal/exec"
	"crestload/internal/model"
)

type groupRecorder struct {
	mu           sync.Mutex
	requests     map[string]int
	transactions map[string]int
}

func newGroupRecorder() *groupRecorder {
	return &groupRecorder{requests: map[string]int{}, transactions: map[string]int{}}
}

func (g *groupRecorder) RecordRequest(string, model.Outcome, time.Duration, int64, int64, string) {}
func (g *groupRecorder) RecordTransaction(string, model.Outcome, time.Duration)                   {}
func (g *groupRecorder) RecordError(string, string, string, string)                               {}
func (g *groupRecorder) SetUsers(model.UsersSnapshot)                                             {}

func (g *groupRecorder) RecordRequestGroup(group, _ string, _ model.Outcome, _ time.Duration) {
	g.mu.Lock()
	g.requests[group]++
	g.mu.Unlock()
}

func (g *groupRecorder) RecordTransactionGroup(group, _ string, _ model.Outcome, _ time.Duration) {
	g.mu.Lock()
	g.transactions[group]++
	g.mu.Unlock()
}

func TestHostRecordsGroupsFromContext(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()
	rec := newGroupRecorder()
	eng, err := New(Config{RunID: "groups", RunConfig: loadCfg(t), Factory: idleFactory{}, Recorder: rec, Logger: testLogger()})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	host := newVUHost(eng, 1)
	ctx := exec.WithGroup(context.Background(), "checkout")
	if resp := host.Do(ctx, &exec.HTTPRequest{Method: http.MethodGet, URL: srv.URL + "/ok"}); resp.Outcome != model.OutcomeSuccess {
		t.Fatalf("response = %+v", resp)
	}
	if err := host.BeginTransaction(ctx, "tx"); err != nil {
		t.Fatalf("begin: %v", err)
	}
	host.EndTransaction(ctx, model.OutcomeSuccess)
	host.BeginTransaction(context.Background(), "ungrouped")
	host.EndTransaction(context.Background(), model.OutcomeSuccess)
	host.RecordAutoTransaction(exec.WithGroup(context.Background(), "browse"), "flow:x", time.Now(), model.OutcomeSuccess)

	rec.mu.Lock()
	defer rec.mu.Unlock()
	if rec.requests["checkout"] != 1 || rec.transactions["checkout"] != 1 {
		t.Fatalf("groups = %+v/%+v", rec.requests, rec.transactions)
	}
	if rec.transactions["browse"] != 1 {
		t.Fatalf("auto transaction group missing: %+v", rec.transactions)
	}
	if len(rec.transactions) != 2 {
		t.Fatalf("ungrouped transaction recorded: %+v", rec.transactions)
	}
}

func TestExecGroupHelpers(t *testing.T) {
	ctx := context.Background()
	if exec.Group(ctx) != "" {
		t.Fatal("empty context has a group")
	}
	if exec.WithGroup(ctx, "") != ctx {
		t.Fatal("empty group changed context")
	}
	grouped := exec.WithGroup(ctx, "g")
	if exec.Group(grouped) != "g" {
		t.Fatal("group not stored")
	}
}
