package metrics

import (
	"time"

	"crestload/internal/model"
)

// RecordScheduled counts planned arrival-rate iterations.
func (c *Collector) RecordScheduled(n int64) {
	if n > 0 {
		c.scheduled.Add(n)
	}
}

// RecordDropped counts iterations that could not start in time.
func (c *Collector) RecordDropped(n int64) {
	if n > 0 {
		c.dropped.Add(n)
	}
}

// RecordIterationLag records how late an arrival-rate iteration started.
func (c *Collector) RecordIterationLag(lag time.Duration) {
	us := lag.Microseconds()
	if us < 0 {
		us = 0
	}
	histUS := us
	if histUS < latencyLowestValueUS {
		histUS = latencyLowestValueUS
	}
	if histUS > latencyHighestValueUS {
		histUS = latencyHighestValueUS
	}
	c.lagMu.Lock()
	if c.lagHist == nil {
		c.lagHist = newLatencyHistogram()
	}
	_ = c.lagHist.RecordValue(histUS)
	c.lagMu.Unlock()
	updateMaxInt64(&c.lagMaxUS, us)
}

// iterationLag returns the lag summary, or nil when no iteration was scheduled.
func (c *Collector) iterationLag() *model.IterationLag {
	c.lagMu.Lock()
	hist := c.lagHist
	if hist == nil || hist.TotalCount() == 0 {
		c.lagMu.Unlock()
		return nil
	}
	p99 := usToMS(quantileUS(hist, 0.99))
	count := hist.TotalCount()
	c.lagMu.Unlock()
	return &model.IterationLag{P99MS: p99, MaxMS: usToMS(c.lagMaxUS.Load()), Count: count}
}
