// Package store persists scripts and load-test runs on the local filesystem.
package store

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"crestload/internal/model"
)

var (
	ErrNotFound = errors.New("store: not found")
	idRe        = regexp.MustCompile(`^[A-Za-z0-9_-]{1,80}$`)
)

// Store owns the data directory layout:
//
//	data/scripts/<id>.json
//	data/runs/<run-id>/{meta.json,script.txt,snapshots.ndjson,report.json,run.log}
type Store struct {
	root string
}

// New creates the data directory layout if needed.
func New(root string) (*Store, error) {
	if root == "" {
		return nil, errors.New("store: empty data dir")
	}
	s := &Store{root: root}
	for _, dir := range []string{s.scriptsDir(), s.runsDir(), filepath.Join(root, "tmp")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("store: mkdir %s: %w", dir, err)
		}
	}
	return s, nil
}

// Root returns the data root.
func (s *Store) Root() string { return s.root }

func (s *Store) scriptsDir() string { return filepath.Join(s.root, "scripts") }
func (s *Store) runsDir() string    { return filepath.Join(s.root, "runs") }

func (s *Store) scriptPath(id string) string { return filepath.Join(s.scriptsDir(), id+".json") }
func (s *Store) runDir(id string) string     { return filepath.Join(s.runsDir(), id) }

// NewScriptID returns a fresh script identifier.
func NewScriptID() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return "scr_" + time.Now().Format("20060102") + "_" + hex.EncodeToString(b[:])
}

// NewRunID returns a fresh run identifier.
func NewRunID() string {
	var b [5]byte
	_, _ = rand.Read(b[:])
	return "run_" + time.Now().Format("20060102_150405") + "_" + hex.EncodeToString(b[:])
}

// HashContent returns the canonical script hash.
func HashContent(content string) string {
	sum := sha256.Sum256([]byte(content))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func checkID(id string) error {
	if !idRe.MatchString(id) || strings.Contains(id, "..") {
		return fmt.Errorf("store: invalid id %q", id)
	}
	return nil
}

// SaveScript creates or updates a script.
func (s *Store) SaveScript(script model.Script) error {
	if err := checkID(script.ID); err != nil {
		return err
	}
	if script.Name == "" || script.Type == "" || script.Content == "" {
		return errors.New("store: script name/type/content required")
	}
	if script.CreatedAt.IsZero() {
		script.CreatedAt = time.Now().UTC()
	}
	script.UpdatedAt = time.Now().UTC()
	script.Size = len(script.Content)
	script.Hash = HashContent(script.Content)
	return writeJSONAtomic(s.scriptPath(script.ID), script)
}

// GetScript returns a script with content.
func (s *Store) GetScript(id string) (model.Script, error) {
	var script model.Script
	if err := checkID(id); err != nil {
		return script, err
	}
	data, err := os.ReadFile(s.scriptPath(id))
	if err != nil {
		if os.IsNotExist(err) {
			return script, ErrNotFound
		}
		return script, err
	}
	if err := json.Unmarshal(data, &script); err != nil {
		return script, fmt.Errorf("store: decode script: %w", err)
	}
	return script, nil
}

// DeleteScript removes a script.
func (s *Store) DeleteScript(id string) error {
	if err := checkID(id); err != nil {
		return err
	}
	err := os.Remove(s.scriptPath(id))
	if os.IsNotExist(err) {
		return ErrNotFound
	}
	return err
}

// ListScripts returns metadata sorted by updated time, newest first.
func (s *Store) ListScripts() ([]model.ScriptMeta, error) {
	entries, err := os.ReadDir(s.scriptsDir())
	if err != nil {
		return nil, err
	}
	out := make([]model.ScriptMeta, 0, len(entries))
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(ent.Name(), ".json") {
			continue
		}
		id := strings.TrimSuffix(ent.Name(), ".json")
		script, err := s.GetScript(id)
		if err != nil {
			continue
		}
		out = append(out, script.Meta())
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UpdatedAt.After(out[j].UpdatedAt) })
	return out, nil
}

// RunRecord is the metadata written when a run starts.
type RunRecord struct {
	SchemaVersion int              `json:"schema_version"`
	RunID         string           `json:"run_id"`
	Name          string           `json:"name,omitempty"`
	Status        model.RunStatus  `json:"status"`
	StartedAt     time.Time        `json:"started_at"`
	FinishedAt    *time.Time       `json:"finished_at,omitempty"`
	Config        model.RunConfig  `json:"config"`
	Script        model.ScriptInfo `json:"script"`
}

func (s *Store) metaPath(id string) string { return filepath.Join(s.runDir(id), "meta.json") }
func (s *Store) scriptSnapshotPath(id string) string {
	return filepath.Join(s.runDir(id), "script.txt")
}
func (s *Store) reportPath(id string) string { return filepath.Join(s.runDir(id), "report.json") }
func (s *Store) snapshotsPath(id string) string {
	return filepath.Join(s.runDir(id), "snapshots.ndjson")
}

// CreateRun creates the run directory and metadata. scriptContent is stored
// verbatim for reproducibility.
func (s *Store) CreateRun(rec RunRecord, scriptContent string) error {
	if err := checkID(rec.RunID); err != nil {
		return err
	}
	if rec.SchemaVersion == 0 {
		rec.SchemaVersion = 1
	}
	if rec.StartedAt.IsZero() {
		rec.StartedAt = time.Now().UTC()
	}
	if err := os.MkdirAll(s.runDir(rec.RunID), 0o755); err != nil {
		return err
	}
	if err := writeAtomic(s.scriptSnapshotPath(rec.RunID), []byte(scriptContent)); err != nil {
		return err
	}
	return writeJSONAtomic(s.metaPath(rec.RunID), rec)
}

// GetRunMeta reads the run metadata.
func (s *Store) GetRunMeta(id string) (RunRecord, error) {
	var rec RunRecord
	if err := checkID(id); err != nil {
		return rec, err
	}
	data, err := os.ReadFile(s.metaPath(id))
	if err != nil {
		if os.IsNotExist(err) {
			return rec, ErrNotFound
		}
		return rec, err
	}
	if err := json.Unmarshal(data, &rec); err != nil {
		return rec, err
	}
	return rec, nil
}

// UpdateRunStatus updates status/finished fields in meta.json.
func (s *Store) UpdateRunStatus(id string, status model.RunStatus, finishedAt *time.Time) error {
	rec, err := s.GetRunMeta(id)
	if err != nil {
		return err
	}
	rec.Status = status
	rec.FinishedAt = finishedAt
	return writeJSONAtomic(s.metaPath(id), rec)
}

// AppendSnapshot appends a snapshot without its (potentially large) time series.
func (s *Store) AppendSnapshot(snapshot model.Snapshot) error {
	if err := checkID(snapshot.RunID); err != nil {
		return err
	}
	snapshot.Series = nil
	data, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(s.snapshotsPath(snapshot.RunID), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(append(data, '\n'))
	return err
}

// FinishRun writes the final report and marks the metadata completed.
func (s *Store) FinishRun(report model.Report) error {
	if err := checkID(report.RunID); err != nil {
		return err
	}
	if err := writeJSONAtomic(s.reportPath(report.RunID), report); err != nil {
		return err
	}
	return s.UpdateRunStatus(report.RunID, report.Status, report.FinishedAt)
}

// GetReport reads a final report.
func (s *Store) GetReport(id string) (model.Report, error) {
	var report model.Report
	if err := checkID(id); err != nil {
		return report, err
	}
	data, err := os.ReadFile(s.reportPath(id))
	if err != nil {
		if os.IsNotExist(err) {
			return report, ErrNotFound
		}
		return report, err
	}
	if err := json.Unmarshal(data, &report); err != nil {
		return report, err
	}
	return report, nil
}

// LatestSnapshot returns the best available snapshot for a run.
func (s *Store) LatestSnapshot(id string) (model.Snapshot, error) {
	if report, err := s.GetReport(id); err == nil {
		snap := report.Snapshot
		snap.Series = report.Series
		return snap, nil
	}
	rec, err := s.GetRunMeta(id)
	if err != nil {
		return model.Snapshot{}, err
	}
	if data, err := os.ReadFile(s.snapshotsPath(id)); err == nil {
		lines := splitNonEmptyLines(data)
		for i := len(lines) - 1; i >= 0; i-- {
			var snap model.Snapshot
			if json.Unmarshal(lines[i], &snap) == nil && snap.RunID != "" {
				return snap, nil
			}
		}
	}
	return model.Snapshot{
		RunID:      rec.RunID,
		Name:       rec.Name,
		Status:     rec.Status,
		StartedAt:  rec.StartedAt,
		FinishedAt: rec.FinishedAt,
		Config:     rec.Config,
		Script:     rec.Script,
	}, nil
}

// ListRuns returns summaries newest first. A non-empty filter is applied to
// every run before pagination, so total counts only matching runs.
func (s *Store) ListRuns(limit, offset int, filter model.RunListFilter) ([]model.RunSummary, int, error) {
	entries, err := os.ReadDir(s.runsDir())
	if err != nil {
		return nil, 0, err
	}
	ids := make([]string, 0, len(entries))
	for _, ent := range entries {
		if ent.IsDir() {
			ids = append(ids, ent.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(ids)))
	if !filter.Empty() {
		ids = s.filterRunIDs(ids, filter)
	}
	total := len(ids)
	if offset < 0 {
		offset = 0
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset >= len(ids) {
		return []model.RunSummary{}, total, nil
	}
	end := offset + limit
	if end > len(ids) {
		end = len(ids)
	}
	out := make([]model.RunSummary, 0, end-offset)
	for _, id := range ids[offset:end] {
		if summary, err := s.runSummary(id); err == nil {
			out = append(out, summary)
		}
	}
	return out, total, nil
}

// filterRunIDs keeps the run ids whose metadata matches the filter. Runs
// without readable metadata are skipped, matching the page-building behavior.
func (s *Store) filterRunIDs(ids []string, filter model.RunListFilter) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		rec, err := s.GetRunMeta(id)
		if err != nil || !runMatchesFilter(rec, filter) {
			continue
		}
		out = append(out, id)
	}
	return out
}

func runMatchesFilter(rec RunRecord, filter model.RunListFilter) bool {
	if filter.Status != "" && !strings.EqualFold(string(rec.Status), filter.Status) {
		return false
	}
	query := strings.ToLower(strings.TrimSpace(filter.Query))
	if query == "" {
		return true
	}
	haystack := strings.ToLower(rec.RunID + " " + rec.Name + " " + rec.Script.Name)
	return strings.Contains(haystack, query)
}

func (s *Store) runSummary(id string) (model.RunSummary, error) {
	rec, err := s.GetRunMeta(id)
	if err != nil {
		return model.RunSummary{}, err
	}
	summary := model.RunSummary{
		RunID:       rec.RunID,
		Name:        rec.Name,
		Status:      rec.Status,
		StartedAt:   rec.StartedAt,
		FinishedAt:  rec.FinishedAt,
		Users:       rec.Config.Users,
		ScriptName:  rec.Script.Name,
		ScriptType:  rec.Script.Type,
		HealthState: model.HealthOK,
	}
	if report, err := s.GetReport(id); err == nil {
		summary.QPS = report.QPS.Avg
		summary.TPS = report.TPS.Avg
		summary.FailureRate = report.QPS.FailureRate
		summary.GeneratorLimited = report.Quality.GeneratorLimited
		summary.HealthState = report.Quality.HealthState
		if !report.StartedAt.IsZero() {
			summary.StartedAt = report.StartedAt
		}
		summary.FinishedAt = report.FinishedAt
		summary.DurationSeconds = report.ElapsedSeconds
		if summary.HealthState == "" {
			summary.HealthState = model.HealthOK
		}
		if report.Name != "" {
			summary.Name = report.Name
		}
	} else if snap, err := s.LatestSnapshot(id); err == nil {
		summary.QPS = snap.QPS.Avg
		summary.TPS = snap.TPS.Avg
		summary.FailureRate = snap.QPS.FailureRate
		summary.GeneratorLimited = snap.Quality.GeneratorLimited
		if snap.Quality.HealthState != "" {
			summary.HealthState = snap.Quality.HealthState
		}
		summary.DurationSeconds = snap.ElapsedSeconds
	}
	return summary, nil
}

// DeleteRun removes a run directory.
func (s *Store) DeleteRun(id string) error {
	if err := checkID(id); err != nil {
		return err
	}
	if _, err := os.Stat(s.runDir(id)); os.IsNotExist(err) {
		return ErrNotFound
	}
	return os.RemoveAll(s.runDir(id))
}

// RecoverInterrupted marks runs that were active at shutdown as interrupted.
func (s *Store) RecoverInterrupted(now time.Time) ([]string, error) {
	entries, err := os.ReadDir(s.runsDir())
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, ent := range entries {
		if !ent.IsDir() {
			continue
		}
		rec, err := s.GetRunMeta(ent.Name())
		if err != nil {
			continue
		}
		if !rec.Status.Active() {
			continue
		}
		if err := s.UpdateRunStatus(rec.RunID, model.RunStatusInterrupted, &now); err != nil {
			continue
		}
		ids = append(ids, rec.RunID)
	}
	return ids, nil
}

func splitNonEmptyLines(data []byte) [][]byte {
	raw := strings.Split(strings.TrimSpace(string(data)), "\n")
	out := make([][]byte, 0, len(raw))
	for _, line := range raw {
		line = strings.TrimSpace(line)
		if line != "" {
			out = append(out, []byte(line))
		}
	}
	return out
}
