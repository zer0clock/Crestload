package metrics

import (
	"fmt"
	"sort"
	"time"

	hdrhistogram "github.com/HdrHistogram/hdrhistogram-go"

	"crestload/internal/model"
)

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
	errors := c.errorStats()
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
		Breakdown:   c.timingBreakdown(),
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
	reasons := make([]string, 0, 2)
	if localSocket := c.localSocketErrors.Load(); localSocket > 0 {
		reasons = append(reasons, reasonEphemeralPortExhaustion)
		notes = append(notes, fmt.Sprintf("生成端本机端口/句柄耗尽：%d 次 local_socket 失败（cannot assign requested address 等），被放弃的连接在 TIME_WAIT 中占用端口，本次容量结论不可用", localSocket))
	}
	if shed := c.shedIterations.Load(); shed > 0 {
		notes = append(notes, fmt.Sprintf("生成端资源退避：%d 次迭代被延迟，压测机曾主动降速", shed))
	}
	quality := model.Quality{
		GeneratorLimited: limited,
		HealthState:      state,
		Notes:            notes,
		GeneratorReasons: reasons,
	}

	if !includeSeries && len(series) > snapshotSeriesWindow {
		series = series[len(series)-snapshotSeriesWindow:]
	}

	snapshot := model.Snapshot{
		RunID:               c.runID,
		Name:                c.runName,
		Status:              status,
		StartedAt:           startedAt,
		ElapsedSeconds:      elapsedSeconds,
		Config:              cloneRunConfig(c.config),
		Script:              c.script,
		Users:               users,
		QPS:                 qpsRate,
		TPS:                 tpsRate,
		Latency:             latency,
		Requests:            requestStats,
		Transactions:        transactionStats,
		Errors:              errors,
		Generator:           gen,
		Quality:             quality,
		Preflight:           preflight,
		Series:              series,
		ScheduledIterations: c.scheduled.Load(),
		DroppedIterations:   c.dropped.Load(),
		IterationLag:        c.iterationLag(),
		StatusCodes:         c.statusStats(),
		Groups:              c.groupStats(elapsedSeconds),
		CustomMetrics:       c.customStats(),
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
