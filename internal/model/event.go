package model

import "time"

// Event is a live-run notification used by the SSE layer.
type Event struct {
	Type       string            `json:"type"`
	RunID      string            `json:"run_id,omitempty"`
	Status     RunStatus         `json:"status,omitempty"`
	Snapshot   *Snapshot         `json:"snapshot,omitempty"`
	Point      *SeriesPoint      `json:"point,omitempty"`
	Thresholds []ThresholdResult `json:"thresholds,omitempty"`
	Message    string            `json:"message,omitempty"`
}

// HealthSummary is the persisted generator health section of a report.
type HealthSummary struct {
	State  HealthState   `json:"state"`
	Events []HealthEvent `json:"events,omitempty"`
}

var _ = time.Now
