package main

import (
	"log/slog"

	goruntime "runtime"

	"crestload/internal/api"
	"crestload/internal/control"
	"crestload/internal/health"
	"crestload/internal/hostmon"
	"crestload/internal/metrics"
	"crestload/internal/model"
	"crestload/internal/store"
	"crestload/internal/threshold"
)

func newManager(st *store.Store, log *slog.Logger, host *hostmon.Sampler) (*control.Manager, error) {
	var hostFn func() (model.SystemSnapshot, bool)
	if host != nil {
		hostFn = host.Current
	}
	return control.New(control.Deps{
		Store: st,
		NewCollector: func(o control.CollectorOptions) control.Collector {
			return metrics.New(metrics.Options{
				RunID: o.RunID, RunName: o.RunName, StartedAt: o.StartedAt,
				Config: o.Config, Script: o.Script,
			})
		},
		NewHealth: func(o control.HealthOptions) control.HealthMonitor {
			return health.New(health.Config{Thresholds: o.Thresholds, CPUs: goruntime.NumCPU()})
		},
		Preflight:           preflight,
		PreflightWithDemand: preflightWithDemand,
		EvaluateThresholds:  threshold.Evaluate,
		Raw:                 rawOptions,
		Environment:         func() model.Environment { return hostEnvironment(host) },
		Host:                hostFn,
		Logger:              log,
	})
}

// hostEnvironment merges static host information into the report environment.
func hostEnvironment(host *hostmon.Sampler) model.Environment {
	env := health.Environment()
	if host == nil {
		return env
	}
	return applyHostInfo(env, host.StaticInfo())
}

// applyHostInfo overlays the non-empty static host fields onto env.
func applyHostInfo(env model.Environment, info model.HostInfo) model.Environment {
	if info.CPUModel != "" {
		env.CPUModel = info.CPUModel
	}
	if info.MemoryTotalMB > 0 {
		env.MemoryTotalMB = info.MemoryTotalMB
	}
	if info.KernelVersion != "" {
		env.KernelVersion = info.KernelVersion
	}
	if info.UptimeSeconds > 0 {
		env.UptimeSeconds = info.UptimeSeconds
	}
	return env
}

func systemInfo(host *hostmon.Sampler) api.SystemInfo {
	env := hostEnvironment(host)
	info := api.SystemInfo{
		Hostname: env.Hostname, OS: env.OS, Arch: env.Arch, CPUs: env.CPUs,
		MemoryMB: uint64(env.MemoryTotalMB), GoVersion: env.GoVersion, Limits: env.Limits,
		Defaults: model.DefaultRunConfig(), CPUModel: env.CPUModel, UptimeSeconds: env.UptimeSeconds,
	}
	if host != nil {
		info = applyStaticSystemInfo(info, host.StaticInfo())
	}
	return info
}

// applyStaticSystemInfo fills system info fields the environment left empty.
func applyStaticSystemInfo(info api.SystemInfo, static model.HostInfo) api.SystemInfo {
	if info.MemoryMB == 0 {
		info.MemoryMB = uint64(static.MemoryTotalMB)
	}
	if info.CPUModel == "" {
		info.CPUModel = static.CPUModel
	}
	return info
}
