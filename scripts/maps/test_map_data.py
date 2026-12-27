"""Offline consumer checks for the signed Android map data offer."""
import base64
import copy
import hashlib
import json
import subprocess
import sys
import tempfile
import unittest
import zipfile
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
READER = ROOT / "scripts/maps/map_data.py"
SAMPLE = ROOT / "contracts/testdata/map/dist-kotlin-v1"
ORIGIN = "http://127.0.0.1:18766"


class MapDataTest(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.temp = Path(directory.name)
        self.properties = self.temp / "sample.properties"
        public_key = (SAMPLE / "test-key.pub").read_text().strip()
        self.properties.write_text(f"mapDistBaseUrl={ORIGIN}\nmapDistKeys=test-key:{public_key}\n")
        self.envelope = SAMPLE / "distribution.json"

    def invoke(self, *args, ok=True):
        result = subprocess.run([sys.executable, "-B", str(READER), *args], capture_output=True)
        if ok:
            self.assertEqual(result.returncode, 0, result.stderr)
        else:
            self.assertNotEqual(result.returncode, 0)
            self.assertEqual(result.stdout, b"")
            self.assertNotIn(b"Traceback", result.stderr)
        return result.stdout

    def test_signed_sample_and_local_files_match_the_android_addresses(self):
        args = ["--properties", self.properties, "--region", "test-rect", self.envelope]
        report = json.loads(self.invoke(*args))
        self.assertEqual(report["manifest_url"], ORIGIN + "/dados/mapa-dist/regions/test-rect/manifest")
        self.assertEqual(report["dependencies"], ["world"])
        self.assertEqual(report["rights"]["license"], "CC-BY-4.0")
        self.assertEqual(report["key_id"], "test-key")
        self.assertEqual(len(report["packages"]), 2)
        for pkg in report["packages"]:
            self.assertEqual(pkg["url"], ORIGIN + "/dados/mapa-dist/test-20261025.1/" + pkg["id"])
            local = (SAMPLE / pkg["path"]).read_bytes()
            self.assertEqual(len(local), pkg["bytes"])
            self.assertEqual(hashlib.sha256(local).hexdigest(), pkg["sha256"])
        raw = self.invoke("--manifest-only", *args)
        self.assertEqual(raw, base64.urlsafe_b64decode(json.loads(self.envelope.read_bytes())["manifest"] + "==="))
        self.assertEqual(hashlib.sha256(raw).hexdigest(), report["manifest_sha256"])

    def test_never_trust_the_fixture_in_an_app_build_or_a_different_region(self):
        self.invoke("--region", "test-rect", self.envelope, ok=False)
        self.invoke("--properties", self.properties, "--region", "brazil-parana-east", self.envelope, ok=False)

    def test_damaged_unsigned_ambiguous_and_oversized_envelopes_print_nothing(self):
        original = json.loads(self.envelope.read_bytes())
        bad = self.temp / "bad"
        for content in (json.dumps(dict(original, signature="A" * 86)).encode(),
                        json.dumps(dict(original, manifest_sha256="0" * 64)).encode(),
                        json.dumps(dict(original, algorithm="other")).encode(),
                        b'{"key_id":"ambiguous",' + self.envelope.read_bytes()[1:],
                        b" " * (1024 * 1024) + self.envelope.read_bytes()):
            bad.write_bytes(content)
            self.invoke("--properties", self.properties, "--region", "test-rect", bad, ok=False)

    def test_no_origin_injection_or_repeated_pins(self):
        original = self.properties.read_text()
        for value in ("http://example.org", "https://example.org@evil.invalid",
                      "https://example.org/path", "https://example.org?q=1", "https://example.org#x"):
            self.properties.write_text(original.replace(ORIGIN, value))
            self.invoke("--properties", self.properties, "--regions", ok=False)
        self.properties.write_text(original + original)
        self.invoke("--properties", self.properties, "--regions", ok=False)

    def test_no_unsafe_or_incomplete_package_set_even_from_a_trusted_signer(self):
        import importlib.util
        spec = importlib.util.spec_from_file_location("map_data", READER)
        reader = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(reader)
        good = json.loads((ROOT / "contracts/testdata/map/native-map-manifest-v1.json").read_text())
        for field, value in (("generation", "../index"), ("generation", "x?token"),
                             ("engine", dict(good["engine"], generator_sha="invalid")),
                             ("dependencies", ["missing"]), ("dependencies", ["world", "world"]),
                             ("rights", dict(good["rights"], redistribution=False)),
                             ("sources", []), ("packages", good["packages"] * 2)):
            with self.subTest(field=field), self.assertRaises(ValueError):
                reader.packages(dict(good, **{field: value}), "br-df", ORIGIN)
        for field, value in (("id", "../x"), ("path", "/tmp/map"), ("path", "a/../map"),
                             ("sha256", "x" * 64), ("bytes", True), ("bytes", -1)):
            altered = copy.deepcopy(good)
            altered["packages"][0][field] = value
            with self.subTest(field=field), self.assertRaises(ValueError):
                reader.packages(altered, "br-df", ORIGIN)
        self.assertEqual(len(reader.packages(good, "br-df", ORIGIN)), 3)

    def test_the_offer_matches_embedded_odbl_resources_and_every_brazil_leaf(self):
        vendor = ROOT / "maps/engine/vendor"
        offer = (vendor / "MAP_DATA.md").read_text()
        regions = json.loads(self.invoke("--regions"))
        self.assertEqual(len(regions), 23)
        self.assertEqual(regions["brazil-mato-grosso"],
                         "https://abastevo.com.br/dados/mapa-dist/regions/brazil-mato-grosso/manifest")
        data = {"assets/map_regions_brazil.txt": (ROOT / "data/src/main/assets/map_regions_brazil.txt").read_bytes()}
        with zipfile.ZipFile(vendor / "sdk-release.aar") as archive:
            self.assertFalse(any(name.endswith(".mwm") for name in archive.namelist()))
            inventory = json.loads(archive.read("assets/abastevo-map-licenses/resources.json"))
            for entry in inventory["resources"]:
                if entry["license"] == "ODbL-1.0":
                    raw = archive.read(entry["path"])
                    self.assertEqual(hashlib.sha256(raw).hexdigest(), entry["sha256"])
                    data[entry["path"]] = raw
        self.assertEqual(len(data), 4)
        for name, raw in data.items():
            self.assertIn(f"| `{name}` | {len(raw)} | `{hashlib.sha256(raw).hexdigest()}` |", offer)


if __name__ == "__main__":
    unittest.main()
