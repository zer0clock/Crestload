package engine

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"crestload/internal/exec"
	"crestload/internal/model"
)

// shedRecorder counts RecordShed on top of the shared fake recorder.
type shedRecorder struct {
	*fakeRecorder
	mu   sync.Mutex
	shed int64
}

func newShedRecorder() *shedRecorder {
	return &shedRecorder{fakeRecorder: newFakeRecorder()}
}

func (r *shedRecorder) RecordShed(n int64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.shed += n
}

func (r *shedRecorder) shedTotal() int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.shed
}

// fixedGate builds a gate with a controllable clock and a recorder of sleeps.
func fixedGate() (*shedGate, *[]time.Duration) {
	gate := newShedGate()
	now := time.Unix(1700000000, 0)
	gate.now = func() time.Time { return now }
	slept := make([]time.Duration, 0, 4)
	gate.sleep = func(_ context.Context, d time.Duration) bool {
		slept = append(slept, d)
		return true
	}
	gate.rnd = func() float64 { return 0.5 }
	return gate, &slept
}

func TestShedBackoffGrowsAndCaps(t *testing.T) {
	gate := newShedGate()
	gate.rnd = func() float64 { return 0.5 } // neutral jitter

	if got := gate.backoff(shedAfterFailures); got != shedBaseDelay {
		t.Fatalf("first backoff = %v, want %v", got, shedBaseDelay)
	}
	if got := gate.backoff(shedAfterFailures + 1); got != 2*shedBaseDelay {
		t.Fatalf("second backoff = %v, want %v", got, 2*shedBaseDelay)
	}
	if got := gate.backoff(100); got != shedMaxDelay {
		t.Fatalf("backoff after many failures = %v, want the %v cap", got, shedMaxDelay)
	}

	previous := time.Duration(0)
	for failures := int64(1); failures <= 20; failures++ {
		got := gate.backoff(failures)
		if got < previous {
			t.Fatalf("backoff at %d failures = %v, smaller than %v", failures, got, previous)
		}
		if got > shedMaxDelay {
			t.Fatalf("backoff at %d failures = %v, above the %v cap", failures, got, shedMaxDelay)
		}
		previous = got
	}
}

func TestShedBackoffJitterStaysInBounds(t *testing.T) {
	gate := newShedGate()
	gate.rnd = func() float64 { return 0 }
	low := gate.backoff(shedAfterFailures)
	gate.rnd = func() float64 { return 1 }
	high := gate.backoff(shedAfterFailures)

	if low != time.Duration(float64(shedBaseDelay)*(1-shedJitter)) {
		t.Fatalf("low jitter = %v", low)
	}
	if high != time.Duration(float64(shedBaseDelay)*(1+shedJitter)) {
		t.Fatalf("high jitter = %v", high)
	}
}

func TestShedGateStaysOpenBelowThreshold(t *testing.T) {
	gate, slept := fixedGate()
	for index := 0; index < shedAfterFailures-1; index++ {
		gate.record(model.OutcomeGeneratorError, exec.ClassLocalSocket)
	}
	if gate.wait(context.Background()) {
		t.Fatalf("gate closed after %d failures, want open", shedAfterFailures-1)
	}
	if len(*slept) != 0 {
		t.Fatalf("slept %d times below the threshold", len(*slept))
	}
}

func TestShedGateClosesOnRepeatedLocalSocketFailures(t *testing.T) {
	gate, slept := fixedGate()
	for index := 0; index < shedAfterFailures; index++ {
		gate.record(model.OutcomeGeneratorError, exec.ClassLocalSocket)
	}
	if !gate.wait(context.Background()) {
		t.Fatalf("gate stayed open after %d local socket failures", shedAfterFailures)
	}
	if len(*slept) != 1 {
		t.Fatalf("sleeps = %d, want 1", len(*slept))
	}
	if gate.shedCount() != 1 {
		t.Fatalf("shedCount = %d, want 1", gate.shedCount())
	}
	if delay := (*slept)[0]; delay < shedBaseDelay {
		t.Fatalf("slept %v, want at least %v", delay, shedBaseDelay)
	}
}

// TestShedGateIgnoresTargetErrors keeps the backoff honest: a slow target is
// not a local resource problem, and slowing the generator there would hide the
// target's real capacity.
func TestShedGateIgnoresTargetErrors(t *testing.T) {
	gate, _ := fixedGate()
	for index := 0; index < 10; index++ {
		gate.record(model.OutcomeTargetError, exec.ClassTimeout)
		gate.record(model.OutcomeTargetError, "conn_refused")
	}
	if gate.wait(context.Background()) {
		t.Fatalf("gate closed on target errors, want open")
	}
}

// TestShedGateKeepsStormWindowOnSuccess pins the anti-thundering-herd rule: a
// single success inside the storm window must not release every VU back onto
// the exhausted resource.
func TestShedGateKeepsStormWindowOnSuccess(t *testing.T) {
	gate, _ := fixedGate()
	for index := 0; index < shedAfterFailures; index++ {
		gate.record(model.OutcomeGeneratorError, exec.ClassLocalSocket)
	}
	gate.record(model.OutcomeSuccess, "")
	if !gate.wait(context.Background()) {
		t.Fatalf("a success inside the storm window reopened the gate")
	}
}

// TestShedGateReopensAfterStormExpires covers the recovery path: once the
// window lapses, one success clears the streak and the deadline.
func TestShedGateReopensAfterStormExpires(t *testing.T) {
	gate, _ := fixedGate()
	current := time.Unix(1700000000, 0)
	gate.now = func() time.Time { return current }
	for index := 0; index < shedAfterFailures; index++ {
		gate.record(model.OutcomeGeneratorError, exec.ClassLocalSocket)
	}
	current = current.Add(shedStormWindow + time.Millisecond)
	gate.record(model.OutcomeSuccess, "")
	if gate.wait(context.Background()) {
		t.Fatalf("gate stayed closed after the storm window expired")
	}
	if gate.stormUntil.Load() != 0 {
		t.Fatalf("stormUntil = %d, want cleared", gate.stormUntil.Load())
	}
}

// TestShedGateReleasesIdleOncePerStorm makes the cleanup callback visible:
// port exhaustion must free the idle pool, but not once per failing request.
func TestShedGateReleasesIdleOncePerStorm(t *testing.T) {
	gate, _ := fixedGate()
	current := time.Unix(1700000000, 0)
	gate.now = func() time.Time { return current }
	released := 0
	gate.onStorm = func() { released++ }
	for index := 0; index < 10; index++ {
		gate.record(model.OutcomeGeneratorError, exec.ClassLocalSocket)
	}
	if released != 1 {
		t.Fatalf("onStorm calls = %d, want 1 per storm", released)
	}
	current = current.Add(shedStormWindow + time.Millisecond)
	gate.record(model.OutcomeSuccess, "")
	for index := 0; index < 10; index++ {
		gate.record(model.OutcomeGeneratorError, exec.ClassLocalSocket)
	}
	if released != 2 {
		t.Fatalf("onStorm calls after a new storm = %d, want 2", released)
	}
}

func TestShedGateExpires(t *testing.T) {
	gate := newShedGate()
	current := time.Unix(1700000000, 0)
	gate.now = func() time.Time { return current }
	gate.rnd = func() float64 { return 0.5 }
	gate.sleep = func(context.Context, time.Duration) bool {
		t.Fatalf("gate slept after it expired")
		return true
	}
	for index := 0; index < shedAfterFailures; index++ {
		gate.record(model.OutcomeGeneratorError, exec.ClassLocalSocket)
	}
	current = current.Add(5 * time.Second)
	if gate.wait(context.Background()) {
		t.Fatalf("wait = true after the gate expired")
	}
}

func TestShedGateWaitHonoursContext(t *testing.T) {
	gate, _ := fixedGate()
	gate.sleep = func(ctx context.Context, _ time.Duration) bool { return ctx.Err() != nil }
	for index := 0; index < shedAfterFailures; index++ {
		gate.record(model.OutcomeGeneratorError, exec.ClassLocalSocket)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if !gate.wait(ctx) {
		t.Fatalf("wait = false, want true even when the context ends first")
	}
}

func TestShedSleep(t *testing.T) {
	if !shedSleep(context.Background(), 0) {
		t.Fatalf("zero-duration sleep = false, want true")
	}
	if !shedSleep(context.Background(), time.Millisecond) {
		t.Fatalf("timer sleep = false, want true")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if shedSleep(ctx, time.Second) {
		t.Fatalf("canceled sleep = true, want false")
	}
}

// TestRecordRequestFeedsTheShedGate covers the single hook both the HTTP and
// the protocol paths pass through.
func TestRecordRequestFeedsTheShedGate(t *testing.T) {
	recorder := newShedRecorder()
	engine := &Engine{cfg: Config{Recorder: recorder}, shed: newShedGate()}
	engine.shed.sleep = func(context.Context, time.Duration) bool { return true }
	host := &vuHost{eng: engine, vuID: 1, vars: map[string]string{}}

	for index := 0; index < shedAfterFailures; index++ {
		host.recordRequest("http-echo", model.OutcomeGeneratorError, time.Millisecond, 0, 0, exec.ClassLocalSocket)
	}
	if !engine.shed.wait(context.Background()) {
		t.Fatalf("recordRequest did not close the gate")
	}

	engine.recordShed(3)
	if got := recorder.shedTotal(); got != 3 {
		t.Fatalf("recorded shed = %d, want 3", got)
	}
	if got := recorder.requests["http-echo"]; got != int64(shedAfterFailures) {
		t.Fatalf("recorded requests = %d, want %d", got, shedAfterFailures)
	}
}

// TestReleaseIdleConnsHandlesMissingClient keeps the storm callback safe for a
// directly constructed engine (tests and the Starlark path build one).
func TestReleaseIdleConnsHandlesMissingClient(t *testing.T) {
	engine := &Engine{}
	engine.releaseIdleConns() // must not panic without a client

	engine.client = &httpClient{Client: &http.Client{Transport: &http.Transport{}}}
	engine.releaseIdleConns() // closes an empty idle pool
}

// TestRecordShedWithoutRecorderSupport keeps the optional interface optional.
func TestRecordShedWithoutRecorderSupport(t *testing.T) {
	engine := &Engine{cfg: Config{Recorder: newFakeRecorder()}, shed: newShedGate()}
	engine.recordShed(2) // must not panic when the recorder has no RecordShed
}

func TestProtocolShedGate(t *testing.T) {
	gate, _ := fixedGate()
	for range shedAfterFailures {
		gate.record(model.OutcomeTargetError, "ws_dial_timeout")
	}
	if gate.wait(context.Background()) {
		t.Fatal("target timeout closed gate")
	}
	for range shedAfterFailures {
		gate.record(model.OutcomeGeneratorError, "ws_dial_local_socket")
	}
	if !gate.wait(context.Background()) {
		t.Fatal("WS local errors failed to close gate")
	}
}
