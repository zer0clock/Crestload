package scenario

import (
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"crestload/internal/model"
)

const (
	maxScriptBytes   = 2 << 20
	maxRequestBody   = 1 << 20
	maxFlows         = 1000
	maxStepsPerFlow  = 1000
	maxRequestsTotal = 10000
	maxHeaderCount   = 100
	maxHeaderValue   = 8192
	maxExtractCount  = 50
	maxAssertions    = 50
)

var (
	varNameRe   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]{0,127}$`)
	methodRe    = regexp.MustCompile(`^[A-Z][A-Z0-9_-]{0,15}$`)
	statusCodes = func() map[int]bool {
		m := make(map[int]bool, 600)
		for i := 100; i <= 599; i++ {
			m[i] = true
		}
		return m
	}()
)

// ValidationErrors aggregates all scenario problems.
type ValidationErrors struct {
	Errors []model.ValidationError
}

func (e *ValidationErrors) Error() string {
	if len(e.Errors) == 0 {
		return "invalid scenario"
	}
	var b strings.Builder
	b.WriteString("invalid scenario: ")
	for i, err := range e.Errors {
		if i > 0 {
			b.WriteString("; ")
		}
		if err.Line > 0 {
			fmt.Fprintf(&b, "line %d: ", err.Line)
		}
		b.WriteString(err.Message)
	}
	return b.String()
}

// ErrorsOf extracts structured validation errors from an error chain.
func ErrorsOf(err error) []model.ValidationError {
	if err == nil {
		return nil
	}
	if ve, ok := err.(*ValidationErrors); ok {
		return ve.Errors
	}
	return []model.ValidationError{{Message: err.Error()}}
}

type builder struct {
	errs            []model.ValidationError
	warnings        []string
	requests        int
	transactions    int
	connections     int
	endpoints       int
	hasRelativeHTTP bool
}

func (b *builder) errf(line int, format string, args ...any) {
	b.errs = append(b.errs, model.ValidationError{Line: line, Message: fmt.Sprintf(format, args...)})
}

func (b *builder) warnf(format string, args ...any) {
	b.warnings = append(b.warnings, fmt.Sprintf(format, args...))
}

// Parse compiles YAML source into a Scenario or returns *ValidationErrors.
func Parse(content []byte) (*Scenario, error) {
	if len(content) > maxScriptBytes {
		return nil, &ValidationErrors{Errors: []model.ValidationError{{Message: fmt.Sprintf("scenario exceeds %d bytes", maxScriptBytes)}}}
	}
	dec := yaml.NewDecoder(strings.NewReader(string(content)))
	dec.KnownFields(true)
	var doc yamlScenario
	if err := dec.Decode(&doc); err != nil {
		return nil, yamlError(err)
	}
	b := &builder{}
	scn := b.compileScenario(&doc)
	if len(b.errs) > 0 {
		return nil, &ValidationErrors{Errors: b.errs}
	}
	scn.Warnings = b.warnings
	scn.Summary = model.ValidationSummary{
		Flows:        len(scn.Flows),
		Tasks:        len(scn.Flows),
		Requests:     b.requests,
		Transactions: b.transactions,
		Connections:  b.connections,
		Endpoints:    b.endpoints,
		Thresholds:   len(scn.Thresholds),
		Datasets:     len(scn.Datasets),
	}
	return scn, nil
}

// LoadFile reads and compiles a scenario file.
func LoadFile(path string) (*Scenario, error) {
	data, err := osReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(data)
}

func yamlError(err error) error {
	var typeErr *yaml.TypeError
	if ok := errorsAs(err, &typeErr); ok {
		out := make([]model.ValidationError, 0, len(typeErr.Errors))
		for _, raw := range typeErr.Errors {
			line, msg := splitYAMLLine(raw)
			out = append(out, model.ValidationError{Line: line, Message: msg})
		}
		return &ValidationErrors{Errors: out}
	}
	return &ValidationErrors{Errors: []model.ValidationError{{Message: err.Error()}}}
}

func splitYAMLLine(s string) (int, string) {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "line ") {
		rest := s[5:]
		i := 0
		for i < len(rest) && rest[i] >= '0' && rest[i] <= '9' {
			i++
		}
		if i > 0 {
			var n int
			fmt.Sscanf(rest[:i], "%d", &n)
			msg := strings.TrimPrefix(rest[i:], ": ")
			return n, msg
		}
	}
	return 0, s
}

func (b *builder) compileScenario(doc *yamlScenario) *Scenario {
	version := doc.Version
	if version == 0 {
		version = 1
	}
	scn := &Scenario{
		Name:        strings.TrimSpace(doc.Name),
		Description: strings.TrimSpace(doc.Description),
		Timeout:     10 * time.Second,
		Headers:     map[string]*Template{},
	}
	if scn.Name == "" {
		scn.Name = "scenario"
	}
	if len(scn.Name) > 120 {
		b.errf(0, "name is too long (max 120)")
	}
	if doc.Defaults != nil {
		if doc.Defaults.BaseURL != "" {
			t, err := CompileTemplate(doc.Defaults.BaseURL)
			if err != nil {
				b.errf(0, "defaults.base_url: %v", err)
			} else {
				scn.BaseURL = t
				if raw, ok := t.Static(); ok {
					if u, err := url.Parse(raw); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
						b.errf(0, "defaults.base_url must be a valid http(s) URL")
					}
				}
			}
		}
		if doc.Defaults.TimeoutMS > 0 {
			if doc.Defaults.TimeoutMS < 100 || doc.Defaults.TimeoutMS > 300000 {
				b.errf(0, "defaults.timeout_ms must be between 100 and 300000")
			} else {
				scn.Timeout = time.Duration(doc.Defaults.TimeoutMS) * time.Millisecond
			}
		}
		scn.Headers = b.compileHeaders(doc.Defaults.Headers, 0, "defaults.headers")
	}
	// Variables are compiled as per-VU templates and evaluated in sorted order.
	varNames := make([]string, 0, len(doc.Variables))
	for k := range doc.Variables {
		varNames = append(varNames, k)
	}
	sort.Strings(varNames)
	for _, name := range varNames {
		if !varNameRe.MatchString(name) {
			b.errf(0, "invalid variable name %q", name)
			continue
		}
		t, err := CompileTemplate(doc.Variables[name])
		if err != nil {
			b.errf(0, "variables.%s: %v", name, err)
			continue
		}
		scn.Variables = append(scn.Variables, VarDef{Name: name, Value: t})
	}
	scn.Thresholds = b.compileThresholds(doc.Thresholds)
	scn.Datasets = b.compileDatasets(doc.Datasets)
	switch version {
	case 1:
		b.rejectV2Sections(doc)
		scn.RequiresBaseURL = true
		b.compileV1(scn, doc)
	case 2:
		b.compileV2(scn, doc)
	default:
		b.errf(0, "unsupported scenario version %d (want 1 or 2)", doc.Version)
	}
	return scn
}

func (b *builder) compileSteps(steps []*yamlStep, insideTx bool) []Step {
	out := make([]Step, 0, len(steps))
	for _, ys := range steps {
		if ys == nil {
			continue
		}
		switch {
		case ys.Request != nil:
			if st := b.compileRequest(ys.Request, ys.Line); st != nil {
				out = append(out, st)
			}
		case ys.Transaction != nil:
			if insideTx {
				b.errf(ys.Line, "nested transactions are not supported")
				continue
			}
			if st := b.compileTransaction(ys.Transaction, ys.Line); st != nil {
				out = append(out, st)
			}
		case ys.Sleep != nil:
			out = append(out, b.compileSleep(ys.Sleep, ys.Line))
		case ys.Set != nil:
			if st := b.compileSet(ys.Set, ys.Line); st != nil {
				out = append(out, st)
			}
		case ys.hasEndpoint:
			b.errf(ys.Line, "endpoint steps require version 2")
		default:
			b.errf(ys.Line, "unknown step")
		}
	}
	return out
}

func (b *builder) compileRequest(yr *yamlRequest, line int) *RequestStep {
	st := &RequestStep{Name: strings.TrimSpace(yr.Name), Group: strings.TrimSpace(yr.Group), Method: strings.ToUpper(strings.TrimSpace(yr.Method)), Line: line, ContinueOnError: yr.ContinueOnError}
	if st.Method == "" {
		st.Method = "GET"
	}
	if !methodRe.MatchString(st.Method) {
		b.errf(line, "invalid HTTP method %q", yr.Method)
	}
	if strings.TrimSpace(yr.Path) == "" {
		b.errf(line, "request path is required")
		return nil
	}
	t, err := CompileTemplate(yr.Path)
	if err != nil {
		b.errf(line, "path: %v", err)
		return nil
	}
	st.URL = t
	st.Name = NameOrDerived(st.Name, st.Method, yr.Path)
	if len(st.Name) > 200 {
		b.errf(line, "request name is too long (max 200)")
	}
	st.Headers = b.compileHeaders(yr.Headers, line, "request headers")
	if yr.Body != "" {
		if len(yr.Body) > maxRequestBody {
			b.errf(line, "request body exceeds %d bytes", maxRequestBody)
		} else if bt, err := CompileTemplate(yr.Body); err != nil {
			b.errf(line, "body: %v", err)
		} else {
			st.Body = bt
		}
	}
	if yr.TimeoutMS > 0 {
		if yr.TimeoutMS < 100 || yr.TimeoutMS > 300000 {
			b.errf(line, "timeout_ms must be between 100 and 300000")
		} else {
			st.Timeout = time.Duration(yr.TimeoutMS) * time.Millisecond
		}
	}
	st.ExpectedStatus, st.Assertions = b.compileExpectations(yr.Expect, line, true)
	st.Extractors = b.compileExtractors(yr.Extract, line, true)
	b.requests++
	return st
}

func classifyExtract(ye *yamlExtract) (ExtractKind, string) {
	n := 0
	var kind ExtractKind
	expr := ""
	if ye.JSON != "" {
		n++
		kind, expr = ExtractJSON, ye.JSON
	}
	if ye.Header != "" {
		n++
		kind, expr = ExtractHeader, ye.Header
	}
	if ye.Regex != "" {
		n++
		kind, expr = ExtractRegex, ye.Regex
	}
	if n != 1 {
		return "", ""
	}
	return kind, expr
}

func (b *builder) compileTransaction(yt *yamlTransaction, line int) *TransactionStep {
	name := strings.TrimSpace(yt.Name)
	if name == "" {
		b.errf(line, "transaction name is required")
		return nil
	}
	if len(yt.Steps) == 0 {
		b.errf(line, "transaction %q must have at least one step", name)
		return nil
	}
	steps := b.compileSteps(yt.Steps, true)
	if len(steps) == 0 {
		return nil
	}
	b.transactions++
	return &TransactionStep{Name: name, Group: strings.TrimSpace(yt.Group), ContinueOnError: yt.ContinueOnError, Steps: steps, Line: line}
}

func (b *builder) compileSleep(ys *yamlSleep, line int) *SleepStep {
	if ys.MinMS < 0 || ys.MaxMS < ys.MinMS || ys.MaxMS > 600000 {
		b.errf(line, "sleep must satisfy 0 <= min_ms <= max_ms <= 600000")
		return &SleepStep{Line: line}
	}
	return &SleepStep{Min: time.Duration(ys.MinMS) * time.Millisecond, Max: time.Duration(ys.MaxMS) * time.Millisecond, Line: line}
}

func (b *builder) compileSet(ys *yamlSet, line int) *SetStep {
	name := strings.TrimSpace(ys.Name)
	if !varNameRe.MatchString(name) {
		b.errf(line, "invalid set variable name %q", name)
		return nil
	}
	t, err := CompileTemplate(ys.Value)
	if err != nil {
		b.errf(line, "set %q: %v", name, err)
		return nil
	}
	return &SetStep{Name: name, Value: t, Line: line}
}

func (b *builder) compileHeaders(headers map[string]string, line int, what string) map[string]*Template {
	out := make(map[string]*Template, len(headers))
	if len(headers) > maxHeaderCount {
		b.errf(line, "too many %s (max %d)", what, maxHeaderCount)
		return out
	}
	names := make([]string, 0, len(headers))
	for k := range headers {
		names = append(names, k)
	}
	sort.Strings(names)
	for _, k := range names {
		v := headers[k]
		if strings.TrimSpace(k) == "" || len(k) > 256 {
			b.errf(line, "invalid %s name %q", what, k)
			continue
		}
		if len(v) > maxHeaderValue {
			b.errf(line, "%s %q value is too long", what, k)
			continue
		}
		t, err := CompileTemplate(v)
		if err != nil {
			b.errf(line, "%s %q: %v", what, k, err)
			continue
		}
		out[k] = t
	}
	return out
}
