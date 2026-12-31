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
