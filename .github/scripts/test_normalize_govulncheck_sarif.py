import copy
import json
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

from normalize_govulncheck_sarif import normalize


def stack(line):
    return {
        "message": {"text": "reachable from caller"},
        "frames": [{"location": {"physicalLocation": {"region": {"startLine": line}}}}],
    }


def report(*runs):
    return {
        "version": "2.1.0",
        "$schema": "https://example.invalid/sarif-schema-2.1.0.json",
        "runs": list(runs),
    }


def run(*results):
    return {"tool": {"driver": {"name": "govulncheck"}}, "results": list(results)}


class NormalizeTest(unittest.TestCase):
    def test_exact_duplicates_only(self):
        first = stack(1)
        reordered = {"frames": first["frames"], "message": first["message"]}
        second = stack(2)
        original = report(run({
            "ruleId": "GO-test",
            "level": "error",
            "message": {"text": "a real finding"},
            "stacks": [first, second, reordered, first, second],
            "locations": [{"id": 5}],
            "properties": {"keep": True},
        }))
        expected = copy.deepcopy(original)
        expected["runs"][0]["results"][0]["stacks"] = [first, second]
        self.assertEqual(normalize(original), expected)

    def test_preserves_distinct_stack_order_and_details(self):
        first = {"frames": [{"location": {"id": 1}}, {"location": {"id": 2}}]}
        second = {"frames": list(reversed(first["frames"]))}
        third = {**first, "message": {"text": "different"}}
        original = report(run({"ruleId": "GO-test", "stacks": [first, second, third]}))
        self.assertEqual(normalize(copy.deepcopy(original)), original)

    def test_json_numeric_equality_and_boolean_distinction(self):
        first = {"frames": [{"location": {"properties": {"value": 1}}}]}
        second = {"frames": [{"location": {"properties": {"value": 1.0}}}]}
        third = {"frames": [{"location": {"properties": {"value": True}}}]}
        original = report(run({"stacks": [first, second, third]}))
        self.assertEqual(normalize(original), report(run({"stacks": [first, third]})))

    def test_dedup_is_scoped_to_each_result(self):
        first = stack(1)
        original = report(
            run({"stacks": [first, first]}, {"stacks": [first]}),
            run({"stacks": [first]}),
        )
        expected = report(run({"stacks": [first]}, {"stacks": [first]}),
                          run({"stacks": [first]}))
        self.assertEqual(normalize(original), expected)

    def test_no_stacks_or_findings_are_unchanged(self):
        for original in [
            report(),
            report({"tool": {"driver": {"name": "govulncheck"}}}),
            report(run()),
            report(run({"ruleId": "GO-test", "message": {"text": "unreachable"}})),
        ]:
            with self.subTest(original=original):
                self.assertEqual(normalize(copy.deepcopy(original)), original)

    def test_rejects_unexpected_structure(self):
        for invalid in [
            [], {}, {"version": "2.0", "runs": []}, report(None),
            report({"results": None}), report(run(None)),
            report(run({"stacks": {}})), report(run({"stacks": []})),
            report(run({"stacks": [None]})),
        ]:
            with self.subTest(invalid=invalid):
                with self.assertRaises(ValueError):
                    normalize(invalid)

    def test_command_line_and_idempotence(self):
        script = Path(__file__).with_name("normalize_govulncheck_sarif.py")
        with tempfile.TemporaryDirectory() as directory:
            source = Path(directory) / "raw.sarif"
            target = Path(directory) / "normalized.sarif"
            again = Path(directory) / "again.sarif"
            original = report(run({"stacks": [stack(1), stack(1), stack(2)]}))
            source.write_text(json.dumps(original), encoding="utf-8")
            subprocess.run([sys.executable, script, source, target], check=True)
            expected = report(run({"stacks": [stack(1), stack(2)]}))
            self.assertEqual(json.loads(target.read_text()), expected)
            subprocess.run([sys.executable, script, target, again], check=True)
            self.assertEqual(target.read_bytes(), again.read_bytes())

    def test_invalid_input_leaves_no_output(self):
        script = Path(__file__).with_name("normalize_govulncheck_sarif.py")
        for invalid in [
            "{", '{"version":"2.1.0","runs":[],"runs":[]}',
            '{"version":"2.1.0","runs":[],"number":NaN}',
            '{"version":"2.1.0","runs":[],"number":1e1000}',
            '{"version":"2.1.0","runs":[],"number":0.1234567890123456789}',
        ]:
            with self.subTest(invalid=invalid), tempfile.TemporaryDirectory() as directory:
                source = Path(directory) / "raw.sarif"
                target = Path(directory) / "normalized.sarif"
                source.write_text(invalid, encoding="utf-8")
                result = subprocess.run(
                    [sys.executable, script, source, target], capture_output=True
                )
                self.assertNotEqual(result.returncode, 0)
                self.assertFalse(target.exists())
                self.assertEqual(list(Path(directory).iterdir()), [source])


if __name__ == "__main__":
    unittest.main()
