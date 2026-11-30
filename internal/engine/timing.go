package engine

import (
	"context"
	"crypto/tls"
	"net/http/httptrace"
	"sync"
	"time"
)

// requestTiming captures the connection phases of one HTTP request. It is only
// installed when timing is enabled; the hot path stays allocation-free
// otherwise.
//
// The net/http transport may run httptrace callbacks on a background dialing
// goroutine even after the response arrives (for example when a raced dial
// completes later), so every mutable field is guarded by mu.
type requestTiming struct {
	mu sync.Mutex

	start       time.Time
	dnsStart    time.Time
	dnsDone     time.Time
	connectFrom time.Time
	connectDone time.Time
	tlsStart    time.Time
	tlsDone     time.Time
	firstByte   time.Time
}

func (t *requestTiming) clientTrace() *httptrace.ClientTrace {
	mark := func(target *time.Time) func() {
		return func() {
			now := time.Now()
			t.mu.Lock()
			*target = now
			t.mu.Unlock()
		}
	}
	return &httptrace.ClientTrace{
		DNSStart:             func(httptrace.DNSStartInfo) { mark(&t.dnsStart)() },
		DNSDone:              func(httptrace.DNSDoneInfo) { mark(&t.dnsDone)() },
		ConnectStart:         func(string, string) { mark(&t.connectFrom)() },
		ConnectDone:          func(string, string, error) { mark(&t.connectDone)() },
		TLSHandshakeStart:    mark(&t.tlsStart),
		TLSHandshakeDone:     func(tls.ConnectionState, error) { mark(&t.tlsDone)() },
		GotFirstResponseByte: mark(&t.firstByte),
	}
}

// attach installs the trace on the request context.
func (t *requestTiming) attach(ctx context.Context) context.Context {
	return httptrace.WithClientTrace(ctx, t.clientTrace())
}

func span(from, to time.Time) time.Duration {
	if from.IsZero() || to.IsZero() || to.Before(from) {
		return 0
	}
	return to.Sub(from)
}

// phases returns the phase durations for a finished request. A request that
// never received a first byte (connect error, timeout) reports zeros.
func (t *requestTiming) phases(total time.Duration) (dns, connect, tlsPhase, ttfb, transfer time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	ttfb = span(t.start, t.firstByte)
	if ttfb <= 0 {
		return 0, 0, 0, 0, 0
	}
	dns = span(t.dnsStart, t.dnsDone)
	connect = span(t.connectFrom, t.connectDone)
	tlsPhase = span(t.tlsStart, t.tlsDone)
	if total > ttfb {
		transfer = total - ttfb
	}
	return dns, connect, tlsPhase, ttfb, transfer
}
