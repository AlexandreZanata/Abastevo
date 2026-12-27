import hashlib
import importlib.util
import json
import io
from pathlib import Path
import re
import tempfile
import unittest
import zipfile
import xml.etree.ElementTree as ET

script = Path(__file__).with_name('audit-comaps-release.py')
spec = importlib.util.spec_from_file_location('audit', script)
audit = importlib.util.module_from_spec(spec)
spec.loader.exec_module(audit)


class LicenseInventoryTest(unittest.TestCase):
    def test_public_credits_separate_the_engine_and_map_data_in_each_language(self):
        root = audit.REPO_ROOT
        resources = root / 'app/src/main/res'
        for folder in ('values', 'values-de', 'values-es', 'values-fr', 'values-ja',
                       'values-pt-rBR', 'values-ru', 'values-zh-rCN'):
            with self.subTest(folder=folder):
                texts = {entry.get('name'): ''.join(entry.itertext())
                         for path in (resources / folder).glob('*.xml')
                         for entry in ET.parse(path).findall('string')}
                for owner in ('OpenStreetMap', '©', 'ODbL'):
                    self.assertIn(owner, texts['map_attribution'])
                self.assertIn('CoMaps', texts['map_engine_credits'])
                self.assertIn('Apache', texts['map_engine_license'])
        readme = (root / 'README.md').read_text()
        for ref in ('maps/engine/vendor/SOURCE_OFFER.md', 'maps/engine/vendor/NOTICE',
                    'maps/engine/vendor/LICENSE', 'https://www.openstreetmap.org/copyright'):
            self.assertIn(ref, readme)

    def test_sbom_lists_every_patch_in_the_build_and_source_offer(self):
        vendor = audit.REPO_ROOT / 'maps/engine/vendor'
        builder = script.with_name('build-comaps-aar.sh').read_text()
        expected = re.findall(r'\$repo_root/(maps/engine/upstream/[\w-]+\.patch)', builder)
        self.assertTrue(expected)
        offer = (vendor / 'SOURCE_OFFER.md').read_text()
        for patch in expected:
            self.assertTrue((audit.REPO_ROOT / patch).is_file(), patch)
            self.assertIn(f'](../upstream/{Path(patch).name})', offer)

        pinned = json.loads((vendor / 'sbom.cdx.json').read_text())
        with tempfile.TemporaryDirectory() as temporary:
            out = Path(temporary) / 'sbom.json'
            audit.write_sbom(out, {'upstream_sha': pinned['metadata']['component']['version'],
                                   'components': [], 'artifacts': {}})
            generated = json.loads(out.read_text())
        for source, sbom in [('generator', generated), ('vendor', pinned)]:
            with self.subTest(source=source):
                core, = [c for c in sbom['components'] if c['name'] == 'comaps/comaps']
                patches = [p['value'] for p in core['properties'] if p['name'] == 'abastevo:patch']
                self.assertEqual(expected, patches)

    def test_source_offer_and_inventory_identify_the_actual_aar_and_its_code(self):
        vendor = audit.REPO_ROOT / "maps/engine/vendor"
        offer = (vendor / "SOURCE_OFFER.md").read_text()
        sbom = json.loads((vendor / "sbom.cdx.json").read_text())
        files = [component for component in sbom["components"] if component["type"] == "file"]
        by_name = {component["name"]: component for component in files}
        self.assertEqual(len(files), len(by_name))
        aar = vendor / "sdk-release.aar"
        self.assertIn(hashlib.sha256(aar.read_bytes()).hexdigest(), offer)
        self.assertIn(f"{aar.stat().st_size:,} bytes", offer)
        with zipfile.ZipFile(aar) as sdk:
            native = {name for name in sdk.namelist() if name.endswith(".so")}
            self.assertEqual(native | {aar.name, "classes.jar"}, set(by_name))
            for name, component in by_name.items():
                with self.subTest(file=name):
                    raw = aar.read_bytes() if name == aar.name else sdk.read(name)
                    self.assertIn({"alg": "SHA-256", "content": hashlib.sha256(raw).hexdigest()},
                                  component["hashes"])
                    self.assertIn({"name": "abastevo:bytes", "value": str(len(raw))},
                                  component["properties"])

    def test_app_and_original_notices_ship_with_the_sdk(self):
        vendor = audit.REPO_ROOT / "maps/engine/vendor"
        with zipfile.ZipFile(vendor / "sdk-release.aar") as sdk:
            payload = sdk.read("assets/abastevo-map-licenses/notices.zip")
        with zipfile.ZipFile(io.BytesIO(payload)) as notices:
            for name, source in (("ABASTEVO-LICENSE", "LICENSE"),
                                 ("ABASTEVO-ORIGINAL-MIT", "LICENSES/MIT-original.txt")):
                self.assertEqual(notices.read(name), (audit.REPO_ROOT / source).read_bytes())

    def test_compressed_java_runtime_constants_are_scanned(self):
        with tempfile.TemporaryDirectory() as temporary:
            jar = Path(temporary) / 'classes.jar'
            with zipfile.ZipFile(jar, 'w', compression=zipfile.ZIP_DEFLATED) as archive:
                archive.writestr('Example.class', b'constant\x00https://test.invalid/api\x00')
            self.assertIn('test.invalid', audit.scan(jar)['url_hosts'])

    def test_all_nested_licenses_are_retained_in_stable_path_order(self):
        with tempfile.TemporaryDirectory() as temporary:
            root = Path(temporary)
            component = root / '3party/combined'
            for folder, name, text in [('z', 'LICENSE', 'license Z'), ('a', 'LICENCE', 'license A')]:
                path = component / folder / name
                path.parent.mkdir(parents=True)
                path.write_text(text)
            found = audit.license_entries(root, '3party/combined', component)
            self.assertEqual(['3party/combined/a/LICENCE', '3party/combined/z/LICENSE'],
                             [item['path'] for item in found])


class AuditAdmissionTest(unittest.TestCase):
    def test_detector_still_recognizes_constructed_token_pattern(self):
        prefix = b"github_" + b"pat_"
        self.assertIsNotNone(audit.SECRET.fullmatch(prefix + b"0" * 40))
        self.assertIsNone(audit.SECRET.fullmatch(prefix + b"0" * 39))

    def clean(self):
        return {'license_files_missing': [], 'submodules_total': 193,
                'submodules_clean': 193, 'endpoint_decision': {'unclassified': []},
                'artifacts': {'jni/core.so': {'secret_pattern_hits': []}}}

    def test_unknown_endpoint_or_license_gap_or_secret_refuses_candidate(self):
        self.assertEqual([], audit.admission_failures(self.clean()))
        for reason in ('license', 'endpoint', 'secret', 'source'):
            report = self.clean()
            if reason == 'license': report['license_files_missing'] = ['3party/unknown']
            if reason == 'endpoint': report['endpoint_decision']['unclassified'] = ['unknown.invalid']
            if reason == 'secret': report['artifacts']['jni/core.so']['secret_pattern_hits'] = ['test-marker']
            if reason == 'source': report['submodules_clean'] = 192
            with self.subTest(reason=reason):
                self.assertTrue(audit.admission_failures(report))


if __name__ == '__main__':
    unittest.main()
