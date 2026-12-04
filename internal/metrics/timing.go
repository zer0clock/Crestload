package metrics

import (
	"time"

	"crestload/internal/model"
)

// Timing phases recorded per request. The order matches RecordTiming's
// arguments and the breakdown fields.
const (
	timingDNS = iota
	timingConnect
	timingTLS
	timingTTFB
	timingTransfer
	numTimingPhases
)

// RecordTiming records the connection phases of one HTTP request. Zero phases
// (connection reuse, plain HTTP) are skipped so averages reflect real samples.
func (c *Collector) RecordTiming(dns, connect, tls, ttfb, transfer time.Duration) {
	phases := [numTimingPhases]time.Duration{dns, connect, tls, ttfb, transfer}
	c.timingMu.Lock()
	defer c.timingMu.Unlock()
	for i, phase := range phases {
		us := phase.Microseconds()
		if us <= 0 {
			continue
		}
		if c.timing[i] == nil {
			c.timing[i] = newLatencyHistogram()
		}
		histUS := us
		if histUS > latencyHighestValueUS {
			histUS = latencyHighestValueUS
		}
		_ = c.timing[i].RecordValue(histUS)
		c.timingSum[i].Add(us)
	}
}

// timingBreakdown builds the report view, or nil when no HTTP request was timed.
func (c *Collector) timingBreakdown() *model.TimingBreakdown {
	c.timingMu.Lock()
	defer c.timingMu.Unlock()
	if c.timing[timingTTFB] == nil || c.timing[timingTTFB].TotalCount() == 0 {
		return nil
	}
	phase := func(index int) model.TimingPhase {
		hist := c.timing[index]
		if hist == nil || hist.TotalCount() == 0 {
			return model.TimingPhase{}
		}
		count := hist.TotalCount()
		return model.TimingPhase{
			P95MS: usToMS(quantileUS(hist, 0.95)),
			AvgMS: usToMS(c.timingSum[index].Load()) / float64(count),
			Count: count,
		}
	}
	return &model.TimingBreakdown{
		DNS:      phase(timingDNS),
		Connect:  phase(timingConnect),
		TLS:      phase(timingTLS),
		TTFB:     phase(timingTTFB),
		Transfer: phase(timingTransfer),
	}
}
