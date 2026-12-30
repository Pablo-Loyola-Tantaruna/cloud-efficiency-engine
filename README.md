# Cloud Efficiency Engine

A Go-based personal prototype for reviewing the resource efficiency of Kubernetes workloads. It explores how resource requests, observed usage and pricing inputs can inform cost estimates and rightsizing recommendations. It is a work in progress, not a production FinOps product.

> **Looking for the full implementation?** The [`develop` branch](https://github.com/Pablo-Loyola-Tantaruna/cloud-efficiency-engine/tree/develop) contains the modular application, Go module, tests, OpenAPI configuration, demo environment and deployment manifests. The default `master` branch currently contains a smaller snapshot of internal components and is not a standalone buildable checkout.

## Explore the implementation

| Component | What to look at |
| --- | --- |
| Resource cost model | [Cost calculator and tests](https://github.com/Pablo-Loyola-Tantaruna/cloud-efficiency-engine/tree/develop/internal/cost) |
| Workload analysis and recommendations | [Analysis engine](https://github.com/Pablo-Loyola-Tantaruna/cloud-efficiency-engine/tree/develop/internal/analysis) and [rightsizing design](https://github.com/Pablo-Loyola-Tantaruna/cloud-efficiency-engine/blob/develop/docs/rightsizing.md) |
| Provider boundaries | [Cloud provider integration design](https://github.com/Pablo-Loyola-Tantaruna/cloud-efficiency-engine/blob/develop/docs/providers.md) |
| Observability | [Prometheus and observability code](https://github.com/Pablo-Loyola-Tantaruna/cloud-efficiency-engine/tree/develop/internal/observability) and [observability guide](https://github.com/Pablo-Loyola-Tantaruna/cloud-efficiency-engine/blob/develop/docs/observability.md) |
| API and deployment | [API specification](https://github.com/Pablo-Loyola-Tantaruna/cloud-efficiency-engine/blob/develop/api/openapi.yml), [architecture notes](https://github.com/Pablo-Loyola-Tantaruna/cloud-efficiency-engine/blob/develop/docs/architecture.md) and [local demo guide](https://github.com/Pablo-Loyola-Tantaruna/cloud-efficiency-engine/blob/develop/docs/demo-environment.md) |

## Try the synthetic demo

The [synthetic FinOps demo](https://github.com/Pablo-Loyola-Tantaruna/cloud-efficiency-engine/blob/develop/docs/synthetic-demo.md) on `develop` exercises the Prometheus adapter, analysis engine, REST API and metrics handler without a Kubernetes cluster, cloud credentials, Docker or a separate Prometheus installation.

With Go 1.26 and module dependencies available:

```sh
git clone -b develop https://github.com/Pablo-Loyola-Tantaruna/cloud-efficiency-engine.git
cd cloud-efficiency-engine
go run ./cmd/demo > report.json
go run ./cmd/demo -metrics
go test ./cmd/demo
```

The report uses an in-process loopback server and synthetic workload usage and prices. Its estimated potential savings are illustrative, not actual billing savings or carbon accounting. It does not execute remediations or deploy resources.

## Illustrative cost estimate

This is a synthetic example based on the existing [calculator test](https://github.com/Pablo-Loyola-Tantaruna/cloud-efficiency-engine/blob/develop/internal/cost/calculator_test.go). It assumes three replicas running for 730 hours/month, USD 0.04 per CPU core-hour and USD 0.005 per GiB-hour of memory.

| Request per replica | Current | Proposed |
| --- | ---: | ---: |
| CPU | 1,000 mCPU | 500 mCPU |
| Memory | 2 GiB | 1 GiB |
| Estimated monthly resource cost (all replicas) | $109.50 | $54.75 |

The calculator estimates a **$54.75/month** resource cost difference (50%). These prices and requests are fictional test inputs, not a recommendation for a real workload or evidence of actual cloud-bill savings. Changing requests alone does not guarantee a smaller cloud bill; node allocation, pricing and performance requirements must also be considered.

## Local verification

On the development branch, the existing cost and pricing package tests can be exercised with Go 1.26:

```sh
git clone -b develop https://github.com/Pablo-Loyola-Tantaruna/cloud-efficiency-engine.git
cd cloud-efficiency-engine
go test ./internal/cost ./internal/pricing
```

The focused tests and the illustrative calculator case were verified locally on Linux, Go 1.26.12, at development commit `32c3c82`. A complete cloud-connected installation or live billing integration is not claimed.

## License

[Apache License 2.0](LICENSE).
