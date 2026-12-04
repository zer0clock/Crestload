// Package hostmon samples the load-generator host itself: machine CPU, memory,
// swap, load average, disk usage and I/O, network I/O and the crestload process,
// together with host health thresholds and a bounded per-second series for the
// live UI. It exists so a run can tell whether the generator machine - not the
// target - was the bottleneck.
//
// Sampling is organized in metric groups. A failing group (for example a
// platform without load averages or a drive that rejects an IOCTL) is reported
// with Available=false and never breaks the other groups or the process.
package hostmon

import (
	"context"
	"fmt"
	"log/slog"
	"runtime"
	"runtime/debug"
	"sync"
	"time"

	"crestload/internal/model"
)

const (
	// defaultInterval is the contract sampling cadence (one point per second).
	defaultInterval = time.Second
	// defaultWindow is the contract series length (15 minutes at 1s).
	defaultWindow = 900
	// diskRefreshInterval bounds how often partitions and filesystem usage are
	// re-enumerated; disk usage changes slowly and enumeration is the most
	// expensive platform call on Windows.
	diskRefreshInterval = 5 * time.Second
	// subscriberBuffer lets a slow stream consumer lag without blocking the
	// sampling loop; when it is full the oldest snapshot is dropped.
	subscriberBuffer = 8
)

// Options configures a Sampler. Zero values use defaults.
type Options struct {
	Interval time.Duration // sampling interval, default 1s
	Window   int           // retained series points, default 900
	DataDir  string        // data directory; its volume is reported as DataDisk
	Logger   *slog.Logger  // defaults to slog.Default()
}

// Sampler samples host metrics and keeps the latest snapshot plus a bounded
// series. All exported methods are safe for concurrent use.
type Sampler struct {
	opts     Options
	logger   *slog.Logger
	interval time.Duration
	window   int
	numCPU   int

	// Injectable dependencies (tests replace them before use).
	now        func() time.Time
	readRaw    rawReader
	loadStatic func() model.HostInfo

	mu      sync.Mutex
	started bool
	closed  bool
	cancel  context.CancelFunc
	done    chan struct{}

	haveCurrent bool
	current     model.SystemSnapshot
	series      []model.SystemPoint

	// Differential sampling state. prev* keep the previous cumulative reading;
	// haveBaseline is only true when its timestamp is strictly earlier.
	haveBaseline          bool
	baselineAt            time.Time
	prevCPU               []rawCPUTimes
	prevDiskIO            map[string]rawDiskIO
	prevNetIO             map[string]rawNetIO
	prevProcessCPUSeconds float64
	havePrevProcessCPU    bool
	prevProcessReadBytes  uint64
	prevProcessWriteBytes uint64
	havePrevProcessIO     bool
	lastProcess           model.ProcessStats

	// Cached disk usage (refreshed at most every diskRefreshInterval).
	haveDiskCache   bool
	lastDiskRefresh time.Time
	cachedDisks     []model.DiskUsage
	cachedDataDisk  model.DiskUsage

	subscribers      map[uint64]*subscriber
	nextSubscriberID uint64

	staticOnce sync.Once
	static     model.HostInfo
}

// subscriber is one bounded subscription channel.
type subscriber struct {
	ch chan model.SystemSnapshot
}

// New returns a Sampler that has not started sampling yet. It performs no
// platform I/O: the first sample is taken immediately by the goroutine that
// Start spawns, so Current is empty until that sample completes.
func New(opts Options) *Sampler {
	interval := opts.Interval
	if interval <= 0 {
		interval = defaultInterval
	}
	window := opts.Window
	if window <= 0 {
		window = defaultWindow
	}
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	opts.Interval = interval
	opts.Window = window
	return &Sampler{
		opts:        opts,
		logger:      logger,
		interval:    interval,
		window:      window,
		numCPU:      runtime.NumCPU(),
		now:         time.Now,
		readRaw:     platformReader{},
		loadStatic:  readStaticHostInfo,
		subscribers: make(map[uint64]*subscriber),
	}
}

// Start begins sampling in a background goroutine and returns immediately. It
// is safe to call more than once: only the first call starts the loop. The loop
// stops when ctx is cancelled or Close is called. Panics inside one sample are
// recovered, logged and do not stop the loop.
func (s *Sampler) Start(ctx context.Context) {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.Lock()
	if s.started || s.closed {
		s.mu.Unlock()
		return
	}
	s.started = true
	runCtx, cancel := context.WithCancel(ctx)
	s.cancel = cancel
	done := make(chan struct{})
	s.done = done
	s.mu.Unlock()

	go s.run(runCtx, done)
}

// run is the sampling loop. The first sample is taken immediately so Current
// becomes useful right after Start; subsequent samples follow the ticker.
func (s *Sampler) run(ctx context.Context, done chan struct{}) {
	defer close(done)
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()

	s.safeSample()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.safeSample()
		}
	}
}

// safeSample isolates one sample from panics so a single misbehaving platform
// call cannot kill the sampler or the process.
func (s *Sampler) safeSample() {
	defer func() {
		if recovered := recover(); recovered != nil {
			s.logger.Error("hostmon: sample panicked",
				"panic", fmt.Sprint(recovered),
				"stack", string(debug.Stack()))
		}
	}()
	s.collect(s.now())
}

// Close stops sampling and closes every subscription channel. It is safe to
// call more than once and blocks until the sampling goroutine has exited (if it
// was ever started). Current keeps returning the last sample after Close.
func (s *Sampler) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	cancel := s.cancel
	done := s.done
	subscribers := s.subscribers
	s.subscribers = nil
	s.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
	for _, sub := range subscribers {
		close(sub.ch)
	}
}
