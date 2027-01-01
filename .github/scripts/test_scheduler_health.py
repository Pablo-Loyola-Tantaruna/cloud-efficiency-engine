"""Generate promtool tests for the shipped scheduler rules and dashboard units."""
import argparse
import json
from pathlib import Path

from test_finops_sources import DEPLOY, read_dashboards, read_yaml, sample

STALE = "cee:analysis_stale"
SUCCESS_RATE = "cee:analysis_success_rate"
FAILURE_RATE = "cee:analysis_failure_rate"
HTTP_ERROR_RATE = "cee:http_error_rate"
RECORDINGS = (STALE, SUCCESS_RATE, FAILURE_RATE, HTTP_ERROR_RATE)
STALE_ALERT = "CloudEfficiencyAnalysisStale"
NEVER_ALERT = "CloudEfficiencyNoSuccessfulAnalysis"
DURATION = "30s"
SOURCE = 'cee_metrics_source="finops"'


def selected_groups(manifests):
    groups = []
    for doc in manifests:
        if not doc or doc.get("kind") != "PrometheusRule":
            continue
        for group in doc["spec"]["groups"]:
            rules = [rule for rule in group["rules"] if rule.get("record") in RECORDINGS
                     or rule.get("alert") in (STALE_ALERT, NEVER_ALERT)]
            if rules:
                groups.append({**group, "rules": rules})
    groups.sort(key=lambda group: "record" not in group["rules"][0])
    names = [rule.get("record", rule.get("alert")) for group in groups for rule in group["rules"]]
    assert sorted(names) == sorted([*RECORDINGS, STALE_ALERT, NEVER_ALERT]), names
    return groups


def series(metric, namespace, values):
    return {"series": f'{metric}{{{SOURCE},namespace="{namespace}"}}', "values": values}


def timestamp_labels(namespace):
    return f'{{__name__="{STALE}",{SOURCE},namespace="{namespace}"}}'


def query(expr, time, expected):
    return {"expr": expr, "eval_time": time, "exp_samples": expected}


def alert_test(rule, time, namespaces):
    return {
        "eval_time": time,
        "alertname": rule["alert"],
        "exp_alerts": [
            {
                "exp_labels": {"cee_metrics_source": "finops", "namespace": namespace, **rule["labels"]},
                "exp_annotations": rule["annotations"],
            }
            for namespace in namespaces
        ],
    }


def scheduler_fixture(groups):
    alerts = {rule["alert"]: rule for group in groups for rule in group["rules"] if "alert" in rule}
    # Last success at t=60s; at t=61m the age is exactly 3600s. Recent
    # namespace gets another success at 60m. Never and explicit zero have
    # attempted but not succeeded; recovered succeeds before the 15m grace.
    return {
        "interval": "1m",
        "input_series": [
            series("cee_scheduler_last_success_timestamp", "old", "60+0x80"),
            series("cee_scheduler_last_success_timestamp", "recent", "60+0x59 3600+0x20"),
            series("cee_scheduler_runs_total", "old", "1+0x80"),
            series("cee_scheduler_success_total", "old", "1+0x80"),
            series("cee_scheduler_runs_total", "recent", "1+0x59 2+0x20"),
            series("cee_scheduler_success_total", "recent", "1+0x59 2+0x20"),
            series("cee_scheduler_runs_total", "never", "1+0x80"),
            series("cee_scheduler_runs_total", "explicit-zero", "1+0x80"),
            series("cee_scheduler_success_total", "explicit-zero", "0+0x80"),
            series("cee_scheduler_runs_total", "recovered", "1+0x4 2+0x75"),
            series("cee_scheduler_success_total", "recovered", "0+0x4 1+0x75"),
        ],
        "promql_expr_test": [
            query(STALE, "61m", [sample(timestamp_labels("old"), 0), sample(timestamp_labels("recent"), 0)]),
            query(STALE, "62m", [sample(timestamp_labels("old"), 1), sample(timestamp_labels("recent"), 0)]),
        ],
        "alert_rule_test": [
            alert_test(alerts[STALE_ALERT], "61m", []),
            alert_test(alerts[STALE_ALERT], "71m", []),
            alert_test(alerts[STALE_ALERT], "72m", ["old"]),
            alert_test(alerts[NEVER_ALERT], "14m", []),
            alert_test(alerts[NEVER_ALERT], "15m", ["never", "explicit-zero"]),
            alert_test(alerts[NEVER_ALERT], "72m", ["never", "explicit-zero"]),
        ],
    }


def missing_scheduler_fixture(groups):
    alerts = {rule["alert"]: rule for group in groups for rule in group["rules"] if "alert" in rule}
    return {"interval": "1m", "input_series": [],
            "promql_expr_test": [query(STALE, "90m", [])],
            "alert_rule_test": [alert_test(alerts[name], "90m", []) for name in (STALE_ALERT, NEVER_ALERT)]}


def dashboard_fixture():
    metrics = {"Analysis Success Rate": ("cee:analysis_success_rate", 75),
               "Scheduler Success Rate": ("cee:analysis_success_rate", 75),
               "HTTP Error Rate": ("cee:http_error_rate", 2)}
    tests = []
    for dashboard in read_dashboards():
        for panel in dashboard["panels"]:
            title = panel["title"]
            if title not in metrics:
                continue
            metric, value = metrics[title]
            assert panel["fieldConfig"]["defaults"]["unit"] == "percent"
            tests.extend(query(target["expr"], "0m", [sample(f'{{__name__="{metric}"}}', value)])
                         for target in panel["targets"])
    assert len(tests) == 4, "Both Kubernetes dashboards must display the recorded percentages"
    return {"interval": "1m", "input_series": [
        {"series": "cee:analysis_success_rate", "values": "75"},
        {"series": "cee:http_error_rate", "values": "2"},
    ], "promql_expr_test": tests}


def ratio_sample(metric, value):
    return [] if value is None else [sample(f'{{__name__="{metric}"}}', value)]


def scheduler_ratio_fixtures():
    # The counter vec creates each outcome only when observed. A missing
    # outcome is zero only with evidence of completed runs.
    cases = [
        ([series("cee_scheduler_runs_total", "a", "5"),
          series("cee_scheduler_success_total", "a", "5")], 100, 0),
        ([series("cee_scheduler_runs_total", "a", "3"),
          series("cee_scheduler_failure_total", "a", "3")], 0, 100),
        ([series("cee_scheduler_runs_total", "a", "3"),
          series("cee_scheduler_success_total", "a", "3"),
          series("cee_scheduler_runs_total", "b", "1"),
          series("cee_scheduler_failure_total", "b", "1")], 75, 25),
        ([series("cee_scheduler_runs_total", "a", "0"),
          series("cee_scheduler_success_total", "a", "0"),
          series("cee_scheduler_failure_total", "a", "0")], None, None),
        ([], None, None),
    ]
    return [{"interval": "1m", "input_series": inputs, "promql_expr_test": [
        query(SUCCESS_RATE, "0m", ratio_sample(SUCCESS_RATE, success)),
        query(FAILURE_RATE, "0m", ratio_sample(FAILURE_RATE, failure)),
    ]} for inputs, success, failure in cases]


def http_counter(status, values):
    return {"series": f'cee_http_requests_total{{cee_metrics_source="api",status="{status}",method="GET",path="/health"}}',
            "values": values}


def http_ratio_fixtures():
    cases = [
        ([http_counter("200", "0+60x5")], 0),
        ([http_counter("404", "0+60x5")], 0),
        ([http_counter("200", "0+48x5"), http_counter("500", "0+12x5")], 20),
        ([http_counter("500", "0+60x5")], 100),
        ([http_counter("200", "100+0x5"), http_counter("500", "2+0x5")], None),
        ([http_counter("200", "0+60x5"), http_counter("500", "_ _ _ _ _ 1")], None),
        ([http_counter("200", "0+48x5"), http_counter("500", "0+12x5"),
          http_counter("503", "_ _ _ _ _ 1")], None),
        ([http_counter("500", "0+60x5"), http_counter("200", "_ _ _ _ _ 1")], None),
        ([http_counter("200", "_ _ _ _ _ 1")], None),
        ([], None),
    ]
    return [{"interval": "1m", "input_series": inputs, "promql_expr_test": [
        query(HTTP_ERROR_RATE, "5m", ratio_sample(HTTP_ERROR_RATE, expected)),
    ]} for inputs, expected in cases]


def write_fixture(output, name, manifests):
    groups = selected_groups(manifests)
    rules_name = f"{name}-scheduler-rules.json"
    (output / rules_name).write_text(json.dumps({"groups": groups}), encoding="utf-8")
    tests = {"rule_files": [rules_name], "evaluation_interval": DURATION,
             "group_eval_order": [group["name"] for group in groups],
             "tests": [scheduler_fixture(groups), missing_scheduler_fixture(groups), dashboard_fixture(),
                       *scheduler_ratio_fixtures(), *http_ratio_fixtures()]}
    (output / f"{name}-scheduler-tests.json").write_text(json.dumps(tests), encoding="utf-8")


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--helm-rendered", required=True, type=Path)
    parser.add_argument("--output-dir", required=True, type=Path)
    args = parser.parse_args()
    args.output_dir.mkdir(parents=True, exist_ok=True)
    raw = read_yaml(DEPLOY / "kubernetes/prometheus-rules.yml")
    raw += read_yaml(DEPLOY / "kubernetes/prometheus-alerts.yml")
    write_fixture(args.output_dir, "kubernetes", raw)
    write_fixture(args.output_dir, "helm", read_yaml(args.helm_rendered))


if __name__ == "__main__":
    main()
