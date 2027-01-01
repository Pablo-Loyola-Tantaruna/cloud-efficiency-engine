# ☁️ Cloud Efficiency Engine

> Analyze Kubernetes workloads and cloud infrastructure to identify cost, resource efficiency, and reliability optimization opportunities.

[![Go](https://img.shields.io/badge/Go-1.25.5-00ADD8?logo=go)](https://go.dev/)
[![Kubernetes](https://img.shields.io/badge/Kubernetes-Cloud--Native-326CE5?logo=kubernetes)](https://kubernetes.io/)
[![Docker](https://img.shields.io/badge/Docker-Containerized-2496ED?logo=docker)](https://www.docker.com/)
[![Terraform](https://img.shields.io/badge/Terraform-Infrastructure-7B42BC?logo=terraform)](https://www.terraform.io/)
[![License](https://img.shields.io/badge/License-Apache--2.0-blue.svg)](LICENSE)

Cloud Efficiency Engine is an experimental platform designed to analyze
Kubernetes workloads and cloud infrastructure and surface actionable
optimization opportunities.

The goal is simple:

> **Understand where infrastructure resources are being wasted,
> estimate the potential impact, and provide actionable recommendations.**

---

## Try the synthetic demo

Run `go run ./cmd/demo` for an illustrative workload analysis using
synthetic Prometheus data and the existing analysis API. No Kubernetes
cluster or cloud credentials are required. For a shareable offline view, run
`go run ./cmd/demo -html > report.html`. To render a previously saved analysis
without running the fixture or a cloud request, use
`go run ./cmd/demo -from-json < report.json > imported.html`.

See [the synthetic demo guide](docs/synthetic-demo.md) for the report,
metrics, and test commands.

---

## 🎯 Problem

Cloud infrastructure becomes increasingly difficult to optimize as systems grow.

Common problems include:

- Over-provisioned Kubernetes workloads
- CPU and memory requests that don't match actual utilization
- Idle or underutilized resources
- Inefficient workload sizing
- Non-optimized autoscaling configuration
- Development/staging resources running unnecessarily
- Infrastructure that grows faster than observability
- Limited visibility into cost at workload level

Cloud bills provide the final number.

They don't always explain **which workloads are creating the waste or what should be changed**.

Cloud Efficiency Engine aims to bridge that gap.

---

## 🚀 What It Does

The platform analyzes workload and infrastructure data and produces:

- Resource utilization analysis
- Cost estimation
- Optimization opportunities
- Potential savings estimation
- Workload efficiency scoring
- Prioritized recommendations

Historical CPU (P95) and memory (P99) decisions take priority independently when
the series is valid and meets the configured confidence threshold (300 samples
by default), even when no reduction is recommended. Low-utilization snapshots
without sufficient history are low-confidence advisories, never actionable
rightsizing recommendations. A zero snapshot is ambiguous when collection is
missing; measured zero historical samples are valid. A Prometheus range series
containing NaN, infinity, or repeated observation timestamps is unavailable,
without dropping the other resource's valid history. Workload status is
insufficient data if neither resource meets the historical decision threshold.
Potential savings are
modeled opportunities, not realized savings or actual billing. Low-confidence
advisory estimates, whether based on snapshots or sparse historical series,
remain visible on the individual recommendation but do not reduce the modeled
optimized cost or increase aggregate potential savings. Whole-cluster and
node-group rightsizing also retain current requests for resources with only
low or unknown-confidence suggestions; only medium/high-confidence reductions
can reduce modeled demand. Report and namespace counts distinguish workloads
with a medium/high-confidence recommendation (`optimizableWorkloads`) from those with only low/unknown-confidence
recommendations (`advisoryOnlyWorkloads`). The independent
`insufficientDataWorkloads` count tracks missing trustworthy historical decisions.
A workload may warrant investigation without being optimizable; an optimizable
workload does not imply an executable action or actual billed savings.

Workload-level cost attribution uses total CPU and memory requests. For
per-replica inputs, requests are multiplied by the replica count (zero replicas
contribute zero demand); observed totals are used unchanged, regardless of the
desired replica count. These allocations remain estimates, not per-workload
invoices.
Cluster and node-group capacity models use the same total demand convention
after applying trusted suggestions. A capacity estimate is omitted when a workload
has an invalid replica count or its scaled request totals overflow.

Example:

```text
┌─────────────────────────────────────────┐
│       Cloud Efficiency Report           │
├─────────────────────────────────────────┤
│                                         │
│ Estimated monthly cost       $1,284     │
│ Potential optimization        $327      │
│ Optimization opportunity      25.4%     │
│                                         │
├─────────────────────────────────────────┤
│ TOP OPPORTUNITIES                       │
│                                         │
│ payments-api                            │
│ CPU request appears over-provisioned    │
│ Estimated impact: $87/month             │
│                                         │
│ worker-service                          │
│ Low resource utilization                │
│ Estimated impact: $64/month             │
│                                         │
│ staging-cluster                         │
│ Idle resources detected                 │
│ Estimated impact: $42/month             │
└─────────────────────────────────────────┘