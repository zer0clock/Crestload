package report

import (
	"math"

	"crestload/internal/model"
)

// defaultCapacityWindow is how many consecutive 1s buckets must hold the SLO.
const defaultCapacityWindow = 10

// ComputeCapacity derives the largest sustained QPS that stayed inside the SLO
// implied by the run's thresholds. It returns nil when no usable SLO or series
// exists: a capacity number without an explicit objective would be misleading.
func ComputeCapacity(r model.Report) *model.CapacityEstimate {
	slo, ok := capacitySLO(r.Thresholds)
	if !ok {
		return nil
	}
	return capacityFromSeries(r.Series, r.Steady, slo)
}

// capacitySLO derives the SLO from latency/failure thresholds.
func capacitySLO(thresholds []model.ThresholdResult) (model.CapacitySLO, bool) {
	slo := model.CapacitySLO{WindowSeconds: defaultCapacityWindow}
	found := false
	for _, result := range thresholds {
		threshold := result.Threshold
		if threshold.Scope != "" {
			continue
		}
		value, ok := thresholdLimit(threshold)
		if !ok {
			continue
		}
		switch threshold.Stat {
		case "latency_request_p95":
			slo.P95MS = value
			found = true
		case "failure_rate":
			slo.MaxFailureRate = value
			found = true
		}
	}
	return slo, found
}

// thresholdLimit returns the numeric bound for a limit-style threshold.
func thresholdLimit(threshold model.Threshold) (float64, bool) {
	switch threshold.Op {
	case "lt", "lte":
		return threshold.Value, true
	case "gt", "gte":
		// "qps>=N" style thresholds do not describe a ceiling.
		return 0, false
	}
	return 0, false
}

// capacityFromSeries scans every window of consecutive buckets and keeps the
// one with the highest average QPS that never violated the SLO.
func capacityFromSeries(points []model.SeriesPoint, steady *model.SteadySummary, slo model.CapacitySLO) *model.CapacityEstimate {
	if len(points) == 0 || slo.WindowSeconds < 1 {
		return nil
	}
	start := 0
	if steady != nil {
		start = steady.FromSeconds
	}
	var best *model.CapacityEstimate
	for i := start; i+slo.WindowSeconds <= len(points); i++ {
		window := points[i : i+slo.WindowSeconds]
		if !windowMeetsSLO(window, slo) {
			continue
		}
		var qps float64
		users := 0
		for _, point := range window {
			qps += point.QPS
			if point.Users > users {
				users = point.Users
			}
		}
		avg := qps / float64(len(window))
		if best == nil || avg > best.QPS {
			best = &model.CapacityEstimate{
				SLO:              slo,
				QPS:              math.Round(avg*100) / 100,
				Users:            users,
				SustainedSeconds: slo.WindowSeconds,
				AtOffsetSeconds:  window[0].T,
			}
		}
	}
	if best == nil {
		return &model.CapacityEstimate{SLO: slo, Reason: "no window met the SLO"}
	}
	return best
}

func windowMeetsSLO(window []model.SeriesPoint, slo model.CapacitySLO) bool {
	for _, point := range window {
		if point.QPS <= 0 {
			return false
		}
		if slo.P95MS > 0 && point.P95RequestMS > slo.P95MS {
			return false
		}
		requests := point.QPS + float64(point.TargetErrors+point.GeneratorErrors)
		failureRate := float64(point.TargetErrors+point.GeneratorErrors) / requests
		if slo.MaxFailureRate > 0 && failureRate > slo.MaxFailureRate {
			return false
		}
	}
	return true
}
