package hostmon

import (
	"fmt"

	"crestload/internal/model"
)

// Thresholds from the v1.1 contract. Memory pressure and data-disk exhaustion
// are the two conditions that can make a run untrustworthy; CPU is only a
// warning because a busy load generator is expected while stressing a target.
const (
	memoryWarnThreshold       = 0.90
	memoryCriticalThreshold   = 0.96
	dataDiskWarnThreshold     = 0.90
	dataDiskCriticalThreshold = 0.95
	cpuWarnThreshold          = 0.90
)

// evaluateHealth classifies the snapshot and fills Health and human readable
// Warnings. The most severe breached dimension wins; unavailable groups are
// never treated as healthy or unhealthy on their own.
func evaluateHealth(snapshot *model.SystemSnapshot) {
	state := model.HealthOK
	warnings := make([]string, 0, 3)

	if snapshot.Memory.Available {
		switch {
		case snapshot.Memory.UsedPercent >= memoryCriticalThreshold:
			state = escalateHealth(state, model.HealthCritical)
			warnings = append(warnings, fmt.Sprintf(
				"内存使用率 %.1f%%，达到严重阈值 %.0f%%", snapshot.Memory.UsedPercent*100, memoryCriticalThreshold*100))
		case snapshot.Memory.UsedPercent >= memoryWarnThreshold:
			state = escalateHealth(state, model.HealthWarn)
			warnings = append(warnings, fmt.Sprintf(
				"内存使用率 %.1f%%，超过警告阈值 %.0f%%", snapshot.Memory.UsedPercent*100, memoryWarnThreshold*100))
		}
	}

	if snapshot.DataDisk.TotalMB > 0 {
		label := snapshot.DataDisk.Mount
		if label == "" {
			label = "数据盘"
		}
		switch {
		case snapshot.DataDisk.UsedPercent >= dataDiskCriticalThreshold:
			state = escalateHealth(state, model.HealthCritical)
			warnings = append(warnings, fmt.Sprintf(
				"数据盘 %s 使用率 %.1f%%，达到严重阈值 %.0f%%", label, snapshot.DataDisk.UsedPercent*100, dataDiskCriticalThreshold*100))
		case snapshot.DataDisk.UsedPercent >= dataDiskWarnThreshold:
			state = escalateHealth(state, model.HealthWarn)
			warnings = append(warnings, fmt.Sprintf(
				"数据盘 %s 使用率 %.1f%%，超过警告阈值 %.0f%%", label, snapshot.DataDisk.UsedPercent*100, dataDiskWarnThreshold*100))
		}
	}

	if snapshot.CPU.Available && snapshot.CPU.Total >= cpuWarnThreshold {
		// CPU pressure is reported but intentionally capped at warn severity:
		// the host is expected to be busy during a run.
		state = escalateHealth(state, model.HealthWarn)
		warnings = append(warnings, fmt.Sprintf(
			"CPU 使用率 %.1f%%，超过 %.0f%% 警戒线（CPU 高不单独判定为严重）",
			snapshot.CPU.Total*100, cpuWarnThreshold*100))
	}

	snapshot.Health = state
	if len(warnings) > 0 {
		snapshot.Warnings = warnings
	} else {
		snapshot.Warnings = nil
	}
}

// escalateHealth returns the more severe of two health states.
func escalateHealth(current, candidate model.HealthState) model.HealthState {
	if healthRank(candidate) > healthRank(current) {
		return candidate
	}
	return current
}

func healthRank(state model.HealthState) int {
	switch state {
	case model.HealthCritical:
		return 2
	case model.HealthWarn:
		return 1
	default:
		return 0
	}
}
