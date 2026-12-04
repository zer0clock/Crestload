package control

import (
	"strings"
	"testing"

	"crestload/internal/model"
)

func TestComputeValidity(t *testing.T) {
	base := model.Snapshot{
		Status:         model.RunStatusCompleted,
		ElapsedSeconds: 10,
		QPS:            model.Rate{Total: 1000},
	}
	if got := computeValidity(base); got == nil || !got.OK || len(got.Reasons) != 0 {
		t.Fatalf("valid run = %+v", got)
	}
	cases := []struct {
		name   string
		mutate func(*model.Snapshot)
		want   string
	}{
		{"generator", func(s *model.Snapshot) { s.Quality.GeneratorLimited = true }, "generator health"},
		{"dropped", func(s *model.Snapshot) { s.ScheduledIterations = 1000; s.DroppedIterations = 100 }, "dropped iterations"},
		{"few drops", func(s *model.Snapshot) { s.ScheduledIterations = 1000; s.DroppedIterations = 5 }, ""},
		{"aborted", func(s *model.Snapshot) { s.Status = model.RunStatusAborted }, "aborted"},
		{"interrupted", func(s *model.Snapshot) { s.Status = model.RunStatusInterrupted }, "aborted"},
		{"short", func(s *model.Snapshot) { s.ElapsedSeconds = 2 }, "insufficient samples"},
		{"few requests", func(s *model.Snapshot) { s.QPS.Total = 10 }, "insufficient samples"},
		{"preflight", func(s *model.Snapshot) {
			s.Preflight = []model.PreflightWarning{{Level: "critical", Message: "no ports"}}
		}, "preflight"},
		{"port exhaustion", func(s *model.Snapshot) {
			s.Quality.GeneratorReasons = []string{"ephemeral_port_exhaustion"}
		}, "ephemeral ports"},
	}
	for _, tc := range cases {
		snap := base
		tc.mutate(&snap)
		got := computeValidity(snap)
		if tc.want == "" {
			if !got.OK {
				t.Fatalf("%s: unexpectedly invalid: %+v", tc.name, got)
			}
			continue
		}
		if got.OK || len(got.Reasons) == 0 || !strings.Contains(got.Reasons[0], tc.want) {
			t.Fatalf("%s: validity = %+v, want reason %q", tc.name, got, tc.want)
		}
	}
}

func TestAddScheduleNotes(t *testing.T) {
	snap := model.Snapshot{}
	addScheduleNotes(&snap)
	if len(snap.Quality.Notes) != 0 {
		t.Fatalf("empty schedule notes = %+v", snap.Quality.Notes)
	}
	snap = model.Snapshot{ScheduledIterations: 1000, DroppedIterations: 5}
	addScheduleNotes(&snap)
	if len(snap.Quality.Notes) != 0 {
		t.Fatalf("small drop ratio notes = %+v", snap.Quality.Notes)
	}
	snap = model.Snapshot{ScheduledIterations: 1000, DroppedIterations: 100}
	addScheduleNotes(&snap)
	if len(snap.Quality.Notes) != 1 || !strings.Contains(snap.Quality.Notes[0], "dropped iterations") {
		t.Fatalf("drop notes = %+v", snap.Quality.Notes)
	}
}
