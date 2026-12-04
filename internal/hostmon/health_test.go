package hostmon

import (
	"strings"
	"testing"

	"crestload/internal/model"
)

func TestEvaluateHealthThresholds(t *testing.T) {
	tests := []struct {
		name         string
		memory       model.SystemMemory
		dataDisk     model.DiskUsage
		cpu          model.SystemCPU
		want         model.HealthState
		wantWarnings int
		contains     string
	}{
		{
			name:         "healthy",
			memory:       model.SystemMemory{Available: true, UsedPercent: 0.5},
			dataDisk:     model.DiskUsage{TotalMB: 100, UsedPercent: 0.5},
			cpu:          model.SystemCPU{Available: true, Total: 0.5},
			want:         model.HealthOK,
			wantWarnings: 0,
		},
		{
			name:         "memory warn boundary",
			memory:       model.SystemMemory{Available: true, UsedPercent: memoryWarnThreshold},
			dataDisk:     model.DiskUsage{TotalMB: 100, UsedPercent: 0.1},
			cpu:          model.SystemCPU{Available: true},
			want:         model.HealthWarn,
			wantWarnings: 1,
			contains:     "内存",
		},
		{
			name:         "memory critical",
			memory:       model.SystemMemory{Available: true, UsedPercent: memoryCriticalThreshold},
			dataDisk:     model.DiskUsage{TotalMB: 100, UsedPercent: 0.1},
			cpu:          model.SystemCPU{Available: true},
			want:         model.HealthCritical,
			wantWarnings: 1,
			contains:     "严重",
		},
		{
			name:         "memory unavailable is ignored",
			memory:       model.SystemMemory{Available: false, UsedPercent: 0.99},
			dataDisk:     model.DiskUsage{TotalMB: 100, UsedPercent: 0.1},
			cpu:          model.SystemCPU{Available: true},
			want:         model.HealthOK,
			wantWarnings: 0,
		},
		{
			name:         "data disk warn",
			memory:       model.SystemMemory{Available: true, UsedPercent: 0.2},
			dataDisk:     model.DiskUsage{TotalMB: 100, Mount: "/data", UsedPercent: dataDiskWarnThreshold},
			cpu:          model.SystemCPU{Available: true},
			want:         model.HealthWarn,
			wantWarnings: 1,
			contains:     "数据盘",
		},
		{
			name:         "data disk critical",
			memory:       model.SystemMemory{Available: true, UsedPercent: 0.2},
			dataDisk:     model.DiskUsage{TotalMB: 100, Mount: "/data", UsedPercent: dataDiskCriticalThreshold},
			cpu:          model.SystemCPU{Available: true},
			want:         model.HealthCritical,
			wantWarnings: 1,
			contains:     "严重",
		},
		{
			name:         "data disk unavailable is ignored",
			memory:       model.SystemMemory{Available: true, UsedPercent: 0.2},
			dataDisk:     model.DiskUsage{UsedPercent: 0.99},
			cpu:          model.SystemCPU{Available: true},
			want:         model.HealthOK,
			wantWarnings: 0,
		},
		{
			name:         "cpu high only warns",
			memory:       model.SystemMemory{Available: true, UsedPercent: 0.2},
			dataDisk:     model.DiskUsage{TotalMB: 100, UsedPercent: 0.2},
			cpu:          model.SystemCPU{Available: true, Total: 0.999},
			want:         model.HealthWarn,
			wantWarnings: 1,
			contains:     "CPU",
		},
		{
			name:         "cpu unavailable is ignored",
			memory:       model.SystemMemory{Available: true, UsedPercent: 0.2},
			dataDisk:     model.DiskUsage{TotalMB: 100, UsedPercent: 0.2},
			cpu:          model.SystemCPU{Available: false, Total: 0.999},
			want:         model.HealthOK,
			wantWarnings: 0,
		},
		{
			name:         "most severe wins",
			memory:       model.SystemMemory{Available: true, UsedPercent: 0.92},
			dataDisk:     model.DiskUsage{TotalMB: 100, Mount: "/data", UsedPercent: 0.96},
			cpu:          model.SystemCPU{Available: true, Total: 0.95},
			want:         model.HealthCritical,
			wantWarnings: 3,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			snapshot := model.SystemSnapshot{Memory: test.memory, DataDisk: test.dataDisk, CPU: test.cpu}
			evaluateHealth(&snapshot)
			if snapshot.Health != test.want {
				t.Fatalf("Health = %q, want %q (warnings %v)", snapshot.Health, test.want, snapshot.Warnings)
			}
			if len(snapshot.Warnings) != test.wantWarnings {
				t.Fatalf("Warnings = %v, want %d entries", snapshot.Warnings, test.wantWarnings)
			}
			if test.contains != "" {
				found := false
				for _, warning := range snapshot.Warnings {
					if strings.Contains(warning, test.contains) {
						found = true
					}
				}
				if !found {
					t.Fatalf("Warnings %v do not mention %q", snapshot.Warnings, test.contains)
				}
			}
			for _, warning := range snapshot.Warnings {
				if strings.TrimSpace(warning) == "" {
					t.Fatalf("empty warning message")
				}
				if !strings.Contains(warning, "%") {
					t.Fatalf("warning %q is not human readable with a percentage", warning)
				}
			}
		})
	}
}

func TestCollectHealthFromMemoryPressure(t *testing.T) {
	reader := &fakeReader{memory: func() (rawMemory, bool) {
		// 990/1024 = 96.7%, above the 96% critical threshold.
		return rawMemory{TotalBytes: 1024 * mib, UsedBytes: 990 * mib, AvailableBytes: 32 * mib}, true
	}}
	sampler := newTestSampler(t, reader, Options{})
	sampler.collect(timeUnix(1700000000))
	snapshot := mustCurrent(t, sampler)
	if snapshot.Health != model.HealthCritical {
		t.Fatalf("Health = %q, want critical for 96.7%% memory use", snapshot.Health)
	}
	if len(snapshot.Warnings) == 0 {
		t.Fatalf("critical snapshot has no warnings")
	}
}

func TestEvaluateHealthRecoversToOK(t *testing.T) {
	snapshot := model.SystemSnapshot{
		Memory:   model.SystemMemory{Available: true, UsedPercent: 0.99},
		DataDisk: model.DiskUsage{TotalMB: 100, UsedPercent: 0.99},
		CPU:      model.SystemCPU{Available: true, Total: 0.99},
	}
	evaluateHealth(&snapshot)
	if snapshot.Health != model.HealthCritical {
		t.Fatalf("Health = %q, want critical", snapshot.Health)
	}
	snapshot.Memory.UsedPercent = 0.1
	snapshot.DataDisk.UsedPercent = 0.1
	snapshot.CPU.Total = 0.1
	evaluateHealth(&snapshot)
	if snapshot.Health != model.HealthOK {
		t.Fatalf("Health = %q after recovery, want ok", snapshot.Health)
	}
	if snapshot.Warnings != nil {
		t.Fatalf("Warnings = %v after recovery, want nil", snapshot.Warnings)
	}
}
