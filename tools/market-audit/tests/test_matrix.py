"""BUC-MARKET-AUDIT-MATRIX. Known defects run apart from the required behaviour."""

import unittest
import unittest.mock
from pathlib import Path

from support import READER, Case, needs_reader

from market_audit import admission, cases, matrix
from market_audit.report import Problem

REQUIRED = {
    "header-repeated",
    "columns-reordered",
    "header-spaces-accents",
    "place-accents",
    "tab-other-month",
    "title-other-month",
    "percentages-absent",
    "percentages-without-marker",
    "column-missing",
    "text-delimiter-comma",
    "text-delimiter-colon",
    "text-bom",
    "text-invalid-utf8",
    "count-negative",
    "text-negative",
    "text-decimal-zero",
    "text-fraction",
    "row-repeated",
    "text-row-repeated",
    "place-unknown",
    "month-missing",
    "new-year",
    "archive-truncated",
    "archive-extra-member",
    "archive-digest",
    "workbook-digest",
    "workbook-html",
    "archive-html",
}


class List(unittest.TestCase):
    def test_every_requested_change_has_a_case_and_names_are_unique(self):
        names = [c.name for g in matrix.NAMES for c in matrix.Bench.cases(g)]
        self.assertEqual(len(names), len(set(names)))
        self.assertLessEqual(REQUIRED, set(names))
        for group in ("fleet", "renavam", "admission"):
            for case in matrix.Bench.cases(group):
                self.assertIn(case.decision, ("supported", "reject", "review"), case)
                if case.decision == "supported" and case.audit != "pass":
                    self.assertTrue(case.finds, case.name)

    def test_admission_never_opens_a_socket(self):
        import socket

        def stop(*_, **__):
            raise Problem("network-attempt", "offline")

        with unittest.mock.patch.object(socket, "create_connection", stop):
            for case in admission.ADMISSION:
                with self.subTest(case.name):
                    self.assertNotEqual(admission.outcome(case)[0], "network")


@needs_reader
class Matrix(Case):
    def matrix(self, *groups):
        args = ["matrix", "--reader", READER, "--output", self.out]
        for group in groups:
            args += ["--group", group]
        return self.call(*args)

    def result(self):
        return {
            row[0]: row[-1]
            for table in self.report()["tables"]
            for row in table["rows"]
        }

    def test_fleet_workbooks(self):
        self.assertEqual(self.matrix("fleet"), 0, self.stdout)
        self.assertEqual(len(self.result()), len(cases.FLEET))

    def test_renavam_files(self):
        self.assertEqual(self.matrix("renavam"), 0, self.stdout)
        self.assertEqual(len(self.result()), len(cases.RENAVAM))

    def test_admission_and_process(self):
        self.assertEqual(self.matrix("admission", "process"), 0, self.stdout)

    def test_a_wrong_expectation_is_reported(self):
        """The matrix must be able to fail."""
        wrong = cases.Case("wrong", "reject", "x", cases.corpus, "invalid_count")
        with unittest.mock.patch.dict(cases.GROUPS, {"fleet": (wrong,)}):
            self.assertEqual(self.matrix("fleet"), 1)
        self.assertEqual(self.result(), {"wrong": "DIFFERENT"})

    def test_one_case_is_found_in_any_group(self):
        """A known defect stays a divergence when it is asked for by name."""
        args = ("matrix", "--reader", READER, "--output", self.out, "--case")
        for name, code, group in (
            ("new-year", 0, "fleet"),
            ("missing-label-capitals", 1, "defects"),
        ):
            with self.subTest(name):
                self.assertEqual(self.call(*args, name), code, self.stderr)
                self.assertEqual(self.report()["subject"], {"groups": [group]})
                self.assertEqual(list(self.result()), [name])

    def test_an_unknown_case_is_an_operational_error(self):
        code = self.call(
            *("matrix", "--reader", READER, "--output", self.out, "--case", "none")
        )
        self.assertEqual(code, 2)
        self.assertFalse(Path(self.out).exists())


@needs_reader
class KnownDefects(Case):
    """Reproductions, not requirements. A fixed reader makes this class fail.

    Then move the case to its group in `cases.py` and delete it from `DEFECTS`.
    """

    def test_recorded_defects_are_still_reproduced(self):
        args = (
            "matrix",
            "--reader",
            READER,
            "--output",
            self.out,
            "--group",
            "defects",
        )
        self.assertEqual(self.call(*args), 1)
        notes = {r["type"]: r["note"] for r in self.rows()}
        wanted = {d.name for d in (*cases.DEFECTS, *admission.DEFECTS)}
        self.assertEqual(set(notes), wanted)
        for name, note in notes.items():
            self.assertTrue(note.startswith("reproduced"), f"{name}: {note}")


if __name__ == "__main__":
    unittest.main()
