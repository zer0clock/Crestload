//go:build unix

package platform

import "testing"

func TestDetectUnix(t *testing.T) {
	limits := Detect()
	if limits.MaxOpenFiles <= 0 {
		t.Fatalf("MaxOpenFiles = %d, want > 0 on unix", limits.MaxOpenFiles)
	}
	if limits.DynamicPorts < 0 {
		t.Fatalf("DynamicPorts = %d, want >= 0", limits.DynamicPorts)
	}
	if len(limits.Detail) == 0 {
		t.Fatal("Detail should describe the detected limits")
	}
}

func TestRSSMBUnix(t *testing.T) {
	if rss := RSSMB(); rss <= 0 {
		t.Fatalf("RSSMB = %v, want > 0 on unix", rss)
	}
}

func TestReadPortRangeRejectsMalformed(t *testing.T) {
	if _, _, ok := readPortRange("/nonexistent/ip_local_port_range"); ok {
		t.Fatal("missing file should not parse")
	}
}
