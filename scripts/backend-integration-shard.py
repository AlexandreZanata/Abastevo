#!/usr/bin/env python3
"""Run one leg of the backend integration gate (real PostGIS, race detector).

Go runs the top-level tests of one package one after another, so the largest
packages dominated a single `go test -race -tags=integration ./...`. The gate
runs in matrix legs on separate runners, each with its own PostGIS and MinIO:

* `--package P --shard I --shards N` runs shard I of the top-level tests,
  examples and fuzz seeds of P;
* `--rest --shard I --shards N` runs shard I of every other package.

Every test is selected by exactly one leg and nothing is skipped or shortened:
the union of the legs is the former single command. Both partitions are pure
functions of the names and of the measured seconds in
backend-integration-weights.json, which only balance the legs; an unknown test
or package still lands in exactly one of them. SHARDED and REST must match the
matrix in .github/workflows/backend.yml
(scripts/tests/test-backend-integration-shard.py).

`--record DIR` rewrites the weights from the times artifacts of a CI run.
"""
import argparse
import collections
import json
import os
from pathlib import Path
import re
import statistics
import subprocess
import sys

SHARDED = {
    "./internal/modules/organization/adapters": 4,
    "./internal/platform/apicontract": 2,
}
REST = 3
GO_TEST = ["go", "test", "-race", "-count=1", "-timeout=45m", "-tags=integration"]
NAME = re.compile(r"^(Test|Example|Fuzz)[A-Za-z0-9_]*$")
MODULE = "github.com/AlexandreZanata/brazil-fuel-prices/backend/"
WEIGHTS = Path(__file__).resolve().with_name("backend-integration-weights.json")

# The portal generator starts no goroutine, so the race detector has nothing to
# watch there and makes its regular expressions fifteen times slower. The quick
# gate runs the whole package without it; here only the tests that start
# goroutines run, under the detector. The unit test keeps both facts true.
SEQUENTIAL = {
    "internal/modules/enterpriseexport/portalgen": ["TestPromotePreservesCurrentDuringCopy", "TestRetainedHTTPReadersSurviveTransitions"],
}


def load_weights(path=WEIGHTS):
    return json.loads(path.read_text()) if path.exists() else {"packages": {}, "tests": {}}


def partition(names, weights, shards):
    """Longest first onto the lightest shard; the same on every runner."""
    known = [weights[n] for n in names if n in weights]
    unknown = statistics.median(known) if known else 1.0
    totals, parts = [0.0] * shards, [[] for _ in range(shards)]
    for name in sorted(names, key=lambda n: (-weights.get(n, unknown), n)):
        lightest = min(range(shards), key=lambda i: (totals[i], i))
        totals[lightest] += weights.get(name, unknown)
        parts[lightest].append(name)
    return [sorted(part) for part in parts]


def select(names, shard, shards, weights=None):
    if shards < 1 or not 0 <= shard < shards:
        raise ValueError(f"shard {shard} outside 0..{shards - 1}")
    return partition(names, weights or {}, shards)[shard]


def run_pattern(names) -> str:
    return "^(" + "|".join(names) + ")$"


def list_tests(package: str):
    # -race so the listing compiles the same test binary the run reuses.
    out = subprocess.run(["go", "test", "-race", "-tags=integration", "-list", ".*", package],
                         check=True, capture_output=True, text=True).stdout
    names = [line.strip() for line in out.splitlines() if NAME.match(line.strip())]
    if not names:
        raise SystemExit(f"no tests listed for {package}")
    return names


def rest_packages(all_packages, sharded_import_paths):
    return [p for p in all_packages if p not in sharded_import_paths]


class Report:
    """Prints failures and package results; keeps the time of every test."""

    def __init__(self, out=sys.stdout):
        self.out, self.pending = out, collections.OrderedDict()
        self.tests, self.packages = {}, {}

    def line(self, raw):
        try:
            event = json.loads(raw)
            action, package = event["Action"], event.get("Package") or event.get("ImportPath", "")
        except (ValueError, KeyError, TypeError):
            self.out.write(raw)  # Build and toolchain messages stay visible.
            return
        test, text = event.get("Test", ""), event.get("Output", "")
        top = test.split("/", 1)[0]
        if action in ("output", "build-output"):
            if top:
                self.pending.setdefault((package, top), []).append(text)
            elif text not in ("PASS\n",):
                self.out.write(text)
        elif action in ("pass", "fail", "skip"):
            if not test:
                self.packages[package.removeprefix(MODULE)] = event.get("Elapsed", 0.0)
            elif test == top:
                lines = self.pending.pop((package, top), [])
                if action != "pass":
                    self.out.write("".join(lines))
                self.tests.setdefault(package.removeprefix(MODULE), {})[top] = event.get("Elapsed", 0.0)

    def finish(self):
        # A panic or a deadline ends the binary before the last events.
        for lines in self.pending.values():
            self.out.write("".join(lines))
        slowest = sorted(((s, p, t) for p, tests in self.tests.items() for t, s in tests.items()), reverse=True)[:15]
        self.out.write("slowest tests:\n" + "".join(f"  {s:7.1f}s {p} {t}\n" for s, p, t in slowest))
        if path := os.environ.get("INTEGRATION_TIMES"):
            Path(path).write_text(json.dumps({"packages": self.packages, "tests": self.tests}))


def run(command):
    report = Report()
    process = subprocess.Popen([*command[:2], "-json", *command[2:]], stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, errors="replace")
    for raw in process.stdout:
        report.line(raw)
        sys.stdout.flush()
    code = process.wait()
    report.finish()
    sys.stdout.flush()
    return code


def record(directory):
    weights = {"packages": {}, "tests": {}}
    for path in sorted(Path(directory).rglob("*.json")):
        times = json.loads(path.read_text())
        for package, tests in times["tests"].items():
            if "./" + package in SHARDED:
                weights["tests"].setdefault("./" + package, {}).update({t: round(s, 1) for t, s in tests.items()})
            elif times["packages"].get(package, 0) >= 1:
                weights["packages"][package] = round(times["packages"][package], 1)
    if set(weights["tests"]) != set(SHARDED) or not weights["packages"]:
        raise SystemExit("the times of some leg are missing")
    WEIGHTS.write_text(json.dumps(weights, indent=1, sort_keys=True) + "\n")


def main(argv=None) -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    group = parser.add_mutually_exclusive_group(required=True)
    group.add_argument("--package")
    group.add_argument("--rest", action="store_true")
    group.add_argument("--record", metavar="DIR")
    parser.add_argument("--shard", type=int, default=0)
    parser.add_argument("--shards", type=int, default=1)
    args = parser.parse_args(argv)
    if args.record:
        record(args.record)
        return 0
    os.chdir(os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "backend"))
    weights = load_weights()
    if args.rest:
        if args.shards != REST:
            raise SystemExit(f"the rest is configured for {REST} shards, not {args.shards}")
        listed = subprocess.run(["go", "list", "-tags=integration", "./..."], check=True,
                                capture_output=True, text=True).stdout.split()
        separate = [MODULE + p.removeprefix("./") for p in SHARDED] + [MODULE + p for p in SEQUENTIAL]
        packages = rest_packages(listed, set(separate))
        if len(packages) != len(listed) - len(separate):
            raise SystemExit("separate packages not found in ./...: " + " ".join(separate))
        # Packages without a time finish in under a second or have no tests.
        chosen = select(packages, args.shard, args.shards, {p: weights["packages"].get(p.removeprefix(MODULE), 0.2) for p in packages})
        print(f"integration rest {args.shard + 1}/{args.shards}: {len(chosen)} of {len(packages)} packages", flush=True)
        code = run([*GO_TEST, *chosen])
        if args.shard == 0:
            for package, tests in SEQUENTIAL.items():
                code = run([*GO_TEST, "-run", run_pattern(tests), "./" + package]) or code
        return code
    if SHARDED.get(args.package) != args.shards:
        raise SystemExit(f"{args.package} is configured for {SHARDED.get(args.package)} shards, not {args.shards}")
    names = list_tests(args.package)
    chosen = select(names, args.shard, args.shards, weights["tests"].get(args.package))
    print(f"integration {args.package} shard {args.shard + 1}/{args.shards}: {len(chosen)} of {len(names)} tests", flush=True)
    if not chosen:
        return 0
    return run([*GO_TEST, "-run", run_pattern(chosen), args.package])


if __name__ == "__main__":
    sys.exit(main())
