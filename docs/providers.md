# Multi-cloud Provider Architecture

Cloud Efficiency Engine keeps the analysis core independent from individual cloud SDKs.
Provider-specific implementations are registered through `internal/providers.Registry`.

## Capabilities

Every cloud provider can expose these capabilities:

- Metrics
- Historical metrics
- Pricing
- Billing
- Capacity

The Registry resolves the capabilities for a `domain.AnalysisContext` and returns a single bundle to the analysis engine.

## Providers

| Provider | Metrics | Historical | Pricing | Billing | Capacity |
| --- | --- | --- | --- | --- | --- |
| AWS | supported | supported | supported | supported | supported |
| Kubernetes | supported | supported | supported | optional | supported |
| Azure | contract/adapter layer | contract/adapter layer | contract/adapter layer | contract/adapter layer | adapter layer |
| GCP | contract/adapter layer | contract/adapter layer | contract/adapter layer | contract/adapter layer | adapter layer |

AWS and Kubernetes are the currently exercised integrations. Azure and GCP provide the same provider contracts and registration model; their cloud-specific API clients can be wired independently without changing the analysis engine.

## Adding a provider

A provider should expose a small adapter layer and one registration function:

```text
internal/providers/<provider>/
  provider.go
  registry.go
  metrics.go
  pricing.go
  billing.go
  capacity.go
```

The adapter translates cloud-specific APIs into the internal contracts. The analysis engine must not contain provider-specific branching.

## Cost attribution

Billing returns the actual cost for the requested period. Cost attribution combines that cost with provider capacity and workload metrics. Attribution uses normalized CPU and memory allocations and can report allocated and unallocated cost.

When observed resource requests exceed available cluster capacity, for example
during a rollout or when the metrics and capacity inventories disagree, the
analysis fails instead of presenting an allocation that can exceed the
modeled bill. The check applies to either resource, including namespace-scoped
inventories. A partial inventory below capacity does not establish idle capacity.
The manual analysis endpoint keeps HTTP 500 and the existing `ANALYSIS_FAILED`
code, with a CPU- or memory-specific diagnostic for this mismatch. Verify
pending or rolling-out workloads and the capacity inventory before retrying.
Other unexpected provider errors remain generic to avoid exposing internal
implementation details.

The provider-reported period total remains unchanged in `billing.totalUsd` and
`summary.actualCloudCostUsd`. For comparison to the 730-hour workload cost
model, `summary.monthlyizedCloudCostUsd` (when billing is available) extrapolates
the total using `totalUsd × 730 / (billing.end - billing.start in hours)`.
For unscoped workload inventories with explicitly cluster-scoped billing, `summary.costVarianceUsd` is the monthlyized
total minus the estimated monthly workload cost, rounded to cents. Billing
providers do not receive a namespace filter; for a namespace-scoped analysis
with billing, or a wider/unknown billing scope, the variance is **null**, even when the numeric totals happen to
coincide. The raw bill and monthlyized value remain available, but are not
namespace-specific costs. When billing is unavailable, the monthlyized field
is absent and the legacy zero variance is a placeholder, not measured
agreement. Attribution uses the same 730-hour conversion before presentation rounding. The extrapolation is not itself an invoice or a
realized saving, and a variance can reflect billing scope, timing, estimates,
or resource coverage as well as differences in modeled prices. Inspect
`billing.start`, `billing.end`, and `billing.estimated` for audit evidence.
Invalid billing periods, unsupported currency, or non-finite/negative cost
evidence fail analysis rather than producing a misleading variance.

For node-group rightsizing estimates, a group's positive monthly price takes
precedence over its hourly per-node price. Only when neither price is available
does the report allocate a proportional share of the cluster cost by node count.
That fallback is labeled estimated, never actual or provider-priced. The
group's original pricing evidence remains unchanged in the attribution report.

Billing query scope is reported separately as `billing.scope`: AWS credential-visible
or linked account, Azure subscription (account), or GCP project. None of these
prove that a bill describes one cluster. Absent or unrecognized scope is also
unproven. Only an explicitly cluster-scoped bill can be used as the cluster
monthly cost. Otherwise, CEE preserves an independent positive cluster price
supplied by the capacity provider, if available. The attribution records
`costBasis` as `CLUSTER_BILLING`, `CLUSTER_PRICE` (a separate cluster price,
not a verified invoice), or `UNAVAILABLE`. When unavailable, numeric monetary
allocations and cluster cost are zero placeholders, not measured zero costs.
Physical allocations and capacity mismatch validation remain available.
Neither a whole-cluster recommendation nor a proportional node-group savings
estimate may use an unproven bill. Independently supplied node-group prices
remain usable when the workload inventory is unscoped. Legacy JSON without
comparable cost basis is rendered conservatively with the same rules. Raw
billing totals and monthlyized billing remain available.

AWS Cost Explorer is queried by UTC date, with inclusive start and exclusive
end ([AWS DateInterval](https://docs.aws.amazon.com/aws-cost-management/latest/APIReference/API_DateInterval.html)).
Its report records the actual selected dates at UTC midnight, including the
existing single-day expansion when both input timestamps fall on the same day.
Other providers retain their reported timestamps; no extra day is added during
monthlyization. Billing query dates and raw provider totals are unchanged.
Cost Explorer can paginate a result. CEE rejects paginated responses rather
than reporting the first page as a complete billing total or automatically
issuing additional metered requests. An empty, complete response is distinct
from an incomplete response. See
[GetCostAndUsage](https://docs.aws.amazon.com/aws-cost-management/latest/APIReference/API_GetCostAndUsage.html)
and [Cost Explorer pricing](https://aws.amazon.com/aws-cost-management/aws-cost-explorer/pricing/).
Cost Explorer amounts used in the report must contain finite numeric `AmortizedCost`
values and explicit USD units. Missing, malformed, non-finite, or non-USD rows
fail the entire billing response instead of yielding zero or partial USD costs.
Signed adjustments and explicit zero amounts are preserved; the analysis still
rejects negative net totals before monthlyization. If a time period contains
only a total, CEE records it without inventing a service name; a grouped total
is not counted again. Empty, complete results remain valid. See
[MetricValue](https://docs.aws.amazon.com/aws-cost-management/latest/APIReference/API_MetricValue.html).

When CLOUD_ACCOUNT_ID is explicitly configured for AWS, Cost Explorer filters
by the linked account ID, intersecting any requested service filter. An empty
account ID retains the legacy credential-visible billing scope (which may
include multiple organization accounts). This is an account-level billing
filter, not a region/cluster filter or a tenant-authorization boundary. See
[AWS Filter Expressions](https://docs.aws.amazon.com/aws-cost-management/latest/APIReference/API_Expression.html).

Azure Cost Management billing rejects paginated responses without requesting
additional pages. Nonempty billing rows must have an unambiguous cost column,
an explicit consistent currency code, and a finite numeric amount. Truncated
or invalid rows never produce a partial total; a consistent non-USD result
retains its currency marker without conversion. Empty complete responses,
including HTTP 204, remain valid zero reports. See
[Azure Cost Management Query Usage](https://learn.microsoft.com/en-us/rest/api/cost-management/query/usage?view=rest-cost-management-2025-03-01).

GCP BigQuery billing uses a single parameterized query grouped by the export's
currency and service description. Each period retains the service's actual
exported cost; a missing description is left unknown unless a service was
explicitly requested. The adapter rejects missing or non-USD currencies rather
than returning a misleading partial USD total; an empty query is a valid zero
report. This sums the exported `cost` field before separately reported credits,
not the final invoice total. See the
[GCP billing export schema](https://docs.cloud.google.com/billing/docs/how-to/export-data-bigquery-tables/standard-usage).

## Manual analysis scope

The manual `POST /api/v1/analyze` endpoint uses the same configured cloud
provider, environment, account, region and cluster as the scheduled analysis.
Set these with `CLOUD_PROVIDER`, `ANALYSIS_ENVIRONMENT`, `CLOUD_ACCOUNT_ID`,
`CLOUD_REGION` and `CLOUD_CLUSTER_NAME` when starting the service.
A namespace-only request is sufficient. Optional `provider`, `environment`,
`accountId`, `region` and `clusterName` request fields may confirm those values;
non-empty mismatches return HTTP 400 without invoking the analysis engine.
Deploy separately for different cloud scopes until per-tenant routing is implemented.

A namespace-scoped report records the requested namespace in its top-level
`namespace` field. Workload recommendations and the provider's billing and
capacity attribution remain available, but **cluster and node-group rightsizing
recommendations are not generated from namespace-only evidence**. Omitted
namespaces may consume the remaining capacity. Unallocated cost in attribution
is the share not assigned to the observed workload requests; it is not proof
of idle capacity or an achievable saving. An unscoped analysis can still
produce the existing capacity recommendations when its provider supplies the
complete workload inventory; this endpoint does not accept an unscoped request.
