import json
import tempfile
import unittest
from pathlib import Path

from profile_queue import assignments, dispatch, inspect_batch


class ProfilesTest(unittest.TestCase):
    def setUp(self):
        self.places = {
            "a": {
                "models": {
                    "top": [
                        {"name": name} for name in ["VW/A", "VW/A", "VW/A II", "R/C"]
                    ]
                }
            },
            "b": {"models": {"top": [{"name": "VW/A II"}, {"name": "FIAT/B"}]}},
        }

    def test_no_duplicate_or_alias_and_stable_ties(self):
        rows = assignments(self.places, ["one", "two"], 10, {"R/C"})
        self.assertEqual(
            rows,
            [
                ("001", "VW/A II", 2, "one"),
                ("002", "FIAT/B", 1, "two"),
                ("003", "VW/A", 1, "one"),
            ],
        )
        self.assertEqual(
            assignments(self.places, ["one", "two"], 2, set(), True), rows[:2]
        )

    def test_reject_duplicate_or_invalid_owner(self):
        for workers in [[], ["a", "a"], ["../a"], [""]]:
            with self.assertRaises(ValueError):
                assignments(self.places, workers, 1, set())

    def test_resume_without_overwriting_or_accepting_wrong_model(self):
        with tempfile.TemporaryDirectory() as folder:
            path = Path(folder) / "review"
            rows = assignments(self.places, ["one"], 1, set())
            dispatch(path, rows)
            with self.assertRaises(FileExistsError):
                dispatch(path, rows)
            self.assertEqual(inspect_batch(path), ["001 incomplete"])
            (path / "registros/001.json").write_text(
                json.dumps({"id": "001", "modelo": "VW/A", "agente": "one"})
            )
            (path / "png/001.png").write_bytes(b"wrong")
            self.assertIn("001 assignment mismatch", inspect_batch(path))

    def test_review_rejects_unsafe_sources_black_body_and_repetition(self):
        with tempfile.TemporaryDirectory() as folder:
            path = Path(folder) / "review"
            rows = assignments(self.places, ["one"], 2, set())
            dispatch(path, rows)
            for key, model, _, worker in rows:
                (path / "registros" / f"{key}.json").write_text(
                    json.dumps(
                        {
                            "id": key,
                            "modelo": model,
                            "agente": worker,
                            "cor": "preta",
                            "fontes": ["https://["],
                            "nota": "review",
                            "prompt": "profile",
                            "status": "review",
                        }
                    )
                )
                (path / "png" / f"{key}.png").write_bytes(b"missing")
            issues = inspect_batch(path)
            self.assertIn("001 missing sources", issues)
            self.assertIn("001 expected RGBA PNG", issues)
            self.assertIn("002 duplicate file", issues)
            self.assertIn("002 black body", issues)
