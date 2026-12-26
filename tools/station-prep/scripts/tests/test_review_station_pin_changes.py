import hashlib
import json
from pathlib import Path
import stat
import sys
import tempfile
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parents[1]))
import review_station_pin_changes as review


def write_rows(path, rows):
    raw = b"".join(json.dumps(row).encode() + b"\n" for row in rows)
    path.write_bytes(raw)
    return {"bytes": len(raw), "sha256": hashlib.sha256(raw).hexdigest()}


class PinReviewTest(unittest.TestCase):
    def setUp(self):
        root = tempfile.TemporaryDirectory()
        self.addCleanup(root.cleanup)
        self.before, self.after, self.a2 = [Path(root.name, p) for p in ("old", "new", "a2")]
        self.output = Path(root.name, "private.json")
        self.ids = [f"{i:014}" for i in range(6)]
        for directory in (self.before, self.after, self.a2):
            directory.mkdir()
        self.pin = {"schema_version": "station-location-tier-v1", "tier": "L3_ANP",
                    "quality": "anp-reported", "provider": "anp-revendedores-api",
                    "latitude_deg": "-15", "longitude_deg": "-48"}
        self.old = [dict(self.pin, cnpj=k) for k in self.ids]
        self.old[1].update(tier="L1_ADDRESS", quality="reviewed", provider="registry-api")
        self.old[3].update(provider="manual", quality="reviewed", tier="L1_CNPJ")
        self.old[4].update(provider="openstreetmap", quality="osm-mapped", tier="L2_CNPJ")
        self.new = [dict(self.pin, cnpj=self.ids[i]) for i in (1, 2)]
        self.decisions = [dict(schema_version="abastevo.national-match-decision-v1", cnpj=k, uf="GO",
                               reason="missing_osm" if i in (1, 2) else "outside_municipality")
                          for i, k in enumerate(self.ids[:-1])]
        self.prepare()

    def prepare(self):
        decisions = write_rows(self.a2 / "decisions.ndjson", self.decisions)
        summary = {"format": "abastevo.national-match-summary-v1",
                   "inputs": {"malha_sha256": "a" * 64, "registry_sha256": "b" * 64},
                   "outputs": {"decisions_ndjson": decisions}}
        (self.a2 / "summary.json").write_text(json.dumps(summary))
        for folder, rows in [(self.before, self.old), (self.after, self.new)]:
            descriptor = write_rows(folder / "locations.ndjson", rows)
            manifest = {"format": "abastevo.station-location-tiers-v1", "generation": folder.name,
                        "schema_version": "station-location-tier-v1",
                        "inputs": {"registry_sha256": "b" * 64, "a2_decisions_sha256": decisions["sha256"]},
                        "files": {"locations.ndjson": descriptor}, "counts": {"total": len(rows)}}
            (folder / "locations-manifest.json").write_text(json.dumps(manifest))

    def check(self):
        return review.compare(self.before, self.after, self.a2, self.output)

    def test_only_omitted_or_downgraded_anp_locations_need_private_review(self):
        original = (self.before / "locations.ndjson").read_bytes()
        self.assertEqual(self.check(), 3)
        report = json.loads(self.output.read_text())
        self.assertEqual([r["cnpj"] for r in report["pending"]], [self.ids[i] for i in (0, 1, 5)])
        self.assertEqual(report["pending"][0]["reason"], "outside_municipality")
        self.assertEqual(report["pending"][1]["new_tier"], "L3_ANP")
        self.assertEqual(report["pending"][2]["reason"], "absent_from_new_registry")
        self.assertEqual(stat.S_IMODE(self.output.stat().st_mode), 0o600)
        self.assertNotIn("latitude", self.output.read_text())
        self.assertNotIn("longitude", self.output.read_text())
        self.assertEqual((self.before / "locations.ndjson").read_bytes(), original)
        with self.assertRaises(FileExistsError):
            self.check()

    def test_tamper_duplicate_key_and_cross_generation_fail_before_output(self):
        for fault in ("old", "new", "decisions", "duplicate", "mismatch", "missing_malha"):
            with self.subTest(fault=fault):
                self.prepare()
                if fault in ("old", "new", "decisions"):
                    file = {"old": self.before / "locations.ndjson",
                            "new": self.after / "locations.ndjson",
                            "decisions": self.a2 / "decisions.ndjson"}[fault]
                    file.write_bytes(file.read_bytes().replace(b"0000", b"1111"))
                elif fault == "duplicate":
                    self.old.append(self.old[0])
                    self.prepare()
                    self.old.pop()
                elif fault == "mismatch":
                    path = self.after / "locations-manifest.json"
                    obj = json.loads(path.read_text())
                    obj["inputs"]["a2_decisions_sha256"] = "c" * 64
                    path.write_text(json.dumps(obj))
                else:
                    path = self.a2 / "summary.json"
                    obj = json.loads(path.read_text())
                    del obj["inputs"]["malha_sha256"]
                    path.write_text(json.dumps(obj))
                with self.assertRaises(ValueError):
                    self.check()
                self.assertFalse(self.output.exists())


if __name__ == "__main__":
    unittest.main()
