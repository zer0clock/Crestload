package scenario

import (
	"fmt"

	"crestload/internal/exec"
)

// Check applies status expectations, extractors and assertions to a protocol
// response. It is shared by all non-HTTP protocols; the engine records any
// returned CheckError as a target-side validation error.
func (s *ProtocolStep) Check(resp *exec.HTTPResponse, vars map[string]string) error {
	if resp == nil {
		return &CheckError{Class: "check", Message: "empty response"}
	}
	if len(s.ExpectedStatus) > 0 {
		ok := false
		for _, code := range s.ExpectedStatus {
			if resp.Status == code {
				ok = true
				break
			}
		}
		if !ok {
			return &CheckError{Class: "status", Message: fmt.Sprintf("%s: unexpected status %d", s.Name, resp.Status)}
		}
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
