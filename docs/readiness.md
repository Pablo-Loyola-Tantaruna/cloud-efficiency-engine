# Offline configuration preflight

Before running CEE, check the shape of its deployment configuration without
starting the API, contacting a cluster, initializing cloud SDKs, reading secrets
or taking any action against resources.

```sh
go run ./cmd/preflight
```

The command prints JSON with a `valid` flag and checks labelled `ok`,
`warning`, or `error`. Exit code 0 means the checked configuration has no
errors, 1 means it has errors, and 2 means the report could not be written.
Values are never included in the report.

The defaults match `cmd/api`: Kubernetes provider, development environment,
`cloud-efficiency-engine` namespace, local Prometheus on port 9090 and a
15-minute analysis interval, 168-hour history window and 300-second resolution. For an explicitly scoped cloud preflight use
synthetic values such as:

```sh
CLOUD_PROVIDER=aws CLOUD_ACCOUNT_ID=synthetic-account \
  CLOUD_REGION=synthetic-region CLOUD_CLUSTER_NAME=synthetic-cluster \
  go run ./cmd/preflight
```

For AWS, Azure and GCP, the preflight deliberately requires an explicit account,
region and cluster. Some provider adapters accept partial settings, but an
unconfirmed scope may select broader resources. This is a conservative
configuration check, not a change to runtime provider behavior.
The namespace must be a Kubernetes DNS label. Prometheus must be configured
as an HTTP(S) base URL without embedded credentials, a query or a fragment;
the analysis interval must be positive. Scheduled analysis reads
`ANALYSIS_LOOKBACK_HOURS` (1–720, default 168) and `ANALYSIS_STEP_SECONDS`
(15–3600, default 300). Their integer interval count
`lookbackHours * 3600 / stepSeconds` must not exceed 11000. Invalid nonempty
values fail preflight and API startup before connecting to providers.
The Helm chart maps `analysis.lookbackHours` and `analysis.stepSeconds` to
these settings; manual POST analysis retains its independent JSON defaults.
Disabled authentication requires an explicit `ANALYSIS_ENVIRONMENT` of
`development` or `test`, matching runtime startup. The general default
environment does not authorize disabling authentication. Disabled mode is
always reported as a warning or error.

This report does not establish production readiness. It does not check
credential validity, identity, permissions, tenant isolation, database or
Prometheus availability, or deployment scope propagation. Tenant ownership of
action plans is enforced at runtime; a cloud account or cluster is not a
tenant identifier, and this command does not implement tenant-aware analysis
routing. See [security](security.md) and [provider architecture](providers.md)
for runtime behavior.

Run the synthetic regression tests with `go test ./cmd/preflight`.
