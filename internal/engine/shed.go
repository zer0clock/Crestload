package engine

import (
	"context"
	"math/rand"
	"sync/atomic"
	"time"

	"crestload/internal/model"
)

// shedGate throttles iterations after the generator loses a local resource.
//
// When ephemeral ports or file descriptors run out, every retry fails
// immediately, so a closed-model VU turns into a busy loop: 10,000 VUs can burn
// every core doing nothing while the port pool needs 60 seconds to drain. The
// gate converts that hot loop into a bounded, jittered backoff and records how
// many iterations were delayed, so backing off never silently changes the load
// model without leaving a trace.
const (
	// shedAfterFailures is how many consecutive local resource failures are
	// tolerated before the gate closes.
	shedAfterFailures = 3
	// shedBaseDelay is the first backoff step; it doubles per extra failure.
	shedBaseDelay = 200 * time.Millisecond
	// shedMaxDelay caps the backoff. Exhausted ephemeral ports take 60s of
	// TIME_WAIT to drain, so a 2s cap just re-runs the kernel's futile port scan
	// (~20ms of CPU per failed connect) 30 times a minute; 10s keeps the failure
	// loop honest without burning the machine on retries that cannot succeed.
	shedMaxDelay = 10 * time.Second
	// shedJitter spreads the backoff over +/-20% so VUs do not retry in lockstep.
	shedJitter = 0.2
	// shedWakeJitter spreads wake-ups after the gate expires.
	shedWakeJitter = 50 * time.Millisecond
	// shedStormWindow is how long one local resource failure keeps the gate
	// closed. A single success inside this window must not release thousands of
	// VUs onto the same exhausted pool; the window is what makes backoff
	// effective instead of alternating open/closed.
	shedStormWindow = time.Second
)

// shedGate is safe for concurrent use by every VU.
type shedGate struct {
	failures   atomic.Int64
	openUntil  atomic.Int64 // unix nanoseconds; 0 means open
	stormUntil atomic.Int64 // unix nanoseconds; 0 means no active storm
	shed       atomic.Int64 // iterations delayed by the gate

	// onStorm runs at most once per storm window. The engine uses it to release
	// idle connections, because holding keep-alive ports is the worst thing the
	// generator can do while the ephemeral port range is exhausted.
	onStorm func()

	// Injectable for tests.
	now   func() time.Time
	sleep func(ctx context.Context, d time.Duration) bool
	rnd   func() float64
}

func newShedGate() *shedGate {
	return &shedGate{
		now:   time.Now,
		sleep: shedSleep,
		rnd:   rand.Float64,
	}
}

// record feeds one finished request into the gate. Only local socket resource
// failures count towards closing it, because those are the failures where
// retrying immediately cannot possibly succeed. A success reopens the gate,
// except inside the storm window: releasing every VU on one success is exactly
// how a port shortage turns into a machine-wide retry spin.
func (g *shedGate) record(outcome model.Outcome, class string) {
	if outcome == model.OutcomeSuccess {
		// Successful requests are the overwhelming majority: only write when the
		// gate actually holds state, otherwise every VU would dirty this cache
		// line on every request. Inside a storm window a success clears nothing:
		// one lucky request must not release every VU back onto the exhausted
		// resource, which is exactly how a port shortage becomes a CPU spin.
		if until := g.stormUntil.Load(); until != 0 {
			if until > g.now().UnixNano() {
				return
			}
			g.stormUntil.CompareAndSwap(until, 0)
		}
		if g.failures.Load() != 0 {
			g.failures.Store(0)
		}
		if g.openUntil.Load() != 0 {
			g.openUntil.Store(0)
		}
		return
	}
	if outcome != model.OutcomeGeneratorError || !model.IsLocalSocketClass(class) {
		return
	}
	failures := g.failures.Add(1)
	if failures < shedAfterFailures {
		return
	}
	now := g.now()
	g.extendStorm(now)
	next := now.Add(g.backoff(failures)).UnixNano()
	for {
		current := g.openUntil.Load()
		if next <= current {
			return
		}
		if g.openUntil.CompareAndSwap(current, next) {
			return
		}
	}
}

// extendStorm keeps the gate closed for a minimum window after a local
// resource failure and fires onStorm once per storm. CAS makes the callback
// fire on exactly one of the concurrent failing VUs.
func (g *shedGate) extendStorm(now time.Time) {
	next := now.Add(shedStormWindow).UnixNano()
	for {
		current := g.stormUntil.Load()
		if next <= current {
			return
		}
		if g.stormUntil.CompareAndSwap(current, next) {
			if current <= now.UnixNano() && g.onStorm != nil {
				g.onStorm()
			}
			return
		}
	}
}

// deadline returns the later of the backoff and storm deadlines in unix nanos.
func (g *shedGate) deadline() int64 {
	openUntil := g.openUntil.Load()
	if storm := g.stormUntil.Load(); storm > openUntil {
		return storm
	}
	return openUntil
}

// backoff returns the delay for the given number of consecutive failures.
func (g *shedGate) backoff(failures int64) time.Duration {
	shift := failures - shedAfterFailures
	if shift < 0 {
		shift = 0
	}
	if shift > 8 {
		shift = 8
	}
	delay := shedBaseDelay << uint(shift)
	if delay > shedMaxDelay {
		delay = shedMaxDelay
	}
	return time.Duration(float64(delay) * (1 - shedJitter + 2*shedJitter*g.rnd()))
}

// wait blocks while the gate is closed. It reports whether the caller was
// delayed. An open gate costs one atomic load.
func (g *shedGate) wait(ctx context.Context) bool {
	until := g.deadline()
	if until == 0 {
		return false
	}
	remaining := time.Duration(until - g.now().UnixNano())
	if remaining <= 0 {
		return false
	}
	g.shed.Add(1)
	g.sleep(ctx, remaining+time.Duration(g.rnd()*float64(shedWakeJitter)))
	return true
}

// shedCount reports how many iterations the gate delayed.
func (g *shedGate) shedCount() int64 { return g.shed.Load() }

// shedSleep sleeps for d unless the context ends first. It reports whether the
// full duration elapsed.
func shedSleep(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return true
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
