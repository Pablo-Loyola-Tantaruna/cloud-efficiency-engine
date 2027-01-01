"""Exercise the three alert definitions previously absent from the Helm chart."""
import argparse
import json
from pathlib import Path

from test_finops_sources import DEPLOY, read_yaml
from test_scheduler_health import DURATION, HTTP_ERROR_RATE, http_counter, series

CRITICAL = "CloudEfficiencyCriticalSavingsOpportunity"
HTTP = "CloudEfficiencyHighHTTPErrorRate"
COVERAGE = "CloudEfficiencyLowOptimizationCoverage"
COVERAGE_RECORD = "cee:optimization_coverage_percentage"
RESTORED = (CRITICAL, HTTP, COVERAGE)


def groups_from(manifests):
    groups = []
    for doc in manifests:
        if not doc or doc.get("kind") != "PrometheusRule":
            continue
        for group in doc["spec"]["groups"]:
            rules = [rule for rule in group["rules"] if "alert" in rule or
                     rule.get("record") in (HTTP_ERROR_RATE, COVERAGE_RECORD)]
            if rules:
                groups.append({**group, "rules": rules})
    return sorted(groups, key=lambda group: "record" not in group["rules"][0])


def alerts_from(groups):
    return {rule["alert"]: rule for group in groups for rule in group["rules"] if "alert" in rule}


def expectation(rule, time, labels=()):
    return {"eval_time": time, "alertname": rule["alert"], "exp_alerts": [
        {"exp_labels": {**extra, **rule["labels"]}, "exp_annotations": rule["annotations"]}
        for extra in labels
    ]}


def critical_fixture(alerts):
    rule = alerts[CRITICAL]
    return {"interval": "30s", "input_series": [
        series("cee_potential_savings_usd", "payments", "5000+0x20 4999+0x10"),
        series("cee_potential_savings_usd", "orders", "4999+0x31"),
        {"series": 'cee_potential_savings_usd{cee_metrics_source="api",namespace="manual"}',
         "values": "9000+0x31"},
    ], "alert_rule_test": [
        expectation(rule, "9m30s"),
        expectation(rule, "10m", [{"cee_metrics_source": "finops", "namespace": "payments"}]),
        expectation(rule, "10m30s"),
    ]}


def http_fixtures(alerts):
    rule = alerts[HTTP]
    return [
        {"interval": "1m", "input_series": [http_counter("200", "0+48x10"),
                                                http_counter("500", "0+12x10")],
         "alert_rule_test": [expectation(rule, "5m30s"), expectation(rule, "6m", [{}])]},
        {"interval": "1m", "input_series": [http_counter("200", "0+57x10"),
                                                http_counter("500", "0+3x10")],
         "alert_rule_test": [expectation(rule, "10m")]},
        {"interval": "1m", "input_series": [http_counter("200", "0+60x10")],
         "alert_rule_test": [expectation(rule, "10m")]},
    ]


def coverage_fixture(alerts, count, optimizable):
    rule = alerts[COVERAGE]
    inputs = [series("cee_workload_count", "payments", f"{count}+0x31")]
    inputs.extend({"series": f'cee_workload_optimizable{{cee_metrics_source="finops",namespace="payments",workload="w{i}"}}',
                   "values": f"{int(i < optimizable)}+0x31"} for i in range(count))
    return {"interval": "1m", "input_series": inputs, "alert_rule_test": [
        expectation(rule, "29m30s"),
        expectation(rule, "30m", [{}] if 100 * optimizable / count < 5 else []),
    ]}


def write_fixture(output, name, groups, alerts):
    rules_file = f"{name}-alert-rules.json"
    (output / rules_file).write_text(json.dumps({"groups": groups}), encoding="utf-8")
    missing = {"interval": "1m", "input_series": [],
               "alert_rule_test": [expectation(alerts[name], "35m") for name in RESTORED]}
    fixtures = [critical_fixture(alerts), *http_fixtures(alerts),
                coverage_fixture(alerts, 25, 1), coverage_fixture(alerts, 20, 1),
                coverage_fixture(alerts, 1, 0), missing]
    tests = {"rule_files": [rules_file], "evaluation_interval": DURATION,
             "group_eval_order": [group["name"] for group in groups], "tests": fixtures}
    (output / f"{name}-alert-tests.json").write_text(json.dumps(tests), encoding="utf-8")


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--helm-rendered", required=True, type=Path)
    parser.add_argument("--output-dir", required=True, type=Path)
    args = parser.parse_args()
    args.output_dir.mkdir(parents=True, exist_ok=True)
    raw = groups_from(read_yaml(DEPLOY / "kubernetes/prometheus-rules.yml") +
                      read_yaml(DEPLOY / "kubernetes/prometheus-alerts.yml"))
    helm = groups_from(read_yaml(args.helm_rendered))
    raw_alerts, helm_alerts = alerts_from(raw), alerts_from(helm)
    write_fixture(args.output_dir, "kubernetes", raw, raw_alerts)
    write_fixture(args.output_dir, "helm", helm, raw_alerts)
    assert raw_alerts.keys() == helm_alerts.keys(), f"Missing alerts: {raw_alerts.keys() - helm_alerts.keys()}"
    for name in RESTORED:
        assert raw_alerts[name] == helm_alerts[name], f"Alert {name} differs between deployment methods"


if __name__ == "__main__":
    main()
