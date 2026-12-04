package control

import "crestload/internal/model"

// computeSteady aggregates the post-warm-up part of the run from the 1s series.
// Percentiles are averages of per-second P95 buckets, so this is a trend view;
// the full-run HDR summary stays authoritative for exact percentiles.
func computeSteady(points []model.SeriesPoint, warmupSeconds int) *model.SteadySummary {
	if warmupSeconds <= 0 {
		return nil
	}
	var (
		count             int
		qps, tps, p95     float64
		targetErr, genErr int64
	)
	for _, point := range points {
		if point.T < warmupSeconds {
			continue
		}
		count++
		qps += point.QPS
		tps += point.TPS
		p95 += point.P95RequestMS
		targetErr += point.TargetErrors
		genErr += point.GeneratorErrors
	}
	if count == 0 {
		return nil
	}
	return &model.SteadySummary{
		FromSeconds:     warmupSeconds,
		Points:          count,
		QPS:             qps / float64(count),
		TPS:             tps / float64(count),
		P95RequestMS:    p95 / float64(count),
		TargetErrors:    targetErr,
		GeneratorErrors: genErr,
	}
}
