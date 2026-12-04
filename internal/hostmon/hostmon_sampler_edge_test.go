package hostmon

import (
	"runtime"
	"testing"
	"time"

	"crestload/internal/model"
)

func TestStartWithNilContext(t *testing.T) {
	sampler := newTestSampler(t, &fakeReader{}, Options{Interval: 5 * time.Millisecond})
	sampler.Start(nil)
	waitForSample(t, sampler)
	sampler.Close()
	if _, ok := sampler.Current(); !ok {
		t.Fatal("Current() lost the last sample after Close")
	}
}

func TestStaticInfoFallsBackToRealLoader(t *testing.T) {
	sampler := New(Options{Logger: testLogger()})
	sampler.loadStatic = nil
	info := sampler.StaticInfo()
	if info.OS != runtime.GOOS || info.Arch != runtime.GOARCH {
		t.Fatalf("static OS/Arch = %q/%q, want %q/%q", info.OS, info.Arch, runtime.GOOS, runtime.GOARCH)
	}
	if info.CPUCores <= 0 {
		t.Fatalf("static CPUCores = %d, want > 0", info.CPUCores)
	}
}

func TestUnsubscribeAfterCloseIsNoop(t *testing.T) {
	sampler := newTestSampler(t, &fakeReader{}, Options{})
	channel, unsubscribe := sampler.Subscribe()
	sampler.Close()
	unsubscribe()
	if _, open := <-channel; open {
		t.Fatal("Close did not close the subscription channel")
	}
}

func TestUnsubscribeIgnoresReplacedSubscription(t *testing.T) {
	sampler := newTestSampler(t, &fakeReader{}, Options{})
	channel, unsubscribe := sampler.Subscribe()
	replacement := make(chan model.SystemSnapshot)
	sampler.mu.Lock()
	sampler.subscribers[0] = &subscriber{ch: replacement}
	sampler.mu.Unlock()

	unsubscribe()
	select {
	case <-channel:
		t.Fatal("stale unsubscribe closed the original channel")
	default:
	}
	select {
	case <-replacement:
		t.Fatal("stale unsubscribe touched the replacement channel")
	default:
	}
	sampler.Close()
}

func TestProcessCPUResetsAndBaselineClears(t *testing.T) {
	base := time.Unix(1700000000, 0)

	resetFeed := &feed[rawProcess]{samples: []rawProcess{
		{CPUSeconds: 5, CPUOK: true, Threads: 2, ThreadsOK: true, OpenFDs: 3, OpenFDsOK: true},
		{CPUSeconds: 3, CPUOK: true, Threads: 2, ThreadsOK: true, OpenFDs: 3, OpenFDsOK: true},
	}}
	resetReader := &fakeReader{process: func() (rawProcess, bool) { return resetFeed.next(), true }}
	resetSampler := newTestSampler(t, resetReader, Options{})
	resetSampler.collect(base)
	resetSampler.collect(base.Add(time.Second))
	reset := mustCurrent(t, resetSampler)
	if reset.Process.CPUPercent != 0 {
		t.Fatalf("CPUPercent = %v, want 0 after a process CPU counter reset", reset.Process.CPUPercent)
	}

	clearFeed := &feed[rawProcess]{samples: []rawProcess{
		{CPUSeconds: 1, CPUOK: true, Threads: 2, ThreadsOK: true, OpenFDs: 3, OpenFDsOK: true},
		{CPUSeconds: 2, CPUOK: false, Threads: 2, ThreadsOK: true, OpenFDs: 3, OpenFDsOK: true},
		{CPUSeconds: 10, CPUOK: true, Threads: 2, ThreadsOK: true, OpenFDs: 3, OpenFDsOK: true},
	}}
	clearReader := &fakeReader{process: func() (rawProcess, bool) { return clearFeed.next(), true }}
	clearSampler := newTestSampler(t, clearReader, Options{})
	clearSampler.collect(base)
	clearSampler.collect(base.Add(time.Second))
	clearSampler.collect(base.Add(2 * time.Second))
	cleared := mustCurrent(t, clearSampler)
	// The failed CPU read clears the baseline, so the next successful counter is
	// not turned into a bogus rate.
	if cleared.Process.CPUPercent != 0 {
		t.Fatalf("CPUPercent = %v, want 0 after a failed CPU read cleared the baseline", cleared.Process.CPUPercent)
	}
}

func TestRefreshDiskSkipsBlankMountpointAndSorts(t *testing.T) {
	reader := &fakeReader{
		partitions: func() ([]rawPartition, bool) {
			return []rawPartition{
				{Mountpoint: "", Fstype: "none"},
				{Mountpoint: " ", Fstype: "none"},
				{Mountpoint: "/b", Fstype: "ext4"},
				{Mountpoint: "/a", Fstype: "xfs"},
			}, true
		},
		usage: func(path string) (rawUsage, bool) {
			switch path {
			case "/a", "/b":
				return rawUsage{TotalBytes: 100 * mib, UsedBytes: 50 * mib, FreeBytes: 50 * mib}, true
			default:
				return rawUsage{}, false
			}
		},
	}
	sampler := newTestSampler(t, reader, Options{})
	sampler.collect(time.Unix(1700000000, 0))
	snapshot := mustCurrent(t, sampler)
	if len(snapshot.Disks) != 2 {
		t.Fatalf("Disks = %+v, want 2 entries", snapshot.Disks)
	}
	if snapshot.Disks[0].Mount != "/a" || snapshot.Disks[1].Mount != "/b" {
		t.Fatalf("Disks mounts = %q,%q, want sorted /a,/b", snapshot.Disks[0].Mount, snapshot.Disks[1].Mount)
	}
}

func TestDataDirVolumeEdgeCases(t *testing.T) {
	volume, filesystem := dataDirVolume("/data/sub", []rawPartition{
		{Mountpoint: ""},
		{Mountpoint: "  "},
		{Mountpoint: "/data", Fstype: "ext4"},
		{Mountpoint: "/data/sub", Fstype: "xfs"},
	})
	if volume != "/data/sub" || filesystem != "xfs" {
		t.Fatalf("dataDirVolume = %q/%q, want /data/sub/xfs (longest mountpoint)", volume, filesystem)
	}

	volume, filesystem = dataDirVolume("/data", nil)
	if volume != "/data" || filesystem != "" {
		t.Fatalf("dataDirVolume(no partitions) = %q/%q, want /data/empty", volume, filesystem)
	}
}

func TestDisplayMount(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"   ", ""},
		{"\\", "\\"},
		{"/", "/"},
		{"C:\\", "C:"},
		{"/data/", "/data"},
		{"  /data  ", "/data"},
	}
	for _, testCase := range cases {
		if got := displayMount(testCase.in); got != testCase.want {
			t.Fatalf("displayMount(%q) = %q, want %q", testCase.in, got, testCase.want)
		}
	}
}
