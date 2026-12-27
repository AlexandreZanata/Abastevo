#!/usr/bin/env bash
# P08-T07 harness: bounded load smoke plus fault suite on the
# disposable dev topology. Small deterministic profile by design
# (minutes, not the 30-minute staging campaign): seed assertion,
# origin reads within budgets, outage/degraded behavior, cleanup.
# Usage: make test-load (or this script directly with LOAD_* overrides).
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
cd "$ROOT"

export LOAD_COMPOSE_FILE="${ANPFUEL_TEST_COMPOSE_FILE:-infra/compose.dev.yml}"
export LOAD_DB_USER=anpfuel
export LOAD_DB_NAME=anpfuel
export LOAD_DB_PASSWORD=anpfuel
export LOAD_SEED_STATIONS=500
export LOAD_DURATION_SECONDS=20
export LOAD_CONCURRENCY=8

# A fixed name in a shared folder would mix the files of two runs.
if grep -nF '/tmp/' infra/scripts/load/run.sh infra/scripts/load/faults.sh; then
    echo "FAIL: a load script writes to a fixed place" >&2
    exit 1
fi

BIN="$ROOT/backend/.tmp-load-api"
(
    cd backend
    GOTOOLCHAIN=go1.27.5 go build -o "$BIN" ./cmd/api
)
export LOAD_API_BIN="$BIN"
trap 'rm -f "$BIN"' EXIT

python3 infra/scripts/load/stats.py --self-test
python3 infra/scripts/load/drive.py --self-test
TMPDIR="$(mktemp -d)"
export TMPDIR
trap 'rm -rf "$BIN" "$TMPDIR"' EXIT
bash infra/scripts/load/run.sh
echo "PASS: load smoke within budgets"
bash infra/scripts/load/faults.sh
if [[ -n "$(ls -A "$TMPDIR")" ]]; then
    echo "FAIL: the load scripts left files: $(ls -A "$TMPDIR")" >&2
    exit 1
fi
echo "load campaign ok (bounded smoke profile; full matrix runs on staging)"
