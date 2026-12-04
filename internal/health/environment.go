package health

import (
	"os"
	"runtime"
	"strconv"
	"time"

	"crestload/internal/model"
	"crestload/internal/version"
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
		Hostname:         hostname,
		OS:               runtime.GOOS,
		Arch:             runtime.GOARCH,
		CPUs:             runtime.NumCPU(),
		GoVersion:        version.GoVersion(),
		CrestloadVersion: version.Version,
		StartedAt:        time.Now(),
		Limits:           limitMap,
	}
}
