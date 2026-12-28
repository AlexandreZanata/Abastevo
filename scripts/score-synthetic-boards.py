#!/usr/bin/env python3
"""Score complete Android synthetic board runs, accepting disjoint JSONL shards."""
import argparse
from collections import Counter, defaultdict
import hashlib
import json
from pathlib import Path
import re

CATALOG = Path(__file__).with_name("ocr-boards-v1.tsv")
DIGEST = "caabb87938900931a21ee522be4170182b24b3599e31316feacf969c066a2542"


def catalog():
    data = CATALOG.read_bytes()
    if hashlib.sha256(data).hexdigest() != DIGEST:
        raise ValueError("Unexpected board catalog revision")
    cases = {}
    for index, line in enumerate(data.decode("utf-8").splitlines()):
        key, level, family, width, height, quality, hint, *cells = line.split("\t")
        rows = set()
        for cell in cells:
            fuel, _, amount = cell.split(":")
            if fuel != "-":
                rows.add((fuel, int(amount)))
        if int(key) != index or len(cells) != 5 or len(rows) != (0 if level == "negative" else 5):
            raise ValueError(f"Invalid synthetic case {index}")
        cases[index] = dict(level=level, family=family, rows=rows, warning=hint != "-")
    return cases


def observed(record, fuels):
    rows = record["rows"]
    if not isinstance(rows, list):
        raise ValueError("Invalid rows")
    found = {}
    for fuel, amount in rows:
        if fuel not in fuels or fuel in found or type(amount) is not int or amount <= 0:
            raise ValueError(f"Invalid prediction in case {record['id']}")
        found[fuel] = amount
    return set(found.items())


def measure(cases, paths):
    seen, images = set(), set()
    fuels = {fuel for case in cases.values() for fuel, _ in case["rows"]}
    results = dict(overall=Counter(), level=defaultdict(Counter), family=defaultdict(Counter))
    for path in paths:
        with path.open(encoding="utf-8") as handle:
            for line in handle:
                r = json.loads(line)
                key, digest = r["id"], r["sha256"]
                if type(key) is not int or key not in cases or key in seen:
                    raise ValueError("Duplicate or invalid board ID")
                if not re.fullmatch("[0-9a-f]{64}", digest) or digest in images:
                    raise ValueError(f"Invalid or duplicate JPEG for case {key}")
                if (type(r["conditional"]) is not bool or type(r["unresolved"]) is not bool
                        or type(r["views"]) is not int or not 1 <= r["views"] <= 4
                        or type(r["elapsed_ms"]) is not int or r["elapsed_ms"] < 0):
                    raise ValueError(f"Invalid observation in case {key}")
                seen.add(key)
                images.add(digest)
                case = cases[key]
                want, got = case["rows"], observed(r, fuels)
                warning = case["warning"]
                counts = dict(
                    images=1, expected=len(want), exact=len(want & got),
                    missed=len(want - got), wrong=len(got - want),
                    clean=int(want == got and warning == r["conditional"]),
                    warnings=int(warning), missed_warnings=int(warning and not r["conditional"]),
                    extra_warnings=int(not warning and r["conditional"]),
                    unresolved=int(r["unresolved"]), over_15s=int(r["elapsed_ms"] > 15_000),
                )
                results["overall"].update(counts)
                for group in ("level", "family"):
                    results[group][case[group]].update(counts)
    if seen != set(cases):
        raise ValueError(f"Missing {len(cases) - len(seen)} boards")
    return results


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("shards", type=Path, nargs="+")
    parser.add_argument("--minimum-exact", type=int, required=True)
    parser.add_argument("--maximum-wrong", type=int, required=True)
    parser.add_argument("--maximum-missed-warnings", type=int, required=True)
    args = parser.parse_args()
    report = measure(catalog(), args.shards)
    print(json.dumps(report, indent=2, sort_keys=True))
    summary = report["overall"]
    if (summary["exact"] < args.minimum_exact or summary["wrong"] > args.maximum_wrong
            or summary["missed_warnings"] > args.maximum_missed_warnings or report["level"]["negative"]["wrong"]):
        raise SystemExit("Synthetic board review required")


if __name__ == "__main__":
    main()
