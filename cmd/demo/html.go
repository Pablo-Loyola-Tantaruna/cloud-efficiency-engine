package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html/template"
	"io"

	"cloud-efficiency-engine/internal/analysis"
)

func runDemo(ctx context.Context, out io.Writer, metrics, htmlReport bool) error {
	if metrics && htmlReport {
		return fmt.Errorf("-metrics and -html are mutually exclusive")
	}
	if !htmlReport {
		return run(ctx, out, metrics)
	}
	var encoded bytes.Buffer
	if err := run(ctx, &encoded, false); err != nil {
		return err
	}
	var report analysis.AnalysisReport
	if err := json.Unmarshal(encoded.Bytes(), &report); err != nil {
		return fmt.Errorf("decode synthetic analysis: %w", err)
	}
	return renderDemoHTML(out, report)
}

func renderDemoHTML(out io.Writer, report analysis.AnalysisReport) error {
	return renderHTML(out, report, false)
}

func renderHTML(out io.Writer, report analysis.AnalysisReport, imported bool) error {
	return demoHTML.Execute(out, struct {
		analysis.AnalysisReport
		Imported bool
	}{report, imported})
}

var demoHTML = template.Must(template.New("demo").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'sha256-mv+f3DfL0nFGmfJgwYp78N0htkhcvLbA2ivX1BzzmXQ='; base-uri 'none'; form-action 'none'">
<title>Cloud Efficiency Engine | {{if .Imported}}Imported report{{else}}Synthetic demo{{end}}</title>
<style>
:root {color-scheme:light; font-family:system-ui,sans-serif; color:#20344c; background:#eef3f8}
body {max-width:68rem; margin:auto; padding:1.5rem; line-height:1.5}
header,section,article {background:white; border:1px solid #d3deeb; border-radius:12px; padding:1.25rem; margin-bottom:1rem}
h1,h2,h3 {line-height:1.2; overflow-wrap:anywhere}
h1 {color:#112e50}
.warning {border-left:5px solid #a56400; padding-left:1rem; color:#784400}
.grid {display:grid; grid-template-columns:repeat(auto-fit,minmax(12rem,1fr)); gap:1rem}
.grid div {padding:1rem; background:#f1f6fb; border-radius:8px}
strong {color:#164b82}
dt {font-weight:600} dd {margin-left:0; margin-bottom:.6rem; overflow-wrap:anywhere}
@media print {body {background:white; padding:0} article {break-inside:avoid}}
</style>
</head>
<body>
<header>
<h1>Cloud Efficiency Engine</h1>
<p>{{if .Imported}}Imported FinOps report (source timestamp){{else}}Offline synthetic FinOps analysis{{end}} &middot; {{.GeneratedAt.UTC.Format "2006-01-02 15:04:05"}} UTC</p>
{{if .Imported}}<p class="warning"><strong>Imported, unverified input.</strong> Displayed estimates and recommendation flags are supplied by the input report, not independently verified. This renderer does not calculate savings, validate cloud bills, or execute actions. Billing, attribution, and cluster-level recommendations are not displayed.</p>{{else}}<p class="warning"><strong>Synthetic data and illustrative prices only.</strong> These estimates are not actual cloud bills or realized savings. No actions were executed.</p>{{end}}
<p>Provider: {{if .Context.Provider}}{{.Context.Provider}}{{else}}Not specified{{end}}.</p>
{{if .Namespace}}<p>Namespace: {{.Namespace}}. This is a partial workload inventory, not evidence for cluster capacity reduction.</p>{{else}}<p>No namespace filter reported.</p>{{end}}
</header>
<section>
<h2>Modeled monthly costs (USD)</h2>
<div class="grid">
<div>Current request cost<br><strong>${{printf "%.2f" .Summary.CurrentMonthlyCostUSD}}</strong></div>
<div>Optimized request cost<br><strong>${{printf "%.2f" .Summary.OptimizedMonthlyCostUSD}}</strong></div>
<div>Potential savings<br><strong>${{printf "%.2f" .Summary.PotentialSavingsUSD}} ({{printf "%.2f" .Summary.SavingsPercentage}}%)</strong></div>
</div>
<p>Workloads: {{.Summary.TotalWorkloads}} total; {{.Summary.OptimizableWorkloads}} {{if .Imported}}reported optimizable{{else}}with trusted optimization evidence{{end}}; {{.Summary.AdvisoryOnlyWorkloads}} advisory only; {{.Summary.InsufficientDataWorkloads}} insufficient data.</p>
<p>{{if .Imported}}Recommendation impacts are supplied for inspection and must not be added to the supplied report summary. The renderer does not verify how estimates were calculated.{{else}}Low-confidence exploratory estimates are not included in the optimized scenario. Individual recommendation impacts are shown for inspection and must not be added to the engine's summary.{{end}}</p>
</section>
<section>
<h2>Workload evidence and recommendations</h2>
{{range .Workloads}}
<article>
<h3>{{.Workload.Namespace}} / {{.Workload.Name}}</h3>
<p>{{.Workload.Type}} &middot; {{.Status}} &middot; {{.Workload.Replicas}} replicas</p>
<p>{{if .Workload.ResourceMetricsAreTotals}}Workload totals across observed pods; aggregate metrics do not establish a safe container mutation target.{{else}}Per-replica resource metrics.{{end}}</p>
<dl>
<dt>CPU request / usage (m)</dt><dd>{{.Workload.CPURequestMillicores}} / {{.Workload.CPUUsageMillicores}}</dd>
<dt>Memory request / usage (bytes)</dt><dd>{{.Workload.MemoryRequestBytes}} / {{.Workload.MemoryUsageBytes}}</dd>
<dt>History samples</dt>{{if .History}}<dd>CPU: {{len .History.CPUUsageMillicores}}; memory: {{len .History.MemoryUsageBytes}}</dd>{{else}}<dd>Not available</dd>{{end}}
<dt>Workload cost estimate (USD/month)</dt>{{if .Cost}}<dd>Current ${{printf "%.2f" .Cost.CurrentMonthlyCostUSD}}; potential savings ${{printf "%.2f" .Cost.PotentialSavingsUSD}}</dd>{{else}}<dd>Not available</dd>{{end}}
</dl>
{{range .Recommendations}}
<h4>{{.Rule}}</h4>
<p>{{.Description}}</p>
<dl>
<dt>Confidence / severity</dt><dd>{{.Confidence}} / {{.Severity}}</dd>
<dt>{{if $.Imported}}Reported{{else}}Engine{{end}} actionable flag</dt><dd>{{if .Actionable}}Yes{{else}}No{{end}} (not authorization to execute)</dd>
<dt>Individual estimated impact (USD/month)</dt><dd>{{if and $.Imported (eq .MonthlySavingsUSD 0.0)}}No nonzero impact reported{{else}}${{printf "%.2f" .MonthlySavingsUSD}}{{end}}{{if .SavingsSource}} &middot; {{.SavingsSource}}{{end}}</dd>
</dl>
{{else}}<p>No recommendations reported.</p>{{end}}
</article>
{{else}}<p>No workloads reported.</p>{{end}}
</section>
</body>
</html>
`))
