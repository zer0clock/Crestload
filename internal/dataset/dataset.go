// Package dataset loads CSV data sets and hands rows to VU iterations.
//
// Data sets are a business-realism primitive: without unique users/orders a load
// test measures the best-cached path instead of production traffic. The pool is
// intentionally small and dependency free; only the iteration path touches it,
// never a request hot path.
package dataset

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
)

// Limits protect the generator from accidental or hostile data sets.
const (
	MaxRows      = 1_000_000
	MaxColumns   = 64
	MaxFileBytes = 64 << 20
	MaxCellBytes = 8192
)

// Limits are variables so tests can exercise the boundary checks cheaply.
var (
	loadRowLimit  = MaxRows
	loadFileLimit = int64(MaxFileBytes)
)

// ErrExhausted reports that a non-cycling data set ran out of rows.
var ErrExhausted = errors.New("dataset exhausted")

// Mode selects how VUs consume rows.
type Mode string

const (
	// ModeShared is one global cursor cycling through all rows.
	ModeShared Mode = "shared"
	// ModePerVU gives every VU its own cursor.
	ModePerVU Mode = "per-vu"
	// ModeUnique hands every row out once, then errors.
	ModeUnique Mode = "unique"
	// ModeRandom picks a random row per iteration.
	ModeRandom Mode = "random"
)

// Cycle controls what happens when a cursor reaches the end.
type Cycle string

const (
	CycleLoop Cycle = "loop"
	CycleOnce Cycle = "once"
	CycleFail Cycle = "fail"
)

// Row is one data-set record keyed by column name.
type Row map[string]string

var columnRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]{0,63}$`)

// Pool hands out rows. It is safe for concurrent use.
type Pool struct {
	name    string
	columns []string
	rows    []Row
	mode    Mode
	cycle   Cycle

	mu     sync.Mutex
	global int
	perVU  map[int]int
	rnd    *rand.Rand
}

// New validates and builds a pool.
func New(name string, columns []string, rows []Row, mode, cycle string) (*Pool, error) {
	if name == "" {
		return nil, errors.New("dataset name is required")
	}
	if len(columns) == 0 || len(columns) > MaxColumns {
		return nil, fmt.Errorf("dataset %q: columns must be between 1 and %d", name, MaxColumns)
	}
	seen := map[string]bool{}
	for _, column := range columns {
		if !columnRe.MatchString(column) {
			return nil, fmt.Errorf("dataset %q: invalid column %q", name, column)
		}
		if seen[column] {
			return nil, fmt.Errorf("dataset %q: duplicate column %q", name, column)
		}
		seen[column] = true
	}
	if len(rows) > MaxRows {
		return nil, fmt.Errorf("dataset %q: too many rows (max %d)", name, MaxRows)
	}
	for i, row := range rows {
		if len(row) != len(columns) {
			return nil, fmt.Errorf("dataset %q: row %d has %d values, want %d", name, i+1, len(row), len(columns))
		}
		for key, value := range row {
			if len(value) > MaxCellBytes {
				return nil, fmt.Errorf("dataset %q: row %d cell %q is too long", name, i+1, key)
			}
		}
	}
	pool := &Pool{name: name, columns: columns, rows: rows, perVU: map[int]int{}, rnd: rand.New(rand.NewSource(1))}
	switch Mode(mode) {
	case ModeShared, ModeUnique:
		pool.mode = Mode(mode)
	case ModePerVU:
		pool.mode = ModePerVU
	case ModeRandom:
		pool.mode = ModeRandom
	default:
		return nil, fmt.Errorf("dataset %q: unsupported mode %q", name, mode)
	}
	switch Cycle(cycle) {
	case CycleLoop, CycleOnce, CycleFail:
		pool.cycle = Cycle(cycle)
	default:
		return nil, fmt.Errorf("dataset %q: unsupported cycle %q", name, cycle)
	}
	return pool, nil
}

// Name returns the data-set name used in templates.
func (p *Pool) Name() string { return p.name }

// Columns returns a copy of the column names.
func (p *Pool) Columns() []string { return append([]string(nil), p.columns...) }

// Next returns the row for one iteration of vuID.
func (p *Pool) Next(vuID int) (Row, error) {
	if len(p.rows) == 0 {
		return nil, fmt.Errorf("dataset %q: %w", p.name, ErrExhausted)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.mode == ModeRandom {
		return p.rows[p.rnd.Intn(len(p.rows))], nil
	}
	index := p.global
	if p.mode == ModePerVU {
		index = p.perVU[vuID]
	}
	row, next, ok := p.advance(index)
	if !ok {
		return nil, fmt.Errorf("dataset %q: %w", p.name, ErrExhausted)
	}
	if p.mode == ModePerVU {
		p.perVU[vuID] = next
	} else {
		p.global = next
	}
	return row, nil
}

// advance resolves the row at index and the next cursor position.
func (p *Pool) advance(index int) (Row, int, bool) {
	if index >= len(p.rows) {
		if p.mode == ModeUnique || p.cycle == CycleFail {
			return nil, 0, false
		}
		if p.cycle == CycleOnce {
			index = len(p.rows) - 1
		} else {
			index = 0
		}
	}
	return p.rows[index], index + 1, true
}

// LoadCSV parses CSV bytes into columns and rows.
func LoadCSV(source io.Reader) ([]string, []Row, error) {
	reader := csv.NewReader(source)
	reader.ReuseRecord = false
	// Let ragged rows through so the error message names the row and field count
	// instead of the generic encoding/csv error.
	reader.FieldsPerRecord = -1
	header, err := reader.Read()
	if err != nil {
		return nil, nil, fmt.Errorf("dataset header: %w", err)
	}
	if err := validateHeader(header); err != nil {
		return nil, nil, err
	}
	rows := make([]Row, 0, 256)
	for {
		record, err := reader.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, nil, fmt.Errorf("dataset row %d: %w", len(rows)+2, err)
		}
		if len(record) != len(header) {
			return nil, nil, fmt.Errorf("dataset row %d has %d fields, want %d", len(rows)+2, len(record), len(header))
		}
		if len(rows) >= loadRowLimit {
			return nil, nil, fmt.Errorf("dataset has more than %d rows", loadRowLimit)
		}
		row := make(Row, len(header))
		for i, value := range record {
			if len(value) > MaxCellBytes {
				return nil, nil, fmt.Errorf("dataset row %d cell %q is too long", len(rows)+2, header[i])
			}
			row[header[i]] = value
		}
		rows = append(rows, row)
	}
	return header, rows, nil
}

func validateHeader(header []string) error {
	if len(header) > MaxColumns {
		return fmt.Errorf("dataset has %d columns (max %d)", len(header), MaxColumns)
	}
	return nil
}

// LoadFile reads a relative CSV path (resolved against baseDir, or the process
// working directory when baseDir is empty) with the size limit enforced.
func LoadFile(baseDir, path string) ([]string, []Row, error) {
	clean, err := CleanPath(path)
	if err != nil {
		return nil, nil, err
	}
	if baseDir != "" {
		clean = filepath.Join(baseDir, clean)
	}
	file, err := os.Open(clean)
	if err != nil {
		return nil, nil, fmt.Errorf("dataset %s: %w", path, err)
	}
	defer file.Close()
	if info, statErr := file.Stat(); statErr == nil && info.Size() > loadFileLimit {
		return nil, nil, fmt.Errorf("dataset %s exceeds %d bytes", path, loadFileLimit)
	}
	return LoadCSV(io.LimitReader(file, loadFileLimit+1))
}

// CleanPath validates that path stays inside the working directory and returns
// its clean filesystem form.
func CleanPath(path string) (string, error) {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return "", errors.New("dataset path is required")
	}
	slashed := filepath.FromSlash(trimmed)
	if filepath.IsAbs(slashed) || filepath.VolumeName(slashed) != "" || strings.HasPrefix(slashed, string(filepath.Separator)) {
		return "", fmt.Errorf("dataset path %q must be relative", path)
	}
	clean := filepath.Clean(slashed)
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("dataset path %q must not escape the working directory", path)
	}
	return clean, nil
}
