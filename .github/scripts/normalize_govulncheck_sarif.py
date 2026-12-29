"""Remove exact duplicate stacks from govulncheck's SARIF 2.1.0 output."""

import argparse
import json
import math
from decimal import Decimal
import os
import tempfile
from pathlib import Path


def _unique_object(pairs):
    obj = {}
    for key, value in pairs:
        if key in obj:
            raise ValueError(f"duplicate JSON key: {key}")
        obj[key] = value
    return obj


def _reject_nonfinite(value):
    raise ValueError(f"invalid JSON number: {value}")


def _safe_float(value):
    parsed = float(value)
    if not math.isfinite(parsed) or Decimal(str(parsed)) != Decimal(value):
        raise ValueError("JSON number cannot round-trip without loss")
    return parsed


def _stack_key(value):
    # SARIF uniqueness uses JSON structural equality, including numeric equality.
    # Bool is distinct from number; object order is irrelevant; array order matters.
    if isinstance(value, dict):
        return ("object", tuple((k, _stack_key(v)) for k, v in sorted(value.items())))
    if isinstance(value, list):
        return ("array", tuple(_stack_key(v) for v in value))
    if isinstance(value, bool):
        return ("boolean", value)
    if isinstance(value, (int, float)):
        return ("number", Decimal(str(value)))
    return ("scalar", value)


def normalize(report):
    """Only deduplicate stacks within each result, retaining first occurrence."""
    if (
        not isinstance(report, dict)
        or report.get("version") != "2.1.0"
        or not isinstance(report.get("runs"), list)
    ):
        raise ValueError("expected a SARIF 2.1.0 object with a runs array")

    for run in report["runs"]:
        if not isinstance(run, dict):
            raise ValueError("expected a SARIF run object")
        results = run.get("results", [])
        if not isinstance(results, list):
            raise ValueError("expected a results array")
        for result in results:
            if not isinstance(result, dict):
                raise ValueError("expected a result object")
            if "stacks" not in result:
                continue
            stacks = result["stacks"]
            if not isinstance(stacks, list) or not stacks:
                raise ValueError("expected a nonempty stacks array")
            seen = set()
            unique_stacks = []
            for stack in stacks:
                if not isinstance(stack, dict):
                    raise ValueError("expected a stack object")
                key = _stack_key(stack)
                if key not in seen:
                    seen.add(key)
                    unique_stacks.append(stack)
            result["stacks"] = unique_stacks

    return report


def normalize_file(source, destination):
    with source.open(encoding="utf-8") as raw:
        report = json.load(
            raw, object_pairs_hook=_unique_object, parse_constant=_reject_nonfinite,
            parse_float=_safe_float
        )
    normalized = normalize(report)
    # Publish only a complete normalized report; a partial file must not upload.
    temporary = None
    try:
        with tempfile.NamedTemporaryFile(
            mode="w", encoding="utf-8", dir=destination.parent, delete=False
        ) as output:
            temporary = Path(output.name)
            json.dump(normalized, output, ensure_ascii=True, allow_nan=False, indent=2)
            output.write("\n")
        os.replace(temporary, destination)
    finally:
        if temporary is not None:
            temporary.unlink(missing_ok=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("source", type=Path)
    parser.add_argument("destination", type=Path)
    args = parser.parse_args()
    if args.source.resolve() == args.destination.resolve():
        parser.error("source and destination must differ")
    normalize_file(args.source, args.destination)


if __name__ == "__main__":
    main()
