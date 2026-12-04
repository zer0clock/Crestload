// Package exec defines the boundary between a scenario/script runtime and the
// load engine. The engine implements Host; YAML and Starlark runtimes call it
// for every HTTP request and transaction so metrics are always recorded once.
package exec

import (
	"context"
	"net/http"
	"time"

	"crestload/internal/model"
)

// groupKey carries the metric group of the current step/transaction.
type groupKey struct{}

// WithGroup tags a context with a metric group name.
func WithGroup(ctx context.Context, group string) context.Context {
	if group == "" {
		return ctx
	}
	return context.WithValue(ctx, groupKey{}, group)
}

// Group returns the metric group carried by ctx, or "".
func Group(ctx context.Context) string {
	group, _ := ctx.Value(groupKey{}).(string)
	return group
}

// HTTPRequest is a fully rendered request ready to execute.
type HTTPRequest struct {
	// Prepared is an immutable net/http prototype for a literal YAML request.
	// Its GetBody, when present, is created by net/http for a bytes.Reader.
	Prepared       *http.Request
	Method         string
	URL            string
	Name           string // metric name; empty derives from method+path
	Headers        map[string]string
	Body           []byte
	Timeout        time.Duration
	MaxBodyBytes   int64
	CaptureBody    bool                      // false: body is drained and only counted
	ExpectedStatus []int                     // nil means 200-399
	Check          func(*HTTPResponse) error // optional assertions/extraction
}

// HTTPResponse is the result of one HTTP attempt.
type HTTPResponse struct {
	Status     int
	Header     http.Header
	Body       []byte
	Elapsed    time.Duration
	BytesIn    int64
	BytesOut   int64
	Err        error
	ErrorClass string
	Outcome    model.Outcome
}

// Host is implemented per VU by the engine.
type Host interface {
	VUID() int
	Iteration() int64
	Vars() map[string]string
	BaseURL() string

	// Do executes one HTTP request, applies expected status/check, records the
	// request metrics and returns the response. It never panics on target errors.
	Do(ctx context.Context, req *HTTPRequest) *HTTPResponse

	// BeginTransaction starts an explicit business transaction. Nested
	// transactions return an error.
	BeginTransaction(ctx context.Context, name string) error
	// EndTransaction finishes the most recent explicit transaction.
	EndTransaction(ctx context.Context, outcome model.Outcome)
	// RecordAutoTransaction records a flow iteration as a transaction when the
	// runtime did not open an explicit transaction.
	RecordAutoTransaction(ctx context.Context, name string, started time.Time, outcome model.Outcome)
	// TransactionsStarted returns how many explicit transactions have been
	// started by this VU so far.
	TransactionsStarted() int

	// RecordScriptError records a scenario/script failure.
	RecordScriptError(ctx context.Context, class string, err error)
	// Logf writes a rate-limited line to the run log.
	Logf(ctx context.Context, format string, args ...any)
	// RecordCustom records one user-defined metric sample (counter/gauge/trend).
	RecordCustom(name, kind string, value float64)
}
