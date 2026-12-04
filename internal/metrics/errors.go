package metrics

import (
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"crestload/internal/model"
)

// errorKey identifies one sampled error class (class plus side).
type errorKey struct {
	class string
	side  string
}

// errorAggregate counts one error class.
//
// The hot path only touches atomics: counting an error never takes the
// collector lock and never allocates once the class has its message and
// samples. Error storms used to serialize every failing request on a single
// exclusive lock, which is exactly when the generator can least afford it.
type errorAggregate struct {
	class string
	side  string

	count     atomic.Int64
	firstSeen atomic.Int64 // unix nanoseconds
	lastSeen  atomic.Int64

	metaMu         sync.Mutex
	message        string
	samples        []string
	sampleAttempts int
	hasMessage     atomic.Bool
	// samplesSealed stops the capture lock once the samples are full or enough
	// attempts were made. A storm of identical errors would otherwise take the
	// lock forever without ever filling the sample list.
	samplesSealed atomic.Bool
}

func newErrorAggregate(class, side string) *errorAggregate {
	return &errorAggregate{class: class, side: side}
}

// record counts one occurrence and captures the first message plus up to
// maxErrorSamples distinct samples.
func (a *errorAggregate) record(now time.Time, message, sample string) {
	a.count.Add(1)
	nano := now.UnixNano()
	a.lastSeen.Store(nano)
	a.firstSeen.CompareAndSwap(0, nano)

	if message != "" && !a.hasMessage.Load() {
		a.metaMu.Lock()
		if a.message == "" {
			a.message = truncateUTF8(message, maxErrorMessageBytes)
		}
		captured := a.message != ""
		a.metaMu.Unlock()
		if captured {
			a.hasMessage.Store(true)
		}
	}

	if sample != "" && !a.samplesSealed.Load() {
		a.metaMu.Lock()
		if len(a.samples) < maxErrorSamples {
			trimmed := truncateUTF8(sample, maxErrorMessageBytes)
			duplicate := false
			for _, existing := range a.samples {
				if existing == trimmed {
					duplicate = true
					break
				}
			}
			if !duplicate {
				a.samples = append(a.samples, trimmed)
			}
		}
		a.sampleAttempts++
		sealed := len(a.samples) >= maxErrorSamples || a.sampleAttempts >= maxSampleAttempts
		a.metaMu.Unlock()
		if sealed {
			a.samplesSealed.Store(true)
		}
	}
}

// stat renders an immutable snapshot of the aggregate.
func (a *errorAggregate) stat() model.ErrorStat {
	a.metaMu.Lock()
	message := a.message
	samples := append([]string(nil), a.samples...)
	a.metaMu.Unlock()

	return model.ErrorStat{
		Class:     a.class,
		Side:      a.side,
		Message:   message,
		Count:     a.count.Load(),
		Sample:    strings.Join(samples, "\n"),
		FirstSeen: time.Unix(0, a.firstSeen.Load()),
		LastSeen:  time.Unix(0, a.lastSeen.Load()),
	}
}

// RecordError records one sampled error occurrence.
//
// class+side identify the error class (at most 50 classes are kept). The
// message and samples are truncated when they are first captured, not on every
// call, so a failing run does not allocate per error.
func (c *Collector) RecordError(class, side, message, sample string) {
	class = normalizeErrorLabel(class, 64, "unknown")
	side = normalizeErrorLabel(side, 32, "generator")

	agg := c.errorAggregateFor(errorKey{class: class, side: side})
	agg.record(time.Now(), message, sample)

	if side == "generator" && model.IsLocalSocketClass(class) {
		c.localSocketErrors.Add(1)
		c.intervalLocalSocketErrors.Add(1)
	}
}

// normalizeErrorLabel trims and bounds one error key component.
func normalizeErrorLabel(value string, limit int, fallback string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return fallback
	}
	return truncateUTF8(value, limit)
}

// errorAggregateFor returns the aggregate for key, creating it while the class
// budget allows and falling back to the overflow bucket afterwards.
func (c *Collector) errorAggregateFor(key errorKey) *errorAggregate {
	c.errorsMu.RLock()
	agg := c.errors[key]
	c.errorsMu.RUnlock()
	if agg != nil {
		return agg
	}

	c.errorsMu.Lock()
	defer c.errorsMu.Unlock()
	return c.createErrorAggregate(key)
}

// createErrorAggregate returns the aggregate for key, inserting it while the
// class budget allows. The caller must hold errorsMu for writing.
func (c *Collector) createErrorAggregate(key errorKey) *errorAggregate {
	if agg := c.errors[key]; agg != nil {
		return agg
	}
	if len(c.errors) < maxRealErrorClasses {
		agg := newErrorAggregate(key.class, key.side)
		c.errors[key] = agg
		c.errorKeys = append(c.errorKeys, key)
		return agg
	}
	if c.overflowErr == nil {
		c.overflowErr = newErrorAggregate(otherMetricName, "mixed")
		c.overflowErr.message = "additional error classes suppressed (max " + itoa(maxErrorClasses) + ")"
	}
	return c.overflowErr
}

// errorStats builds sorted error stats.
func (c *Collector) errorStats() []model.ErrorStat {
	c.errorsMu.RLock()
	aggregates := make([]*errorAggregate, 0, len(c.errorKeys)+1)
	for _, key := range c.errorKeys {
		if agg := c.errors[key]; agg != nil {
			aggregates = append(aggregates, agg)
		}
	}
	if c.overflowErr != nil {
		aggregates = append(aggregates, c.overflowErr)
	}
	c.errorsMu.RUnlock()

	out := make([]model.ErrorStat, 0, len(aggregates))
	for _, agg := range aggregates {
		out = append(out, agg.stat())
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
