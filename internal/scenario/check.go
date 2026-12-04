package scenario

import (
	"fmt"
	"strings"

	"github.com/tidwall/gjson"

	"crestload/internal/exec"
)

// Check validates status, performs extraction and assertions for one response.
// vars is the VU variable map. A failure is a CheckError; the engine records it
// as a target-side validation error.
func (s *RequestStep) Check(resp *exec.HTTPResponse, vars map[string]string) error {
	if resp == nil {
		return &CheckError{Class: "check", Message: "empty response"}
	}
	if !s.statusOK(resp.Status) {
		return &CheckError{Class: "status", Message: fmt.Sprintf("%s: unexpected status %d", s.Name, resp.Status)}
	}
	for _, ex := range s.Extractors {
		value, found := extractValue(resp, ex)
		if !found || value == "" {
			if ex.Required {
				return &CheckError{Class: "extract", Message: fmt.Sprintf("%s: extract %q produced no value", s.Name, ex.Name)}
			}
			continue
		}
		if vars != nil {
			vars[ex.Name] = value
		}
	}
	for _, a := range s.Assertions {
		if err := checkAssertion(resp, a); err != nil {
			return &CheckError{Class: "assertion", Message: fmt.Sprintf("%s: %v", s.Name, err)}
		}
	}
	return nil
}

func (s *RequestStep) statusOK(status int) bool {
	if len(s.ExpectedStatus) == 0 {
		return status >= 200 && status < 400
	}
	for _, code := range s.ExpectedStatus {
		if status == code {
			return true
		}
	}
	return false
}

func extractValue(resp *exec.HTTPResponse, ex Extractor) (string, bool) {
	switch ex.Kind {
	case ExtractJSON:
		r := gjson.GetBytes(resp.Body, ex.Expr)
		if !r.Exists() {
			return "", false
		}
		if r.Type == gjson.JSON {
			return r.Raw, true
		}
		return r.String(), true
	case ExtractHeader:
		if resp.Header == nil {
			return "", false
		}
		v := resp.Header.Get(ex.Expr)
		return v, v != ""
	case ExtractRegex:
		if ex.Regex == nil {
			return "", false
		}
		m := ex.Regex.FindStringSubmatch(string(resp.Body))
		if m == nil {
			return "", false
		}
		if ex.Group < 0 || ex.Group >= len(m) {
			return "", false
		}
		return m[ex.Group], true
	default:
		return "", false
	}
}

func checkAssertion(resp *exec.HTTPResponse, a Assertion) error {
	switch a.Kind {
	case AssertBodyContains:
		if !strings.Contains(string(resp.Body), a.Value) {
			return fmt.Errorf("body does not contain %q", a.Value)
		}
	case AssertJSONEquals:
		r := gjson.GetBytes(resp.Body, a.Path)
		if !r.Exists() {
			return fmt.Errorf("json path %q not found", a.Path)
		}
		got := r.String()
		if r.Type == gjson.JSON {
			got = r.Raw
		}
		if got != a.Value {
			return fmt.Errorf("json path %q = %q, want %q", a.Path, got, a.Value)
		}
	case AssertHeaderEquals:
		if resp.Header == nil || resp.Header.Get(a.Header) != a.Value {
			return fmt.Errorf("header %q does not equal %q", a.Header, a.Value)
		}
	default:
		return fmt.Errorf("unknown assertion %q", a.Kind)
	}
	return nil
}
