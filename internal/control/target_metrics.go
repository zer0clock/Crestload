package control

import (
	"context"
	"strings"
	"sync"
	"time"

	"crestload/internal/model"
	"crestload/internal/targetmetrics"
)

// targetScraper is the target metrics client surface (seam for tests).
type targetScraper interface {
	Scrape(ctx context.Context) (map[string]float64, error)
	Interval() time.Duration
}

// newTargetScraper is replaceable by tests.
var newTargetScraper = func(cfg model.TargetMetricsConfig) targetScraper {
	return targetmetrics.New(cfg)
}

// targetSampler scrapes target metrics while a run is active.
type targetSampler struct {
	cfg     model.TargetMetricsConfig
	scraper targetScraper
	cancel  context.CancelFunc
	done    chan struct{}

	mu        sync.Mutex
	samples   []model.TargetSample
	errors    int
	lastError string
}

// startTargetSampler starts sampling for a run; it returns nil when the
// config has no URL.
func startTargetSampler(parent context.Context, cfg model.TargetMetricsConfig) *targetSampler {
	if strings.TrimSpace(cfg.URL) == "" {
		return nil
	}
	ctx, cancel := context.WithCancel(parent)
	sampler := &targetSampler{cfg: cfg, scraper: newTargetScraper(cfg), cancel: cancel, done: make(chan struct{})}
	go sampler.loop(ctx)
	return sampler
}

func (s *targetSampler) loop(ctx context.Context) {
	defer close(s.done)
	ticker := time.NewTicker(s.scraper.Interval())
	defer ticker.Stop()
	s.scrape(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.scrape(ctx)
		}
	}
}

func (s *targetSampler) scrape(ctx context.Context) {
	values, err := s.scraper.Scrape(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.errors++
		s.lastError = err.Error()
		return
	}
	sample := model.TargetSample{Timestamp: time.Now().UTC(), Values: values}
	s.samples = targetmetrics.CapSamples(append(s.samples, sample))
}

// report builds the current target view (used both live and at finish).
func (s *targetSampler) report(includeSummary bool) *model.TargetMetricsReport {
	s.mu.Lock()
	defer s.mu.Unlock()
	report := &model.TargetMetricsReport{
		URL:             s.cfg.URL,
		IntervalSeconds: int(s.scraper.Interval() / time.Second),
		Samples:         append([]model.TargetSample(nil), s.samples...),
		Errors:          s.errors,
		LastError:       s.lastError,
	}
	if includeSummary {
		report.Summary = targetmetrics.Summarize(s.cfg.Queries, s.samples)
	}
	return report
}

// stopAndReport stops sampling and returns the final target view.
func (s *targetSampler) stopAndReport() *model.TargetMetricsReport {
	s.cancel()
	<-s.done
	return s.report(true)
}
