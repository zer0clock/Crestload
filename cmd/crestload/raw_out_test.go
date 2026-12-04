package main

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"crestload/internal/engine"
	"crestload/internal/model"
)

func rawSamples(n int) []engine.RawSample {
	samples := make([]engine.RawSample, 0, n)
	for i := 0; i < n; i++ {
		samples = append(samples, engine.RawSample{
			At: time.Unix(0, int64(i)).UnixNano(), Kind: engine.RawRequest, Name: "GET /x",
			Outcome: model.OutcomeSuccess, Elapsed: 1000, BytesIn: 10, BytesOut: 20, Status: 200,
		})
	}
	return samples
}

type failingCloser struct{}

func (failingCloser) Close() error { return errors.New("close boom") }

func TestCloseRawOutput(t *testing.T) {
	_, errOut := capture(t)
	closeRawOutput(failingCloser{})
	if !strings.Contains(errOut.String(), "close boom") {
		t.Fatalf("stderr = %q", errOut.String())
	}
}

func TestNewRawWriterValidation(t *testing.T) {
	if _, err := newRawWriter("no-colon", 0); err == nil {
		t.Fatal("missing colon accepted")
	}
	if _, err := newRawWriter("xml:/tmp/x", 0); err == nil {
		t.Fatal("unsupported format accepted")
	}
	if _, err := newRawWriter("jsonl:"+t.TempDir(), 0); err == nil {
		t.Fatal("directory path accepted")
	}
	blocker := writeTempFile(t, t.TempDir(), "blocker", "x")
	if _, err := newRawWriter("jsonl:"+filepath.Join(blocker, "raw.jsonl"), 0); err == nil {
		t.Fatal("parent file path accepted")
	}
}

func TestRawWriterJSONL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "raw.jsonl")
	writer, err := newRawWriter("jsonl:"+path, 0)
	if err != nil {
		t.Fatalf("newRawWriter: %v", err)
	}
	if err := writer.Sink(rawSamples(2)); err != nil {
		t.Fatalf("Sink: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 {
		t.Fatalf("lines = %d", len(lines))
	}
	var sample engine.RawSample
	if err := json.Unmarshal([]byte(lines[0]), &sample); err != nil {
		t.Fatalf("json line: %v", err)
	}
	if sample.Name != "GET /x" || sample.Status != 200 {
		t.Fatalf("sample = %+v", sample)
	}
}

func TestRawWriterCSV(t *testing.T) {
	path := filepath.Join(t.TempDir(), "raw.csv")
	writer, err := newRawWriter("csv:"+path, 0)
	if err != nil {
		t.Fatalf("newRawWriter: %v", err)
	}
	samples := rawSamples(2)
	samples[1].Kind = engine.RawTransaction
	samples[1].Outcome = model.OutcomeTargetError
	if err := writer.Sink(samples); err != nil {
		t.Fatalf("Sink: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	records, err := csv.NewReader(bytes.NewReader(data)).ReadAll()
	if err != nil {
		t.Fatalf("csv: %v", err)
	}
	if len(records) != 3 {
		t.Fatalf("records = %d", len(records))
	}
	if records[2][1] != "transaction" || records[2][3] != "target_error" {
		t.Fatalf("row = %+v", records[2])
	}
}

func TestRawWriterWriteErrors(t *testing.T) {
	for _, format := range []string{"jsonl", "csv"} {
		writer := newRawWriterTo(failingWriter{}, format, 0)
		if err := writer.Sink(rawSamples(2000)); err == nil {
			t.Fatalf("%s: write error not reported", format)
		}
		if err := writer.Close(); err == nil {
			t.Fatalf("%s: close error not reported", format)
		}
	}
}

func TestRawWriterMaxBytes(t *testing.T) {
	writer := newRawWriterTo(&bytes.Buffer{}, "jsonl", 10)
	if err := writer.Sink(rawSamples(2)); err == nil || !strings.Contains(err.Error(), "exceeded") {
		t.Fatalf("max bytes err = %v", err)
	}
}

func TestRawWriterCloseTwice(t *testing.T) {
	path := filepath.Join(t.TempDir(), "raw.jsonl")
	writer, err := newRawWriter("jsonl:"+path, 0)
	if err != nil {
		t.Fatalf("newRawWriter: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("first close: %v", err)
	}
	if err := writer.Close(); err == nil {
		t.Fatal("second close did not report an error")
	}
	if rawKindName(engine.RawTransaction) != "transaction" || rawKindName(engine.RawRequest) != "request" {
		t.Fatal("rawKindName mismatch")
	}
}

func TestCmdRunRawOutput(t *testing.T) {
	target := startTarget(t, 0)
	dir := t.TempDir()
	scenario := writeTempFile(t, dir, "scenario.yaml", scenarioYAML(target.URL))
	jsonlPath := filepath.Join(dir, "out", "raw.jsonl")
	capture(t)
	err := cmdRun(context.Background(), []string{
		"-f", scenario, "-data-dir", filepath.Join(dir, "data"),
		"-users", "2", "-spawn-rate", "100", "-duration", "1s",
		"-out", "jsonl:" + jsonlPath, "-sample-rate", "1", "-quiet", "-log-level", "error",
	})
	if err != nil {
		t.Fatalf("cmdRun: %v", err)
	}
	data, err := os.ReadFile(jsonlPath)
	if err != nil {
		t.Fatalf("read raw: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) == "" {
		t.Fatalf("no raw samples written to %s", jsonlPath)
	}
	var sample engine.RawSample
	if err := json.Unmarshal([]byte(lines[0]), &sample); err != nil {
		t.Fatalf("raw jsonl line is not a sample: %v (%q)", err, lines[0])
	}
	if sample.Kind != engine.RawRequest && sample.Kind != engine.RawTransaction {
		t.Fatalf("raw sample kind = %d", sample.Kind)
	}
	if sample.At == 0 || sample.Name == "" {
		t.Fatalf("raw sample incomplete: %+v", sample)
	}
	csvPath := filepath.Join(dir, "out", "raw.csv")
	err = cmdRun(context.Background(), []string{
		"-f", scenario, "-data-dir", filepath.Join(dir, "data"),
		"-users", "2", "-spawn-rate", "100", "-duration", "1s",
		"-out", "csv:" + csvPath, "-quiet", "-log-level", "error",
	})
	if err != nil {
		t.Fatalf("cmdRun csv: %v", err)
	}
	if data, err := os.ReadFile(csvPath); err != nil || !strings.Contains(string(data), "t,kind,name") {
		t.Fatalf("csv header missing: %v %q", err, string(data))
	}
}

func TestCmdRunRawOutputSpecError(t *testing.T) {
	target := startTarget(t, 0)
	dir := t.TempDir()
	scenario := writeTempFile(t, dir, "scenario.yaml", scenarioYAML(target.URL))
	capture(t)
	if err := cmdRun(context.Background(), []string{"-f", scenario, "-data-dir", filepath.Join(dir, "data"), "-out", "bogus"}); err == nil {
		t.Fatal("invalid --out accepted")
	}
}
