package engine

import (
	"sync"
	"sync/atomic"
	"time"

	"crestload/internal/model"
)

// RawKind distinguishes raw sample records.
type RawKind uint8

const (
	// RawRequest is one request-level sample.
	RawRequest RawKind = 1
	// RawTransaction is one transaction-level sample.
	RawTransaction RawKind = 2
)

// RawSample is one recorded request/transaction for offline analysis. Raw
// samples are optional and flow through a lock-free ring so the request hot
// path never blocks or encodes JSON.
type RawSample struct {
	At       int64         `json:"t"`
	Kind     RawKind       `json:"kind"`
	Name     string        `json:"name"`
	Outcome  model.Outcome `json:"outcome"`
	Elapsed  int64         `json:"elapsed_us"`
	BytesIn  int64         `json:"bytes_in,omitempty"`
	BytesOut int64         `json:"bytes_out,omitempty"`
	Status   int           `json:"status,omitempty"`
}

// RawOptions enables raw sampling. Sink is called from a background drain
// goroutine, never from the request path.
type RawOptions struct {
	SampleRate float64
	Sink       func([]RawSample) error
}

const rawRingCapacity = 1 << 16

type rawSlot struct {
	seq    atomic.Uint64
	sample RawSample
}

// rawRing is a bounded MPSC queue. Producers claim a tail index, write their
// slot and publish a sequence number; the consumer only reads published slots.
type rawRing struct {
	slots   []rawSlot
	tail    atomic.Uint64
	head    atomic.Uint64
	dropped atomic.Int64
	sampled atomic.Int64
}

func newRawRing() *rawRing {
	ring := &rawRing{slots: make([]rawSlot, rawRingCapacity)}
	for i := range ring.slots {
		ring.slots[i].seq.Store(uint64(i))
	}
	return ring
}

// push enqueues one sample without blocking. A full queue drops the sample and
// increments the dropped counter.
func (r *rawRing) push(sample RawSample) {
	pos := r.tail.Add(1) - 1
	if pos-r.head.Load() >= rawRingCapacity {
		r.dropped.Add(1)
		return
	}
	slot := &r.slots[pos&(rawRingCapacity-1)]
	slot.sample = sample
	slot.seq.Store(pos + 1)
}

// drain appends all published samples to dst and advances head.
func (r *rawRing) drain(dst []RawSample) []RawSample {
	head := r.head.Load()
	tail := r.tail.Load()
	for head < tail {
		slot := &r.slots[head&(rawRingCapacity-1)]
		if slot.seq.Load() != head+1 {
			break
		}
		dst = append(dst, slot.sample)
		slot.seq.Store(head + rawRingCapacity)
		head++
	}
	r.head.Store(head)
	return dst
}

// shouldSample applies a deterministic rate based on the VU and iteration so a
// sampled run is reproducible with the same seed.
func shouldSample(rate float64, vuID int, iter int64) bool {
	if rate >= 1 {
		return true
	}
	if rate <= 0 {
		return false
	}
	hash := uint64(vuID)*2654435761 + uint64(iter)*40503
	bucket := hash % 10000
	return float64(bucket) < rate*10000
}

// pushRaw records a sample when raw output is enabled.
func (e *Engine) pushRaw(sample RawSample) {
	ring := e.raw
	if ring == nil || e.rawDisabled.Load() {
		return
	}
	ring.sampled.Add(1)
	ring.push(sample)
}

func (e *Engine) rawDrainLoop(done <-chan struct{}) {
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-done:
			return
		case <-ticker.C:
			e.drainRaw()
		}
	}
}

var rawBufPool = sync.Pool{New: func() any { buf := make([]RawSample, 0, 4096); return &buf }}

func (e *Engine) drainRaw() {
	ring := e.raw
	if ring == nil || e.rawDisabled.Load() {
		return
	}
	bufPtr := rawBufPool.Get().(*[]RawSample)
	buf := (*bufPtr)[:0]
	buf = ring.drain(buf)
	if len(buf) > 0 && e.rawSink != nil {
		if err := e.rawSink(buf); err != nil {
			e.rawDisabled.Store(true)
			e.logger.Warn("raw sample sink failed; raw output disabled", "run_id", e.cfg.RunID, "error", err)
		}
	}
	*bufPtr = buf[:0]
	rawBufPool.Put(bufPtr)
}

// RawStats reports sampled and dropped raw records (for tests and diagnostics).
func (e *Engine) RawStats() (sampled, dropped int64) {
	if e.raw == nil {
		return 0, 0
	}
	return e.raw.sampled.Load(), e.raw.dropped.Load()
}
