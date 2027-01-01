"""Integrity and scorer-schema checks for the reserved OCR fixtures."""

from __future__ import annotations

import hashlib
import json
import unittest
from pathlib import Path

from PIL import Image

ROOT = Path(__file__).resolve().parent.parent / "corpus" / "reserve"


class ReserveCorpusTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls) -> None:
        cls.manifest = json.loads((ROOT / "manifest.json").read_text(encoding="utf-8"))
        cls.samples = cls.manifest["samples"]

    def test_manifest_has_scorer_fields_and_frozen_counts(self) -> None:
        self.assertEqual(self.manifest["schema_version"], 1)
        self.assertEqual(
            self.manifest["corpus"], "reserved-brazilian-fuel-board-alignment-v1"
        )
        self.assertEqual(len(self.samples), 32)
        self.assertEqual(self.manifest["summary"]["images"], 32)
        self.assertEqual(self.manifest["summary"]["negative"], 4)
        self.assertEqual(self.manifest["summary"]["ambiguous"], 2)
        self.assertEqual(len({sample["file"] for sample in self.samples}), 32)
        for sample in self.samples:
            with self.subTest(sample_id=sample["id"]):
                self.assertTrue(sample["file"].endswith(".jpg"))
                self.assertIsInstance(sample["tags"], list)
                self.assertIsInstance(sample["expected_rows"], list)
                self.assertIsInstance(sample["conditional_required"], bool)
                self.assertEqual(
                    sample["conditional_required"], bool(sample["payment_hint"])
                )
                self.assertRegex(sample["sha256"], r"^[a-f0-9]{64}$")

    def test_frozen_jpeg_membership_hashes_and_dimensions(self) -> None:
        expected_files = {sample["file"] for sample in self.samples}
        actual_files = {path.name for path in (ROOT / "images").glob("*.jpg")}
        self.assertEqual(actual_files, expected_files)
        for sample in self.samples:
            path = ROOT / "images" / sample["file"]
            with self.subTest(sample_id=sample["id"]):
                self.assertEqual(
                    hashlib.sha256(path.read_bytes()).hexdigest(), sample["sha256"]
                )
                with Image.open(path) as image:
                    self.assertEqual(image.format, "JPEG")
                    self.assertEqual(image.size, (1200, 860))
                    image.verify()

    def test_visible_offer_amounts_match_answer_keys(self) -> None:
        for sample in self.samples:
            with self.subTest(sample_id=sample["id"]):
                expected = {row["milli_brl"] for row in sample["expected_rows"]}
                visible = set()
                for row in sample["visual_rows"]:
                    if row["disposition"] != "offer":
                        continue
                    value = row["display"].removeprefix("R$ ").replace(",", ".")
                    whole, fraction = value.split(".")
                    visible.add(int(whole) * 1000 + int(fraction.ljust(3, "0")))
                self.assertEqual(visible, expected)

    def test_negative_and_ambiguous_rows_are_not_auto_assigned(self) -> None:
        for sample in self.samples:
            if sample["class"] in {"hard-negative", "ambiguous"}:
                with self.subTest(sample_id=sample["id"]):
                    self.assertEqual(sample["expected_rows"], [])
        ambiguous = [
            sample for sample in self.samples if sample["class"] == "ambiguous"
        ]
        self.assertEqual(len(ambiguous), 2)
        self.assertTrue(all(sample["manual_prices"] for sample in ambiguous))


if __name__ == "__main__":
    unittest.main()
