#!/usr/bin/env bash
# Builds the Lean proofs of the business rules, refuses an unfinished one and
# writes the cases that the product replays (docs/architecture/rule-contracts.md).
# With --check nothing is written: the cases in the repository must be the ones
# that Lean gives. Needs elan, or the Lean of contracts/lean/lean-toolchain.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
CASES="$ROOT/contracts/testdata/lean"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

command -v lake >/dev/null || { echo "ERROR: missing lake; install elan (https://github.com/leanprover/elan)" >&2; exit 1; }
if [[ "${1:-}" != "--check" ]]; then python3 "$ROOT/scripts/rule_contracts.py" sync; fi

cd "$ROOT/contracts/lean"
lake build
lake env lean Tool.lean > "$WORK/audit.json" || { grep -v '^\[' "$WORK/audit.json" >&2; exit 1; }
python3 "$ROOT/scripts/rule_contracts.py" audit "$WORK/audit.json"
mkdir "$WORK/cases"
lake env lean --run Tool.lean "$WORK/cases" > /dev/null

if [[ "${1:-}" == "--check" ]]; then
    diff -r "$CASES" "$WORK/cases" || { echo "ERROR: the cases are not the ones of the model; run make rule-contracts" >&2; exit 1; }
else
    rm -rf "$CASES"
    cp -r "$WORK/cases" "$CASES"
fi
python3 "$ROOT/scripts/rule_contracts.py" check
