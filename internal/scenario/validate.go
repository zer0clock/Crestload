package scenario

import (
	"crestload/internal/model"
)

// Validate parses a YAML scenario and returns the API validation result. It
// never panics and never returns a transport-level error.
func Validate(content []byte) model.ValidationResult {
	scn, err := Parse(content)
	if err != nil {
		return model.ValidationResult{
			Valid:  false,
			Type:   model.ScriptTypeYAML,
			Errors: ErrorsOf(err),
		}
	}
	return model.ValidationResult{
		Valid:    true,
		Type:     model.ScriptTypeYAML,
		Summary:  scn.Summary,
		Warnings: scn.Warnings,
	}
}
