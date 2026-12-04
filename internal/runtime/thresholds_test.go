package runtime

import (
	"testing"

	"crestload/internal/model"
)

func TestCompiledThresholds(t *testing.T) {
	cfg := model.DefaultRunConfig()
	cfg.Normalize()
	cfg.BaseURL = "http://127.0.0.1:1"
	content := `version: 1
flows:
  - name: browse
    steps:
      - request: {path: /x}
thresholds:
  - {stat: qps, gte: 10}
`
	compiled, err := Compile(model.Script{Name: "t", Type: model.ScriptTypeYAML, Content: content}, cfg, func(string) string { return "" })
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	thresholds := compiled.Thresholds()
	if len(thresholds) != 1 || thresholds[0].Stat != "qps" {
		t.Fatalf("thresholds = %+v", thresholds)
	}

	star := model.Script{Name: "s", Type: model.ScriptTypeStarlark, Content: `def ping():
    pass

add_task('ping', ping)
`}
	starCfg := cfg
	starCfg.BaseURL = "http://127.0.0.1:1"
	starCompiled, err := Compile(star, starCfg, func(string) string { return "" })
	if err != nil {
		t.Fatalf("Compile starlark: %v", err)
	}
	if thresholds := starCompiled.Thresholds(); len(thresholds) != 0 {
		t.Fatalf("starlark thresholds = %+v", thresholds)
	}
}
