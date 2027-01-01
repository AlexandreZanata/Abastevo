"""A result is reused only for the same files, from a trusted run."""
from pathlib import Path
import importlib.util
import re
import subprocess
import unittest

ROOT = Path(__file__).resolve().parents[2]
spec = importlib.util.spec_from_file_location('verified', ROOT / 'scripts/ci-verified-tree.py')
verified = importlib.util.module_from_spec(spec)
spec.loader.exec_module(verified)

REPOSITORY = 'owner/project'


def tree(**changes):
    files = {'.github/workflows/quick.yml': 'a', '.github/workflows/ci.yml': 'b', '.github/workflows/backend.yml': 'c',
             'backend/go.mod': 'd', 'docs/README.md': 'e', 'README.md': 'f', 'app/build.gradle.kts': 'g', 'contracts/openapi/v1.yaml': 'h',
             '.github/workflows/android-device.yml': 'l', '.github/workflows/ios.yml': 'i', 'iosApp/App/Info.plist': 'j', 'contracts/testdata/anp/a.json': 'k'}
    files.update({k: v for k, v in changes.pop('files', {}).items()})
    return b''.join(f'100644 blob {v}\t{k}\0'.encode() for k, v in files.items() if v)


def run(**changes):
    base = {'path': '.github/workflows/backend.yml', 'status': 'completed', 'conclusion': 'success', 'event': 'pull_request',
            'head_branch': 'feature', 'html_url': 'https://example.test/run/7',
            'repository': {'full_name': REPOSITORY}, 'head_repository': {'full_name': REPOSITORY}}
    return {**base, **changes}


class DigestTests(unittest.TestCase):
    def test_every_file_counts_for_the_gates_that_read_the_whole_tree(self):
        for workflow in ('quick', 'backend'):
            for path in ('backend/go.mod', 'docs/README.md', 'README.md', 'app/build.gradle.kts', f'.github/workflows/{workflow}.yml', 'new.txt'):
                with self.subTest(workflow=workflow, path=path):
                    self.assertNotEqual(verified.digest(workflow, tree()), verified.digest(workflow, tree(files={path: 'changed'})))
            self.assertNotEqual(verified.digest(workflow, tree()), verified.digest(workflow, tree(files={'docs/README.md': None})))

    def test_the_mode_of_a_file_counts(self):
        self.assertNotEqual(verified.digest('quick', tree()), verified.digest('quick', tree().replace(b'100644', b'100755', 1)))

    def test_android_ignores_only_what_its_pull_request_filter_ignores(self):
        for path in ('backend/go.mod', 'docs/README.md', 'README.md', 'infra/new.yml'):
            self.assertEqual(verified.digest('ci', tree()), verified.digest('ci', tree(files={path: 'changed'})), path)
        for path in ('app/build.gradle.kts', 'contracts/openapi/v1.yaml', 'app/README.md', '.github/workflows/ci.yml', 'backend/internal/platform/legalterms/text/terms.txt', 'backend/cmd/api/testdata/reads.json'):
            self.assertNotEqual(verified.digest('ci', tree()), verified.digest('ci', tree(files={path: 'changed'})), path)
        paths = (ROOT / '.github/workflows/ci.yml').read_text().split('    paths:\n', 1)[1].split('\npermissions:', 1)[0]
        for prefix in verified.UNREAD['ci']:
            self.assertIn(f"      - '!{prefix}**'\n", paths)
        for prefix in verified.READ:
            self.assertIn(f"      - '{prefix.decode()}**'\n", paths)

    def test_android_rechecks_the_store_inventory_after_an_edit_or_removal(self):
        path = 'docs/store/play-readiness.md'
        before = verified.digest('ci', tree(files={path: 'original'}))
        for value in ('changed', None):
            with self.subTest(value=value):
                self.assertNotEqual(before, verified.digest('ci', tree(files={path: value})))
        workflow = (ROOT / '.github/workflows/ci.yml').read_text()
        self.assertGreater(workflow.index("'docs/store/**'"), workflow.index("'!docs/**'"))

    def test_android_tests_read_nothing_that_the_digest_leaves_out(self):
        read = tuple(p.decode().rstrip('/') for p in verified.READ)
        unread = re.compile(r'"(?:\.\./)*(?!(?:%s)/)(?:docs|infra|backend)/' % '|'.join(map(re.escape, read)))
        self.assertRegex('"../backend/cmd/api/main.go"', unread)
        for source in ROOT.glob('*/src/test/**/*.kt'):
            self.assertNotRegex(source.read_text(), unread, source)
        for source in (ROOT / 'scripts/android').glob('test_*.py'):
            self.assertNotRegex(source.read_text(), unread, source)
        for build in [ROOT / 'build.gradle.kts', *ROOT.glob('*/build.gradle.kts')]:
            code = re.sub(r'(?m)(^|\s)//.*$', '', build.read_text())
            for path in re.findall(r'(?:docs|infra|backend)/[^"\s]*', code):
                self.assertTrue(path.startswith(read), f'{build}: {path}')

    def test_the_device_tests_count_everything_that_the_app_is_built_from(self):
        for path in ('backend/go.mod', 'docs/README.md', 'README.md', 'landing/index.html', 'iosApp/New.swift', 'scripts/quick-verify.sh', '.github/workflows/ci.yml'):
            self.assertEqual(verified.digest('android-device', tree()), verified.digest('android-device', tree(files={path: 'changed'})), path)
        for path in ('app/build.gradle.kts', 'data/src/New.kt', 'maps/engine/vendor/NOTICE', 'gradle/libs.versions.toml', 'gradle.properties', 'LICENSE', 'THIRD_PARTY_NOTICES.md',
                     'release/notices/comaps/THIRD_PARTY_NOTICES.md', 'contracts/testdata/anp/a.json', 'backend/internal/platform/legalterms/text/terms.txt', 'new-module/New.kt',
                     'scripts/android/device_run.py', 'scripts/android/emulator.sh', 'scripts/maps/provision-comaps-aar.py', 'scripts/ci-verified-tree.py', '.github/workflows/android-device.yml'):
            self.assertNotEqual(verified.digest('android-device', tree()), verified.digest('android-device', tree(files={path: 'changed'})), path)

    def test_the_android_build_reads_nothing_that_the_device_digest_leaves_out(self):
        unread = verified.UNREAD['android-device']
        read = tuple(p.decode() for p in verified.READ + verified.DEVICE_READ)
        build = re.compile(r'"(?:\$rootDir/|\.\./)*((?:%s)[^"]*)"' % '|'.join(map(re.escape, unread)))
        self.assertTrue(build.search('srcDir("$rootDir/landing/static")'))
        # Tasks that no build of an APK runs.
        tools = {'scripts/scan-secrets.sh', 'scripts/publish-github-release.sh'}
        for path in [ROOT / 'build.gradle.kts', ROOT / 'settings.gradle.kts', *ROOT.glob('*/build.gradle.kts'), *ROOT.glob('*/*/build.gradle.kts')]:
            code = re.sub(r'(?m)(^|\s)//.*$', '', path.read_text())
            for name in build.findall(code):
                self.assertTrue(f'{name}/'.startswith(read) or name in tools, f'{path}: {name}')

    def test_ios_counts_only_the_files_that_its_build_and_tests_read(self):
        for path in ('backend/go.mod', 'docs/README.md', 'app/build.gradle.kts', 'contracts/openapi/v1.yaml', 'scripts/ios_adsx.py', '.github/workflows/ci.yml'):
            self.assertEqual(verified.digest('ios', tree()), verified.digest('ios', tree(files={path: 'changed'})), path)
        for path in ('iosApp/App/Info.plist', 'iosApp/New.swift', 'contracts/testdata/anp/a.json', 'backend/cmd/api/testdata/reads.json', 'scripts/ios_ads.py', '.github/workflows/ios.yml', 'scripts/ci-verified-tree.py'):
            self.assertNotEqual(verified.digest('ios', tree()), verified.digest('ios', tree(files={path: 'changed'})), path)
        project = (ROOT / 'iosApp/AnpFuel.xcodeproj/project.pbxproj').read_text()
        for path in set(re.findall(r'path = "?\.\./([^;"]+)', project)):
            self.assertTrue(path.startswith(verified.ONLY['ios']), path)

    def test_ios_rechecks_shared_game_art_when_it_changes_or_disappears(self):
        folder = 'app/src/main/res/drawable-nodpi/'
        path = folder + 'game_cargo_t4.webp'
        original = verified.digest('ios', tree(files={path: 'original'}))
        for value in ('changed', None):
            with self.subTest(value=value):
                self.assertNotEqual(original, verified.digest('ios', tree(files={path: value})))
        workflow = (ROOT / '.github/workflows/ios.yml').read_text()
        for event in ('pull_request', 'push'):
            section = workflow.split(f'  {event}:\n', 1)[1]
            paths = section.split('    paths:\n', 1)[1]
            paths = re.split(r'(?m)^\S|^  \S', paths, maxsplit=1)[0]
            self.assertIn(f"      - '{folder}**'", paths.splitlines(), event)

    def test_a_tree_without_the_workflow_is_refused(self):
        with self.assertRaises(SystemExit):
            verified.digest('quick', tree(files={'.github/workflows/quick.yml': None}))

    def test_the_real_tree_has_one_name_per_workflow(self):
        listing = subprocess.run(['git', 'ls-tree', '-r', '-z', 'HEAD'], cwd=ROOT, check=True, capture_output=True).stdout
        names = {verified.artifact_name(w, listing) for w in verified.WORKFLOWS}
        self.assertEqual(len(names), 5)
        self.assertTrue(all(re.fullmatch(r'verified-(quick|ci|backend|ios|android-device)-[0-9a-f]{64}', n) for n in names))


class TrustTests(unittest.TestCase):
    def find(self, *runs, expired=False, name='verified-backend-1'):
        def get(path):
            if '/artifacts?' in path:
                return {'artifacts': [{'name': name, 'expired': expired, 'workflow_run': {'id': i}} for i in range(len(runs))]}
            return runs[int(path.rsplit('/', 1)[1])]
        return verified.verified('backend', 'verified-backend-1', REPOSITORY, get)

    def test_a_successful_run_of_the_same_repository_is_reused(self):
        self.assertEqual(self.find(run()), 'https://example.test/run/7')
        self.assertEqual(self.find(run(event='push', head_branch='main')), 'https://example.test/run/7')
        self.assertEqual(self.find(run(conclusion='failure'), run()), 'https://example.test/run/7')

    def test_anything_else_runs_every_check(self):
        fork = {'full_name': 'stranger/project'}
        for name, changes in {'fork': {'head_repository': fork}, 'other repository': {'repository': fork}, 'no head repository': {'head_repository': {}},
                              'other workflow': {'path': '.github/workflows/quick.yml'}, 'failed': {'conclusion': 'failure'},
                              'cancelled': {'conclusion': 'cancelled'}, 'running': {'status': 'in_progress', 'conclusion': None},
                              'branch push': {'event': 'push'}, 'dispatch': {'event': 'workflow_dispatch'}}.items():
            with self.subTest(name):
                self.assertIsNone(self.find(run(**changes)))
        self.assertIsNone(self.find())
        self.assertIsNone(self.find(run(), expired=True))
        self.assertIsNone(self.find(run(), name='verified-backend-2'))

    def test_an_unavailable_api_runs_every_check(self):
        def broken(_):
            raise subprocess.CalledProcessError(1, 'gh')
        for get in (broken, lambda _: {}, lambda _: {'artifacts': [{'name': 'n'}]}, lambda _: {'artifacts': [{'name': 'n', 'workflow_run': None}]}):
            self.assertIsNone(verified.verified('backend', 'n', REPOSITORY, get))


if __name__ == '__main__':
    unittest.main()
