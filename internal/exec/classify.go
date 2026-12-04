package exec

import (
	"context"
	"errors"
	"net"
	"strings"

	"crestload/internal/model"
)

// Error classes that other packages branch on. Keeping them here means the
// classifier and its consumers cannot drift apart.
const (
	// ClassLocalSocket covers failures where the generator itself ran out of a
	// local resource (ephemeral ports, file descriptors, socket buffers).
	ClassLocalSocket = model.LocalSocketClass
	// ClassTimeout covers a deadline that expired before the response completed.
	ClassTimeout = "timeout"
)

// ClassifyNetworkError maps transport errors to a stable error class and the
// target/generator outcome used by metrics. It never returns an empty outcome.
func ClassifyNetworkError(err error) (string, model.Outcome) {
	if err == nil {
		return "", model.OutcomeSuccess
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout", model.OutcomeTargetError
	}
	var nerr net.Error
	if errors.As(err, &nerr) && nerr.Timeout() {
		return "timeout", model.OutcomeTargetError
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return "dns", model.OutcomeTargetError
	}
	s := strings.ToLower(err.Error())
	switch {
	case strings.Contains(s, "cannot assign requested address"),
		strings.Contains(s, "only one usage of each socket address"),
		strings.Contains(s, "address already in use"),
		strings.Contains(s, "too many open files"),
		strings.Contains(s, "no buffer space available"),
		strings.Contains(s, "insufficient buffer space"):
		return ClassLocalSocket, model.OutcomeGeneratorError
	case strings.Contains(s, "connection refused"):
		return "conn_refused", model.OutcomeTargetError
	case strings.Contains(s, "no such host"):
		return "dns", model.OutcomeTargetError
	case strings.Contains(s, "tls:"):
		return "tls", model.OutcomeTargetError
	case strings.Contains(s, "connection reset"),
		strings.Contains(s, "broken pipe"),
		strings.Contains(s, "unexpected eof"),
		strings.Contains(s, "server closed"),
		strings.Contains(s, "use of closed network connection"):
		return "reset", model.OutcomeTargetError
	default:
		return "network", model.OutcomeTargetError
	}
}

// TruncateString shortens s to at most n bytes, appending an ellipsis marker
// when it was cut. It is used for bounded error samples in reports.
func TruncateString(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
