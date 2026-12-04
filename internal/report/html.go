package report

import (
	"fmt"
	"html"
	"sort"
	"strings"
	"time"

	"crestload/internal/model"
)

const htmlStyle = `body{font-family:-apple-system,Segoe UI,Roboto,sans-serif;margin:0;background:#070B12;color:#E6EFF7}
main{max-width:1080px;margin:0 auto;padding:32px 24px 64px}
h1{font-size:22px;margin:0 0 4px}h2{font-size:15px;margin:28px 0 10px;color:#8FA3B8;text-transform:uppercase;letter-spacing:.08em}
.meta{color:#8FA3B8;font-size:13px}
.badge{display:inline-block;padding:2px 10px;border-radius:999px;font-size:12px;font-weight:600}
.ok{background:#0f3d2e;color:#34D399}.warn{background:#3d2f0f;color:#FBBF24}.bad{background:#3d1620;color:#FB7185}
.cards{display:grid;grid-template-columns:repeat(auto-fit,minmax(150px,1fr));gap:12px;margin:18px 0}
.card{background:#0F1722;border:1px solid rgba(148,163,184,.14);border-radius:12px;padding:12px 14px}
.card .label{color:#8FA3B8;font-size:12px}.card .value{font-size:22px;font-variant-numeric:tabular-nums;margin-top:4px}
.chart{width:100%;height:auto;background:#0F1722;border:1px solid rgba(148,163,184,.14);border-radius:12px;margin:8px 0}
.chart-title{fill:#E6EFF7;font-size:12px}.chart-empty{fill:#8FA3B8;font-size:13px}
.grid{stroke:rgba(148,163,184,.18);stroke-width:1}.line{fill:none;stroke:#2DD4BF;stroke-width:2}
.axis-label{fill:#8FA3B8;font-size:10px}
table{width:100%;border-collapse:collapse;font-size:12.5px;margin:6px 0 14px}
th,td{text-align:right;padding:6px 8px;border-bottom:1px solid rgba(148,163,184,.12);font-variant-numeric:tabular-nums}
th:first-child,td:first-child{text-align:left}th{color:#8FA3B8;font-weight:600}
.pass{color:#34D399}.fail{color:#FB7185}
.note{background:#0F1722;border-left:3px solid #FBBF24;padding:10px 14px;border-radius:8px;margin:10px 0;font-size:13px}
footer{color:#64748B;font-size:12px;margin-top:40px}
@media print{body{background:#fff;color:#0F172A}main{max-width:none}.card,.chart{border-color:#E2E8F0;background:#fff}}`

// HTML renders a run report as one self-contained HTML document (inline CSS and
// SVG, no scripts, no external resources).
func HTML(r model.Report) []byte {
	var b strings.Builder
	b.WriteString("<!doctype html><html lang=\"zh-CN\"><head><meta charset=\"utf-8\">")
	b.WriteString("<meta name=\"viewport\" content=\"width=device-width,initial-scale=1\">")
	fmt.Fprintf(&b, "<title>Crestload report %s</title><style>%s</style></head><body><main>",
		html.EscapeString(r.RunID), htmlStyle)
	writeHeader(&b, r)
	writeConclusion(&b, r)
	writeCards(&b, r)
	writeCharts(&b, r)
	writeThresholds(&b, r)
	writeCapacity(&b, r)
	writeTargetMetrics(&b, r)
	writeTables(&b, r)
	writeGenerator(&b, r)
	writeEnvironment(&b, r)
	fmt.Fprintf(&b, "<footer>Crestload %s · schema v%d%s</footer>",
		html.EscapeString(r.Environment.CrestloadVersion), r.SchemaVersion, footerTime(r))
	b.WriteString("</main></body></html>")
	return []byte(b.String())
}

// footerTime renders the run timestamp without wall-clock time so the document
// is reproducible for a given report.
func footerTime(r model.Report) string {
	stamp := r.StartedAt
	if r.FinishedAt != nil {
		stamp = *r.FinishedAt
	}
	if stamp.IsZero() {
		return ""
	}
	return " · run " + stamp.UTC().Format(time.RFC3339)
}

func writeHeader(b *strings.Builder, r model.Report) {
	fmt.Fprintf(b, "<h1>%s</h1>", html.EscapeString(displayName(r)))
	fmt.Fprintf(b, "<div class=\"meta\">run %s · %s · %s · elapsed %.1fs",
		html.EscapeString(r.RunID), statusBadge(r.Status), html.EscapeString(r.Script.Name), r.ElapsedSeconds)
	if !r.StartedAt.IsZero() {
		fmt.Fprintf(b, " · started %s", r.StartedAt.UTC().Format(time.RFC3339))
	}
	b.WriteString("</div>")
}

func displayName(r model.Report) string {
	if r.Name != "" {
		return r.Name
	}
	if r.Script.Name != "" {
		return r.Script.Name
	}
	return r.RunID
}

func statusBadge(status model.RunStatus) string {
	class := "ok"
	switch status {
	case model.RunStatusFailed, model.RunStatusInterrupted:
		class = "bad"
	case model.RunStatusAborted, model.RunStatusStopping:
		class = "warn"
	}
	return fmt.Sprintf("<span class=\"badge %s\">%s</span>", class, html.EscapeString(string(status)))
}

func writeConclusion(b *strings.Builder, r model.Report) {
	b.WriteString("<h2>结论</h2>")
	if r.Validity != nil {
		if r.Validity.OK {
			b.WriteString("<p><span class=\"badge ok\">有效结果</span> 可用于容量判断。</p>")
		} else {
			b.WriteString("<p><span class=\"badge bad\">结果不可用于容量判断</span></p><ul>")
			for _, reason := range r.Validity.Reasons {
				fmt.Fprintf(b, "<li>%s</li>", html.EscapeString(reason))
			}
			b.WriteString("</ul>")
		}
	}
	failed := 0
	for _, threshold := range r.Thresholds {
		if !threshold.Passed {
			failed++
		}
	}
	if len(r.Thresholds) > 0 {
		class := "ok"
		text := fmt.Sprintf("门禁通过（%d 条阈值）", len(r.Thresholds))
		if failed > 0 {
			class, text = "bad", fmt.Sprintf("门禁失败（%d/%d 条阈值未通过）", failed, len(r.Thresholds))
		}
		if r.ThresholdAborted {
			class = "bad"
			text += "，已因阈值提前中止"
		}
		fmt.Fprintf(b, "<p><span class=\"badge %s\">%s</span></p>", class, html.EscapeString(text))
	}
	for _, note := range r.Quality.Notes {
		fmt.Fprintf(b, "<div class=\"note\">%s</div>", html.EscapeString(note))
	}
}

func writeCards(b *strings.Builder, r model.Report) {
	b.WriteString("<h2>关键指标</h2><div class=\"cards\">")
	cards := []struct{ label, value string }{
		{"QPS avg", fmt.Sprintf("%.1f", r.QPS.Avg)},
		{"TPS avg", fmt.Sprintf("%.1f", r.TPS.Avg)},
		{"失败率", fmt.Sprintf("%.2f%%", r.QPS.FailureRate*100)},
		{"请求 P95", fmt.Sprintf("%.1f ms", r.Latency.Request.P95MS)},
		{"请求 P99", fmt.Sprintf("%.1f ms", r.Latency.Request.P99MS)},
		{"生成端错误", fmt.Sprintf("%d", r.QPS.GeneratorErrors)},
	}
	if r.ScheduledIterations > 0 {
		cards = append(cards,
			struct{ label, value string }{"计划迭代", fmt.Sprintf("%d", r.ScheduledIterations)},
			struct{ label, value string }{"丢弃迭代", fmt.Sprintf("%d", r.DroppedIterations)})
	}
	for _, card := range cards {
		fmt.Fprintf(b, "<div class=\"card\"><div class=\"label\">%s</div><div class=\"value\">%s</div></div>",
			html.EscapeString(card.label), html.EscapeString(card.value))
	}
	b.WriteString("</div>")
}

func writeCharts(b *strings.Builder, r model.Report) {
	if len(r.Series) == 0 {
		return
	}
	qps := make([]float64, 0, len(r.Series))
	p95 := make([]float64, 0, len(r.Series))
	errs := make([]float64, 0, len(r.Series))
	for _, point := range r.Series {
		qps = append(qps, point.QPS)
		p95 = append(p95, point.P95RequestMS)
		errs = append(errs, float64(point.TargetErrors+point.GeneratorErrors))
	}
	b.WriteString("<h2>趋势</h2>")
	b.WriteString(svgLine("QPS", "qps", qps, 960, 220))
	b.WriteString(svgLine("请求 P95", "ms", p95, 960, 220))
	b.WriteString(svgLine("错误/秒", "errors", errs, 960, 220))
}

func writeThresholds(b *strings.Builder, r model.Report) {
	if len(r.Thresholds) == 0 {
		return
	}
	b.WriteString("<h2>阈值</h2><table><tr><th>指标</th><th>实际</th><th>条件</th><th>结果</th></tr>")
	for _, result := range r.Thresholds {
		state := "<span class=\"pass\">PASS</span>"
		if !result.Passed {
			state = "<span class=\"fail\">FAIL</span>"
		}
		fmt.Fprintf(b, "<tr><td>%s</td><td>%.3f</td><td>%s %.3f</td><td>%s</td></tr>",
			html.EscapeString(result.Metric()), result.Actual, html.EscapeString(result.Op), result.Value, state)
	}
	b.WriteString("</table>")
}

func writeCapacity(b *strings.Builder, r model.Report) {
	if r.Capacity == nil {
		return
	}
	b.WriteString("<h2>SLO 容量点</h2>")
	if r.Capacity.Reason != "" {
		fmt.Fprintf(b, "<p class=\"meta\">%s（SLO p95 ≤ %.1fms，失败率 ≤ %.2f%%）</p>",
			html.EscapeString(r.Capacity.Reason), r.Capacity.SLO.P95MS, r.Capacity.SLO.MaxFailureRate*100)
		return
	}
	fmt.Fprintf(b, "<p>在 p95 ≤ %.1fms、失败率 ≤ %.2f%% 的 SLO 下，可持续 <b>%.1f QPS</b>（%d 秒窗口，%d 并发）。</p>",
		r.Capacity.SLO.P95MS, r.Capacity.SLO.MaxFailureRate*100, r.Capacity.QPS,
		r.Capacity.SustainedSeconds, r.Capacity.Users)
}

func writeTables(b *strings.Builder, r model.Report) {
	if len(r.Requests) > 0 {
		b.WriteString("<h2>请求</h2><table><tr><th>名称</th><th>总数</th><th>失败</th><th>QPS</th><th>P95</th><th>P99</th><th>P99.9</th></tr>")
		for _, item := range topRequests(r.Requests, 20) {
			fmt.Fprintf(b, "<tr><td>%s</td><td>%d</td><td>%d</td><td>%.1f</td><td>%.1f</td><td>%.1f</td><td>%.1f</td></tr>",
				html.EscapeString(item.Name), item.Total, item.TargetErrors+item.GeneratorErrors,
				item.QPS, item.P95MS, item.P99MS, item.P999MS)
		}
		b.WriteString("</table>")
	}
	if len(r.Transactions) > 0 {
		b.WriteString("<h2>事务</h2><table><tr><th>名称</th><th>总数</th><th>失败</th><th>TPS</th><th>P95</th><th>P99</th></tr>")
		for _, item := range topTransactions(r.Transactions, 20) {
			fmt.Fprintf(b, "<tr><td>%s</td><td>%d</td><td>%d</td><td>%.1f</td><td>%.1f</td><td>%.1f</td></tr>",
				html.EscapeString(item.Name), item.Total, item.TargetErrors+item.GeneratorErrors,
				item.TPS, item.P95MS, item.P99MS)
		}
		b.WriteString("</table>")
	}
	if len(r.Errors) > 0 {
		b.WriteString("<h2>错误</h2><table><tr><th>class</th><th>side</th><th>次数</th><th>消息</th></tr>")
		for i, item := range r.Errors {
			if i >= 20 {
				break
			}
			fmt.Fprintf(b, "<tr><td>%s</td><td>%s</td><td>%d</td><td>%s</td></tr>",
				html.EscapeString(item.Class), html.EscapeString(item.Side), item.Count, html.EscapeString(item.Message))
		}
		b.WriteString("</table>")
	}
	if len(r.StatusCodes) > 0 {
		b.WriteString("<h2>状态码</h2><table><tr><th>code</th><th>count</th></tr>")
		for _, item := range r.StatusCodes {
			fmt.Fprintf(b, "<tr><td>%d</td><td>%d</td></tr>", item.Code, item.Count)
		}
		b.WriteString("</table>")
	}
	if breakdown := r.Latency.Breakdown; breakdown != nil {
		b.WriteString("<h2>延迟分解</h2><table><tr><th>阶段</th><th>P95</th><th>平均</th><th>样本</th></tr>")
		phases := []struct {
			name  string
			phase model.TimingPhase
		}{{"dns", breakdown.DNS}, {"connect", breakdown.Connect}, {"tls", breakdown.TLS}, {"ttfb", breakdown.TTFB}, {"transfer", breakdown.Transfer}}
		for _, phase := range phases {
			fmt.Fprintf(b, "<tr><td>%s</td><td>%.1f ms</td><td>%.1f ms</td><td>%d</td></tr>",
				phase.name, phase.phase.P95MS, phase.phase.AvgMS, phase.phase.Count)
		}
		b.WriteString("</table>")
	}
}

func topRequests(items []model.RequestStats, limit int) []model.RequestStats {
	sorted := append([]model.RequestStats(nil), items...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Total > sorted[j].Total })
	if len(sorted) > limit {
		sorted = sorted[:limit]
	}
	return sorted
}

func topTransactions(items []model.TransactionStats, limit int) []model.TransactionStats {
	sorted := append([]model.TransactionStats(nil), items...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Total > sorted[j].Total })
	if len(sorted) > limit {
		sorted = sorted[:limit]
	}
	return sorted
}

func writeGenerator(b *strings.Builder, r model.Report) {
	gen := r.Generator
	b.WriteString("<h2>生成端</h2><table><tr><th>项</th><th>值</th></tr>")
	fmt.Fprintf(b, "<tr><td>health</td><td>%s</td></tr>", html.EscapeString(string(gen.State)))
	fmt.Fprintf(b, "<tr><td>CPU</td><td>%.1f%%</td></tr>", gen.CPU*100)
	fmt.Fprintf(b, "<tr><td>GC CPU</td><td>%.1f%%</td></tr>", gen.GCCPU*100)
	fmt.Fprintf(b, "<tr><td>调度 P99</td><td>%.1f ms</td></tr>", gen.SchedP99MS)
	if system := gen.System; system != nil {
		fmt.Fprintf(b, "<tr><td>整机 CPU</td><td>%.1f%%</td></tr>", system.CPU.Total*100)
		fmt.Fprintf(b, "<tr><td>整机内存</td><td>%.1f%%</td></tr>", system.Memory.UsedPercent*100)
	}
	b.WriteString("</table>")
}

func writeEnvironment(b *strings.Builder, r model.Report) {
	env := r.Environment
	b.WriteString("<h2>环境</h2><table><tr><th>项</th><th>值</th></tr>")
	fmt.Fprintf(b, "<tr><td>hostname</td><td>%s</td></tr>", html.EscapeString(env.Hostname))
	fmt.Fprintf(b, "<tr><td>OS/arch</td><td>%s/%s</td></tr>", html.EscapeString(env.OS), html.EscapeString(env.Arch))
	fmt.Fprintf(b, "<tr><td>cpus</td><td>%d</td></tr>", env.CPUs)
	fmt.Fprintf(b, "<tr><td>go</td><td>%s</td></tr>", html.EscapeString(env.GoVersion))
	b.WriteString("</table>")
}

// writeTargetMetrics renders the optional target-side Prometheus summary.
func writeTargetMetrics(b *strings.Builder, r model.Report) {
	if r.Target == nil || len(r.Target.Summary) == 0 {
		return
	}
	b.WriteString("<h2>目标侧指标</h2>")
	fmt.Fprintf(b, "<div class=\"meta\">%s · %ds interval · %d samples",
		html.EscapeString(r.Target.URL), r.Target.IntervalSeconds, len(r.Target.Samples))
	if r.Target.Errors > 0 {
		fmt.Fprintf(b, " · %d scrape errors", r.Target.Errors)
	}
	b.WriteString("</div><table><tr><th>metric</th><th>min</th><th>mean</th><th>max</th><th>last</th><th>samples</th></tr>")
	for _, stat := range r.Target.Summary {
		fmt.Fprintf(b, "<tr><td>%s</td><td>%s</td><td>%s</td><td>%s</td><td>%s</td><td>%d</td></tr>",
			html.EscapeString(stat.Name), formatAxis(stat.Min), formatAxis(stat.Mean),
			formatAxis(stat.Max), formatAxis(stat.Last), stat.Samples)
	}
	b.WriteString("</table>")
	if r.Target.LastError != "" {
		fmt.Fprintf(b, "<div class=\"note\">last scrape error: %s</div>", html.EscapeString(r.Target.LastError))
	}
}
