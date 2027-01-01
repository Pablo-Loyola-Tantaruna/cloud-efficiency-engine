docker-compose
→ recording-rules.yml

Kubernetes + kube-prometheus-stack
→ cloud-efficiency-engine-rules.yml

## Resource measurement scope

The bundled `cee_workload_*_request_*` and usage recording rules sum over the
observed pods for each workload. `cee_workload_replicas` reports desired
deployment replicas separately; replica counts may differ from observed pods
during rolling updates and scale-down.

The bundled Pod → ReplicaSet → Deployment mapping requires controller ownership
at both links (`owner_is_controller="true"` from kube-state-metrics).
Non-controller references and missing controller labels do not establish
workload attribution. Preserve that label in custom metric relabeling. The
bundled rules cover Deployments; StatefulSets and DaemonSets are not included
in these aggregates. Do not interpret them as complete inventory across all
workload kinds.

Pods positively identified as Succeeded or Failed by `kube_pod_status_phase`
are excluded from these resource aggregates. Pending and other nonterminal
pods remain included; missing phase evidence does not imply termination.
Desired replica counts are unchanged.

Prometheus-backed workload metrics and their resource recommendations expose
`resourceMetricsAreTotals: true`. Cost estimates use these totals once, with no
additional replica multiplier. Other providers supplying per-replica values
retain the existing multiplier. A workload-total recommendation can inform
cost/capacity review, but cannot be turned directly into a single-container
resource action; that requires verified container-level values.

### Duplicate workload series

Each workload recording rule must return at most one series for a given
`(namespace, workload)`. If multiple series share that identity within one
instant metric or one historical metric, CEE rejects the analysis rather than
choosing a value by response order or assuming the series can be summed.
Ensure that the queried endpoint supplies a deduplicated, workload-level
aggregate (including when querying overlapping Prometheus sources). Matching
identities across different metrics are expected and are merged normally.

### Instant workload quantity validation

Workload instant measurements must be finite, nonnegative and representable
as signed 64-bit CPU millicores or memory bytes. Valid fractional resource
measurements keep the existing truncation toward zero. Desired replica counts
must be whole nonnegative numbers representable as a Go `int`. Invalid
measurements cause the analysis to fail, rather than publishing a negative
or wrapped resource quantity and a misleading cost estimate. Zero is still
valid; the separate historical decision and data confidence rules are unchanged.

### Historical observation timestamps

A historical resource series must contain at most one observation per source
timestamp, even when repeated observations are not adjacent. A repeated
timestamp cannot supply independent evidence for the confidence threshold.
As with nonfinite readings, CEE excludes the entire affected resource series
rather than selecting a duplicate by response order or counting it again.
Valid history for another resource of the same workload remains available.
