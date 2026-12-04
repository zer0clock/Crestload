package control

import (
	"errors"
	"testing"

	"crestload/internal/engine"
	"crestload/internal/model"
)

type baseURLRuntime struct{ requires bool }

func (r baseURLRuntime) Info() model.ScriptInfo                    { return model.ScriptInfo{} }
func (r baseURLRuntime) Summary() model.ValidationSummary          { return model.ValidationSummary{} }
func (r baseURLRuntime) Content() string                           { return "" }
func (r baseURLRuntime) BaseURL() string                           { return "" }
func (r baseURLRuntime) RequiresBaseURL() bool                     { return r.requires }
func (r baseURLRuntime) Thresholds() []model.Threshold             { return nil }
func (x baseURLRuntime) RenderSummary() (map[string]string, error) { return nil, nil }
func (r baseURLRuntime) NewFactory(model.RunConfig, string) (engine.Factory, error) {
	return nil, nil
}

func TestRequireBaseURL(t *testing.T) {
	if err := requireBaseURL(baseURLRuntime{requires: false}, ""); err != nil {
		t.Fatalf("optional base URL: %v", err)
	}
	if err := requireBaseURL(baseURLRuntime{requires: true}, "http://127.0.0.1:1"); err != nil {
		t.Fatalf("provided base URL: %v", err)
	}
	err := requireBaseURL(baseURLRuntime{requires: true}, "")
	if !errors.Is(err, ErrInvalid) {
		t.Fatalf("missing base URL: %v", err)
	}
}
