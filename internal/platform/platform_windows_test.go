//go:build windows

package platform

import (
	"strconv"
	"testing"
)

func TestDetectWindowsDynamicPorts(t *testing.T) {
	limits := Detect()
	if limits.DynamicPorts <= 0 {
		t.Fatalf("DynamicPorts = %d, want > 0", limits.DynamicPorts)
	}
	if limits.MaxOpenFiles != 0 {
		t.Fatalf("MaxOpenFiles = %d, want 0 on windows", limits.MaxOpenFiles)
	}

	start, errStart := strconv.Atoi(limits.Detail["dynamic_port_start"])
	end, errEnd := strconv.Atoi(limits.Detail["dynamic_port_end"])
	if errStart != nil || errEnd != nil {
		t.Fatalf("dynamic port detail missing: %#v", limits.Detail)
	}
	if end-start+1 != limits.DynamicPorts {
		t.Fatalf("port range %d..%d does not match count %d", start, end, limits.DynamicPorts)
	}

	switch source := limits.Detail["dynamic_ports_source"]; source {
	case "registry":
		// Custom range configured on this machine; only invariants above apply.
	case "default":
		if start != 49152 || limits.DynamicPorts != 16384 {
			t.Fatalf("default range = %d..%d (%d ports), want 49152..65535 (16384)", start, end, limits.DynamicPorts)
		}
	default:
		t.Fatalf("dynamic_ports_source = %q, want registry or default", source)
	}
}

func TestRSSMBWindows(t *testing.T) {
	if rss := RSSMB(); rss <= 0 {
		t.Fatalf("RSSMB = %v, want > 0 on windows", rss)
	}
}

func TestReadRegistryDWORDMissingValue(t *testing.T) {
	if _, err := readRegistryDWORD(regPathTCPIP, "CrestloadMissingValue"); err == nil {
		t.Fatal("expected an error for a missing registry value")
	}
}
