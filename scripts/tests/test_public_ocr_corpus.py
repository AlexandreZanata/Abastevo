"""Integrity checks for the public OCR evaluation inputs, independent of ML Kit."""
import hashlib
import json
import unittest
from collections import Counter
from pathlib import Path

SCRIPTS = Path(__file__).resolve().parents[1]


class PublicOcrCorpusTest(unittest.TestCase):
    def test_partition_answers_and_image_identity(self):
        digests = set()
        owners = {}
        splits = Counter()
        for directory in ("ocr-eval/corpus", "ocr-scenes"):
            root = SCRIPTS / directory
            manifest = json.loads((root / "manifest.json").read_text(encoding="utf-8"))
            samples = manifest["samples"]
            files = {sample["file"] for sample in samples}
            self.assertEqual(len(samples), len(files))
            self.assertEqual(files, {p.name for p in (root / "images").iterdir()})
            for sample in samples:
                name = sample["file"]
                with self.subTest(name=name):
                    self.assertRegex(name, r"^[a-z0-9-]+\.jpg$")
                    path = root / "images" / name
                    self.assertFalse(path.is_symlink())
                    data = path.read_bytes()
                    self.assertTrue(data.startswith(b"\xff\xd8") and data.endswith(b"\xff\xd9"))
                    self.assertNotIn(b"Exif\x00\x00", data)
                    self.assertEqual(hashlib.sha256(data).hexdigest(), sample["sha256"])
                    self.assertNotIn(sample["sha256"], digests)
                    digests.add(sample["sha256"])
                    splits[sample["split"]] += 1
                    rows = sample["expected_rows"]
                    self.assertEqual(sample["class"] == "offers", bool(rows))
                    self.assertEqual(len(rows), len({r["fuel"] for r in rows}))
                    self.assertEqual(bool(sample["payment_hint"]), sample["conditional_required"])
                    if directory == "ocr-scenes":
                        self.assertEqual(sample["split"], "challenge")
                        self.assertEqual(len(data), sample["bytes"])
                        self.assertIn(b"c2pa", data)
                    else:
                        self.assertEqual(len(data), sample["image"]["bytes"])
                        owner = owners.setdefault(sample["family"], sample["split"])
                        self.assertEqual(owner, sample["split"])
                        for source, expected in (
                            ("offer", [r["milli_brl"] for r in rows]),
                            ("manual", sample["manual_prices"]),
                        ):
                            self.assertEqual(expected, [
                                r["milli_brl"] for r in sample["visual_rows"] if r["disposition"] == source
                            ])
        self.assertEqual(splits, {"development": 864, "held-out": 432, "challenge": 13})
        self.assertEqual(Counter(owners.values()), {"development": 8, "held-out": 4})


    def test_device_input_is_unlabeled_and_checked_before_and_after_recognition(self):
        import io
        import runpy
        import tarfile
        runner = runpy.run_path(str(SCRIPTS / "ocr-eval/device.py"))
        root, challenge = runner["inputs"]("challenge")
        batch = challenge[:2]
        payload = runner["archive"](root, batch)
        with tarfile.open(fileobj=io.BytesIO(payload)) as archive:
            self.assertEqual(archive.getnames(), ["0000.jpg", "0001.jpg"])
            for entry, sample in zip(archive, batch):
                self.assertEqual(hashlib.sha256(archive.extractfile(entry).read()).hexdigest(), sample["sha256"])
        records = [
            {
                "file": f"{i:04}.jpg", "status": "recognized", "input_sha256": s["sha256"],
                "elapsed_ms": 1, "rows": [], "orphans": [], "conditional": False,
                "view_tokens": [{"text": "private"}],
            }
            for i, s in enumerate(batch)
        ]
        result = runner["match"](batch, records)
        self.assertEqual([r["file"] for r in result], [s["file"] for s in batch])
        self.assertNotIn("view_tokens", result[0])
        for invalid in (records[:1], records[::-1], [records[0], records[0]],
                        [dict(records[0], input_sha256="0"*64), records[1]]):
            with self.assertRaises(ValueError):
                runner["match"](batch, invalid)
        for sample in (dict(batch[0], file="../photo.jpg"), dict(batch[0], sha256="0"*64)):
            with self.assertRaises(ValueError):
                runner["archive"](root, [sample])

    def test_supplemental_boards_use_frozen_inputs_and_anonymous_names(self):
        import io
        import runpy
        import tarfile

        runner = runpy.run_path(str(SCRIPTS / "ocr-eval/device.py"))
        hashes = {
            row["sha256"]
            for split in ("development", "held-out", "challenge")
            for row in runner["inputs"](split)[1]
        }
        for split, count in (
            ("stress-development", 80), ("stress-held-out", 80), ("extended", 8), ("reserve", 32),
            ("price-order", 3), ("fractions", 24), ("fraction-check", 12), ("currency", 3),
        ):
            images, samples = runner["inputs"](split)
            self.assertEqual(len(samples), count)
            if split == "extended":
                self.assertEqual(sum(len(s["expected_rows"]) for s in samples), 16)
                self.assertEqual(sum(len(s["manual_prices"]) for s in samples), 4)
                self.assertEqual(sum(s["conditional_required"] for s in samples), 2)
                self.assertEqual(sum(not (s["expected_rows"] or s["manual_prices"]) for s in samples), 1)
                self.assertEqual({s["file"] for s in samples}, {p.name for p in images.iterdir()})
            if split in {"price-order", "currency"}:
                self.assertEqual(sum(len(s["expected_rows"]) for s in samples), 9)
                self.assertEqual(sum(s["conditional_required"] for s in samples), 1)
                self.assertEqual({s["file"] for s in samples}, {p.name for p in images.iterdir()})
            if split == "fraction-check":
                self.assertEqual({s["file"] for s in samples}, {p.name for p in images.iterdir()})
                self.assertEqual(sum(s["scenario"] == "raised-final-digit" for s in samples), 6)
                self.assertEqual(sum(s["scenario"] == "two-decimal-control" for s in samples), 4)
                self.assertEqual(sum(s["scenario"] == "normal-three-decimals" for s in samples), 2)
            if split == "fractions":
                self.assertEqual({s["file"] for s in samples}, {p.name for p in images.iterdir()})
                self.assertEqual(sum(s["scenario"] == "raised-final-digit" for s in samples), 12)
                self.assertEqual(sum(s["scenario"] == "two-decimal-control" for s in samples), 6)
                self.assertEqual(sum(s["scenario"] == "normal-three-decimals" for s in samples), 4)
                self.assertEqual(sum(s["scenario"] == "no-price" for s in samples), 2)
            self.assertTrue(hashes.isdisjoint(row["sha256"] for row in samples))
            hashes.update(row["sha256"] for row in samples)
            with tarfile.open(fileobj=io.BytesIO(runner["archive"](images, samples))) as archive:
                for index, sample in enumerate(samples):
                    entry = archive.getmembers()[index]
                    self.assertEqual(entry.name, f"{index:04}" + Path(sample["file"]).suffix)
                    data = archive.extractfile(entry).read()
                    self.assertEqual(hashlib.sha256(data).hexdigest(), sample["sha256"])
                    self.assertEqual(sample["conditional_required"], bool(sample.get("payment_hint")))
                    if split in {"extended", "price-order", "currency"}:
                        self.assertEqual(sample["bytes"], len(data))
                        if entry.name.endswith(".jpg"):
                            self.assertIn(b"c2pa", data)
                        else:
                            self.assertTrue(data.startswith(b"\x89PNG\r\n\x1a\n"))
                    if split in {"fractions", "fraction-check"}:
                        self.assertEqual(sample["image"]["bytes"], len(data))
                self.assertEqual(len(archive.getmembers()), count)
        self.assertEqual(len(hashes), 1551)
