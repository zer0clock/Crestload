package main

import (
	"encoding/json"
	"strings"
	"testing"

	"crestload/internal/model"
)

func TestCmdValidateValidYAML(t *testing.T) {
	out, _ := capture(t)
	path := writeTempFile(t, t.TempDir(), "scenario.yaml", scenarioYAML("http://127.0.0.1:1"))
	if code := cmdValidate([]string{"-f", path}); code != 0 {
		t.Fatalf("cmdValidate(valid) = %d, want 0; stdout=%q", code, out.String())
	}
	if !strings.Contains(out.String(), "valid yaml:") || !strings.Contains(out.String(), "flows=1") {
		t.Fatalf("cmdValidate stdout = %q", out.String())
	}
}

func TestCmdValidateInvalidYAML(t *testing.T) {
	out, _ := capture(t)
	path := writeTempFile(t, t.TempDir(), "broken.yaml", "version: 1\nflows: [\n")
	if code := cmdValidate([]string{"-f", path}); code != 1 {
		t.Fatalf("cmdValidate(invalid) = %d, want 1; stdout=%q", code, out.String())
	}
	if strings.TrimSpace(out.String()) == "" {
		t.Fatal("cmdValidate(invalid) printed no diagnostics")
	}
}

func TestCmdValidateWarnings(t *testing.T) {
	out, _ := capture(t)
	hook(t, &validateScript, func(model.ScriptType, string) model.ValidationResult {
		return model.ValidationResult{Valid: true, Type: model.ScriptTypeYAML, Warnings: []string{"watch out"}}
	})
	path := writeTempFile(t, t.TempDir(), "scenario.yaml", "x")
	if code := cmdValidate([]string{"-f", path}); code != 0 {
		t.Fatalf("cmdValidate(warning) = %d, want 0", code)
	}
	if !strings.Contains(out.String(), "warning: watch out") {
		t.Fatalf("cmdValidate stdout = %q, want warning line", out.String())
	}
}

func TestCmdValidateErrorWithoutLine(t *testing.T) {
	out, _ := capture(t)
	hook(t, &validateScript, func(model.ScriptType, string) model.ValidationResult {
		return model.ValidationResult{Valid: false, Errors: []model.ValidationError{{Message: "syntax boom"}}}
	})
	path := writeTempFile(t, t.TempDir(), "scenario.yaml", "x")
	if code := cmdValidate([]string{"-f", path}); code != 1 {
		t.Fatalf("cmdValidate(error) = %d, want 1", code)
	}
	if !strings.Contains(out.String(), "syntax boom") || strings.Contains(out.String(), "line ") {
		t.Fatalf("cmdValidate stdout = %q, want plain message", out.String())
	}
}

func TestCmdValidateErrorWithLine(t *testing.T) {
	out, _ := capture(t)
	hook(t, &validateScript, func(model.ScriptType, string) model.ValidationResult {
		return model.ValidationResult{Valid: false, Errors: []model.ValidationError{{Line: 3, Message: "bad step"}}}
	})
	path := writeTempFile(t, t.TempDir(), "scenario.yaml", "x")
	if code := cmdValidate([]string{"-f", path}); code != 1 {
		t.Fatalf("cmdValidate = %d, want 1", code)
	}
	if !strings.Contains(out.String(), "line 3: bad step") {
		t.Fatalf("stdout = %q, want line-prefixed error", out.String())
	}
}

func TestCmdValidateJSON(t *testing.T) {
	out, _ := capture(t)
	path := writeTempFile(t, t.TempDir(), "scenario.yaml", scenarioYAML("http://127.0.0.1:1"))
	if code := cmdValidate([]string{"-f", path, "-json"}); code != 0 {
		t.Fatalf("cmdValidate(json) = %d, want 0", code)
	}
	var got model.ValidationResult
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("decode json output: %v (%q)", err, out.String())
	}
	if !got.Valid || got.Type != model.ScriptTypeYAML {
		t.Fatalf("validation result = %+v, want valid yaml", got)
	}
}

func TestCmdValidateUsageErrors(t *testing.T) {
	t.Run("missing file flag", func(t *testing.T) {
		_, errOut := capture(t)
		if code := cmdValidate(nil); code != 2 {
			t.Fatalf("code = %d, want 2", code)
		}
		if !strings.Contains(errOut.String(), "-f is required") {
			t.Fatalf("stderr = %q", errOut.String())
		}
	})
	t.Run("flag parse error", func(t *testing.T) {
		capture(t)
		if code := cmdValidate([]string{"-bad"}); code != 2 {
			t.Fatalf("code = %d, want 2", code)
		}
	})
	t.Run("unreadable file", func(t *testing.T) {
		_, errOut := capture(t)
		if code := cmdValidate([]string{"-f", t.TempDir() + "/missing.yaml"}); code != 1 {
			t.Fatalf("code = %d, want 1", code)
		}
		if !strings.Contains(errOut.String(), "error:") {
			t.Fatalf("stderr = %q", errOut.String())
		}
	})
	t.Run("unknown extension", func(t *testing.T) {
		_, errOut := capture(t)
		path := writeTempFile(t, t.TempDir(), "script", "x")
		if code := cmdValidate([]string{"-f", path}); code != 1 {
			t.Fatalf("code = %d, want 1", code)
		}
		if !strings.Contains(errOut.String(), "cannot detect script type") {
			t.Fatalf("stderr = %q", errOut.String())
		}
	})
}

func TestCmdValidateStarlark(t *testing.T) {
	out, _ := capture(t)
	path := writeTempFile(t, t.TempDir(), "script.star", "def task(ctx):\n    pass\n\nadd_task(\"t\", task)\n")
	if code := cmdValidate([]string{"-f", path}); code != 0 {
		t.Fatalf("cmdValidate(star) = %d, want 0; stdout=%q", code, out.String())
	}
	if !strings.Contains(out.String(), "valid starlark:") {
		t.Fatalf("cmdValidate stdout = %q, want starlark result", out.String())
	}
}
