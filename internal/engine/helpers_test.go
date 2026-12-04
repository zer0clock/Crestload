package engine

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"crestload/internal/exec"
	"crestload/internal/model"
	"crestload/internal/scenario"
)

type testTimeoutError struct{}

func (testTimeoutError) Error() string   { return "timeout" }
func (testTimeoutError) Timeout() bool   { return true }
func (testTimeoutError) Temporary() bool { return true }

func TestHostHelpers(t *testing.T) {
	cfg := model.DefaultRunConfig()
	cfg.Users = 1
	cfg.SpawnRate = 1
	cfg.BaseURL = "http://127.0.0.1:1"
	cfg.Normalize()
	rec := newFakeRecorder()
	eng, err := New(Config{
		RunID: "helpers", RunConfig: cfg, Factory: idleFactory{}, Recorder: rec,
		Logger: testLogger(), BaseURL: "http://127.0.0.1:1",
	})
	if err != nil {
		t.Fatal(err)
	}
	h := newVUHost(eng, 7)
	if h.VUID() != 7 || h.BaseURL() != "http://127.0.0.1:1" {
		t.Fatalf("host identity: %d %q", h.VUID(), h.BaseURL())
	}
	if err := h.BeginTransaction(context.Background(), "tx"); err != nil {
		t.Fatal(err)
	}
	if err := h.BeginTransaction(context.Background(), "nested"); err == nil {
		t.Fatal("expected nested transaction error")
	}
	if h.TransactionsStarted() != 1 {
		t.Fatalf("tx count = %d", h.TransactionsStarted())
	}
	h.EndTransaction(context.Background(), model.OutcomeSuccess)
	h.EndTransaction(context.Background(), model.OutcomeSuccess)
	h.RecordAutoTransaction(context.Background(), "flow:x", time.Now(), model.OutcomeSuccess)
	h.RecordScriptError(context.Background(), "script", errors.New("boom"))
	h.Logf(context.Background(), "hello %d", 1)
	if rec.errors["script"] != 1 {
		t.Fatalf("script error not recorded: %+v", rec.errors)
	}
}

func TestEngineLifecycleHelpers(t *testing.T) {
	cfg := model.DefaultRunConfig()
	cfg.Users = 1
	cfg.SpawnRate = 100
	cfg.Normalize()
	rec := newFakeRecorder()
	eng, err := New(Config{RunID: "life", RunConfig: cfg, Factory: idleFactory{}, Recorder: rec, Logger: testLogger()})
	if err != nil {
		t.Fatal(err)
	}
	if eng.Aborted() {
		t.Fatal("new engine is aborted")
	}
	eng.Stop()
	eng.Abort()
	if !eng.Aborted() {
		t.Fatal("Abort did not set the flag")
	}
	if got := eng.Users(); got.Target != 1 {
		t.Fatalf("users = %+v", got)
	}
}

type failingFactory struct{}

func (failingFactory) NewVU(int, exec.Host) (Executor, error) {
	return nil, errors.New("factory boom")
}

func TestVUInitFailureRecorded(t *testing.T) {
	cfg := model.DefaultRunConfig()
	cfg.Users = 1
	cfg.SpawnRate = 100
	cfg.DurationSeconds = 1
	cfg.Normalize()
	rec := newFakeRecorder()
	eng, err := New(Config{RunID: "fail-init", RunConfig: cfg, Factory: failingFactory{}, Recorder: rec, Logger: testLogger()})
	if err != nil {
		t.Fatal(err)
	}
	if err := eng.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if rec.errors["vu_init"] == 0 {
		t.Fatalf("expected vu_init error: %+v", rec.errors)
	}
}

func TestMiscHelpers(t *testing.T) {
	if got := deriveName("GET", "http://x/y?z=1"); got != "GET /y" {
		t.Fatalf("deriveName = %q", got)
	}
	if got := deriveName("POST", "http://x"); got != "POST /" {
		t.Fatalf("deriveName root = %q", got)
	}
	if got := resolveURL("http://x/", "/a"); got != "http://x/a" {
		t.Fatalf("resolve = %q", got)
	}
	if got := resolveURL("", "/a"); got != "/a" {
		t.Fatalf("resolve empty = %q", got)
	}
	if got := resolveURL("http://x", "https://y/z"); got != "https://y/z" {
		t.Fatalf("resolve absolute = %q", got)
	}
	if worseOutcome(model.OutcomeSuccess, model.OutcomeTargetError) != model.OutcomeTargetError {
		t.Fatal("target should win")
	}
	if worseOutcome(model.OutcomeTargetError, model.OutcomeGeneratorError) != model.OutcomeGeneratorError {
		t.Fatal("generator should win")
	}
	if !stepAllowsContinue(&scenario.RequestStep{ContinueOnError: true}) {
		t.Fatal("request continue_on_error")
	}
	if stepAllowsContinue(&scenario.SleepStep{}) {
		t.Fatal("sleep should not continue")
	}
	if got := exec.TruncateString("abcdef", 3); got != "abc..." {
		t.Fatalf("truncate = %q", got)
	}
	if !statusAllowed(200, nil) || !statusAllowed(399, nil) || statusAllowed(400, nil) {
		t.Fatal("default status rule")
	}
	if !statusAllowed(201, []int{201}) || statusAllowed(200, []int{201}) {
		t.Fatal("explicit status rule")
	}
	if got := checkErrorClass(&scenario.CheckError{Class: "assertion"}); got != "assertion" {
		t.Fatalf("check class = %q", got)
	}
	if got := checkErrorClass(errors.New("x")); got != "check" {
		t.Fatalf("check default = %q", got)
	}

	body, n, _, err := readResponseBody(strings.NewReader("hello"), false, 1024)
	if err != nil || body != nil || n != 5 {
		t.Fatalf("drain body: %q %d %v", body, n, err)
	}
	body, n, truncated, err := readResponseBody(strings.NewReader("abcdef"), true, 3)
	if err != nil || string(body) != "abc" || n != 6 || !truncated {
		t.Fatalf("capture body: %q %d %v %v", body, n, truncated, err)
	}
	body, n, _, err = readResponseBody(strings.NewReader("ab"), true, 10)
	if err != nil || string(body) != "ab" || n != 2 {
		t.Fatalf("small body: %q %d %v", body, n, err)
	}
	_ = io.Discard

	if err := new(yamlExecutor).sleepCtx(context.Background(), 0); err != nil {
		t.Fatalf("zero sleep: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := new(yamlExecutor).sleepCtx(ctx, time.Second); err == nil {
		t.Fatal("expected canceled sleep error")
	}
	if err := (&yamlExecutor{}).sleep(ctx, 0, 0); err == nil {
		t.Fatal("expected canceled sleep in executor")
	}
	_ = http.MethodGet
}

type idleFactory struct{}

func (idleFactory) NewVU(int, exec.Host) (Executor, error) { return idleExecutor{}, nil }

type idleExecutor struct{}

func (idleExecutor) Start(context.Context) error { return nil }
func (idleExecutor) Iterate(ctx context.Context) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(10 * time.Millisecond):
		return nil
	}
}
func (idleExecutor) Stop(context.Context) {}
