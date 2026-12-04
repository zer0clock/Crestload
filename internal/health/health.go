// Package health monitors the load generator host itself: CPU busy fraction, GC
// CPU share, scheduler P99, goroutines and memory, plus startup preflight
// checks. It exists so a run can flag when the generator, not the target, was
// the bottleneck.
package health

import (
	"fmt"
	"runtime"
	"sync"
	"time"

	"crestload/internal/model"
	"crestload/internal/platform"
)

const (
	defaultCPUWarn     = 0.85
	defaultCPUCrit     = 0.95
	defaultGCWarn      = 0.10
	defaultGCCrit      = 0.20
	defaultSchedWarnMS = 2.0
	defaultSchedCritMS = 10.0

	// Generator error rate thresholds are not evaluated by Sample (it has no
	// error-rate input); they are normalized here so consumers can read them
	// back through Monitor.Thresholds.
	defaultGeneratorErrWarn = 0.05
	defaultGeneratorErrCrit = 0.20

	// escalationSamples is how many consecutive breaching samples are required
	// before the state escalates to warn or critical.
	escalationSamples = 3
	// maxHealthEvents bounds retained health events.
	maxHealthEvents = 100
)

// Config configures a Monitor. Zero threshold fields use defaults.
type Config struct {
	Thresholds model.HealthThresholds
	CPUs       int
}

// healthLevel is the internal ordered health level.
type healthLevel int

const (
	levelOK healthLevel = iota
	levelWarn
	levelCritical
)

// streakState counts consecutive breaching samples for one dimension.
type streakState struct {
	warn int
	crit int
}

// dimension identifies one health signal.
type dimension int

const (
	dimCPU dimension = iota
	dimGC
	dimSched
	dimCount
)

// dimensionReading is the current value and classification of one signal.
type dimensionReading struct {
	dim   dimension
	level healthLevel
	value float64
	warn  float64
	crit  float64
}

// Monitor samples runtime/metrics and maintains the generator health state
// machine. All exported methods are safe for concurrent use.
type Monitor struct {
	thresholds model.HealthThresholds
	cpus       int

	// Injectable sampling hooks (tests replace them).
	readSample func(now time.Time) sampleReading
	readRSS    func() float64

	mu                    sync.Mutex
	havePrev              bool
	lastAt                time.Time
	prev                  sampleReading
	state                 healthLevel
	events                []model.HealthEvent
	lastCriticalDimension dimension
	snapshot              model.GeneratorSnapshot
	limited               bool
	streaks               [dimCount]streakState
}

// New creates a Monitor. The first Sample call only establishes the CPU/GC
// baseline (its CPU and GC values are zero); subsequent calls report interval
// rates.
func New(cfg Config) *Monitor {
	cpus := cfg.CPUs
	if cpus <= 0 {
		cpus = runtime.NumCPU()
	}
	monitor := &Monitor{
		thresholds:            normalizeThresholds(cfg.Thresholds),
		cpus:                  cpus,
		readSample:            readRuntimeMetrics,
		readRSS:               platform.RSSMB,
		state:                 levelOK,
		lastCriticalDimension: -1,
	}
	monitor.snapshot = model.GeneratorSnapshot{State: model.HealthOK}
	return monitor
}

// Thresholds returns the effective thresholds after defaults were applied.
func (m *Monitor) Thresholds() model.HealthThresholds {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.thresholds
}

// Sample reads runtime/metrics, updates the state machine and returns the new
// generator snapshot. It is meant to be called once per second.
func (m *Monitor) Sample(now time.Time) model.GeneratorSnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()

	reading := m.readSample(now)
	rss := m.readRSS()

	elapsed := 0.0
	if m.havePrev {
		elapsed = now.Sub(m.lastAt).Seconds()
	}

	// Process CPU is read from the OS counter, which advances every clock tick.
	// The runtime's /cpu/classes counters only move when a GC cycle completes,
	// so a 1Hz reading derived from them alternates between 0 and the whole GC
	// window and can never escalate the CPU dimension.
	cpuCores := 0.0
	cpuFraction := 0.0
	gcFraction := m.snapshot.GCCPU
	createdPerSec := 0.0
	mutexWaitMS := 0.0
	if m.havePrev && elapsed > 0 {
		if reading.cpuOK && m.prev.cpuOK {
			delta := reading.cpuSeconds - m.prev.cpuSeconds
			if delta < 0 {
				delta = 0
			}
			cpuCores = delta / elapsed
			cpuFraction = clamp01(cpuCores / float64(m.cpus))
		} else {
			// Platforms without a process CPU source keep the legacy estimate.
			busyDelta := (reading.cpuTotalSeconds - m.prev.cpuTotalSeconds) - (reading.cpuIdleSeconds - m.prev.cpuIdleSeconds)
			if busyDelta < 0 {
				busyDelta = 0
			}
			cpuFraction = clamp01(busyDelta / elapsed / float64(m.cpus))
			cpuCores = cpuFraction * float64(m.cpus)
		}

		// The GC classes are still useful, but only across a GC window: hold
		// the last ratio when no GC completed in this interval.
		totalDelta := reading.cpuTotalSeconds - m.prev.cpuTotalSeconds
		if totalDelta > 0 {
			gcFraction = clamp01((reading.gcCPUSeconds - m.prev.gcCPUSeconds) / totalDelta)
		}
		if delta := reading.created - m.prev.created; delta > 0 {
			createdPerSec = float64(delta) / elapsed
		}
		if delta := reading.mutexWaitSeconds - m.prev.mutexWaitSeconds; delta > 0 {
			mutexWaitMS = delta * 1000 / elapsed
		}
	}

	var schedP99 float64
	if m.havePrev {
		schedP99 = schedulerP99MS(reading.sched, m.prev.sched)
	} else {
		schedP99 = schedulerP99MS(reading.sched, nil)
	}
	if schedP99 < 0 {
		// No scheduler samples in the interval: keep the last reported value.
		schedP99 = m.snapshot.SchedP99MS
	}

	m.updateStateLocked(now, cpuFraction, gcFraction, schedP99)

	snapshot := model.GeneratorSnapshot{
		State:             healthStateOf(m.state),
		CPU:               cpuFraction,
		CPUCores:          cpuCores,
		GCCPU:             gcFraction,
		SchedP99MS:        schedP99,
		Goroutines:        reading.goroutines,
		GoroutinesCreated: createdPerSec,
		Runnable:          reading.runnable,
		MutexWaitMS:       mutexWaitMS,
		HeapMB:            float64(reading.heapBytes) / (1024 * 1024),
		RSSMB:             rss,
		Events:            m.copyEventsLocked(),
	}
	m.snapshot = snapshot
	m.prev = reading
	m.lastAt = now
	m.havePrev = true
	return cloneSnapshot(snapshot)
}

// Current returns the latest generator snapshot without sampling.
func (m *Monitor) Current() model.GeneratorSnapshot {
	m.mu.Lock()
	defer m.mu.Unlock()
	return cloneSnapshot(m.snapshot)
}

// Limited reports whether the generator has ever been classified critical
// during this monitor's lifetime. It is latched so final run quality can be
// downgraded even if health recovers.
func (m *Monitor) Limited() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.limited
}

// State returns the current health state.
func (m *Monitor) State() model.HealthState {
	m.mu.Lock()
	defer m.mu.Unlock()
	return healthStateOf(m.state)
}

// updateStateLocked advances the threshold state machine. Escalation requires
// escalationSamples consecutive breaches; de-escalation is immediate once the
// instantaneous level drops.
func (m *Monitor) updateStateLocked(now time.Time, cpu, gc, schedP99MS float64) {
	readings := [dimCount]dimensionReading{
		dimCPU:   {dim: dimCPU, level: classifyFraction(cpu, m.thresholds.CPUWarn, m.thresholds.CPUCrit), value: cpu, warn: m.thresholds.CPUWarn, crit: m.thresholds.CPUCrit},
		dimGC:    {dim: dimGC, level: classifyFraction(gc, m.thresholds.GCCPUWarn, m.thresholds.GCCPUCrit), value: gc, warn: m.thresholds.GCCPUWarn, crit: m.thresholds.GCCPUCrit},
		dimSched: {dim: dimSched, level: classifyMS(schedP99MS, m.thresholds.SchedP99WarnMS, m.thresholds.SchedP99CritMS), value: schedP99MS, warn: m.thresholds.SchedP99WarnMS, crit: m.thresholds.SchedP99CritMS},
	}

	instant := levelOK
	for index := range readings {
		reading := readings[index]
		if reading.level >= levelWarn {
			m.streaks[index].warn++
		} else {
			m.streaks[index].warn = 0
		}
		if reading.level >= levelCritical {
			m.streaks[index].crit++
		} else {
			m.streaks[index].crit = 0
		}
		if reading.level > instant {
			instant = reading.level
		}
	}

	gated := levelOK
	for index := range readings {
		if m.streaks[index].crit >= escalationSamples {
			gated = levelCritical
			break
		}
		if m.streaks[index].warn >= escalationSamples && gated < levelWarn {
			gated = levelWarn
		}
	}

	switch {
	case gated > m.state:
		m.state = gated
		m.recordEventLocked(now, gated, breachReason(bestBreachingDimension(readings, gated)), readings)
		if gated == levelCritical {
			m.lastCriticalDimension = criticalDimension(readings)
		} else {
			m.lastCriticalDimension = -1
		}
	case instant < m.state:
		m.state = instant
		reason := "health recovered to ok"
		if instant != levelOK {
			reason = "health downgraded to " + levelWord(instant) + ": " + breachReason(bestBreachingDimension(readings, instant))
		}
		m.recordEventLocked(now, instant, reason, readings)
		m.lastCriticalDimension = -1
	}

	// Record critical entries: while critical, a different dimension becoming
	// critical is worth an event; an unchanged critical condition is not.
	if m.state == levelCritical {
		criticalDim := criticalDimension(readings)
		if criticalDim != -1 && criticalDim != m.lastCriticalDimension {
			m.recordEventLocked(now, levelCritical, breachReason(bestBreachingDimension(readings, levelCritical)), readings)
			m.lastCriticalDimension = criticalDim
		}
	} else {
		m.lastCriticalDimension = -1
	}
}

// recordEventLocked appends an event, keeps the ring bounded and latches
// Limited on critical entries.
func (m *Monitor) recordEventLocked(now time.Time, level healthLevel, reason string, readings [dimCount]dimensionReading) {
	if level == levelCritical {
		m.limited = true
	}
	event := model.HealthEvent{
		At:     now,
		State:  healthStateOf(level),
		Reason: reason,
		Metrics: map[string]float64{
			"cpu":          readings[dimCPU].value,
			"gc_cpu":       readings[dimGC].value,
			"sched_p99_ms": readings[dimSched].value,
		},
	}
	m.events = append(m.events, event)
	if len(m.events) > maxHealthEvents {
		copy(m.events, m.events[len(m.events)-maxHealthEvents:])
		m.events = m.events[:maxHealthEvents]
	}
}

func (m *Monitor) copyEventsLocked() []model.HealthEvent {
	if len(m.events) == 0 {
		return nil
	}
	events := make([]model.HealthEvent, len(m.events))
	for index, event := range m.events {
		copied := event
		if event.Metrics != nil {
			copied.Metrics = make(map[string]float64, len(event.Metrics))
			for key, value := range event.Metrics {
				copied.Metrics[key] = value
			}
		}
		events[index] = copied
	}
	return events
}

// normalizeThresholds applies defaults and enforces crit >= warn.
func normalizeThresholds(thresholds model.HealthThresholds) model.HealthThresholds {
	out := thresholds
	if out.CPUWarn <= 0 {
		out.CPUWarn = defaultCPUWarn
	}
	if out.CPUCrit <= 0 {
		out.CPUCrit = defaultCPUCrit
	}
	if out.GCCPUWarn <= 0 {
		out.GCCPUWarn = defaultGCWarn
	}
	if out.GCCPUCrit <= 0 {
		out.GCCPUCrit = defaultGCCrit
	}
	if out.SchedP99WarnMS <= 0 {
		out.SchedP99WarnMS = defaultSchedWarnMS
	}
	if out.SchedP99CritMS <= 0 {
		out.SchedP99CritMS = defaultSchedCritMS
	}
	if out.GeneratorErrWarn <= 0 {
		out.GeneratorErrWarn = defaultGeneratorErrWarn
	}
	if out.GeneratorErrCrit <= 0 {
		out.GeneratorErrCrit = defaultGeneratorErrCrit
	}
	if out.CPUCrit < out.CPUWarn {
		out.CPUCrit = out.CPUWarn
	}
	if out.GCCPUCrit < out.GCCPUWarn {
		out.GCCPUCrit = out.GCCPUWarn
	}
	if out.SchedP99CritMS < out.SchedP99WarnMS {
		out.SchedP99CritMS = out.SchedP99WarnMS
	}
	if out.GeneratorErrCrit < out.GeneratorErrWarn {
		out.GeneratorErrCrit = out.GeneratorErrWarn
	}
	return out
}

func classifyFraction(value, warn, crit float64) healthLevel {
	if value >= crit {
		return levelCritical
	}
	if value >= warn {
		return levelWarn
	}
	return levelOK
}

func classifyMS(value, warn, crit float64) healthLevel {
	if value >= crit {
		return levelCritical
	}
	if value >= warn {
		return levelWarn
	}
	return levelOK
}

func clamp01(value float64) float64 {
	if value < 0 {
		return 0
	}
	if value > 1 {
		return 1
	}
	return value
}

// bestBreachingDimension picks the dimension that best represents a state.
func bestBreachingDimension(readings [dimCount]dimensionReading, level healthLevel) dimensionReading {
	best := dimensionReading{dim: dimCPU}
	bestScore := -1.0
	for _, reading := range readings {
		if reading.level < level {
			continue
		}
		threshold := reading.warn
		if reading.level >= levelCritical {
			threshold = reading.crit
		}
		score := 0.0
		if threshold > 0 {
			score = reading.value / threshold
		}
		if score > bestScore {
			best = reading
			bestScore = score
		}
	}
	return best
}

// criticalDimension returns the first dimension at critical level, or -1.
func criticalDimension(readings [dimCount]dimensionReading) dimension {
	for _, reading := range readings {
		if reading.level >= levelCritical {
			return reading.dim
		}
	}
	return -1
}

func breachReason(reading dimensionReading) string {
	switch reading.dim {
	case dimCPU:
		return fmt.Sprintf("cpu %.1f%% >= %s %.1f%%", reading.value*100, levelWord(reading.level), thresholdFor(reading)*100)
	case dimGC:
		return fmt.Sprintf("gc cpu %.1f%% >= %s %.1f%%", reading.value*100, levelWord(reading.level), thresholdFor(reading)*100)
	case dimSched:
		return fmt.Sprintf("sched p99 %.2fms >= %s %.2fms", reading.value, levelWord(reading.level), thresholdFor(reading))
	}
	return levelWord(reading.level)
}

func thresholdFor(reading dimensionReading) float64 {
	if reading.level >= levelCritical {
		return reading.crit
	}
	return reading.warn
}

func levelWord(level healthLevel) string {
	switch level {
	case levelCritical:
		return "critical"
	case levelWarn:
		return "warn"
	default:
		return "ok"
	}
}

func healthStateOf(level healthLevel) model.HealthState {
	switch level {
	case levelCritical:
		return model.HealthCritical
	case levelWarn:
		return model.HealthWarn
	default:
		return model.HealthOK
	}
}

func cloneSnapshot(snapshot model.GeneratorSnapshot) model.GeneratorSnapshot {
	out := snapshot
	if len(snapshot.Events) == 0 {
		return out
	}
	events := make([]model.HealthEvent, len(snapshot.Events))
	for index, event := range snapshot.Events {
		copied := event
		if event.Metrics != nil {
			copied.Metrics = make(map[string]float64, len(event.Metrics))
			for key, value := range event.Metrics {
				copied.Metrics[key] = value
			}
		}
		events[index] = copied
	}
	out.Events = events
	return out
}
