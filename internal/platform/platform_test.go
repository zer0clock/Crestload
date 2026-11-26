package platform

import "testing"

func TestDetectReturnsDetail(t *testing.T) {
	limits := Detect()
	if limits.Detail == nil {
		t.Fatal("Detail must never be nil")
	}
	if len(limits.Detail) == 0 {
		t.Fatal("Detail should describe the detected limits")
	}
	if limits.DynamicPorts < 0 {
		t.Fatalf("DynamicPorts = %d, want >= 0", limits.DynamicPorts)
	}
	if limits.MaxOpenFiles < 0 {
		t.Fatalf("MaxOpenFiles = %d, want >= 0", limits.MaxOpenFiles)
	}
}

func TestRSSMBPlausible(t *testing.T) {
	rss := RSSMB()
	if rss < 0 {
		t.Fatalf("RSSMB = %v, want >= 0", rss)
	}
	// A Go test binary is never this large; guards against unit mixups.
	if rss > 1024*1024 {
		t.Fatalf("RSSMB = %v, suspiciously large", rss)
	}
}
