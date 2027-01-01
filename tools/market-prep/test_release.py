"""Synthetic statistical controls, never used as a site input."""

import json
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import geography

import release

WHOLE = dict.fromkeys([*geography.CITIES, *geography.STATES, "BR"])


class ReleaseTest(unittest.TestCase):
    def test_an_edition_has_the_ibge_table_and_nothing_else(self):
        release.covered(WHOLE)
        for missing, unknown in (
            (["5107925"], []),
            (["MT"], []),
            (["BR"], []),
            ([], ["5107999"]),
            ([], ["XX"]),
            (["5107925"], ["5107999"]),
        ):
            places = {k: v for k, v in WHOLE.items() if k not in missing}
            places |= dict.fromkeys(unknown)
            with (
                self.subTest(missing=missing, unknown=unknown),
                self.assertRaises(release.Coverage) as caught,
            ):
                release.covered(places)
            for code in missing + unknown:
                self.assertIn(code, str(caught.exception))
        # Almost everything is missing. The message stays short.
        with self.assertRaisesRegex(release.Coverage, "5571 .*missing") as caught:
            release.covered({k: None for k in WHOLE if len(k) == 2})
        self.assertLess(len(str(caught.exception)), 300)

    def test_a_person_cannot_prepare_an_edition_without_a_municipality(self):
        """The command of docs/product/market.md, with Sorriso left out."""
        places = {k: v for k, v in WHOLE.items() if k != "5107925"}
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder)
            for name in ("fleet", "models"):
                (root / name).write_text(
                    json.dumps(
                        {"month": "2026-10", "months": ["2026-10"], "places": places}
                    )
                )
            argv = ["release.py", "--dest", str(root / "edition"), "prepare"]
            argv += ["--fleet", str(root / "fleet"), "--models", str(root / "models")]
            argv += ["--reviewed", "2026-12-30"]
            with (
                patch("sys.argv", argv),
                self.assertRaisesRegex(release.Coverage, "1 .*missing.*5107925"),
            ):
                release.main()
            self.assertFalse((root / "edition").exists())

    def test_annual_types(self):
        rows = [("X", 1), ("Y", 2)]
        self.assertEqual(
            release.vehicle_types(rows, 3, {"X": 2, "Y": 0}, 2)[0]["previous"], 2
        )
        for bad in ({"X": 2}, {"X": 0, "Y": 1}, {"X": -1, "Y": 3}):
            with self.assertRaisesRegex(ValueError, "annual"):
                release.vehicle_types(rows, 3, bad, 2)

    def test_civil_comparisons_and_shares(self):
        history = [880] + [None] * 10 + [1000, 1100]
        self.assertEqual(release.change(history, 1), {"delta": 100, "percent": 10})
        self.assertEqual(release.change(history, 12), {"delta": 220, "percent": 25})
        self.assertEqual(release.share(220, 1100), 20)
        self.assertIsNone(release.change([40, None, 0], 1))
        self.assertIsNone(release.change([1, 2], 12))
        self.assertEqual(release.change([0, 5], 1), {"delta": 5, "percent": None})
        self.assertEqual(release.change([5, 0], 1), {"delta": -5, "percent": -100})
        self.assertEqual(release.change([5, 5], 1), {"delta": 0, "percent": 0})
        self.assertEqual(release.calendar("2026-01", 2), ["2025-12", "2026-01"])

    def test_reject_noncanonical_date_and_inverted_ranks(self):
        with self.assertRaisesRegex(ValueError, "review date"):
            release.assemble(
                {"month": "2026-10", "months": ["2026-10"]}, {}, "20261230"
            )
        for rows in ([["A", 2], ["B", 3]], [["B", 1], ["A", 1]]):
            with self.assertRaisesRegex(ValueError, "order"):
                release.ranked(rows, sum(n for _, n in rows), 0)

    def test_bad_composition(self):
        with self.assertRaises(ValueError):
            release.ranked([["A", 30], ["B", 1]], 5, 1)
        with self.assertRaises(ValueError):
            release.ranked([["B", 1], ["B", 1]], 10, 0)
        self.assertEqual(
            release.ranked([[str(i), 1] for i in range(10)], 16, 2)["other"], 4
        )

    def test_atomic_promotion_reimport_correction_and_recovery(self):
        with tempfile.TemporaryDirectory() as folder:
            dest = Path(folder)

            def save(n):
                release.publish(dest, {"places": {"BR": {"total": n}}}, {"version": 1})

            save(1)
            original = (dest / "manifest.json").read_bytes()
            compress = release.gzip.compress

            def portable(*args, **kwargs):
                data = compress(*args, **kwargs)
                return data[:9] + bytes([255]) + data[10:]

            with patch.object(release.gzip, "compress", portable):
                save(1)
            self.assertEqual((dest / "manifest.json").read_bytes(), original)
            with release.exclusive(dest):
                self.assertRaises(BlockingIOError, save, 2)
            self.assertEqual((dest / "manifest.json").read_bytes(), original)
            save(2)
            self.assertNotEqual((dest / "manifest.json").read_bytes(), original)
            bad = dict(json.loads(original), sha256="0" * 64)
            self.assertRaises(ValueError, release.restore, dest, bad)
            self.assertEqual(release.read(dest)["places"]["BR"]["total"], 2)
            release.restore(dest, json.loads(original))
            self.assertEqual(release.read(dest)["places"]["BR"]["total"], 1)
