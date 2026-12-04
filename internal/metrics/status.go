package metrics

import (
	"sort"

	"crestload/internal/model"
)

// RecordStatus counts one HTTP response status code (100-599). Codes outside
// that range are ignored: transport failures are tracked as error classes.
func (c *Collector) RecordStatus(code int) {
	if code < 100 || code > 599 {
		return
	}
	c.statusCodes[code].Add(1)
}

// statusStats returns the non-zero status buckets sorted by code.
func (c *Collector) statusStats() []model.StatusCodeStat {
	out := make([]model.StatusCodeStat, 0, 8)
	for code := 100; code <= 599; code++ {
		if count := c.statusCodes[code].Load(); count > 0 {
			out = append(out, model.StatusCodeStat{Code: code, Count: count})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Code < out[j].Code })
	return out
}
