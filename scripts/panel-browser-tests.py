#!/usr/bin/env python3
"""Run every browser test of the company panel that needs only its static build.

Each test serves business-web/dist on its own loopback port with synthetic
data, so they run side by side. A new test file joins by existing; the ones
that need something else are named below with the place where they run.

Build business-web first. Usage: panel-browser-tests.py [--jobs N] [--list]
"""
import argparse
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
import subprocess
import sys
import time

TESTS = Path(__file__).resolve().parents[1] / "business-web/tests"
ELSEWHERE = {
    "browser.py": "real API and PostGIS: the walk leg of panels.yml",
    "backoffice.py": "real API, PostGIS and storage: the backoffice leg of panels.yml",
    "supportaccess.py": "real API and PostGIS: the support leg of panels.yml",
    "caddy.py": "Caddy container: quick (web)",
    "native_mission.py": "started by TestMissionNativeSourceFixture",
}
LIMIT = 300


def selected():
    found = {path.name for path in TESTS.glob("*.py") if '__name__ == "__main__"' in path.read_text()}
    missing = set(ELSEWHERE) - found
    if missing:
        raise SystemExit("listed as running elsewhere but gone: " + ", ".join(sorted(missing)))
    return sorted(found - set(ELSEWHERE))


def run(name):
    started = time.monotonic()
    try:
        done = subprocess.run([sys.executable, "-B", str(TESTS / name)], cwd=TESTS.parent, stdout=subprocess.PIPE,
                              stderr=subprocess.STDOUT, text=True, timeout=LIMIT)
        code, output = done.returncode, done.stdout
    except subprocess.TimeoutExpired as late:
        code, output = 124, (late.stdout or b"").decode(errors="replace") + f"\nno end after {LIMIT} s"
    return name, code, time.monotonic() - started, output


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--jobs", type=int, default=3)
    parser.add_argument("--list", action="store_true")
    args = parser.parse_args()
    names, failed = selected(), []
    if args.list:
        print("\n".join(names))
        return 0
    with ThreadPoolExecutor(args.jobs) as pool:
        for name, code, seconds, output in pool.map(run, names):
            print(f"{'ok  ' if code == 0 else 'FAIL'} {name} {seconds:.1f} s", flush=True)
            if code:
                failed.append(name)
                print(output, flush=True)
    print(f"{len(names) - len(failed)} of {len(names)} browser tests passed")
    return 1 if failed or not names else 0


if __name__ == "__main__":
    raise SystemExit(main())
