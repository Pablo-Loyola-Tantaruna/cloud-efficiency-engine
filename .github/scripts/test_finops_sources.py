"""Generate promtool regressions from the actual shipped queries and scrape config."""
import argparse
import json
from pathlib import Path

import yaml

ROOT = Path(__file__).resolve().parents[2]
DEPLOY = ROOT / "deployments"
SOURCE = "cee_metrics_source"
PATH_SOURCES = {"/metrics": "api", "/metrics/finops": "finops"}
METRICS = {
    "cee_current_monthly_cost_usd": (1500, 109.50, 45.00),
    "cee_optimized_monthly_cost_usd": (300, 30.57, 30.00),
    "cee_potential_savings_usd": (1200, 78.93, 15.00),
    "cee_savings_percentage": (80, 72.08, 33.33),
}
COST_TITLES = {
    "Current Monthly Cost": "cee_current_monthly_cost_usd",
    "Optimized Monthly Cost": "cee_optimized_monthly_cost_usd",
    "Potential Monthly Savings": "cee_potential_savings_usd",
    "Monthly Savings Opportunity": "cee_potential_savings_usd",
}


def read_yaml(path):
    with path.open(encoding="utf-8") as handle:
        return list(yaml.safe_load_all(handle))


def verify_scrape_config(rendered):
    config = read_yaml(DEPLOY / "prometheus/prometheus.yml")[0]
    jobs = {job.get("metrics_path"): job for job in config["scrape_configs"]}
    for path, source in PATH_SOURCES.items():
        labels = jobs[path]["static_configs"][0]["labels"]
        assert labels[SOURCE] == source, f"Incorrect scrape source for {path}"

    manifests = read_yaml(DEPLOY / "kubernetes/servicemonitor.yml") + rendered
    monitors = [doc for doc in manifests if doc and doc.get("kind") == "ServiceMonitor"]
    assert len(monitors) == 2, "Both raw Kubernetes and Helm monitors are required"
    for monitor in monitors:
        endpoints = {endpoint["path"]: endpoint for endpoint in monitor["spec"]["endpoints"]}
        for path, source in PATH_SOURCES.items():
            labels = {entry["targetLabel"]: entry["replacement"] for entry in endpoints[path]["relabelings"]}
            assert labels[SOURCE] == source, f"Incorrect ServiceMonitor source for {path}"
        assert endpoints["/metrics/finops"]["honorLabels"] is True, "Preserve analyzed namespace"


def sample(labels, value):
    return {"labels": labels, "value": value}


def query_test(expr, expected):
    return {"expr": expr, "eval_time": "0m", "exp_samples": expected}


def namespace_samples(metric, raw):
    _, payments, orders = METRICS[metric]
    prefix = f'__name__="{metric}",{SOURCE}="finops",' if raw else ""
    return [
        sample("{" + prefix + 'namespace="payments"}', payments),
        sample("{" + prefix + 'namespace="orders"}', orders),
    ]


def read_dashboards():
    for path in ("dashboard-configmap.yml", "dashboard-cloud-efficiency.yml"):
        doc = read_yaml(DEPLOY / "kubernetes/grafana" / path)[0]
        yield json.loads(next(iter(doc["data"].values())))
    path = DEPLOY / "observability/grafana/dashboards/finops-overview.json"
    yield json.loads(path.read_text(encoding="utf-8"))


def dashboard_tests():
    tests = []
    for dashboard in read_dashboards():
        for panel in dashboard["panels"]:
            for target in panel.get("targets", []):
                expr = target["expr"]
                title = panel["title"]
                if title in COST_TITLES:
                    _, payments, orders = METRICS[COST_TITLES[title]]
                    tests.append(query_test(expr, [sample("{}", payments + orders)]))
                elif title == "Potential Savings by Namespace":
                    tests.append(query_test(expr, namespace_samples("cee_potential_savings_usd", True)))
                elif title == "Savings Percentage by Namespace":
                    tests.append(query_test(expr, namespace_samples("cee_savings_percentage", True)))
                elif title == "Potential monthly savings":
                    tests.append(query_test(expr, namespace_samples("cee_potential_savings_usd", False)))
    assert len(tests) == 10, "Expected all ten monetary dashboard queries"
    return tests


def business_rule_tests(rendered):
    manifests = rendered[:]
    for path in ("prometheus-rules.yml", "prometheus-alerts.yml"):
        manifests += read_yaml(DEPLOY / "kubernetes" / path)
    tests = []
    for doc in manifests:
        if not doc or doc.get("kind") != "PrometheusRule":
            continue
        for group in doc["spec"]["groups"]:
            for rule in group["rules"]:
                if rule.get("record") == "cee:monthly_savings_percentage":
                    expected = sample("{}", (78.93 + 15) / (109.50 + 45) * 100)
                    tests.append(query_test(rule["expr"], [expected]))
                elif rule.get("alert") in ("CloudEfficiencyHighSavingsOpportunity", "CloudEfficiencyCriticalSavingsOpportunity"):
                    # Manual savings exceed the threshold; scheduled savings do not.
                    tests.append(query_test(rule["expr"], []))
    assert len(tests) == 5, "Both recording rules and all three savings alerts must be covered"
    return tests


def input_series():
    series = []
    for metric, values in METRICS.items():
        for (source, namespace), value in zip(
            (("api", "cloud-efficiency-engine"), ("finops", "payments"), ("finops", "orders")),
            values,
            strict=True,
        ):
            series.append({
                "series": f'{metric}{{{SOURCE}="{source}",namespace="{namespace}"}}',
                "values": str(value),
            })
    return series


def no_scheduled_data_tests(tests):
    # Manual or historical unlabelled data must never be a scheduler fallback.
    series = [entry for entry in input_series() if f'{SOURCE}="api"' in entry["series"]]
    series.append({"series": "cee_potential_savings_usd", "values": "9000"})
    return {"interval": "1m", "input_series": series, "promql_expr_test": [
        query_test(test["expr"], []) for test in tests
    ]}


def positive_scheduled_alert_tests(tests):
    metric = "cee_potential_savings_usd"
    labels = f'{{{SOURCE}="finops",namespace="payments"}}'
    series = [{"series": metric + labels, "values": "6000"}]
    expected = []
    for test in tests:
        expr = test["expr"].strip()
        if ">=" not in expr:
            continue
        # Aggregated Helm alerts drop the series labels; raw namespace alerts keep them.
        result_labels = "{}" if expr.startswith("sum(") else (
            f'{{__name__="{metric}",{SOURCE}="finops",namespace="payments"}}'
        )
        expected.append(query_test(expr, [sample(result_labels, 6000)]))
    assert len(expected) == 3
    return {"interval": "1m", "input_series": series, "promql_expr_test": expected}


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--helm-rendered", required=True, type=Path)
    args = parser.parse_args()
    rendered = read_yaml(args.helm_rendered)
    verify_scrape_config(rendered)
    tests = dashboard_tests() + business_rule_tests(rendered)
    print(json.dumps({
        "tests": [
            {"interval": "1m", "input_series": input_series(), "promql_expr_test": tests},
            no_scheduled_data_tests(tests),
            positive_scheduled_alert_tests(tests),
        ]
    }))


if __name__ == "__main__":
    main()
