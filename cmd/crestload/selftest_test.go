package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"crestload/internal/engine"
	"crestload/internal/hostmon"
	"crestload/internal/model"
	"crestload/internal/scenario"
)

type failWriter struct{}

func (failWriter) Write([]byte) (int, error) { return 0, errors.New("write boom") }

func TestCmdSelftestArgumentErrors(t *testing.T) {
	cases := []struct {
		name    string
		args    []string
		wantErr string
	}{
		{name: "flag parse error", args: []string{"-bad"}, wantErr: "flag provided but not defined"},
		{name: "bad duration", args: []string{"-duration", "nope"}, wantErr: "duration:"},
		{name: "users below one", args: []string{"-users", "0"}, wantErr: "users must be >= 1"},
		{name: "negative body", args: []string{"-body-bytes", "-1"}, wantErr: "body-bytes must be between"},
		{name: "oversized body", args: []string{"-body-bytes", "1048577"}, wantErr: "body-bytes must be between"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			capture(t)
			err := cmdSelftest(tc.args)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("cmdSelftest(%v) = %v, want error containing %q", tc.args, err, tc.wantErr)
			}
		})
	}
}

func TestCmdSelftestParserError(t *testing.T) {
	hook(t, &parseScenario, func([]byte) (*scenario.Scenario, error) { return nil, errors.New("parse boom") })
	capture(t)
	if err := cmdSelftest([]string{"-users", "1"}); err == nil || !strings.Contains(err.Error(), "parse boom") {
		t.Fatalf("cmdSelftest = %v, want parse boom", err)
	}
}

func TestCmdSelftestEngineNewError(t *testing.T) {
	hook(t, &engineNew, func(engine.Config) (*engine.Engine, error) { return nil, errors.New("engine boom") })
	capture(t)
	if err := cmdSelftest([]string{"-users", "1"}); err == nil || !strings.Contains(err.Error(), "engine boom") {
		t.Fatalf("cmdSelftest = %v, want engine boom", err)
	}
}

func TestCmdSelftestRunError(t *testing.T) {
	hook(t, &engineRun, func(*engine.Engine, context.Context) error { return errors.New("run boom") })
	out, _ := capture(t)
	if err := cmdSelftest([]string{"-users", "1", "-duration", "1s", "-body-bytes", "8"}); err != nil {
		t.Fatalf("cmdSelftest = %v, want nil", err)
	}
	if !strings.Contains(out.String(), "status: failed") {
		t.Fatalf("stdout = %q, want failed status", out.String())
	}
}

func TestCmdSelftestSuccess(t *testing.T) {
	out, _ := capture(t)
	if err := cmdSelftest([]string{"-users", "2", "-duration", "0s", "-body-bytes", "16"}); err != nil {
		t.Fatalf("cmdSelftest = %v", err)
	}
	got := out.String()
	for _, want := range []string{"crestload selftest: users=2 duration=1s body=16B", "status: completed", "note: the loopback target shares CPU"} {
		if !strings.Contains(got, want) {
			t.Fatalf("stdout missing %q:\n%s", want, got)
		}
	}
}

func TestCmdSelftestJSON(t *testing.T) {
	out, _ := capture(t)
	if err := cmdSelftest([]string{"-users", "1", "-duration", "1s", "-body-bytes", "0", "-json"}); err != nil {
		t.Fatalf("cmdSelftest(json) = %v", err)
	}
	var report model.Report
	if err := json.Unmarshal(out.Bytes(), &report); err != nil {
		t.Fatalf("decode report: %v (%q)", err, out.String())
	}
	if report.SchemaVersion != model.ReportSchemaVersion || report.Status != model.RunStatusCompleted || report.RunID != "selftest" {
		t.Fatalf("report = schema %d status %q run %q", report.SchemaVersion, report.Status, report.RunID)
	}
}

func TestCmdSelftestJSONEncodeError(t *testing.T) {
	capture(t)
	hook(t, &stdout, io.Writer(failWriter{}))
	if err := cmdSelftest([]string{"-users", "1", "-duration", "1s", "-json"}); err == nil || !strings.Contains(err.Error(), "write boom") {
		t.Fatalf("cmdSelftest(json encode error) = %v, want write boom", err)
	}
}

// scriptedHostSampler returns queued Current results, then keeps returning false.
type scriptedHostSampler struct {
	results []bool
	index   int
}

func (s *scriptedHostSampler) Current() (model.SystemSnapshot, bool) {
	if s.index >= len(s.results) {
		return model.SystemSnapshot{}, false
	}
	ok := s.results[s.index]
	s.index++
	if !ok {
		return model.SystemSnapshot{}, false
	}
	return model.SystemSnapshot{SampledAt: time.Unix(1700000000, 0)}, true
}

func TestWaitHostSample(t *testing.T) {
	if _, ok := waitHostSample(&scriptedHostSampler{}, time.Millisecond); ok {
		t.Fatal("waitHostSample(never ready) = true, want false on timeout")
	}
	sampler := &scriptedHostSampler{results: []bool{false, true}}
	sys, ok := waitHostSample(sampler, time.Second)
	if !ok || sys.SampledAt.IsZero() {
		t.Fatalf("waitHostSample(second attempt) = %+v, %v; want sample", sys, ok)
	}
	if sampler.index != 2 {
		t.Fatalf("sampler Current calls = %d, want 2", sampler.index)
	}

	host := hostmon.New(hostmon.Options{})
	host.Start(context.Background())
	defer host.Close()
	live, ok := waitHostSample(host, 5*time.Second)
	if !ok || live.SampledAt.IsZero() {
		t.Fatalf("waitHostSample(real sampler) = %+v, %v", live, ok)
	}
}
