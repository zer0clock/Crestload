package model

import "time"

// SystemCPU is the machine-wide CPU state. All fractions are 0..1.
type SystemCPU struct {
	Total     float64   `json:"total"`
	PerCore   []float64 `json:"per_core,omitempty"`
	IOWait    float64   `json:"iowait"`
	Available bool      `json:"available"`
}

// SystemMemory is the machine-wide memory state in mebibytes.
type SystemMemory struct {
	TotalMB     float64 `json:"total_mb"`
	UsedMB      float64 `json:"used_mb"`
	AvailableMB float64 `json:"available_mb"`
	UsedPercent float64 `json:"used_percent"`
	Available   bool    `json:"available"`
}

// SystemSwap is the machine-wide swap state.
type SystemSwap struct {
	TotalMB     float64 `json:"total_mb"`
	UsedMB      float64 `json:"used_mb"`
	UsedPercent float64 `json:"used_percent"`
	Available   bool    `json:"available"`
}

// SystemLoad is the Unix load average. Windows reports Available=false.
type SystemLoad struct {
	Load1     float64 `json:"load1"`
	Load5     float64 `json:"load5"`
	Load15    float64 `json:"load15"`
	Available bool    `json:"available"`
}

// DiskUsage describes one mounted filesystem.
type DiskUsage struct {
	Mount       string  `json:"mount"`
	FS          string  `json:"fs,omitempty"`
	TotalMB     float64 `json:"total_mb"`
	UsedMB      float64 `json:"used_mb"`
	FreeMB      float64 `json:"free_mb"`
	UsedPercent float64 `json:"used_percent"`
}

// DiskDeviceIO is one block device's throughput.
type DiskDeviceIO struct {
	Device    string  `json:"device"`
	ReadMBps  float64 `json:"read_mbps"`
	WriteMBps float64 `json:"write_mbps"`
	ReadIOPS  float64 `json:"read_iops"`
	WriteIOPS float64 `json:"write_iops"`
}

// DiskIOStats is aggregated disk throughput.
type DiskIOStats struct {
	Available bool           `json:"available"`
	ReadMBps  float64        `json:"read_mbps"`
	WriteMBps float64        `json:"write_mbps"`
	ReadIOPS  float64        `json:"read_iops"`
	WriteIOPS float64        `json:"write_iops"`
	Devices   []DiskDeviceIO `json:"devices,omitempty"`
}

// NetInterfaceIO is one network interface's throughput.
type NetInterfaceIO struct {
	Name     string  `json:"name"`
	RecvMBps float64 `json:"recv_mbps"`
	SendMBps float64 `json:"send_mbps"`
	RecvPPS  float64 `json:"recv_pps"`
	SendPPS  float64 `json:"send_pps"`
}

// NetIOStats is aggregated network throughput.
type NetIOStats struct {
	Available  bool             `json:"available"`
	RecvMBps   float64          `json:"recv_mbps"`
	SendMBps   float64          `json:"send_mbps"`
	RecvPPS    float64          `json:"recv_pps"`
	SendPPS    float64          `json:"send_pps"`
	Interfaces []NetInterfaceIO `json:"interfaces,omitempty"`
}

// ProcessStats describes the crestload process itself.
type ProcessStats struct {
	CPUPercent float64 `json:"cpu_percent"`
	// CPUCores is the same rate in absolute cores. CPUPercent is clamped to
	// 0..1 of the whole machine, which cannot distinguish a saturated machine
	// from a process that used all of it; CPUCores keeps the magnitude.
	CPUCores    float64 `json:"cpu_cores,omitempty"`
	RSSMB       float64 `json:"rss_mb"`
	HeapMB      float64 `json:"heap_mb"`
	Goroutines  int64   `json:"goroutines"`
	Threads     int     `json:"threads"`
	OpenFDs     int     `json:"open_fds"`
	IOAvailable bool    `json:"io_available"`
	ReadMBps    float64 `json:"read_mbps"`
	WriteMBps   float64 `json:"write_mbps"`
}

// SystemSnapshot is the load-generator host at one instant.
type SystemSnapshot struct {
	SampledAt time.Time    `json:"sampled_at"`
	Health    HealthState  `json:"health"`
	Warnings  []string     `json:"warnings,omitempty"`
	CPU       SystemCPU    `json:"cpu"`
	Memory    SystemMemory `json:"memory"`
	Swap      SystemSwap   `json:"swap"`
	Load      SystemLoad   `json:"load"`
	Disks     []DiskUsage  `json:"disks,omitempty"`
	DataDisk  DiskUsage    `json:"data_disk"`
	DiskIO    DiskIOStats  `json:"disk_io"`
	NetIO     NetIOStats   `json:"net_io"`
	Process   ProcessStats `json:"process"`
}

// SystemPoint is the compact per-second host series used by charts.
type SystemPoint struct {
	T                   int64   `json:"t,omitempty"` // Unix seconds for host series
	SystemCPU           float64 `json:"system_cpu"`
	MemoryUsedPercent   float64 `json:"memory_used_percent"`
	SwapUsedPercent     float64 `json:"swap_used_percent"`
	DiskReadMBps        float64 `json:"disk_read_mbps"`
	DiskWriteMBps       float64 `json:"disk_write_mbps"`
	DiskReadIOPS        float64 `json:"disk_read_iops"`
	DiskWriteIOPS       float64 `json:"disk_write_iops"`
	NetRecvMBps         float64 `json:"net_recv_mbps"`
	NetSendMBps         float64 `json:"net_send_mbps"`
	DataDiskUsedPercent float64 `json:"data_disk_used_percent"`
	ProcessRSSMB        float64 `json:"process_rss_mb"`
	ProcessHeapMB       float64 `json:"process_heap_mb"`
	Goroutines          int64   `json:"goroutines"`
}

// HostInfo is static host information.
type HostInfo struct {
	Hostname      string  `json:"hostname"`
	OS            string  `json:"os"`
	Arch          string  `json:"arch"`
	KernelVersion string  `json:"kernel_version,omitempty"`
	CPUModel      string  `json:"cpu_model,omitempty"`
	CPUCores      int     `json:"cpu_cores"`
	MemoryTotalMB float64 `json:"memory_total_mb"`
	UptimeSeconds uint64  `json:"uptime_seconds"`
}

// HostSnapshot is the API payload for GET /api/v1/host.
type HostSnapshot struct {
	Current         SystemSnapshot `json:"current"`
	Series          []SystemPoint  `json:"series"`
	IntervalSeconds float64        `json:"interval_seconds"`
	WindowSeconds   int            `json:"window_seconds"`
	Environment     Environment    `json:"environment"`
}

// ToPoint flattens the snapshot into the compact per-second series point.
// t is the Unix second used by the host series; run series can pass 0.
func (s SystemSnapshot) ToPoint(t int64) SystemPoint {
	return SystemPoint{
		T:                   t,
		SystemCPU:           s.CPU.Total,
		MemoryUsedPercent:   s.Memory.UsedPercent,
		SwapUsedPercent:     s.Swap.UsedPercent,
		DiskReadMBps:        s.DiskIO.ReadMBps,
		DiskWriteMBps:       s.DiskIO.WriteMBps,
		DiskReadIOPS:        s.DiskIO.ReadIOPS,
		DiskWriteIOPS:       s.DiskIO.WriteIOPS,
		NetRecvMBps:         s.NetIO.RecvMBps,
		NetSendMBps:         s.NetIO.SendMBps,
		DataDiskUsedPercent: s.DataDisk.UsedPercent,
		ProcessRSSMB:        s.Process.RSSMB,
		ProcessHeapMB:       s.Process.HeapMB,
		Goroutines:          s.Process.Goroutines,
	}
}
