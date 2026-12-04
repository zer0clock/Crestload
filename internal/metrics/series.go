package metrics

import (
	"time"

	hdrhistogram "github.com/HdrHistogram/hdrhistogram-go"

	"crestload/internal/model"
)

// Tick closes the current one-second interval, appends a series point and
// returns it. gen is the latest generator health sample.
func (c *Collector) Tick(now time.Time, gen model.GeneratorSnapshot) model.SeriesPoint {
	return c.tick(now, gen, false)
}

// TickFinal closes the last interval of a stopping run. The point is marked
// Partial so current rates only average complete one-second buckets; run totals
// and the series tail still include it.
func (c *Collector) TickFinal(now time.Time, gen model.GeneratorSnapshot) model.SeriesPoint {
	return c.tick(now, gen, true)
}

func (c *Collector) tick(now time.Time, gen model.GeneratorSnapshot, partial bool) model.SeriesPoint {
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

		CPUCores:          gen.CPUCores,
		GoroutinesCreated: gen.GoroutinesCreated,
		MutexWaitMS:       gen.MutexWaitMS,
		LocalSocketErrors: c.intervalLocalSocketErrors.Swap(0),
		ShedIterations:    c.intervalShedIterations.Swap(0),
		Partial:           partial,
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

// Series returns a copy of all retained series points.
func (c *Collector) Series() []model.SeriesPoint {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]model.SeriesPoint, len(c.series))
	copy(out, c.series)
	return out
}

// completeWindow returns the last n complete (non-partial) series points. The
// final bucket of a run covers less than a full second, so averaging it with
// complete buckets would give that fraction a full second's weight.
func completeWindow(series []model.SeriesPoint, n int) []model.SeriesPoint {
	out := make([]model.SeriesPoint, 0, n)
	for i := len(series) - 1; i >= 0 && len(out) < n; i-- {
		if series[i].Partial {
			continue
		}
		out = append(out, series[i])
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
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
	window := completeWindow(series, currentRateBuckets)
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
