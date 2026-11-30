package report

import (
	"strings"
	"testing"
)

func TestSVGLine(t *testing.T) {
	empty := svgLine("QPS", "qps", []float64{1}, 200, 100)
	if !strings.Contains(empty, "no data") || !strings.HasSuffix(empty, "</svg>") {
		t.Fatalf("short series = %q", empty)
	}
	chart := svgLine("QPS <perf>", "qps", []float64{10, 30, 20}, 400, 200)
	for _, want := range []string{"<svg", "chart-title", "QPS &lt;perf&gt;", "path d=", "grid", "last qps"} {
		if !strings.Contains(chart, want) {
			t.Fatalf("chart missing %q: %s", want, chart)
		}
	}
	flat := svgLine("flat", "ms", []float64{5, 5, 5}, 200, 100)
	if !strings.Contains(flat, "path d=") {
		t.Fatalf("flat chart = %s", flat)
	}
}

func TestFormatAxis(t *testing.T) {
	if got := formatAxis(1234.5); got != "1234" && got != "1235" {
		t.Fatalf("formatAxis large = %q", got)
	}
	if got := formatAxis(1.234); got != "1.23" {
		t.Fatalf("formatAxis small = %q", got)
	}
}
