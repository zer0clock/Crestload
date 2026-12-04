package scenario

import (
	"strings"

	"crestload/internal/dataset"
)

// DatasetDef is one data-set declaration from a scenario.
type DatasetDef struct {
	Name  string
	Path  string
	Mode  string
	Cycle string
}

type yamlDataset struct {
	Name  string `yaml:"name"`
	File  string `yaml:"file"`
	Mode  string `yaml:"mode"`
	Cycle string `yaml:"cycle"`
}

const maxDatasets = 20

// compileDatasets validates and converts data-set declarations.
func (b *builder) compileDatasets(defs []*yamlDataset) []DatasetDef {
	if len(defs) == 0 {
		return nil
	}
	if len(defs) > maxDatasets {
		b.errf(0, "too many datasets (max %d)", maxDatasets)
		return nil
	}
	out := make([]DatasetDef, 0, len(defs))
	seen := map[string]bool{}
	for i, def := range defs {
		if def == nil {
			b.errf(0, "datasets[%d]: empty entry", i)
			continue
		}
		name := strings.TrimSpace(def.Name)
		if !varNameRe.MatchString(name) || len(name) > 64 {
			b.errf(0, "datasets[%d]: invalid dataset name %q", i, def.Name)
			continue
		}
		if seen[name] {
			b.errf(0, "datasets[%d]: duplicate dataset name %q", i, name)
			continue
		}
		seen[name] = true
		clean, err := dataset.CleanPath(def.File)
		if err != nil {
			b.errf(0, "datasets[%d] %q: %v", i, name, err)
			continue
		}
		mode := strings.ToLower(strings.TrimSpace(def.Mode))
		if mode == "" {
			mode = string(dataset.ModeShared)
		}
		if !validDatasetMode(mode) {
			b.errf(0, "datasets[%d] %q: unsupported mode %q", i, name, def.Mode)
			continue
		}
		cycle := strings.ToLower(strings.TrimSpace(def.Cycle))
		if cycle == "" {
			cycle = string(dataset.CycleLoop)
		}
		if !validDatasetCycle(cycle) {
			b.errf(0, "datasets[%d] %q: unsupported cycle %q", i, name, def.Cycle)
			continue
		}
		out = append(out, DatasetDef{Name: name, Path: clean, Mode: mode, Cycle: cycle})
	}
	return out
}

func validDatasetMode(mode string) bool {
	switch dataset.Mode(mode) {
	case dataset.ModeShared, dataset.ModePerVU, dataset.ModeUnique, dataset.ModeRandom:
		return true
	}
	return false
}

func validDatasetCycle(cycle string) bool {
	switch dataset.Cycle(cycle) {
	case dataset.CycleLoop, dataset.CycleOnce, dataset.CycleFail:
		return true
	}
	return false
}
