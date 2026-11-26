// Package scenario parses and compiles YAML load-test scenarios into an
// immutable execution plan. The engine executes the plan without a scripting
// interpreter on the hot path.
package scenario

import (
	"regexp"
	"time"

	"gostress/internal/model"
)

// Scenario is a compiled immutable scenario.
type Scenario struct {
	Name        string
	Description string
	BaseURL     *Template
	Timeout     time.Duration
	Headers     map[string]*Template
	Variables   []VarDef
	Flows       []*Flow
	Summary     model.ValidationSummary
	Warnings    []string
}

// VarDef is a per-VU variable template evaluated once at VU start.
type VarDef struct {
	Name  string
	Value *Template
}

// Flow is a weighted business flow.
type Flow struct {
	Name            string
	Weight          int
	Wait            Wait
	ContinueOnError bool
	Steps           []Step
}

// Wait is a uniform think-time range.
type Wait struct {
	Min time.Duration
	Max time.Duration
}

// Step is one node in a flow. The unexported marker method seals the
// interface; the implementations are explicit no-ops.
type Step interface {
	step()
}

// RequestStep is one HTTP request with assertions and extractions.
type RequestStep struct {
	Name            string
	Method          string
	URL             *Template
	Headers         map[string]*Template
	Body            *Template
	Timeout         time.Duration
	ExpectedStatus  []int
	Extractors      []Extractor
	Assertions      []Assertion
	ContinueOnError bool
	Line            int
}

func (s *RequestStep) step() { _ = s }

// TransactionStep is an explicit business transaction boundary.
type TransactionStep struct {
	Name            string
	ContinueOnError bool
	Steps           []Step
	Line            int
}

func (s *TransactionStep) step() { _ = s }

// SleepStep sleeps inside a flow (or transaction).
type SleepStep struct {
	Min  time.Duration
	Max  time.Duration
	Line int
}

func (s *SleepStep) step() { _ = s }

// SetStep assigns a VU variable.
type SetStep struct {
	Name  string
	Value *Template
	Line  int
}

func (s *SetStep) step() { _ = s }

// ExtractKind identifies an extraction source.
type ExtractKind string

const (
	ExtractJSON   ExtractKind = "json"
	ExtractHeader ExtractKind = "header"
	ExtractRegex  ExtractKind = "regex"
)

// Extractor captures a value from a response into a VU variable.
type Extractor struct {
	Name     string
	Kind     ExtractKind
	Expr     string
	Group    int
	Required bool
	Regex    *regexp.Regexp
}

// AssertKind identifies an assertion type.
type AssertKind string

const (
	AssertBodyContains AssertKind = "body_contains"
	AssertJSONEquals   AssertKind = "json_equals"
	AssertHeaderEquals AssertKind = "header_equals"
)

// Assertion is a post-response check.
type Assertion struct {
	Kind   AssertKind
	Path   string
	Value  string
	Header string
}

// CheckError is a response validation failure with a class for metrics.
type CheckError struct {
	Class   string
	Message string
}

func (e *CheckError) Error() string { return e.Message }

// NameOrDerived returns the configured metric name or a method+path default.
func NameOrDerived(name, method, rawPath string) string {
	if name != "" {
		return name
	}
	p := rawPath
	if i := len(p); i > 0 {
		for j := 0; j < len(p); j++ {
			if p[j] == '?' || p[j] == '#' {
				p = p[:j]
				break
			}
		}
	}
	if p == "" {
		p = "/"
	}
	return method + " " + p
}
