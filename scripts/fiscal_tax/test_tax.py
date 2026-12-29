"""Decimal results against the hand-worked and generated shared vectors."""

import ast
import copy
import unittest
from decimal import Decimal
from pathlib import Path

import engine
import vectors


class SharedVectorTests(unittest.TestCase):
    maxDiff = None

    @classmethod
    def setUpClass(cls):
        cls.named = vectors.load(vectors.NAMED)
        cls.table = engine.Table(cls.named["table"], True)

    def test_named_cases(self):
        self.assertGreaterEqual(len(self.named["cases"]), 140)
        for case in self.named["cases"]:
            with self.subTest(case=case["id"]):
                wanted = {k: case[k] for k in ("expected", "refusal") if k in case}
                self.assertEqual(len(wanted), 1)
                got = vectors.result(self.table, case["kind"], case["input"])
                self.assertEqual(got, wanted)

    def test_generated_file_is_reproducible(self):
        committed = vectors.GENERATED.read_text(encoding="utf-8")
        self.assertEqual(vectors.render(), committed)
        cases = vectors.load(vectors.GENERATED)["cases"]
        self.assertGreater(sum("expected" in case for case in cases), 250)

    def test_table_is_synthetic_and_refused_as_reviewed(self):
        table = self.named["table"]
        for rows in table.values():
            for row in rows:
                self.assertTrue(row["evidence"]["synthetic"])
                self.assertNotIn("reviewer", row["evidence"])
        with self.assertRaises(engine.Refused) as caught:
            engine.Table(table, False)
        self.assertEqual(caught.exception.reason, ["UNREVIEWED", "rate.evidence"])

    def test_missing_window_is_refused(self):
        table = copy.deepcopy(self.named["table"])
        table["windows"] = []
        case = self.named["cases"][0]
        got = vectors.result(engine.Table(table, True), case["kind"], case["input"])
        self.assertEqual(got, {"refusal": ["NO_WINDOW", "date"]})

    def test_display_only_window_collects_nothing(self):
        cases = self.named["cases"] + vectors.load(vectors.GENERATED)["cases"]
        checked = 0
        for case in cases:
            date = case["input"].get("date", "")
            if "expected" not in case or not "2027-01-01" <= date <= "2027-02-28":
                continue
            checked += 1
            self.assertTrue(all(row[2] == 0 for row in case["expected"]["totals"]))
        self.assertGreater(checked, 30)

    def test_no_binary_floating_point(self):
        tree = ast.parse(Path(engine.__file__).read_text(encoding="utf-8"))
        for node in ast.walk(tree):
            if isinstance(node, ast.Constant):
                self.assertNotIsInstance(node.value, float)
            if isinstance(node, ast.Name):
                self.assertNotEqual(node.id, "float")
        self.assertEqual(engine.EXACT.prec, 120)
        self.assertEqual(engine.number("rate", "10.4"), Decimal("10.4"))


if __name__ == "__main__":
    unittest.main()
