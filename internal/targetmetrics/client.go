// Package targetmetrics queries a Prometheus-compatible endpoint so a run can
// record target-side metrics (CPU, queue depth, replication lag, ...) next to
// the generator-side numbers.
package targetmetrics

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"crestload/internal/model"
)

// DefaultInterval is used when the config does not set one.
const DefaultInterval = 5 * time.Second

// defaultTimeout bounds one scrape round.
const defaultTimeout = 3 * time.Second

// maxSamples caps the in-memory series (one scrape per interval).
const maxSamples = 600

// Client scrapes one Prometheus-compatible endpoint.
type Client struct {
	cfg  model.TargetMetricsConfig
	http *http.Client
}

// New builds a client for cfg.
func New(cfg model.TargetMetricsConfig) *Client {
	timeout := defaultTimeout
	if cfg.TimeoutMS > 0 {
		timeout = time.Duration(cfg.TimeoutMS) * time.Millisecond
	}
	return &Client{cfg: cfg, http: &http.Client{Timeout: timeout}}
}

// Interval returns the configured scrape interval.
func (c *Client) Interval() time.Duration {
	if c.cfg.IntervalSeconds > 0 {
		return time.Duration(c.cfg.IntervalSeconds) * time.Second
	}
	return DefaultInterval
}

// Scrape runs every configured query and returns the summed value per metric.
// Queries that fail make the whole scrape fail; the caller records the error
// and keeps earlier samples.
func (c *Client) Scrape(ctx context.Context) (map[string]float64, error) {
	values := make(map[string]float64, len(c.cfg.Queries))
	for _, query := range c.cfg.Queries {
		value, err := c.query(ctx, query.Query)
		if err != nil {
			return nil, fmt.Errorf("target metric %q: %w", query.Name, err)
		}
		values[query.Name] = value
	}
	return values, nil
}

// promResponse is the subset of the Prometheus query API response used here.
type promResponse struct {
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
	Data   struct {
		ResultType string `json:"resultType"`
		Result     []struct {
			Value []json.RawMessage `json:"value"`
		} `json:"result"`
	} `json:"data"`
}

func (c *Client) query(ctx context.Context, promQL string) (float64, error) {
	endpoint := strings.TrimRight(c.cfg.URL, "/") + "/api/v1/query?query=" + url.QueryEscape(promQL)
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return 0, err
	}
	for key, value := range c.cfg.Headers {
		request.Header.Set(key, value)
	}
	response, err := c.http.Do(request)
	if err != nil {
		return 0, err
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("prometheus returned %s", response.Status)
	}
	var payload promResponse
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil {
		return 0, fmt.Errorf("decode prometheus response: %w", err)
	}
	if payload.Status != "success" {
		if payload.Error != "" {
			return 0, fmt.Errorf("prometheus: %s", payload.Error)
		}
		return 0, fmt.Errorf("prometheus status %q", payload.Status)
	}
	if payload.Data.ResultType != "vector" {
		return 0, fmt.Errorf("prometheus result type %q is not vector", payload.Data.ResultType)
	}
	total := 0.0
	for _, series := range payload.Data.Result {
		if len(series.Value) != 2 {
			return 0, fmt.Errorf("prometheus series has %d values", len(series.Value))
		}
		var raw string
		if err := json.Unmarshal(series.Value[1], &raw); err != nil {
			return 0, fmt.Errorf("prometheus sample: %w", err)
		}
		value, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return 0, fmt.Errorf("prometheus sample %q: %w", raw, err)
		}
		total += value
	}
	return total, nil
}

// Summarize computes per-metric min/max/mean/last from samples in query order.
// Metrics missing from a sample are ignored for that sample.
func Summarize(queries []model.TargetMetricQuery, samples []model.TargetSample) []model.TargetSeriesStat {
	stats := make([]model.TargetSeriesStat, 0, len(queries))
	for _, query := range queries {
		stat := model.TargetSeriesStat{Name: query.Name, Min: math.Inf(1), Max: math.Inf(-1)}
		sum := 0.0
		for _, sample := range samples {
			value, ok := sample.Values[query.Name]
			if !ok {
				continue
			}
			stat.Samples++
			sum += value
			stat.Last = value
			if value < stat.Min {
				stat.Min = value
			}
			if value > stat.Max {
				stat.Max = value
			}
		}
		if stat.Samples == 0 {
			stat.Min = 0
			stat.Max = 0
		} else {
			stat.Mean = sum / float64(stat.Samples)
		}
		stats = append(stats, stat)
	}
	return stats
}

// CapSamples drops the oldest samples when the ring exceeds maxSamples.
func CapSamples(samples []model.TargetSample) []model.TargetSample {
	if len(samples) <= maxSamples {
		return samples
	}
	return samples[len(samples)-maxSamples:]
}
