package health

import (
	"os"
	"runtime"
	"strconv"
	"time"

	"gostress/internal/model"
	"gostress/internal/version"
)

// Environment captures the generator host for report reproducibility.
func Environment() model.Environment {
	limits := detectPlatform()

	limitMap := make(map[string]string, len(limits.Detail)+2)
	limitMap["dynamic_ports"] = strconv.Itoa(limits.DynamicPorts)
	limitMap["max_open_files"] = strconv.Itoa(limits.MaxOpenFiles)
	for key, value := range limits.Detail {
		limitMap[key] = value
	}

	hostname, _ := os.Hostname()
	return model.Environment{
		Hostname:        hostname,
		OS:              runtime.GOOS,
		Arch:            runtime.GOARCH,
		CPUs:            runtime.NumCPU(),
		GoVersion:       version.GoVersion(),
		GostressVersion: version.Version,
		StartedAt:       time.Now(),
		Limits:          limitMap,
	}
}
