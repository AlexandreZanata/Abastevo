#!/usr/bin/env bash
# Bounded Rust selection for tools/* changes (RST-02+ station-prep).
# Runs the frozen Rust gate: fmt check, clippy with warnings denied and
# locked-dependency tests. Fails explicitly on missing toolchain/crate;
# never silently skips the area that triggered it.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
CRATE="$ROOT/tools/station-prep"
if [[ ! -d "$CRATE" ]]; then
    echo "ERROR: Rust crate missing: tools/station-prep" >&2
    exit 1
fi
if ! command -v cargo >/dev/null 2>&1; then
    echo "ERROR: missing tool cargo (rustup toolchain install 1.99.0 --profile minimal --component rustfmt,clippy)" >&2
    exit 1
fi
if ! command -v python3 >/dev/null 2>&1; then
    echo "ERROR: missing python3 for offline acquisition tests" >&2
    exit 1
fi
cd "$CRATE"
# One clean build per run: debug information and incremental state cost time
# and disk (4.7 GB against 0.5 GB) and no check reads them. Overflow checks and
# debug assertions stay on.
export CARGO_INCREMENTAL=0 CARGO_PROFILE_DEV_DEBUG=0 CARGO_PROFILE_TEST_DEBUG=0
echo "== offline source preparation tests =="
PYTHONDONTWRITEBYTECODE=1 python3 -m unittest discover -s scripts/tests -p 'test_*.py'

echo "== rust fmt =="
cargo fmt --check
echo "== rust clippy =="
cargo clippy --all-targets -- -D warnings
echo "== rust tests (locked) =="
cargo test --locked
echo "check-rust-fast: ok"
