#!/usr/bin/env python3
"""Run every Fiscal check and refuse a silent skip (B-BR-FIS-194).

The suites skip a check when its verifier or official package is absent, which
is right on a laptop and wrong in a gate. This script asks for the verifiers it
needs, runs `make test-fiscal`, compares what was skipped with the list below
and compiles the code behind the integration and restore tags.

Without options it is the gate of .github/workflows/fiscal.yml. The official
schema packages are not in Git and are not downloaded there; the checks that
need them are listed as outstanding. With --packages the local, reviewed copies
must be set and only the service contracts may stay out.
"""
import argparse
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys

ROOT = Path(__file__).resolve().parents[1]
MODULE = "github.com/AlexandreZanata/brazil-fuel-prices/backend/internal/modules/fiscalissuance/adapters/"
PACKAGES = ("NFE_XSD_ZIP", "NFSE_XSD_ZIP", "NFSE_ANNEX_DIR")
# Reviewed exports of the service contracts (MT_NFE_WSDL_DIR, NFSE_SWAGGER_JSON).
# The project keeps no local copy yet, so they stay out of both modes.
CONTRACTS = {
    MODULE + "nfe": {"TestRestrictedMTContracts", "TestRestrictedMTBatchContract"},
    MODULE + "nfse": {"TestOfficialRestrictedOpenAPI"},
}
SCHEMAS = {
    MODULE + "nfe": {
        "TestEventOfficialBaseTypes",
        "TestGoodsSignatureBatchSchema",
        "TestGoodsSignatureInquirySchema",
        "TestGoodsSignatureSchema",
        "TestOfficialDocumentXSD",
        "TestOfficialRestrictedGoodsXSD",
    },
    MODULE + "nfse": {
        "TestOfficialRestrictedCancellationRequestXSD",
        "TestOfficialRestrictedCancellationXSD",
        "TestOfficialRestrictedReviewXSD",
        "TestOfficialRestrictedXSD",
        "TestOfficialVariantXSD",
        "TestSignedDPSRestrictedSchema",
    },
}
# The workbook comparison of scripts/fiscal_contract/test_restricted.py.
WORKBOOKS = 1
TAGGED = ("./internal/modules/organization/adapters", "./internal/platform/migrate")


def expected(packages):
    """The skipped Go tests and the number of skipped Python tests allowed."""
    names = {f"{package}.{test}" for package, tests in CONTRACTS.items() for test in tests}
    if packages:
        return names, 0
    return names | {f"{package}.{test}" for package, tests in SCHEMAS.items() for test in tests}, WORKBOOKS


def read(lines):
    """Go tests that ran and were skipped, skipped Python tests and Python suites."""
    ran, skipped, python, suites = set(), set(), 0, 0
    for line in lines:
        if line.startswith("{"):
            try:
                event = json.loads(line)
            except ValueError:
                continue
            name = f"{event.get('Package')}.{event.get('Test')}"
            if event.get("Test") and event.get("Action") == "skip":
                skipped.add(name)
            elif event.get("Test") and event.get("Action") == "pass":
                ran.add(name)
        elif re.match(r"Ran \d+ tests? in ", line):
            suites += 1
        elif found := re.match(r"OK \(.*skipped=(\d+)", line):
            python += int(found.group(1))
    return ran, skipped, python, suites


def problems(lines, packages):
    ran, skipped, python, suites = read(lines)
    allowed, workbooks = expected(packages)
    found = [f"skipped without being declared: {name}" for name in sorted(skipped - allowed)]
    found += [f"declared as skipped but it is gone or it ran: {name}" for name in sorted(allowed - skipped)]
    if python != workbooks:
        found.append(f"{python} Python tests were skipped, expected {workbooks}")
    if not ran or not suites:
        found.append("the output holds no Go test or no Python suite")
    for verifier in ("nfe.TestGoodsSignatureJava", "nfse.TestDPSJavaVerify"):
        if MODULE + verifier not in ran:
            found.append(f"the independent Java verification did not run: {verifier}")
    return found


def tools(packages, environment, which=shutil.which, run=subprocess.run):
    """Name every missing verifier before any long test."""
    missing = [f"{tool} is not installed" for tool in ("go", "make", "xmllint", "java") if not which(tool)]
    if not any(item.startswith("java") for item in missing):
        version = run(["java", "-version"], capture_output=True, text=True, check=False).stderr
        if not re.search(r'version "21[.\"]', version):
            missing.append("Java 21 is required")
    for name in PACKAGES:
        if packages and not Path(environment.get(name) or "/nonexistent").exists():
            missing.append(f"{name} does not name a local official package")
        elif not packages and environment.get(name):
            missing.append(f"{name} is set: use --packages")
    return missing


def main():
    parser = argparse.ArgumentParser(description=__doc__.split("\n", 1)[0])
    parser.add_argument("--packages", action="store_true", help="also require the official packages")
    packages = parser.parse_args().packages
    if missing := tools(packages, os.environ):
        sys.exit("ERROR: " + "; ".join(missing))
    environment = {**os.environ, "NFE_JAVA_VERIFY": "1", "NFSE_JAVA_VERIFY": "1"}
    subprocess.run(["go", "vet", "-tags=integration,fiscalrestore", *TAGGED], cwd=ROOT / "backend", check=True)
    print("== compiled the integration and restore checks ==", flush=True)
    process = subprocess.Popen(
        ["make", "test-fiscal", "FISCAL_GO_FLAGS=-json"], cwd=ROOT, env=environment,
        stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True,
    )
    lines, output = [], {}
    for line in process.stdout:
        lines.append(line)
        if not line.startswith("{"):
            print(line, end="", flush=True)
            continue
        event = json.loads(line)
        key = (event.get("Package"), event.get("Test"))
        if event.get("Action") == "output":
            output.setdefault(key, []).append(event.get("Output", ""))
        elif event.get("Action") == "fail":
            print(f"--- FAIL {key[0]} {key[1] or ''}", *output.get(key, [])[-40:], sep="\n", flush=True)
        elif event.get("Action") == "pass":
            output.pop(key, None)
    if process.wait() != 0:
        sys.exit("ERROR: make test-fiscal failed")
    if found := problems(lines, packages):
        sys.exit("ERROR: " + "\n".join(found))
    outstanding = sorted(expected(packages)[0])
    print(f"== {len(read(lines)[0])} Go tests passed. Not verified here, {len(outstanding)}: ==")
    for name in outstanding:
        print("  " + name.removeprefix(MODULE))
    if not packages:
        print("  scripts/fiscal_contract/test_restricted.py")
        print("Run scripts/fiscal-checks.py --packages with the reviewed local copies before a release.")


if __name__ == "__main__":
    main()
