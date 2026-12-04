package metrics

import (
	hdrhistogram "github.com/HdrHistogram/hdrhistogram-go"

	"crestload/internal/model"
)

// Latency histograms use HdrHistogram with the parameters required by the
// internal contract: 1µs lowest discernible value, 120s highest trackable
// value and 3 significant digits. Histograms are allocated lazily per metric
// (on the first recorded latency) so cardinality limits cannot blow up memory
// for metrics that only ever report generator errors.
const (
	latencyLowestValueUS     int64 = 1
	latencyHighestValueUS    int64 = 120_000_000
	latencySignificantDigits       = 3
)

// newLatencyHistogram creates an empty latency histogram.
func newLatencyHistogram() *hdrhistogram.Histogram {
	return hdrhistogram.New(latencyLowestValueUS, latencyHighestValueUS, latencySignificantDigits)
}

// quantileUS returns the latency in microseconds at the given fraction in
// [0,1], or 0 when the histogram is nil or empty.
func quantileUS(histogram *hdrhistogram.Histogram, fraction float64) int64 {
	if histogram == nil || histogram.TotalCount() == 0 {
		return 0
	}
	return histogram.ValueAtQuantile(fraction * 100)
}

// quantilesFromHistogram converts an HDR histogram plus exact sum/max values
// (microseconds) into the model summary. Average and max use the exact values
// recorded by the collector instead of bucket approximations.
func quantilesFromHistogram(histogram *hdrhistogram.Histogram, sumUS, maxUS int64) model.Quantiles {
	if histogram == nil {
		return model.Quantiles{}
	}
	count := histogram.TotalCount()
	if count <= 0 {
		return model.Quantiles{}
	}
	return model.Quantiles{
		P50MS:  usToMS(quantileUS(histogram, 0.50)),
		P90MS:  usToMS(quantileUS(histogram, 0.90)),
		P95MS:  usToMS(quantileUS(histogram, 0.95)),
		P99MS:  usToMS(quantileUS(histogram, 0.99)),
		P999MS: usToMS(quantileUS(histogram, 0.999)),
		MaxMS:  usToMS(maxUS),
		AvgMS:  usToMS(sumUS) / float64(count),
		Count:  count,
	}
}
