"""Contract tests for the public generated pixel benchmark."""
import hashlib
import json
from pathlib import Path
import runpy
import tempfile
import unittest


scorer = runpy.run_path(str(Path(__file__).resolve().parents[1] / "score-synthetic-boards.py"))


class SyntheticBoardsTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.cases = scorer["catalog"]()
        cls.records = [
            dict(id=i, sha256=hashlib.sha256(str(i).encode()).hexdigest(), elapsed_ms=50, views=2,
                 rows=sorted(sample["rows"]), conditional=sample["warning"], unresolved=False)
            for i, sample in cls.cases.items()
        ]

    def measure(self, rows):
        with tempfile.TemporaryDirectory() as work:
            path = Path(work) / "results.jsonl"
            path.write_text("".join(json.dumps(r) + "\n" for r in rows), encoding="utf-8")
            return scorer["measure"](self.cases, [path])

    def test_catalog_and_clean_replay(self):
        self.assertEqual(len(self.cases), 2640)
        summary = self.measure(reversed(self.records))
        self.assertEqual(summary["overall"]["exact"], 12000)
        self.assertEqual(summary["overall"]["clean"], 2640)
        self.assertEqual(summary["overall"]["warnings"], 400)
        self.assertEqual(summary["level"]["negative"]["images"], 240)
        self.assertEqual(len(summary["family"]), 20)

    def test_mismatched_amounts_missing_alerts_and_false_positives(self):
        rows = list(self.records)
        i = next(j for j, r in enumerate(rows) if r["conditional"])
        fuel, price = rows[i]["rows"][0]
        rows[i] = dict(rows[i], conditional=False, rows=[(fuel, price + 1)], elapsed_ms=15_001)
        rows[-1] = dict(rows[-1], rows=[(fuel, price)])
        report = self.measure(rows)
        self.assertEqual(report["overall"]["missed"], 5)
        self.assertEqual(report["overall"]["wrong"], 2)
        self.assertEqual(report["overall"]["missed_warnings"], 1)
        self.assertEqual(report["overall"]["over_15s"], 1)
        self.assertEqual(report["level"]["negative"]["wrong"], 1)
        self.assertEqual(report["overall"]["clean"], 2638)

    def test_rejects_missing_reused_or_malformed_results(self):
        first = self.records[0]
        for change in (dict(id=1), dict(id=-1), dict(id=False), dict(views=0), dict(views=5),
                       dict(sha256=self.records[1]["sha256"]), dict(conditional=1), dict(sha256="bad"),
                       dict(elapsed_ms=-1), dict(rows=first["rows"] * 2), dict(rows=[("ETHANOL", 123.5)])):
            with self.subTest(fields=list(change)), self.assertRaises(ValueError):
                self.measure([dict(first, **change)] + self.records[1:])
        with self.assertRaises(ValueError):
            self.measure(self.records[:-1])
