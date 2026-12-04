package control

import "crestload/internal/model"

// computeValidity decides whether a finished run's numbers support a capacity
// conclusion. The reasons are user visible; an empty list means valid.
func computeValidity(snap model.Snapshot) *model.Validity {
	validity := &model.Validity{OK: true}
	add := func(reason string) {
		validity.OK = false
		validity.Reasons = append(validity.Reasons, reason)
	}
	if snap.Quality.GeneratorLimited {
		add("generator health critical: measured throughput may understate target capacity")
	}
	for _, reason := range snap.Quality.GeneratorReasons {
		if reason == "ephemeral_port_exhaustion" {
			add("generator ran out of local ephemeral ports: connections could not be opened, so the measured throughput is not a target capacity figure")
		}
	}
	if snap.ScheduledIterations > 0 && snap.DroppedIterations > 0 {
		ratio := float64(snap.DroppedIterations) / float64(snap.ScheduledIterations)
		if ratio > 0.01 {
			add("arrival-rate scheduler dropped iterations")
		}
	}
	if snap.Status == model.RunStatusAborted || snap.Status == model.RunStatusInterrupted {
		add("run aborted before completion; metrics cover only the completed portion")
	}
	if snap.ElapsedSeconds < 5 || snap.QPS.Total < 100 {
		add("insufficient samples for a capacity conclusion (need >=5s and >=100 requests)")
	}
	for _, warning := range snap.Preflight {
		if warning.Level == "critical" {
			add("preflight reported a critical condition: " + warning.Message)
			break
		}
	}
	return validity
}

// addScheduleNotes records generator-side scheduling problems on the snapshot.
// A non-trivial drop ratio means the arrival-rate scheduler could not keep up;
// the run is still reported but the quality notes must say so.
func addScheduleNotes(snap *model.Snapshot) {
	if snap.ScheduledIterations <= 0 || snap.DroppedIterations <= 0 {
		return
	}
	ratio := float64(snap.DroppedIterations) / float64(snap.ScheduledIterations)
	if ratio <= 0.01 {
		return
	}
	snap.Quality.Notes = append(snap.Quality.Notes,
		"arrival-rate scheduler dropped iterations: generator could not keep up")
}
