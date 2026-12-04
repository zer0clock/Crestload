package script

import (
	"context"
	"fmt"
	"sync"
	"time"

	"crestload/internal/exec"
	"crestload/internal/model"
)

// fakeHost is a thread-safe exec.Host used by the tests. Each VU gets its own
// instance, mirroring the engine contract.
type fakeHost struct {
	mu      sync.Mutex
	vuid    int
	baseURL string
	vars    map[string]string
	iter    int64

	// handler produces the response for one request; nil means 200 with "{}".
	handler func(*exec.HTTPRequest) *exec.HTTPResponse

	requests   []recordedRequest
	begun      []string
	ended      []model.Outcome
	auto       []autoTxn
	scriptErrs []scriptErrRecord
	logs       []string
	custom     []customRecord

	activeTxns  int
	startedTxns int
	beginErr    error
}

type recordedRequest struct {
	method  string
	url     string
	name    string
	headers map[string]string
	body    string
	timeout time.Duration
	expect  []int
}

type autoTxn struct {
	name    string
	started time.Time
	outcome model.Outcome
	elapsed time.Duration
}

type customRecord struct {
	name  string
	kind  string
	value float64
}

type scriptErrRecord struct {
	class string
	err   error
}

func newFakeHost(vuid int) *fakeHost {
	return &fakeHost{vuid: vuid, vars: map[string]string{}}
}

func (h *fakeHost) VUID() int               { return h.vuid }
func (h *fakeHost) Iteration() int64        { return h.iter }
func (h *fakeHost) BaseURL() string         { return h.baseURL }
func (h *fakeHost) Vars() map[string]string { return h.vars }

func (h *fakeHost) Do(_ context.Context, req *exec.HTTPRequest) *exec.HTTPResponse {
	h.mu.Lock()
	h.requests = append(h.requests, recordedRequest{
		method:  req.Method,
		url:     req.URL,
		name:    req.Name,
		headers: cloneStrings(req.Headers),
		body:    string(req.Body),
		timeout: req.Timeout,
		expect:  append([]int(nil), req.ExpectedStatus...),
	})
	handler := h.handler
	h.mu.Unlock()
	if handler != nil {
		if resp := handler(req); resp != nil {
			return resp
		}
	}
	return &exec.HTTPResponse{
		Status:  200,
		Header:  map[string][]string{"Content-Type": {"application/json"}},
		Body:    []byte("{}"),
		Elapsed: time.Millisecond,
		Outcome: model.OutcomeSuccess,
	}
}

func (h *fakeHost) BeginTransaction(_ context.Context, name string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.beginErr != nil {
		return h.beginErr
	}
	if h.activeTxns > 0 {
		return fmt.Errorf("transaction %q: nested transactions are not supported", name)
	}
	h.activeTxns++
	h.startedTxns++
	h.begun = append(h.begun, name)
	return nil
}

func (h *fakeHost) EndTransaction(_ context.Context, outcome model.Outcome) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.activeTxns > 0 {
		h.activeTxns--
	}
	h.ended = append(h.ended, outcome)
}

func (h *fakeHost) RecordAutoTransaction(_ context.Context, name string, started time.Time, outcome model.Outcome) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.auto = append(h.auto, autoTxn{name: name, started: started, outcome: outcome, elapsed: time.Since(started)})
}

func (h *fakeHost) TransactionsStarted() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.startedTxns
}

func (h *fakeHost) RecordCustom(name, kind string, value float64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.custom = append(h.custom, customRecord{name: name, kind: kind, value: value})
}

func (h *fakeHost) customRecords() []customRecord {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]customRecord(nil), h.custom...)
}

func (h *fakeHost) RecordScriptError(_ context.Context, class string, err error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.scriptErrs = append(h.scriptErrs, scriptErrRecord{class: class, err: err})
}

func (h *fakeHost) Logf(_ context.Context, format string, args ...any) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.logs = append(h.logs, fmt.Sprintf(format, args...))
}

// snapshot helpers ---------------------------------------------------------

func (h *fakeHost) requestCount() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.requests)
}

func (h *fakeHost) requestAt(i int) recordedRequest {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.requests[i]
}

func (h *fakeHost) urls() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make([]string, len(h.requests))
	for i, r := range h.requests {
		out[i] = r.url
	}
	return out
}

func (h *fakeHost) autoTxns() []autoTxn {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]autoTxn(nil), h.auto...)
}

func (h *fakeHost) begunTxns() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.begun...)
}

func (h *fakeHost) endedTxns() []model.Outcome {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]model.Outcome(nil), h.ended...)
}

func (h *fakeHost) errors() []scriptErrRecord {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]scriptErrRecord(nil), h.scriptErrs...)
}

func (h *fakeHost) logLines() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.logs...)
}

func (h *fakeHost) varSnapshot() map[string]string {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make(map[string]string, len(h.vars))
	for k, v := range h.vars {
		out[k] = v
	}
	return out
}

func cloneStrings(m map[string]string) map[string]string {
	if m == nil {
		return nil
	}
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// jsonResponse builds a JSON HTTP response with the given status/body.
func jsonResponse(status int, body string) *exec.HTTPResponse {
	return &exec.HTTPResponse{
		Status:  status,
		Header:  map[string][]string{"Content-Type": {"application/json"}, "X-Request-Id": {"req-42"}},
		Body:    []byte(body),
		Elapsed: 12 * time.Millisecond,
		Outcome: model.OutcomeSuccess,
	}
}

// failedResponse builds a target-error response.
func failedResponse(status int) *exec.HTTPResponse {
	return &exec.HTTPResponse{
		Status:     status,
		Header:     map[string][]string{},
		Body:       []byte("nope"),
		Elapsed:    3 * time.Millisecond,
		Err:        fmt.Errorf("unexpected status %d", status),
		ErrorClass: "status",
		Outcome:    model.OutcomeTargetError,
	}
}

// generatorErrResponse builds a generator-error response.
func generatorErrResponse() *exec.HTTPResponse {
	return &exec.HTTPResponse{
		Elapsed:    time.Millisecond,
		Err:        fmt.Errorf("connection refused"),
		ErrorClass: "network",
		Outcome:    model.OutcomeGeneratorError,
	}
}
