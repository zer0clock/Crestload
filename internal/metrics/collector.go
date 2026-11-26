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
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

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
	// maxErrorMessageBytes truncates stored error messages (1KiB).
	maxErrorMessageBytes = 1024
	// maxMetricNameBytes truncates pathological metric names.
	maxMetricNameBytes = 256
	// maxWarningNotes bounds quality notes derived from internal warnings.
	maxWarningNotes = 50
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

// errorKey identifies one sampled error class (class plus side).
type errorKey struct {
	class string
	side  string
}

// errorAggregate holds the exported error stat plus up to three samples.
type errorAggregate struct {
	stat    model.ErrorStat
	samples []string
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
	errors       map[errorKey]*errorAggregate
	errorKeys    []errorKey
	overflowErr  *errorAggregate
	users        model.UsersSnapshot
	series       []model.SeriesPoint
	warnings     []string
	reqCardWarn  bool
	txCardWarn   bool
	lastGen      model.GeneratorSnapshot
	lastTick     time.Time
	hasTicked    bool
	status       model.RunStatus
	preflight    []model.PreflightWarning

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

// RecordError records one sampled error occurrence.
//
// class+side identify the error class (at most 50 classes are kept), message is
// truncated to 1KiB and up to three sample lines per class are retained.
func (c *Collector) RecordError(class, side, message, sample string) {
	class = strings.TrimSpace(class)
	if class == "" {
		class = "unknown"
	}
	class = truncateUTF8(class, 64)
	side = strings.TrimSpace(side)
	if side == "" {
		side = "generator"
	}
	side = truncateUTF8(side, 32)
	message = truncateUTF8(strings.TrimSpace(message), maxErrorMessageBytes)
	sample = truncateUTF8(sample, maxErrorMessageBytes)

	now := time.Now()
	key := errorKey{class: class, side: side}

	c.mu.Lock()
	defer c.mu.Unlock()

	agg := c.errors[key]
	if agg == nil {
		if len(c.errors) < maxRealErrorClasses {
			agg = &errorAggregate{stat: model.ErrorStat{
				Class:     class,
				Side:      side,
				Message:   message,
				FirstSeen: now,
			}}
			c.errors[key] = agg
			c.errorKeys = append(c.errorKeys, key)
		} else {
			if c.overflowErr == nil {
				c.overflowErr = &errorAggregate{stat: model.ErrorStat{
					Class:     otherMetricName,
					Side:      "mixed",
					Message:   "additional error classes suppressed (max " + itoa(maxErrorClasses) + ")",
					FirstSeen: now,
				}}
			}
			agg = c.overflowErr
		}
	}
	agg.stat.Count++
	agg.stat.LastSeen = now
	if agg.stat.Message == "" && message != "" {
		agg.stat.Message = message
	}
	if sample != "" && len(agg.samples) < maxErrorSamples {
		duplicate := false
		for _, existing := range agg.samples {
			if existing == sample {
				duplicate = true
				break
			}
		}
		if !duplicate {
			agg.samples = append(agg.samples, sample)
		}
	}
}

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

// Tick closes the current one-second interval, appends a series point and
// returns it. gen is the latest generator health sample.
func (c *Collector) Tick(now time.Time, gen model.GeneratorSnapshot) model.SeriesPoint {
	reqSuccess := c.intervalReqSuccess.Swap(0)
	reqTarget := c.intervalReqTarget.Swap(0)
	reqGenerator := c.intervalReqGenerator.Swap(0)
	txSuccess := c.intervalTxSuccess.Swap(0)
	txTarget := c.intervalTxTarget.Swap(0)
	c.intervalTxGenerator.Swap(0)

	c.mu.RLock()
	requests := make([]*requestMetric, 0, len(c.requests))
	for _, m := range c.requests {
		requests = append(requests, m)
	}
	transactions := make([]*transactionMetric, 0, len(c.transactions))
	for _, m := range c.transactions {
		transactions = append(transactions, m)
	}
	users := c.users.Active
	lastTick, hasTicked := c.lastTick, c.hasTicked
	c.mu.RUnlock()

	var reqInterval *hdrhistogram.Histogram
	for _, m := range requests {
		m.latencyMu.Lock()
		if m.interval != nil {
			if reqInterval == nil {
				reqInterval = newLatencyHistogram()
			}
			reqInterval.Merge(m.interval)
			m.interval.Reset()
		}
		m.latencyMu.Unlock()
	}
	var txInterval *hdrhistogram.Histogram
	for _, m := range transactions {
		m.latencyMu.Lock()
		if m.interval != nil {
			if txInterval == nil {
				txInterval = newLatencyHistogram()
			}
			txInterval.Merge(m.interval)
			m.interval.Reset()
		}
		m.latencyMu.Unlock()
	}

	elapsedSeconds := now.Sub(c.startedAt).Seconds()
	if elapsedSeconds < 0 {
		elapsedSeconds = 0
	}

	dt := elapsedSeconds
	if hasTicked {
		dt = now.Sub(lastTick).Seconds()
	}
	if dt <= 0 {
		dt = 0.001
	}

	point := model.SeriesPoint{
		T:                int(elapsedSeconds),
		QPS:              float64(reqSuccess+reqTarget) / dt,
		QPSuccess:        float64(reqSuccess) / dt,
		TPS:              float64(txSuccess+txTarget) / dt,
		TPSSuccess:       float64(txSuccess) / dt,
		TargetErrors:     reqTarget,
		GeneratorErrors:  reqGenerator,
		P95RequestMS:     usToMS(quantileUS(reqInterval, 0.95)),
		P95TransactionMS: usToMS(quantileUS(txInterval, 0.95)),
		Users:            users,
		CPU:              gen.CPU,
		GCCPU:            gen.GCCPU,
		SchedP99MS:       gen.SchedP99MS,
	}
	if gen.System != nil {
		sp := gen.System.ToPoint(0)
		point.System = &sp
	}

	c.mu.Lock()
	c.lastTick = now
	c.hasTicked = true
	c.lastGen = cloneGeneratorSnapshot(gen)
	c.series = append(c.series, point)
	if over := len(c.series) - c.seriesLimit; over > 0 {
		copy(c.series, c.series[over:])
		c.series = c.series[:c.seriesLimit]
	}
	c.mu.Unlock()
	return point
}

// Snapshot returns an immutable snapshot. includeSeries limits series to the
// most recent 600 points when false (API default) or all points when true.
func (c *Collector) Snapshot(now time.Time, includeSeries bool) model.Snapshot {
	return c.snapshot(now, includeSeries, false)
}

// FinalSnapshot uses the final elapsed duration and marks quality.
func (c *Collector) FinalSnapshot(now time.Time) model.Snapshot {
	return c.snapshot(now, true, true)
}

func (c *Collector) snapshot(now time.Time, includeSeries, final bool) model.Snapshot {
	c.mu.RLock()
	requests := make([]*requestMetric, 0, len(c.requests))
	for _, m := range c.requests {
		requests = append(requests, m)
	}
	transactions := make([]*transactionMetric, 0, len(c.transactions))
	for _, m := range c.transactions {
		transactions = append(transactions, m)
	}
	users := c.users
	series := make([]model.SeriesPoint, len(c.series))
	copy(series, c.series)
	gen := cloneGeneratorSnapshot(c.lastGen)
	warnings := append([]string(nil), c.warnings...)
	status := c.status
	preflight := append([]model.PreflightWarning(nil), c.preflight...)
	errors := c.errorStatsLocked()
	startedAt := c.startedAt
	c.mu.RUnlock()

	elapsed := now.Sub(startedAt)
	if elapsed < 0 {
		elapsed = 0
	}
	elapsedSeconds := elapsed.Seconds()

	requestStats := make([]model.RequestStats, 0, len(requests))
	var reqAggregate *hdrhistogram.Histogram
	var (
		reqLatencySumUS int64
		reqMaxLatencyUS int64
	)
	var (
		reqTotal     int64
		reqSuccess   int64
		reqTarget    int64
		reqGenerator int64
	)
	for _, m := range requests {
		stats := m.stats(elapsedSeconds)
		requestStats = append(requestStats, stats)
		reqTotal += stats.Total
		reqSuccess += stats.Success
		reqTarget += stats.TargetErrors
		reqGenerator += stats.GeneratorErrors
		reqLatencySumUS += m.latencySumUS.Load()
		reqMaxLatencyUS = maxInt64(reqMaxLatencyUS, m.maxLatencyUS.Load())
		m.latencyMu.Lock()
		if m.cumulative != nil {
			if reqAggregate == nil {
				reqAggregate = newLatencyHistogram()
			}
			reqAggregate.Merge(m.cumulative)
		}
		m.latencyMu.Unlock()
	}
	sort.Slice(requestStats, func(i, j int) bool { return requestStats[i].Name < requestStats[j].Name })

	transactionStats := make([]model.TransactionStats, 0, len(transactions))
	var txAggregate *hdrhistogram.Histogram
	var (
		txLatencySumUS int64
		txMaxLatencyUS int64
	)
	var (
		txTotal     int64
		txSuccess   int64
		txTarget    int64
		txGenerator int64
	)
	for _, m := range transactions {
		stats := m.stats(elapsedSeconds)
		transactionStats = append(transactionStats, stats)
		txTotal += stats.Total
		txSuccess += stats.Success
		txTarget += stats.TargetErrors
		txGenerator += stats.GeneratorErrors
		txLatencySumUS += m.latencySumUS.Load()
		txMaxLatencyUS = maxInt64(txMaxLatencyUS, m.maxLatencyUS.Load())
		m.latencyMu.Lock()
		if m.cumulative != nil {
			if txAggregate == nil {
				txAggregate = newLatencyHistogram()
			}
			txAggregate.Merge(m.cumulative)
		}
		m.latencyMu.Unlock()
	}
	sort.Slice(transactionStats, func(i, j int) bool { return transactionStats[i].Name < transactionStats[j].Name })

	qpsRate := buildRate(reqTotal, reqSuccess, reqTarget, reqGenerator, elapsedSeconds, series,
		func(p model.SeriesPoint) (float64, float64) { return p.QPS, p.QPSuccess })
	tpsRate := buildRate(txTotal, txSuccess, txTarget, txGenerator, elapsedSeconds, series,
		func(p model.SeriesPoint) (float64, float64) { return p.TPS, p.TPSSuccess })

	latency := model.LatencySnapshot{
		Request:     quantilesFromHistogram(reqAggregate, reqLatencySumUS, reqMaxLatencyUS),
		Transaction: quantilesFromHistogram(txAggregate, txLatencySumUS, txMaxLatencyUS),
	}

	state := gen.State
	if state == "" {
		state = model.HealthOK
	}
	notes := append([]string(nil), warnings...)
	hostCritical := gen.System != nil && gen.System.Health == model.HealthCritical
	limited := state == model.HealthCritical || hostCritical
	if limited && state == model.HealthCritical {
		notes = append(notes, "generator health critical: measured throughput may understate target capacity")
	}
	if gen.System != nil {
		for _, warning := range gen.System.Warnings {
			notes = append(notes, "压测机资源警告: "+warning)
		}
		if hostCritical {
			notes = append(notes, "压测机内存/磁盘资源 critical，结果可能受压测机资源影响")
		}
	}
	quality := model.Quality{
		GeneratorLimited: limited,
		HealthState:      state,
		Notes:            notes,
	}

	if !includeSeries && len(series) > snapshotSeriesWindow {
		series = series[len(series)-snapshotSeriesWindow:]
	}

	snapshot := model.Snapshot{
		RunID:          c.runID,
		Name:           c.runName,
		Status:         status,
		StartedAt:      startedAt,
		ElapsedSeconds: elapsedSeconds,
		Config:         cloneRunConfig(c.config),
		Script:         c.script,
		Users:          users,
		QPS:            qpsRate,
		TPS:            tpsRate,
		Latency:        latency,
		Requests:       requestStats,
		Transactions:   transactionStats,
		Errors:         errors,
		Generator:      gen,
		Quality:        quality,
		Preflight:      preflight,
		Series:         series,
	}
	if final {
		finished := now
		snapshot.FinishedAt = &finished
		if status.Active() {
			snapshot.Status = model.RunStatusCompleted
		}
	}
	return snapshot
}

// Series returns a copy of all retained series points.
func (c *Collector) Series() []model.SeriesPoint {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]model.SeriesPoint, len(c.series))
	copy(out, c.series)
	return out
}

// errorStatsLocked builds sorted error stats. The collector mutex must be held
// for reading.
func (c *Collector) errorStatsLocked() []model.ErrorStat {
	out := make([]model.ErrorStat, 0, len(c.errors)+1)
	for _, key := range c.errorKeys {
		agg := c.errors[key]
		if agg == nil {
			continue
		}
		stat := agg.stat
		stat.Sample = strings.Join(agg.samples, "\n")
		out = append(out, stat)
	}
	if c.overflowErr != nil {
		stat := c.overflowErr.stat
		stat.Sample = strings.Join(c.overflowErr.samples, "\n")
		out = append(out, stat)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		if out[i].Class != out[j].Class {
			return out[i].Class < out[j].Class
		}
		return out[i].Side < out[j].Side
	})
	if len(out) > maxErrorClasses {
		out = out[:maxErrorClasses]
	}
	return out
}

// buildRate assembles a model.Rate. Current rates average the last ten complete
// one-second buckets; averages use the actual elapsed run time.
func buildRate(total, success, target, generator int64, elapsedSeconds float64, series []model.SeriesPoint, pick func(model.SeriesPoint) (float64, float64)) model.Rate {
	rate := model.Rate{
		Total:           total,
		Success:         success,
		TargetErrors:    target,
		GeneratorErrors: generator,
	}
	if total > 0 {
		rate.FailureRate = float64(target+generator) / float64(total)
	}
	if elapsedSeconds > 0 {
		rate.Avg = float64(success+target) / elapsedSeconds
		rate.SuccessAvg = float64(success) / elapsedSeconds
	}
	window := series
	if len(window) > currentRateBuckets {
		window = window[len(window)-currentRateBuckets:]
	}
	if len(window) > 0 {
		var current, currentSuccess float64
		for _, point := range window {
			qps, qpsSuccess := pick(point)
			current += qps
			currentSuccess += qpsSuccess
		}
		rate.Current = current / float64(len(window))
		rate.SuccessCurrent = currentSuccess / float64(len(window))
	}
	return rate
}

func sanitizeMetricName(name string) string {
	if name == "" {
		return "unnamed"
	}
	name = strings.TrimSpace(name)
	if name == "" {
		return "unnamed"
	}
	if !utf8.ValidString(name) {
		name = strings.ToValidUTF8(name, "\uFFFD")
	}
	if len(name) > maxMetricNameBytes {
		name = truncateUTF8(name, maxMetricNameBytes)
	}
	return name
}

// truncateUTF8 cuts s to at most maxBytes bytes without splitting a rune.
func truncateUTF8(s string, maxBytes int) string {
	if len(s) <= maxBytes {
		return s
	}
	cut := 0
	for index := range s {
		if index > maxBytes {
			break
		}
		cut = index
	}
	if cut == 0 {
		return ""
	}
	return s[:cut]
}

func updateMaxInt64(target *atomic.Int64, candidate int64) {
	for {
		current := target.Load()
		if candidate <= current {
			return
		}
		if target.CompareAndSwap(current, candidate) {
			return
		}
	}
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func usToMS(us int64) float64 { return float64(us) / 1000.0 }

// itoa avoids importing strconv just for warning text.
func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	var digits [20]byte
	pos := len(digits)
	for v > 0 {
		pos--
		digits[pos] = byte('0' + v%10)
		v /= 10
	}
	return string(digits[pos:])
}

// cloneRunConfig returns a snapshot-safe copy of cfg.
func cloneRunConfig(cfg model.RunConfig) model.RunConfig {
	out := cfg
	if cfg.ThinkTime != nil {
		wait := *cfg.ThinkTime
		out.ThinkTime = &wait
	}
	if cfg.HTTP.Headers != nil {
		out.HTTP.Headers = make(map[string]string, len(cfg.HTTP.Headers))
		for key, value := range cfg.HTTP.Headers {
			out.HTTP.Headers[key] = value
		}
	}
	if cfg.Variables != nil {
		out.Variables = make(map[string]string, len(cfg.Variables))
		for key, value := range cfg.Variables {
			out.Variables[key] = value
		}
	}
	if cfg.Health != nil {
		health := *cfg.Health
		out.Health = &health
	}
	return out
}

// cloneGeneratorSnapshot deep-copies the mutable parts of a generator snapshot.
func cloneGeneratorSnapshot(gen model.GeneratorSnapshot) model.GeneratorSnapshot {
	out := gen
	if gen.System != nil {
		sys := *gen.System
		sys.CPU.PerCore = append([]float64(nil), gen.System.CPU.PerCore...)
		sys.Warnings = append([]string(nil), gen.System.Warnings...)
		sys.Disks = append([]model.DiskUsage(nil), gen.System.Disks...)
		sys.DiskIO.Devices = append([]model.DiskDeviceIO(nil), gen.System.DiskIO.Devices...)
		sys.NetIO.Interfaces = append([]model.NetInterfaceIO(nil), gen.System.NetIO.Interfaces...)
		out.System = &sys
	}
	if len(gen.Events) == 0 {
		return out
	}
	events := make([]model.HealthEvent, len(gen.Events))
	for i, event := range gen.Events {
		copied := event
		if event.Metrics != nil {
			copied.Metrics = make(map[string]float64, len(event.Metrics))
			for key, value := range event.Metrics {
				copied.Metrics[key] = value
			}
		}
		events[i] = copied
	}
	out.Events = events
	return out
}
