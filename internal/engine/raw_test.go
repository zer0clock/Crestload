package engine

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"crestload/internal/exec"
	"crestload/internal/model"
)

func TestShouldSample(t *testing.T) {
	if !shouldSample(1, 1, 1) || !shouldSample(1.5, 9, 9) {
		t.Fatal("rate >= 1 must sample")
	}
	if shouldSample(0, 1, 1) || shouldSample(-1, 1, 1) {
		t.Fatal("rate <= 0 must not sample")
	}
	seen := 0
	for vu := 1; vu < 100; vu++ {
		if shouldSample(0.5, vu, int64(vu*7)) {
			seen++
		}
	}
	if seen == 0 || seen == 99 {
		t.Fatalf("50%% sampling was all-or-nothing: %d/99", seen)
	}
}

func TestRawRingPushDrainAndOverflow(t *testing.T) {
	ring := newRawRing()
	if got := ring.drain(nil); len(got) != 0 {
		t.Fatalf("empty drain = %d", len(got))
	}
	for i := 0; i < 5; i++ {
		ring.push(RawSample{Name: "x", At: int64(i)})
	}
	batch := ring.drain(nil)
	if len(batch) != 5 || batch[4].At != 4 {
		t.Fatalf("batch = %+v", batch)
	}
	if got := ring.drain(nil); len(got) != 0 {
		t.Fatalf("second drain = %d", len(got))
	}
	for i := 0; i < rawRingCapacity+7; i++ {
		ring.push(RawSample{Name: "y"})
	}
	if dropped := ring.dropped.Load(); dropped != 7 {
		t.Fatalf("dropped = %d", dropped)
	}
	if got := ring.drain(nil); len(got) != rawRingCapacity {
		t.Fatalf("overflow drain = %d", len(got))
	}
}

func TestEngineRawDefaultRateAndSamplingSkip(t *testing.T) {
	cfg := loadCfg(t)
	eng, err := New(Config{
		RunID: "rawrate", RunConfig: cfg, Factory: idleFactory{}, Recorder: newFakeRecorder(), Logger: testLogger(),
		Raw: &RawOptions{SampleRate: 0, Sink: func([]RawSample) error { return nil }},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if eng.rawRate != 1 {
		t.Fatalf("default raw rate = %v", eng.rawRate)
	}
	sampled, _ := eng.RawStats()
	host := newVUHost(eng, 1)
	host.iter = 0
	host.pushRawRequest("x", model.OutcomeSuccess, time.Millisecond, 1, 1, 200)
	if after, _ := eng.RawStats(); after <= sampled {
		t.Fatalf("default rate should sample: %d -> %d", sampled, after)
	}
	partial, err := New(Config{
		RunID: "rawhalf", RunConfig: cfg, Factory: idleFactory{}, Recorder: newFakeRecorder(), Logger: testLogger(),
		Raw: &RawOptions{SampleRate: 0.5, Sink: func([]RawSample) error { return nil }},
	})
	if err != nil {
		t.Fatalf("New partial: %v", err)
	}
	partialHost := newVUHost(partial, 1)
	partialHost.iter = 0
	partialHost.pushRawRequest("x", model.OutcomeSuccess, time.Millisecond, 1, 1, 200)
	if sampled, _ := partial.RawStats(); sampled != 0 {
		t.Fatalf("deterministically skipped sample was recorded: %d", sampled)
	}
}

func TestEngineRawSamples(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()
	var mu sync.Mutex
	var samples []RawSample
	cfg := loadCfg(t)
	rec := newFakeRecorder()
	eng, err := New(Config{
		RunID: "raw", RunConfig: cfg, Factory: idleFactory{}, Recorder: rec, Logger: testLogger(),
		Raw: &RawOptions{SampleRate: 1, Sink: func(batch []RawSample) error {
			mu.Lock()
			samples = append(samples, batch...)
			mu.Unlock()
			return nil
		}},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	host := newVUHost(eng, 1)
	for i := 0; i < 20; i++ {
		if resp := host.Do(context.Background(), &exec.HTTPRequest{Method: http.MethodGet, URL: srv.URL + "/ok"}); resp.Outcome != model.OutcomeSuccess {
			t.Fatalf("response = %+v", resp)
		}
		host.BeginTransaction(context.Background(), "tx")
		host.EndTransaction(context.Background(), model.OutcomeSuccess)
	}
	eng.drainRaw()
	mu.Lock()
	count := len(samples)
	mu.Unlock()
	if count < 40 {
		t.Fatalf("samples = %d, want request+transaction samples", count)
	}
	if sampled, dropped := eng.RawStats(); sampled < 40 || dropped != 0 {
		t.Fatalf("stats = %d/%d", sampled, dropped)
	}
}

func TestEngineRawSinkFailureDisables(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer srv.Close()
	cfg := loadCfg(t)
	eng, err := New(Config{
		RunID: "rawfail", RunConfig: cfg, Factory: idleFactory{}, Recorder: newFakeRecorder(), Logger: testLogger(),
		Raw: &RawOptions{SampleRate: 1, Sink: func([]RawSample) error { return errors.New("boom") }},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	host := newVUHost(eng, 1)
	host.Do(context.Background(), &exec.HTTPRequest{Method: http.MethodGet, URL: srv.URL + "/ok"})
	eng.drainRaw()
	if !eng.rawDisabled.Load() {
		t.Fatal("sink failure did not disable raw output")
	}
	host.Do(context.Background(), &exec.HTTPRequest{Method: http.MethodGet, URL: srv.URL + "/again"})
	eng.drainRaw()
	eng.pushRaw(RawSample{Name: "disabled"})
	eng.drainRaw()
}

func TestEngineWithoutRaw(t *testing.T) {
	cfg := loadCfg(t)
	eng, err := New(Config{RunID: "noraw", RunConfig: cfg, Factory: idleFactory{}, Recorder: newFakeRecorder(), Logger: testLogger()})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if sampled, dropped := eng.RawStats(); sampled != 0 || dropped != 0 {
		t.Fatalf("stats = %d/%d", sampled, dropped)
	}
	host := newVUHost(eng, 1)
	host.pushRawRequest("x", model.OutcomeSuccess, time.Millisecond, 1, 1, 200)
	host.pushRawTransaction("t", model.OutcomeSuccess, time.Millisecond)
	eng.pushRaw(RawSample{Name: "direct"})
	eng.drainRaw()
}

func TestEngineRawRunDrainsAtEnd(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()
	cfg := loadCfg(t)
	cfg.DurationSeconds = 1
	var mu sync.Mutex
	total := 0
	eng, err := New(Config{
		RunID: "rawrun", RunConfig: cfg, Factory: andThenFactory{srv.URL}, Recorder: newFakeRecorder(), Logger: testLogger(),
		Raw: &RawOptions{SampleRate: 1, Sink: func(batch []RawSample) error {
			mu.Lock()
			total += len(batch)
			mu.Unlock()
			return nil
		}},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	if err := eng.Run(context.Background()); err != nil {
		t.Fatalf("Run: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if total == 0 {
		t.Fatal("no raw samples were flushed at the end of the run")
	}
}

// andThenFactory runs one request per iteration against url.
type andThenFactory struct{ url string }

func (f andThenFactory) NewVU(_ int, host exec.Host) (Executor, error) {
	return &oneRequestExecutor{url: f.url, host: host}, nil
}

type oneRequestExecutor struct {
	url  string
	host exec.Host
}

func (e *oneRequestExecutor) Start(context.Context) error { return nil }

func (e *oneRequestExecutor) Iterate(ctx context.Context) error {
	resp := e.host.Do(ctx, &exec.HTTPRequest{Method: http.MethodGet, URL: e.url + "/ok", CaptureBody: true})
	_ = resp
	return nil
}
func (e *oneRequestExecutor) Stop(context.Context) {}
