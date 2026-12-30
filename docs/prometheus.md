docker-compose
→ recording-rules.yml

Kubernetes + kube-prometheus-stack
→ cloud-efficiency-engine-rules.yml

## Resource measurement scope

The bundled `cee_workload_*_request_*` and usage recording rules sum over the
observed pods for each workload. `cee_workload_replicas` reports desired
deployment replicas separately; replica counts may differ from observed pods
during rolling updates and scale-down.

Prometheus-backed workload metrics and their resource recommendations expose
`resourceMetricsAreTotals: true`. Cost estimates use these totals once, with no
additional replica multiplier. Other providers supplying per-replica values
retain the existing multiplier. A workload-total recommendation can inform
cost/capacity review, but cannot be turned directly into a single-container
resource action; that requires verified container-level values.
