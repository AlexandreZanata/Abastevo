"""The matrix may only point at code and tests that exist."""

import tempfile
import unittest
from pathlib import Path

import traceability

HEADER = "| " + " | ".join(traceability.COLUMNS) + " |\n" + "|---" * 9 + "|\n"


def row(ident="LED-01", code="`area/a.go`", tests="`TestReal`", state="LOCAL_DONE"):
    return f"| {ident} | r | s | o | {code} | {tests} | PG | {state} | n |\n"


class Traceability(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory()
        self.addCleanup(folder.cleanup)
        self.root = Path(folder.name)
        for name, text in {
            "backend/internal/modules/area/a.go": "package area\n",
            "backend/internal/modules/area/a_test.go": "func TestReal(t *testing.T) {\n// func TestGone(\n",
            "scripts/test_x.py": "class X:\n    def test_real(self):\n",
        }.items():
            path = self.root / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text(text, encoding="utf-8")

    def check(self, body):
        return traceability.problems(HEADER + body, self.root)

    def test_published_matrix(self):
        text = (traceability.ROOT / traceability.MATRIX).read_text(encoding="utf-8")
        self.assertEqual(traceability.problems(text), [])

    def test_existing_names_pass(self):
        self.assertEqual(self.check(row(tests="`TestReal`, `test_real`")), [])
        command = "\nRun `cd backend && go test -run '^TestReal$' ./internal/modules/area/...` or `<test>/x`.\n"
        self.assertEqual(self.check(row() + command), [])

    def test_missing_path_or_test_fails(self):
        for change, message in (
            ({"code": "`area/b.go`"}, "no path area/b.go"),
            ({"code": "`b.go`"}, "no path b.go"),
            ({"code": "`../outside/a.go`"}, "no path ../outside/a.go"),
            ({"tests": "`TestGone`"}, "no test named TestGone"),
            ({"tests": "`test_gone`"}, "no test named test_gone"),
        ):
            with self.subTest(message):
                self.assertEqual(self.check(row(**change)), [f"line 3: {message}"])

    def test_rows_stay_usable(self):
        for body, message in (
            (row(state="CERTIFIED"), "line 3: unknown state CERTIFIED"),
            (row(tests="none"), "line 3: LOCAL_DONE names no test"),
            (row() + row(), "line 4: LED-01 is repeated"),
            ("| LED-01 | r |\n", "line 3: a row needs 9 filled cells"),
            ("", "the matrix has no row"),
        ):
            with self.subTest(message):
                self.assertEqual(self.check(body), [message])
        self.assertEqual(self.check(row(tests="none", state="NOT_BUILT")), [])


if __name__ == "__main__":
    unittest.main()
