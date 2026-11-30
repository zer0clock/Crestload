// Package metrics collects gostress run metrics: request/transaction outcome
// counters, HDR latency distributions, per-name aggregates, one-second series,
// sampled errors and immutable snapshots.
//
// The collector is safe for concurrent use by all VUs plus the run manager
// (Tick/Snapshot/SetUsers). Recording a request takes a read lock for the name
// lookup and a per-metric mutex for the latency histograms; counters are
// atomics.
package metrics

import (
	"sync"
	"sync/atomic"
	"time"

	hdrhistogram "github.com/HdrHistogram/hdrhistogram-go"

	"gostress/internal/model"
)

const (
	// defaultSeriesLimit keeps 4h of 1Hz points.
	defaultSeriesLimit = 14400
	// snapshotSeriesWindow is the default API window for live snapshots.
	snapshotSeriesWindow = 600
	// currentRateBuckets is how many complete 1s buckets feed Rate.Current.
	currentRateBuckets = 10

	// maxMetricNames bounds request/transaction metric cardinality.
	maxMetricNames = 1000
	// otherMetricName receives names beyond the cardinality limit.
	otherMetricName = "other"

	// maxErrorClasses bounds distinct error classes in a snapshot. One slot is
	// reserved for the overflow class, so at most 49 named classes are kept.
	maxErrorClasses     = 50
	maxRealErrorClasses = maxErrorClasses - 1
	// maxErrorSamples is how many example lines are kept per error class.
	maxErrorSamples = 3
	// maxSampleAttempts bounds how many times the sample capture lock is taken
	// per class, so a storm of identical errors does not keep locking.
	maxSampleAttempts = 8
	// maxErrorMessageBytes truncates stored error messages (1KiB).
	maxErrorMessageBytes = 1024
	// maxMetricNameBytes truncates pathological metric names.
	maxMetricNameBytes = 256
	// maxWarningNotes bounds quality notes derived from internal warnings.
	maxWarningNotes = 50

	// classLocalSocket is the error class the engine assigns to local socket
	// resource failures such as ephemeral port exhaustion (EADDRNOTAVAIL) and
	// file descriptor exhaustion. It is counted separately because it means the
	// generator, not the target, ran out of something.
	classLocalSocket = "local_socket"

	// reasonEphemeralPortExhaustion is the machine readable cause reported when
	// local socket failures were observed during a run.
	reasonEphemeralPortExhaustion = "ephemeral_port_exhaustion"
)

// Options configures a Collector. It mirrors the internal contract.
type Options struct {
	RunID       string
	RunName     string
	StartedAt   time.Time
	Config      model.RunConfig
	Script      model.ScriptInfo
	SeriesLimit int // default 14400 (4h at 1Hz)
}

// requestMetric is the per request-name accumulator.
type requestMetric struct {
	name string

	latencyMu  sync.Mutex
	cumulative *hdrhistogram.Histogram
	interval   *hdrhistogram.Histogram

	latencySumUS atomic.Int64
	maxLatencyUS atomic.Int64
	bytesIn      atomic.Int64
	bytesOut     atomic.Int64

	total           atomic.Int64
	success         atomic.Int64
	targetErrors    atomic.Int64
	generatorErrors atomic.Int64
}

func newRequestMetric(name string) *requestMetric {
	return &requestMetric{name: name}
}

// recordLatency records one latency sample for the request. Generator errors
// never reach this method.
func (m *requestMetric) recordLatency(elapsed time.Duration) {
	rawUS := elapsed.Microseconds()
	if rawUS < 0 {
		rawUS = 0
	}
	histUS := rawUS
	if histUS < latencyLowestValueUS {
		histUS = latencyLowestValueUS
	}
	if histUS > latencyHighestValueUS {
		histUS = latencyHighestValueUS
	}

	m.latencyMu.Lock()
	if m.cumulative == nil {
		m.cumulative = newLatencyHistogram()
		m.interval = newLatencyHistogram()
	}
	_ = m.cumulative.RecordValue(histUS)
	_ = m.interval.RecordValue(histUS)
	m.latencySumUS.Add(rawUS)
	updateMaxInt64(&m.maxLatencyUS, rawUS)
	m.latencyMu.Unlock()
}

func (m *requestMetric) addOutcome(outcome model.Outcome) {
	m.total.Add(1)
	switch outcome {
	case model.OutcomeSuccess:
		m.success.Add(1)
	case model.OutcomeTargetError:
		m.targetErrors.Add(1)
	default:
		// Unknown outcomes are generator-side failures: they never count as
		// target throughput.
		m.generatorErrors.Add(1)
	}
}

func (m *requestMetric) stats(elapsedSeconds float64) model.RequestStats {
	stats := model.RequestStats{
		Name:            m.name,
		Total:           m.total.Load(),
		Success:         m.success.Load(),
		TargetErrors:    m.targetErrors.Load(),
		GeneratorErrors: m.generatorErrors.Load(),
		BytesIn:         m.bytesIn.Load(),
		BytesOut:        m.bytesOut.Load(),
	}
	if elapsedSeconds > 0 {
		stats.QPS = float64(stats.Success+stats.TargetErrors) / elapsedSeconds
		stats.QPSSuccess = float64(stats.Success) / elapsedSeconds
	}
	m.latencyMu.Lock()
	stats.Quantiles = quantilesFromHistogram(m.cumulative, m.latencySumUS.Load(), m.maxLatencyUS.Load())
	m.latencyMu.Unlock()
	return stats
}

// transactionMetric is the per transaction-name accumulator.
type transactionMetric struct {
	name string

	latencyMu  sync.Mutex
	cumulative *hdrhistogram.Histogram
	interval   *hdrhistogram.Histogram

	latencySumUS atomic.Int64
	maxLatencyUS atomic.Int64

	total           atomic.Int64
	success         atomic.Int64
	targetErrors    atomic.Int64
	generatorErrors atomic.Int64
}

func newTransactionMetric(name string) *transactionMetric {
	return &transactionMetric{name: name}
}

func (m *transactionMetric) recordLatency(elapsed time.Duration) {
	rawUS := elapsed.Microseconds()
	if rawUS < 0 {
		rawUS = 0
	}
	histUS := rawUS
	if histUS < latencyLowestValueUS {
		histUS = latencyLowestValueUS
	}
	if histUS > latencyHighestValueUS {
		histUS = latencyHighestValueUS
	}

	m.latencyMu.Lock()
	if m.cumulative == nil {
		m.cumulative = newLatencyHistogram()
		m.interval = newLatencyHistogram()
	}
	_ = m.cumulative.RecordValue(histUS)
	_ = m.interval.RecordValue(histUS)
	m.latencySumUS.Add(rawUS)
	updateMaxInt64(&m.maxLatencyUS, rawUS)
	m.latencyMu.Unlock()
}

func (m *transactionMetric) addOutcome(outcome model.Outcome) {
	m.total.Add(1)
	switch outcome {
	case model.OutcomeSuccess:
		m.success.Add(1)
	case model.OutcomeTargetError:
		m.targetErrors.Add(1)
	default:
		m.generatorErrors.Add(1)
	}
}

func (m *transactionMetric) stats(elapsedSeconds float64) model.TransactionStats {
	stats := model.TransactionStats{
		Name:            m.name,
		Total:           m.total.Load(),
		Success:         m.success.Load(),
		TargetErrors:    m.targetErrors.Load(),
		GeneratorErrors: m.generatorErrors.Load(),
	}
	if elapsedSeconds > 0 {
		stats.TPS = float64(stats.Success+stats.TargetErrors) / elapsedSeconds
		stats.TPSSuccess = float64(stats.Success) / elapsedSeconds
	}
	m.latencyMu.Lock()
	stats.Quantiles = quantilesFromHistogram(m.cumulative, m.latencySumUS.Load(), m.maxLatencyUS.Load())
	m.latencyMu.Unlock()
	return stats
}

// Collector aggregates all metrics for one run.
type Collector struct {
	runID       string
	runName     string
	startedAt   time.Time
	config      model.RunConfig
	script      model.ScriptInfo
	seriesLimit int

	mu           sync.RWMutex
	requests     map[string]*requestMetric
	transactions map[string]*transactionMetric

	// errorsMu guards the error map and its key order. RecordError only takes
	// the write side when a class is first seen, so an error storm does not
	// serialize on the collector lock.
	errorsMu    sync.RWMutex
	errors      map[errorKey]*errorAggregate
	errorKeys   []errorKey
	overflowErr *errorAggregate
	users       model.UsersSnapshot
	series      []model.SeriesPoint
	warnings    []string
	reqCardWarn bool
	txCardWarn  bool
	lastGen     model.GeneratorSnapshot
	lastTick    time.Time
	hasTicked   bool
	status      model.RunStatus
	preflight   []model.PreflightWarning

	scheduled atomic.Int64
	dropped   atomic.Int64
	lagMu     sync.Mutex
	lagHist   *hdrhistogram.Histogram
	lagMaxUS  atomic.Int64

	statusCodes [600]atomic.Int64
	groupsMu    sync.Mutex
	groups      map[string]*groupMetric
	customMu    sync.Mutex
	custom      map[string]*customMetric

	timingMu  sync.Mutex
	timing    [numTimingPhases]*hdrhistogram.Histogram
	timingSum [numTimingPhases]atomic.Int64

	localSocketErrors         atomic.Int64
	intervalLocalSocketErrors atomic.Int64
	shedIterations            atomic.Int64
	intervalShedIterations    atomic.Int64

	intervalReqSuccess   atomic.Int64
	intervalReqTarget    atomic.Int64
	intervalReqGenerator atomic.Int64
	intervalTxSuccess    atomic.Int64
	intervalTxTarget     atomic.Int64
	intervalTxGenerator  atomic.Int64
}

// New creates a Collector. Only model is imported: no locking, I/O or logging
// happens here.
func New(opts Options) *Collector {
	startedAt := opts.StartedAt
	if startedAt.IsZero() {
		startedAt = time.Now()
	}
	limit := opts.SeriesLimit
	if limit <= 0 {
		limit = defaultSeriesLimit
	}
	return &Collector{
		runID:        opts.RunID,
		runName:      opts.RunName,
		startedAt:    startedAt,
		config:       cloneRunConfig(opts.Config),
		script:       opts.Script,
		seriesLimit:  limit,
		requests:     make(map[string]*requestMetric),
		transactions: make(map[string]*transactionMetric),
		errors:       make(map[errorKey]*errorAggregate),
		groups:       make(map[string]*groupMetric),
		custom:       make(map[string]*customMetric),
		status:       model.RunStatusRunning,
	}
}

// RecordRequest records one target-facing HTTP attempt.
//
// errClass is accepted for API compatibility; error classes and samples are
// recorded through RecordError so sampling decisions stay in one place.
func (c *Collector) RecordRequest(name string, outcome model.Outcome, elapsed time.Duration, bytesIn, bytesOut int64, errClass string) {
	_ = errClass
	m := c.requestMetric(name)
	m.addOutcome(outcome)
	switch outcome {
	case model.OutcomeSuccess:
		c.intervalReqSuccess.Add(1)
	case model.OutcomeTargetError:
		c.intervalReqTarget.Add(1)
	default:
		c.intervalReqGenerator.Add(1)
	}
	if outcome == model.OutcomeSuccess || outcome == model.OutcomeTargetError {
		m.recordLatency(elapsed)
	}
	if bytesIn != 0 {
		m.bytesIn.Add(bytesIn)
	}
	if bytesOut != 0 {
		m.bytesOut.Add(bytesOut)
	}
}

// RecordTransaction records one completed business transaction.
func (c *Collector) RecordTransaction(name string, outcome model.Outcome, elapsed time.Duration) {
	m := c.transactionMetric(name)
	m.addOutcome(outcome)
	switch outcome {
	case model.OutcomeSuccess:
		c.intervalTxSuccess.Add(1)
	case model.OutcomeTargetError:
		c.intervalTxTarget.Add(1)
	default:
		c.intervalTxGenerator.Add(1)
	}
	if outcome == model.OutcomeSuccess || outcome == model.OutcomeTargetError {
		m.recordLatency(elapsed)
	}
}

func (c *Collector) requestMetric(name string) *requestMetric {
	name = sanitizeMetricName(name)
	c.mu.RLock()
	m := c.requests[name]
	c.mu.RUnlock()
	if m != nil {
		return m
	}
	return c.createRequestMetric(name)
}

func (c *Collector) createRequestMetric(name string) *requestMetric {
	c.mu.Lock()
	defer c.mu.Unlock()
	if m := c.requests[name]; m != nil {
		return m
	}
	name, merged := c.cardinalityNameLocked(len(c.requests), name)
	if merged {
		c.reqCardWarn = true
		c.addWarningLocked("metrics: request metric cardinality exceeded " + itoa(maxMetricNames) + "; additional names are merged into the \"other\" bucket")
		if m := c.requests[otherMetricName]; m != nil {
			return m
		}
	}
	m := newRequestMetric(name)
	c.requests[name] = m
	return m
}

func (c *Collector) transactionMetric(name string) *transactionMetric {
	name = sanitizeMetricName(name)
	c.mu.RLock()
	m := c.transactions[name]
	c.mu.RUnlock()
	if m != nil {
		return m
	}
	return c.createTransactionMetric(name)
}

func (c *Collector) createTransactionMetric(name string) *transactionMetric {
	c.mu.Lock()
	defer c.mu.Unlock()
	if m := c.transactions[name]; m != nil {
		return m
	}
	name, merged := c.cardinalityNameLocked(len(c.transactions), name)
	if merged {
		c.txCardWarn = true
		c.addWarningLocked("metrics: transaction metric cardinality exceeded " + itoa(maxMetricNames) + "; additional names are merged into the \"other\" bucket")
		if m := c.transactions[otherMetricName]; m != nil {
			return m
		}
	}
	m := newTransactionMetric(name)
	c.transactions[name] = m
	return m
}

// cardinalityNameLocked decides whether a new metric name fits the cardinality
// budget. One slot is reserved for the "other" overflow metric, so at most
// maxMetricNames distinct names are exposed.
func (c *Collector) cardinalityNameLocked(existing int, name string) (string, bool) {
	if name == otherMetricName {
		return name, false
	}
	if existing < maxMetricNames-1 {
		return name, false
	}
	return otherMetricName, true
}

func (c *Collector) addWarningLocked(message string) {
	if len(c.warnings) >= maxWarningNotes {
		return
	}
	for _, existing := range c.warnings {
		if existing == message {
			return
		}
	}
	c.warnings = append(c.warnings, message)
}

// RecordShed counts iterations the generator deliberately delayed because it
// had exhausted a local resource (ephemeral ports, file descriptors). The count
// is surfaced so backoff stays visible instead of silently lowering load.
func (c *Collector) RecordShed(n int64) {
	if n <= 0 {
		return
	}
	c.shedIterations.Add(n)
	c.intervalShedIterations.Add(n)
}

// ShedIterations returns how many iterations generator backoff delayed.
func (c *Collector) ShedIterations() int64 { return c.shedIterations.Load() }

// LocalSocketErrors returns how many local socket resource failures occurred.
func (c *Collector) LocalSocketErrors() int64 { return c.localSocketErrors.Load() }

// SetUsers stores the current VU population.
func (c *Collector) SetUsers(users model.UsersSnapshot) {
	c.mu.Lock()
	c.users = users
	c.mu.Unlock()
}

// SetStatus stores the run status reflected in snapshots. It is an optional
// integration helper: callers that know the lifecycle state can keep the
// snapshot Status field accurate.
func (c *Collector) SetStatus(status model.RunStatus) {
	c.mu.Lock()
	c.status = status
	c.mu.Unlock()
}

// SetPreflight stores startup warnings to expose on every snapshot.
func (c *Collector) SetPreflight(warnings []model.PreflightWarning) {
	copied := append([]model.PreflightWarning(nil), warnings...)
	c.mu.Lock()
	c.preflight = copied
	c.mu.Unlock()
}
