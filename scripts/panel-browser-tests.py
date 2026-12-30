#!/usr/bin/env python3
"""Run every browser test that needs only a static build and synthetic data.

`company` is the company panel (business-web); `sites` is the public site and
the developer portal (landing, developer-web). The tests run side by side. A new
test file joins by existing; the ones that need something else are named below
with the place where they run.

Build the pages first. Usage: panel-browser-tests.py [company|sites] [--jobs N] [--list]
"""
import argparse
import subprocess
import sys
import time
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
GROUPS = {
    "company": ["business-web/tests/*.py"],
    "sites": ["landing/tests/*_browser.py", "developer-web/tests/*_browser.py"],
}
COMPANY_ELSEWHERE = {
    "browser.py": "real API and PostGIS: the walk leg of panels.yml",
    "backoffice.py": "real API, PostGIS and storage: the backoffice leg of panels.yml",
    "supportaccess.py": "real API and PostGIS: the support leg of panels.yml",
    "caddy.py": "Caddy container: quick (web)",
    "native_mission.py": "started by TestMissionNativeSourceFixture",
}
ELSEWHERE = {
    "company": COMPANY_ELSEWHERE,
    "sites": {
        "market_browser.py": "real price portal: the Mercado job in sites.yml",
        "market_billing_browser.py": "real API and PostGIS: the Mercado job in sites.yml",
    },
}
ARGUMENTS = {"navigation_browser.py": ["chrome"]}
LIMIT = 300


def selected(group):
    found = {path for pattern in GROUPS[group] for path in ROOT.glob(pattern) if "\nif __name__ == " in path.read_text()}
    missing = set(ELSEWHERE[group]) - {path.name for path in found}
    if missing:
        raise SystemExit("listed as running elsewhere but gone: " + ", ".join(sorted(missing)))
    return sorted(path for path in found if path.name not in ELSEWHERE[group])


def run(path):
    started, name = time.monotonic(), path.name
    try:
        done = subprocess.run([sys.executable, "-B", str(path), *ARGUMENTS.get(name, [])], cwd=path.parents[1],
                              stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True, timeout=LIMIT, check=False)
        code, output = done.returncode, done.stdout
    except subprocess.TimeoutExpired as late:
        code, output = 124, (late.stdout or b"").decode(errors="replace") + f"\nno end after {LIMIT} s"
    return name, code, time.monotonic() - started, output


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("group", nargs="?", choices=sorted(GROUPS), default="company")
    parser.add_argument("--jobs", type=int, default=3)
    parser.add_argument("--list", action="store_true")
    args = parser.parse_args()
    tests, failed = selected(args.group), []
    if args.list:
        print("\n".join(path.name for path in tests))
        return 0
    with ThreadPoolExecutor(args.jobs) as pool:
        for name, code, seconds, output in pool.map(run, tests):
            print(f"{'ok  ' if code == 0 else 'FAIL'} {name} {seconds:.1f} s", flush=True)
            if code:
                failed.append(name)
                print(output, flush=True)
    print(f"{len(tests) - len(failed)} of {len(tests)} browser tests passed")
    return 1 if failed or not tests else 0


if __name__ == "__main__":
    raise SystemExit(main())
