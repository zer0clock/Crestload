package report

import (
	"fmt"
	"html"
	"math"
	"strings"
)

// svgLine renders a self-contained line chart as inline SVG. It is deliberately
// dependency free so a report stays a single HTML file.
func svgLine(title, unit string, values []float64, width, height int) string {
	var b strings.Builder
	fmt.Fprintf(&b, `<svg class="chart" viewBox="0 0 %d %d" role="img" aria-label="%s">`,
		width, height, html.EscapeString(title))
	fmt.Fprintf(&b, `<text x="8" y="16" class="chart-title">%s</text>`, html.EscapeString(title))
	if len(values) < 2 {
		fmt.Fprintf(&b, `<text x="%d" y="%d" class="chart-empty" text-anchor="middle">no data</text>`,
			width/2, height/2)
		b.WriteString("</svg>")
		return b.String()
	}
	min, max := values[0], values[0]
	for _, value := range values {
		if value < min {
			min = value
		}
		if value > max {
			max = value
		}
	}
	if max == min {
		max = min + 1
	}
	const (
		left   = 64.0
		top    = 32.0
		right  = 16.0
		bottom = 28.0
	)
	plotW := float64(width) - left - right
	plotH := float64(height) - top - bottom
	x := func(i int) float64 {
		return left + plotW*float64(i)/float64(len(values)-1)
	}
	y := func(value float64) float64 {
		return top + plotH*(1-(value-min)/(max-min))
	}
	for i := 0; i <= 3; i++ {
		gy := top + plotH*float64(i)/3
		fmt.Fprintf(&b, `<line x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f" class="grid"/>`, left, gy, left+plotW, gy)
	}
	var path strings.Builder
	for i, value := range values {
		if i == 0 {
			fmt.Fprintf(&path, "M%.1f,%.1f", x(i), y(value))
			continue
		}
		fmt.Fprintf(&path, " L%.1f,%.1f", x(i), y(value))
	}
	fmt.Fprintf(&b, `<path d="%s" class="line"/>`, path.String())
	fmt.Fprintf(&b, `<text x="56" y="%.1f" class="axis-label" text-anchor="end">%s</text>`, top+4, formatAxis(max))
	fmt.Fprintf(&b, `<text x="56" y="%.1f" class="axis-label" text-anchor="end">%s</text>`, top+plotH, formatAxis(min))
	fmt.Fprintf(&b, `<text x="%.1f" y="%d" class="axis-label" text-anchor="end">last %s</text>`,
		float64(width)-right, height-8, html.EscapeString(unit+" "+formatAxis(values[len(values)-1])))
	b.WriteString("</svg>")
	return b.String()
}

func formatAxis(value float64) string {
	if math.Abs(value) >= 100 {
		return fmt.Sprintf("%.0f", value)
	}
	return fmt.Sprintf("%.2f", value)
}
