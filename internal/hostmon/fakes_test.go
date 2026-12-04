package hostmon

import (
	"fmt"
	"io"
	"log/slog"
	"math"
	"testing"
	"time"

	"crestload/internal/model"
)

// fakeReader is a rawReader whose metric groups are supplied per test. A nil
// hook reports the group as unavailable, so every test only opts into the
// metrics it cares about.
type fakeReader struct {
	cpu        func() ([]rawCPUTimes, bool)
	memory     func() (rawMemory, bool)
	swap       func() (rawSwap, bool)
	load       func() (rawLoad, bool)
	partitions func() ([]rawPartition, bool)
	usage      func(path string) (rawUsage, bool)
	diskIO     func() ([]rawDiskIO, bool)
	netIO      func() ([]rawNetIO, bool)
	process    func() (rawProcess, bool)
}

func (f *fakeReader) CPU() ([]rawCPUTimes, bool) {
	if f.cpu == nil {
		return nil, false
	}
	return f.cpu()
}

func (f *fakeReader) Memory() (rawMemory, bool) {
	if f.memory == nil {
		return rawMemory{}, false
	}
	return f.memory()
}

func (f *fakeReader) Swap() (rawSwap, bool) {
	if f.swap == nil {
		return rawSwap{}, false
	}
	return f.swap()
}

func (f *fakeReader) Load() (rawLoad, bool) {
	if f.load == nil {
		return rawLoad{}, false
	}
	return f.load()
}

func (f *fakeReader) Partitions() ([]rawPartition, bool) {
	if f.partitions == nil {
		return nil, false
	}
	return f.partitions()
}

func (f *fakeReader) Usage(path string) (rawUsage, bool) {
	if f.usage == nil {
		return rawUsage{}, false
	}
	return f.usage(path)
}

func (f *fakeReader) DiskIO() ([]rawDiskIO, bool) {
	if f.diskIO == nil {
		return nil, false
	}
	return f.diskIO()
}

func (f *fakeReader) NetIO() ([]rawNetIO, bool) {
	if f.netIO == nil {
		return nil, false
	}
	return f.netIO()
}

func (f *fakeReader) Process() (rawProcess, bool) {
	if f.process == nil {
		return rawProcess{}, false
	}
	return f.process()
}

// feed replays prepared samples and then keeps repeating the last one, so a
// sampling loop can run without the test having to know how often it ticks.
type feed[T any] struct {
	samples []T
	index   int
}

func (f *feed[T]) next() T {
	if len(f.samples) == 0 {
		var zero T
		return zero
	}
	if f.index >= len(f.samples) {
		return f.samples[len(f.samples)-1]
	}
	value := f.samples[f.index]
	f.index++
	return value
}

// buildCPUSequence turns per-step per-core busy fractions into cumulative
// cpu.Times(true) readings. Each step advances every core by one second; the
// first step is normally all zeros and acts as the baseline.
func buildCPUSequence(coreCount int, steps [][]float64) [][]rawCPUTimes {
	cumulative := make([]rawCPUTimes, coreCount)
	for core := range cumulative {
		cumulative[core] = rawCPUTimes{Name: fmt.Sprintf("cpu%d", core)}
	}
	out := make([][]rawCPUTimes, 0, len(steps))
	for _, step := range steps {
		current := make([]rawCPUTimes, coreCount)
		for core := 0; core < coreCount; core++ {
			busy := 0.0
			if core < len(step) {
				busy = step[core]
			}
			cumulative[core].User += busy
			cumulative[core].Idle += 1 - busy
			current[core] = cumulative[core]
		}
		out = append(out, current)
	}
	return out
}

func timeUnix(seconds int64) time.Time {
	return time.Unix(seconds, 0)
}

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func newTestSampler(t *testing.T, reader rawReader, options Options) *Sampler {
	t.Helper()
	options.Logger = testLogger()
	sampler := New(options)
	sampler.readRaw = reader
	return sampler
}

func mustCurrent(t *testing.T, sampler *Sampler) model.SystemSnapshot {
	t.Helper()
	snapshot, ok := sampler.Current()
	if !ok {
		t.Fatalf("Current() reported no sample yet")
	}
	return snapshot
}

// sampleWaitTimeout bounds tests that wait for the background sampling loop.
// It is deliberately generous: agent/CI hosts may run many test binaries
// concurrently and starve a goroutine for longer than the usual few
// milliseconds. Healthy runs complete immediately.
const sampleWaitTimeout = 10 * time.Second

func waitForSample(t *testing.T, sampler *Sampler) {
	t.Helper()
	deadline := time.Now().Add(sampleWaitTimeout)
	for time.Now().Before(deadline) {
		if _, ok := sampler.Current(); ok {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("timed out waiting for the first sample")
}

// waitForPublished blocks until the sampler publishes a snapshot on the given
// subscription. It is signal based (no polling) and bounded by sampleWaitTimeout.
func waitForPublished(t *testing.T, channel <-chan model.SystemSnapshot) model.SystemSnapshot {
	t.Helper()
	select {
	case snapshot := <-channel:
		return snapshot
	case <-time.After(sampleWaitTimeout):
		t.Fatalf("timed out after %v waiting for a published sample", sampleWaitTimeout)
		return model.SystemSnapshot{}
	}
}

func requireClose(t *testing.T, got, want float64, what string) {
	t.Helper()
	if math.Abs(got-want) > 1e-9 {
		t.Fatalf("%s = %v, want %v", what, got, want)
	}
}

func requireEqual(t *testing.T, got, want any, what string) {
	t.Helper()
	switch expected := want.(type) {
	case float64:
		requireClose(t, got.(float64), expected, what)
	default:
		if got != want {
			t.Fatalf("%s = %v, want %v", what, got, want)
		}
	}
}
