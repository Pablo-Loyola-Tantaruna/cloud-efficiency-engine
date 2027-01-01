"""Test controller-owned Deployment attribution in every bundled workload rule source."""
import argparse
import json
from pathlib import Path

from test_finops_sources import DEPLOY, read_yaml, sample

CPU_REQUEST = "cee_workload_cpu_request_millicores"
CPU_USAGE = "cee_workload_cpu_usage_millicores"
MEMORY_REQUEST = "cee_workload_memory_request_bytes"
MEMORY_USAGE = "cee_workload_memory_usage_bytes"
REPLICAS = "cee_workload_replicas"
RESOURCES = (CPU_REQUEST, CPU_USAGE, MEMORY_REQUEST, MEMORY_USAGE)
OWNERS = ("cee_workload_pod_owner", "cee:pod_workload:owner")


def extract_groups(groups):
    result = []
    for group in groups:
        rules = [rule for rule in group["rules"] if rule.get("record") in (*OWNERS, *RESOURCES, REPLICAS)]
        if rules:
            result.append({**group, "rules": rules})
    return result


def manifest_groups(documents):
    return [group for doc in documents if doc and doc.get("kind") == "PrometheusRule"
            for group in doc["spec"]["groups"]]


def input_series(metric, values, labels):
    label_text = ",".join(f'{name}="{value}"' for name, value in labels.items())
    return {"series": f"{metric}{{{label_text}}}", "values": values}


def pod_owner(namespace, pod, replica_set, controller, instance="ksm-a"):
    labels = {"namespace": namespace, "pod": pod, "owner_kind": "ReplicaSet",
              "owner_name": replica_set, "instance": instance}
    if controller is not None:
        labels["owner_is_controller"] = controller
    return input_series("kube_pod_owner", "1+0x6", labels)


def replica_owner(namespace, replica_set, workload, controller, instance="ksm-a"):
    labels = {"namespace": namespace, "replicaset": replica_set, "owner_kind": "Deployment",
              "owner_name": workload, "instance": instance}
    if controller is not None:
        labels["owner_is_controller"] = controller
    return input_series("kube_replicaset_owner", "1+0x6", labels)


def pod_resources(namespace, pod, cpu, cpu_rate, memory, used):
    labels = {"namespace": namespace, "pod": pod, "container": "app"}
    return [
        input_series("kube_pod_container_resource_requests", f"{cpu}+0x6", {**labels, "resource": "cpu", "unit": "core"}),
        input_series("container_cpu_usage_seconds_total", f"0+{cpu_rate * 60}x6", {**labels, "image": "demo"}),
        input_series("kube_pod_container_resource_requests", f"{memory}+0x6", {**labels, "resource": "memory", "unit": "byte"}),
        input_series("container_memory_working_set_bytes", f"{used}+0x6", {**labels, "image": "demo"}),
    ]


def query(metric, expected):
    return {"expr": metric, "eval_time": "5m", "exp_samples": expected}


def resource_sample(metric, namespace, workload, value):
    return sample(f'{{__name__="{metric}",namespace="{namespace}",workload="{workload}"}}', value)


def controller_fixture(owner_metric):
    # A non-controller owner reference is not management ownership. Duplicate
    # observations of the same true controller from multiple scrapes collapse.
    # The identical pod and ReplicaSet names in another namespace are independent.
    inputs = [
        pod_owner("payments", "p", "rs", "true"),
        pod_owner("payments", "p", "rs", "true", "ksm-b"),
        pod_owner("payments", "p", "other-rs", "false"),
        replica_owner("payments", "rs", "api", "true"),
        replica_owner("payments", "rs", "api", "true", "ksm-b"),
        replica_owner("payments", "rs", "noncontroller", "false"),
        replica_owner("payments", "other-rs", "other", "true"),
        pod_owner("orders", "p", "rs", "true"),
        replica_owner("orders", "rs", "api", "true"),
        *pod_resources("payments", "p", 0.25, 0.1, 268435456, 134217728),
        *pod_resources("orders", "p", 0.5, 0.2, 536870912, 268435456),
    ]
    owner_expected = [sample(f'{{__name__="{owner_metric}",namespace="{ns}",pod="p",workload="api"}}', 1)
                      for ns in ("orders", "payments")]
    resource_values = ((250, 500), (100, 200), (268435456, 536870912), (134217728, 268435456))
    tests = [query(owner_metric, owner_expected)]
    for metric, (payments, orders) in zip(RESOURCES, resource_values, strict=True):
        tests.append(query(metric, [resource_sample(metric, "payments", "api", payments),
                                    resource_sample(metric, "orders", "api", orders)]))
    return {"interval": "1m", "input_series": inputs, "promql_expr_test": tests}


def noncontroller_fixture(owner_metric):
    inputs = [
        pod_owner("a", "p", "rs", "false"), replica_owner("a", "rs", "api", "true"),
        pod_owner("b", "p", "rs", "true"), replica_owner("b", "rs", "api", "false"),
        pod_owner("c", "p", "rs", None), replica_owner("c", "rs", "api", "true"),
        pod_owner("d", "p", "rs", "true"), replica_owner("d", "rs", "api", None),
    ]
    for namespace in ("a", "b", "c", "d"):
        inputs.extend(pod_resources(namespace, "p", 0.25, 0.1, 268435456, 134217728))
    return {"interval": "1m", "input_series": inputs,
            "promql_expr_test": [query(metric, []) for metric in (owner_metric, *RESOURCES)]}


def terminal_pods_fixture(owner_metric):
    # Positive terminal status excludes a pod; zero or missing phase does not.
    pods = [("payments", "running", "Running"),
            ("payments", "pending", "Pending"),
            ("payments", "unknown", "Unknown"),
            ("payments", "missing", None),
            ("payments", "failed", "Failed"),
            ("payments", "succeeded", "Succeeded"),
            ("orders", "failed", "Running"),
            ("retired", "p", "Succeeded")]
    inputs = []
    replicas = {"payments": 2, "orders": 1, "retired": 0}
    for namespace, count in replicas.items():
        inputs.extend([replica_owner(namespace, "rs", "api", "true"),
                       input_series("kube_deployment_spec_replicas", f"{count}+0x6",
                                    {"namespace": namespace, "deployment": "api"})])
    for namespace, pod, phase in pods:
        inputs.append(pod_owner(namespace, pod, "rs", "true"))
        inputs.extend(pod_resources(namespace, pod, 0.25, 0.1, 268435456, 134217728))
        if phase is not None:
            for candidate in ("Failed", "Succeeded", "Running", "Pending", "Unknown"):
                inputs.append(input_series("kube_pod_status_phase", f"{int(phase == candidate)}+0x6",
                                           {"namespace": namespace, "pod": pod, "phase": candidate}))
    eligible = [(ns, pod) for ns, pod, phase in pods if phase not in ("Failed", "Succeeded")]
    owner_expected = [sample(f'{{__name__="{owner_metric}",namespace="{ns}",pod="{pod}",workload="api"}}', 1)
                      for ns, pod in eligible]
    tests = [query(owner_metric, owner_expected)]
    for metric, value in zip(RESOURCES, (250, 100, 268435456, 134217728), strict=True):
        tests.append(query(metric, [resource_sample(metric, "payments", "api", 4 * value),
                                    resource_sample(metric, "orders", "api", value)]))
    tests.append(query(REPLICAS, [sample(f'{{__name__="{REPLICAS}",deployment="api",namespace="{ns}",workload="api"}}', count)
                                 for ns, count in replicas.items()]))
    return {"interval": "1m", "input_series": inputs, "promql_expr_test": tests}


def terminal_transition_fixture(owner_metric):
    # A previously running pod counts before its phase changes, then disappears
    # from workload resource totals even when retained CPU and memory samples exist.
    namespace, pod = "transition", "p"
    inputs = [pod_owner(namespace, pod, "rs", "true"),
              replica_owner(namespace, "rs", "api", "true"),
              *pod_resources(namespace, pod, 0.25, 0.1, 268435456, 134217728),
              input_series("kube_pod_status_phase", "1 1 1 1 1 1 0",
                           {"namespace": namespace, "pod": pod, "phase": "Running"}),
              input_series("kube_pod_status_phase", "0 0 0 0 0 0 1",
                           {"namespace": namespace, "pod": pod, "phase": "Failed"})]
    metrics = [(owner_metric, sample(f'{{__name__="{owner_metric}",namespace="{namespace}",pod="{pod}",workload="api"}}', 1))]
    metrics.extend((metric, resource_sample(metric, namespace, "api", value))
                   for metric, value in zip(RESOURCES, (250, 100, 268435456, 134217728), strict=True))
    tests = [{"expr": metric, "eval_time": "5m", "exp_samples": [expected]}
             for metric, expected in metrics]
    tests.extend({"expr": metric, "eval_time": "6m", "exp_samples": []}
                 for metric, _ in metrics)
    return {"interval": "1m", "input_series": inputs, "promql_expr_test": tests}


def write_fixture(output, name, groups):
    groups = extract_groups(groups)
    records = [rule["record"] for group in groups for rule in group["rules"]]
    owner_metric = next(metric for metric in OWNERS if metric in records)
    assert sorted(records) == sorted([owner_metric, *RESOURCES, REPLICAS]), (name, records)
    filename = f"{name}-workload-rules.json"
    (output / filename).write_text(json.dumps({"groups": groups}), encoding="utf-8")
    tests = {"rule_files": [filename], "evaluation_interval": "30s",
             "tests": [controller_fixture(owner_metric), noncontroller_fixture(owner_metric),
                       terminal_pods_fixture(owner_metric), terminal_transition_fixture(owner_metric)]}
    (output / f"{name}-workload-tests.json").write_text(json.dumps(tests), encoding="utf-8")


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--helm-rendered", required=True, type=Path)
    parser.add_argument("--output-dir", required=True, type=Path)
    args = parser.parse_args()
    args.output_dir.mkdir(parents=True, exist_ok=True)
    sources = {
        "kubernetes": manifest_groups(read_yaml(DEPLOY / "kubernetes/prometheus-rules.yml")),
        "helm": manifest_groups(read_yaml(args.helm_rendered)),
        "docker": read_yaml(DEPLOY / "prometheus/recording-rules.yml")[0]["groups"],
        "monitoring": read_yaml(DEPLOY / "helm/monitoring/values.yml")[0]["additionalPrometheusRulesMap"]["cloud-efficiency-engine"]["groups"],
    }
    for name, groups in sources.items():
        write_fixture(args.output_dir, name, groups)


if __name__ == "__main__":
    main()
