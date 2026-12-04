package metrics

import (
	"strings"
	"sync/atomic"
	"unicode/utf8"

	"crestload/internal/model"
)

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
