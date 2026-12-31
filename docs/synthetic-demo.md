# Synthetic FinOps demo

Run a complete analysis report locally with no Kubernetes cluster, cloud account,
credentials, Docker, or separately installed Prometheus. From the repository root,
with Go 1.26 and module dependencies available:

```sh
go run ./cmd/demo > report.json
jq '.summary, .topRecommendations' report.json
go run ./cmd/demo -html > report.html
go run ./cmd/demo -metrics
go test ./cmd/demo
```

The demo uses an ephemeral loopback HTTP server to supply Prometheus instant and
range results. It feeds the existing Prometheus adapter, analysis engine, REST
handler (`POST /api/v1/analyze`), and HTTP metrics handler (`GET /metrics`).
Nothing is deployed, and no action plans or remediations are executed. API output
goes to stdout, so the JSON can be saved or piped into another tool. The metrics
option performs the same analysis, then prints its metrics instead of the report.
The `-html` option renders the same analysis report as a self-contained HTML
page with no remote assets or scripts. Open `report.html` locally in a browser
to inspect modeled costs, evidence and recommendations. HTML and metrics are
mutually exclusive; without either flag the default JSON output is unchanged.

## Render a saved analysis without a live analysis

```sh
go run ./cmd/demo -from-json < saved-analysis.json > saved-analysis.html
```

This mode reads one current-format `AnalysisReport` JSON object from standard
input (at most 8 MiB, valid UTF-8), and prints HTML to stdout. It does not
start the synthetic fixture, contact cloud services, recalculate the report,
or execute recommendations. Do not redirect stdout to the source JSON file.
The current API report has no version field. Missing/null required displayed
fields, duplicate keys, case aliases of displayed fields, unknown fields, invalid
scopes or workload counts, and
trailing JSON are rejected before emitting HTML; optional missing cost or
history evidence is explicitly shown as unavailable. Optional scalar fields
must be omitted rather than null, including an absent namespace filter. The renderer checks
structure and basic value ranges, not whether estimates or recommendations are
accurate. Imported data remains unverified and is not presented as synthetic
or as actual cloud billing. Billing, cost attribution, cluster-level
recommendations, and other non-displayed fields are not rendered. Imported
recommendation impact omitted or zero is labeled as no nonzero impact reported.
Do not share an HTML file containing sensitive workload names without reviewing
its contents. No upload or network access is performed by the renderer.

`-from-json` implies HTML (it can also be used with `-html`) and conflicts
with `-metrics`. The existing synthetic commands above are unchanged.

## Synthetic fixture details

The synthetic `synthetic-demo/example-api` deployment has three replicas,
each with 1000m requested CPU and 200m usage, plus 2 GiB requested memory
and 700 MiB usage. The fixture emits the summed workload totals (3000m/600m
CPU and 6 GiB/2100 MiB memory) and constant measurements for 48 hours at
five-minute steps. Its illustrative
prices are USD 0.04/core-hour and USD 0.005/GiB-hour, using 730 hours/month;
the current monthly request-cost estimate is USD 109.50. The engine calculates
recommendations and potential savings from these inputs, not actual cloud bills.
Report timestamps vary per run. The data and prices are deliberately artificial;
do not treat these recommendations as suitable for production.

This example covers workload right-sizing and basic analysis metrics only. It
does not exercise billing connectors, capacity optimization, authentication,
Grafana, persistence, or live remediation. For the multi-component Kind setup,
see [the demo environment](demo-environment.md).
