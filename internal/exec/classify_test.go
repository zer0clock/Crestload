package exec

import (
	"context"
	"errors"
	"net"
	"testing"

	"crestload/internal/model"
)

type testTimeoutError struct{}

func (testTimeoutError) Error() string   { return "timeout" }
func (testTimeoutError) Timeout() bool   { return true }
func (testTimeoutError) Temporary() bool { return true }

func TestClassifyNetworkError(t *testing.T) {
	cases := []struct {
		err     error
		class   string
		outcome model.Outcome
	}{
		{context.DeadlineExceeded, "timeout", model.OutcomeTargetError},
		{testTimeoutError{}, "timeout", model.OutcomeTargetError},
		{&net.DNSError{Name: "example"}, "dns", model.OutcomeTargetError},
		{errors.New("dial tcp: connectex: Only one usage of each socket address"), "local_socket", model.OutcomeGeneratorError},
		{errors.New("dial tcp: cannot assign requested address"), "local_socket", model.OutcomeGeneratorError},
		{errors.New("listen tcp: too many open files"), "local_socket", model.OutcomeGeneratorError},
		{errors.New("dial tcp: connection refused"), "conn_refused", model.OutcomeTargetError},
		{errors.New("lookup x: no such host"), "dns", model.OutcomeTargetError},
		{errors.New("tls: handshake failure"), "tls", model.OutcomeTargetError},
		{errors.New("read: connection reset by peer"), "reset", model.OutcomeTargetError},
		{errors.New("unexpected eof"), "reset", model.OutcomeTargetError},
		{errors.New("mystery"), "network", model.OutcomeTargetError},
	}
	for _, tc := range cases {
		class, outcome := ClassifyNetworkError(tc.err)
		if class != tc.class || outcome != tc.outcome {
			t.Fatalf("%v => %s/%s want %s/%s", tc.err, class, outcome, tc.class, tc.outcome)
		}
	}
	if class, outcome := ClassifyNetworkError(nil); class != "" || outcome != model.OutcomeSuccess {
		t.Fatalf("nil => %s/%s", class, outcome)
	}
}

func TestTruncateString(t *testing.T) {
	if got := TruncateString("abcdef", 3); got != "abc..." {
		t.Fatalf("truncate = %q", got)
	}
	if got := TruncateString("abc", 3); got != "abc" {
		t.Fatalf("short = %q", got)
	}
}
