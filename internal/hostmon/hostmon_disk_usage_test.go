package hostmon

import (
	"testing"
	"time"
)

func TestDiskUsageCachedAndDataDiskSeparate(t *testing.T) {
	percentUsage := func(percent float64) rawUsage {
		total := uint64(100) * 1024 * mib
		used := uint64(percent * float64(total))
		return rawUsage{TotalBytes: total, UsedBytes: used, FreeBytes: total - used}
	}
	partitionCalls := 0
	usageCalls := 0
	partitionPercent := 0.5
	dataPercent := 0.6
	reader := &fakeReader{
		partitions: func() ([]rawPartition, bool) {
			partitionCalls++
			return []rawPartition{{Mountpoint: "/data", Fstype: "ext4"}}, true
		},
		usage: func(path string) (rawUsage, bool) {
			usageCalls++
			switch path {
			case "/data":
				return percentUsage(partitionPercent), true
			case "/data/crestload":
				return percentUsage(dataPercent), true
			default:
				return rawUsage{}, false
			}
		},
	}
	sampler := newTestSampler(t, reader, Options{DataDir: "/data/crestload"})
	base := time.Unix(1700000000, 0)

	sampler.collect(base)
	first := mustCurrent(t, sampler)
	if len(first.Disks) != 1 {
		t.Fatalf("Disks len = %d, want 1", len(first.Disks))
	}
	requireClose(t, first.Disks[0].UsedPercent, 0.5, "first disk UsedPercent")
	requireClose(t, first.DataDisk.UsedPercent, 0.6, "first DataDisk UsedPercent")
	if first.DataDisk.Mount != "/data" {
		t.Fatalf("DataDisk.Mount = %q, want /data", first.DataDisk.Mount)
	}
	requireClose(t, first.DataDisk.TotalMB, 100*1024, "first DataDisk TotalMB")
	if partitionCalls != 1 || usageCalls != 2 {
		t.Fatalf("first refresh calls partitions=%d usage=%d, want 1/2", partitionCalls, usageCalls)
	}

	// Values change, but within the 5s cache window nothing is re-read.
	partitionPercent = 0.9
	dataPercent = 0.95
	sampler.collect(base.Add(time.Second))
	cached := mustCurrent(t, sampler)
	requireClose(t, cached.Disks[0].UsedPercent, 0.5, "cached disk UsedPercent")
	requireClose(t, cached.DataDisk.UsedPercent, 0.6, "cached DataDisk UsedPercent")
	if partitionCalls != 1 || usageCalls != 2 {
		t.Fatalf("cached sample re-read disk usage: partitions=%d usage=%d", partitionCalls, usageCalls)
	}

	// After the cache interval the values refresh.
	sampler.collect(base.Add(5 * time.Second))
	refreshed := mustCurrent(t, sampler)
	requireClose(t, refreshed.Disks[0].UsedPercent, 0.9, "refreshed disk UsedPercent")
	requireClose(t, refreshed.DataDisk.UsedPercent, 0.95, "refreshed DataDisk UsedPercent")
	if partitionCalls != 2 || usageCalls != 4 {
		t.Fatalf("refresh calls partitions=%d usage=%d, want 2/4", partitionCalls, usageCalls)
	}
}
