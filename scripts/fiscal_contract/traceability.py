"""Fail when the Fiscal traceability matrix names something that is gone.

Every inline code span is read. A word with a slash or a file suffix is a path,
Test* is a Go test and test_* is a Python test. A path may start at the
repository root or at one of ROOTS. Words with a <placeholder> are ignored.
"""

import re
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
MATRIX = "docs/enterprise/fiscal/traceability.md"
ROOTS = ("", "backend", "backend/internal/modules", "backend/internal/platform")
STATES = (
    "LOCAL_DONE",
    "INTEGRATION_PENDING",
    "INTEGRATED",
    "HOMOLOGATION_BLOCKED",
    "RELEASE_BLOCKED",
    "NOT_BUILT",
)
COLUMNS = (
    "ID",
    "Requirement",
    "Rule and source",
    "Responsible",
    "Code",
    "Tests",
    "Evidence",
    "State",
    "Next action",
)
SUFFIX = re.compile(
    r"\.(css|go|html|java|json|kt|md|mjs|py|sh|sql|toml|ts|txt|ya?ml|zip)$"
)
GO_TEST = re.compile(r"^func (Test\w+)\(", re.MULTILINE)
PYTHON_TEST = re.compile(r"^\s*(?:async )?def (test_\w+)\(", re.MULTILINE)


def names(root):
    """Every Go and Python test name below the source folders."""
    found = set()
    for folder, pattern, expression in (
        ("backend", "*_test.go", GO_TEST),
        ("scripts", "*.py", PYTHON_TEST),
        ("infra", "*.py", PYTHON_TEST),
        ("business-web/tests", "*.py", PYTHON_TEST),
    ):
        for path in (root / folder).rglob(pattern):
            if "node_modules" not in path.parts:
                found.update(expression.findall(path.read_text(encoding="utf-8")))
    return found


def rows(text):
    """Line number and cells of each row in the tables that open with ID."""
    inside = False
    for number, line in enumerate(text.splitlines(), 1):
        if not line.startswith("|"):
            inside = False
            continue
        cells = [cell.strip() for cell in line.strip().strip("|").split("|")]
        if cells[0] == "ID":
            inside = True
            yield number, cells, True
        elif inside and not set(cells[0]) <= set(":-"):
            yield number, cells, False


def exists(root, word):
    path = word.removeprefix("./").removesuffix("/...")
    return ".." not in path.split("/") and any(
        (root / base / path).exists() for base in ROOTS
    )


def problems(text, root=ROOT):
    found, seen, tests, listed = [], set(), names(root), 0
    for number, line in enumerate(text.splitlines(), 1):
        for span in re.findall(r"`([^`]+)`", line):
            for word in re.split(r"[\s'\"^$|(),;]+", span):
                if not word or "<" in word or "://" in word:
                    continue
                if re.fullmatch(r"Test[A-Z]\w*|test_\w+", word):
                    if word not in tests:
                        found.append(f"line {number}: no test named {word}")
                elif ("/" in word or SUFFIX.search(word)) and not exists(root, word):
                    found.append(f"line {number}: no path {word}")
    for number, cells, header in rows(text):
        if header:
            if tuple(cells) != COLUMNS:
                found.append(f"line {number}: unexpected columns")
            continue
        listed += 1
        if len(cells) != len(COLUMNS) or not all(cells):
            found.append(f"line {number}: a row needs {len(COLUMNS)} filled cells")
            continue
        if cells[0] in seen:
            found.append(f"line {number}: {cells[0]} is repeated")
        seen.add(cells[0])
        if cells[7] not in STATES:
            found.append(f"line {number}: unknown state {cells[7]}")
        elif cells[7] in ("LOCAL_DONE", "INTEGRATED") and "`" not in cells[5]:
            found.append(f"line {number}: {cells[7]} names no test")
    if not listed:
        found.append("the matrix has no row")
    return found


def main():
    found = problems((ROOT / MATRIX).read_text(encoding="utf-8"))
    for problem in found:
        print(f"{MATRIX}: {problem}", file=sys.stderr)
    return 1 if found else 0


if __name__ == "__main__":
    sys.exit(main())
