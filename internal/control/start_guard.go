package control

import "fmt"

// requireBaseURL rejects a run that needs a base URL but has none. Scenarios
// made only of absolute/non-HTTP operations do not need one.
func requireBaseURL(rt Runtime, baseURL string) error {
	if baseURL == "" && rt.RequiresBaseURL() {
		return fmt.Errorf("%w: base_url is required", ErrInvalid)
	}
	return nil
}
