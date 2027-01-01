"""Static cadence constraints, not a YAML parser or live GitHub proof.

Uses the Python standard library so the fast helper suite needs no package
installation. Validate workflow YAML independently when its shape changes.
"""
import ast
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import importlib.util
import os
from pathlib import Path
import re
import subprocess
import sys
import textwrap
import threading
import unittest

ROOT = Path(__file__).resolve().parents[2]
READY = "github.event_name != 'pull_request' || github.event.pull_request.draft == false"
SCOPE = f"    if: ${{{{ {READY} }}}}"
CHECKS = f"    if: ${{{{ ({READY}) && needs.scope.outputs.verified != 'true' }}}}"
REQUIRED = f"    if: ${{{{ always() && ({READY}) }}}}"


def jobs(workflow):
    return dict(re.findall(r'(?ms)^  ([a-z]+):\n(.*?)(?=^  [a-z]+:\n|\Z)', workflow.split('\njobs:\n', 1)[1]))


class CadenceTests(unittest.TestCase):
    def test_backups_and_drafts_do_not_execute_jobs(self):
        for name, checks in (('quick', ['parts']), ('backend', ['integration']), ('ci', ['test', 'size'])):
            workflow = (ROOT / f'.github/workflows/{name}.yml').read_text()
            with self.subTest(workflow=name):
                push = workflow.split('  push:\n', 1)[1].split('\n  pull_request:', 1)[0]
                self.assertRegex(push, r'(?m)^    branches: \[main\]$')
                self.assertNotIn('pull_request_target:', workflow)
                pull = re.search(r'(?ms)^  pull_request:\n(.*?)(?=^[^ \n#])', workflow).group(1)
                types = re.search(r'(?m)^    types: \[(.*?)\]$', pull).group(1).split(', ')
                self.assertIn('ready_for_review', types)
                self.assertIn('synchronize', types)
                self.assertIn('permissions:\n  contents: read\n', workflow)
                self.assertIn('  cancel-in-progress: true\n', workflow)
                found = jobs(workflow)
                self.assertEqual(set(found), {'scope', *checks, 'record'} | ({'quick'} if name == 'quick' else set()))
                self.assertIn(SCOPE + '\n', found['scope'])
                for check in checks:
                    self.assertIn('    needs: scope\n' + CHECKS + '\n', found[check])
                # Without a condition the record is skipped unless every check passed.
                self.assertIn(f'    needs: [{", ".join(checks)}]\n', found['record'])
                self.assertNotRegex(found['record'], r'(?m)^    if:')
                self.assertNotIn('continue-on-error', workflow)

    def test_the_release_build_is_checked_before_the_merge_without_a_secret(self):
        size = jobs((ROOT / '.github/workflows/ci.yml').read_text())['size']
        self.assertIn('./gradlew :app:assembleRelease :app:verifyReleaseApkSize ', size)
        self.assertNotIn('secrets.', size)

    def test_only_main_asks_for_an_earlier_result(self):
        for name in ('quick', 'backend', 'ci'):
            found = jobs((ROOT / f'.github/workflows/{name}.yml').read_text())
            with self.subTest(workflow=name):
                self.assertIn(f'run: python3 scripts/ci-verified-tree.py check --workflow {name}\n', found['scope'])
                self.assertIn(f'run: python3 scripts/ci-verified-tree.py record --workflow {name}\n', found['record'])
                self.assertIn('      verified: ${{ steps.tree.outputs.verified }}\n', found['scope'])
        self.assertIn('REUSED_ON = {"ios": ("push", "pull_request"), "android-device": ("pull_request",)}\n', (ROOT / 'scripts/ci-verified-tree.py').read_text())

    def test_caches_are_written_on_main_and_hold_no_test_result(self):
        for name in ('quick', 'backend', 'ci'):
            workflow = (ROOT / f'.github/workflows/{name}.yml').read_text()
            with self.subTest(workflow=name):
                self.assertIn('actions/cache/restore@', workflow)
                self.assertNotIn('actions/cache/save@', workflow)
                self.assertNotRegex(workflow, r'(?m)^ +cache: (true|gradle)$')
        cache = (ROOT / '.github/workflows/ci-cache.yml').read_text()
        self.assertNotIn('pull_request', cache.split('\njobs:\n', 1)[0])
        for command in re.findall(r'go test [^\n]*', cache):
            self.assertIn("-run '^$'", command)
        self.assertIn('AbstractTestTask>().configureEach { enabled = false }', cache)
        # Workflows with signing keys or registry access build from nothing.
        for name in ('release-staging', 'android-play-deploy', 'android-release'):
            self.assertNotIn('actions/cache', (ROOT / f'.github/workflows/{name}.yml').read_text())

    def test_every_action_is_pinned_by_commit(self):
        for path in [*(ROOT / '.github').rglob('*.yml')]:
            for used in re.findall(r'(?m)^\s*(?:- )?uses: (\S+)', path.read_text()):
                with self.subTest(path=path.name, used=used):
                    self.assertRegex(used, r'^(\./\S+|\S+@[0-9a-f]{40})$')

    def test_checkouts_do_not_leave_the_token_in_the_workspace(self):
        # Each step that needs GitHub receives its own GH_TOKEN.
        for path in [*(ROOT / '.github').rglob('*.yml')]:
            workflow = path.read_text()
            steps = re.findall(r'(?m)^( *)- uses: actions/checkout@\S+.*\n((?:\1  .*\n)*)', workflow)
            with self.subTest(path=path.name):
                self.assertEqual(len(steps), workflow.count('actions/checkout@'))
                for indent, inputs in steps:
                    self.assertRegex(inputs, rf'(?m)\A{indent}  with:\n(?:{indent}    .*\n)*{indent}    persist-credentials: false$')

    def test_required_ready_check_has_no_path_filter(self):
        quick = (ROOT / '.github/workflows/quick.yml').read_text()
        events = quick.split('\npermissions:', 1)[0]
        self.assertNotIn('paths:', events)
        self.assertNotIn('paths-ignore:', events)
        self.assertIn('    name: Quick verification\n', quick)
        found = jobs(quick)
        self.assertIn('        run: make quick-verify PART=${{ matrix.part }}\n', found['parts'])
        self.assertIn('    name: Quick verification\n', found['quick'])
        self.assertIn('    needs: [scope, parts]\n' + REQUIRED + '\n', found['quick'])
        self.assertIn('          test "$SCOPE" = success\n', found['quick'])
        self.assertIn('          test "$PARTS" = success || { test "$PARTS" = skipped && test "$VERIFIED" = true; }\n', found['quick'])

    def test_the_market_audit_checks_real_isolation_on_the_hosted_rust_runner(self):
        parts = jobs((ROOT / '.github/workflows/quick.yml').read_text())['parts']
        start = '      - name: Check the market reader namespaces'
        self.assertIn(start, parts)
        step = parts.split(start, 1)[1].split('\n      - ', 1)[0]
        self.assertIn("if: matrix.part == 'rust' && runner.environment == 'github-hosted'", step)
        self.assertIn('sudo apparmor_parser --add', step)
        self.assertIn('profile abastevo-market-unshare /usr/bin/unshare ', step)
        self.assertIn('userns,', step)
        self.assertNotIn('sysctl -w', step)
        self.assertNotIn('--no-isolation', parts)
        self.assertNotIn('sudo make', parts)
        self.assertIn('unshare --user --map-root-user --net --mount', step)
        self.assertIn('/proc/self/ns/net', step)
        self.assertLess(parts.index(start), parts.index('run: make quick-verify'))

    def test_the_parts_of_the_quick_gate_are_the_whole_gate(self):
        quick = (ROOT / '.github/workflows/quick.yml').read_text()
        script = (ROOT / 'scripts/quick-verify.sh').read_text()
        parts = re.search(r'(?m)^        part: \[(.*)\]$', quick).group(1).split(', ')
        self.assertEqual(sorted(parts), sorted(set(re.findall(r'\bruns ([a-z]+)\b', script))))
        self.assertIn(f"    all|{'|'.join(parts)}) ;;\n", script)
        self.assertIn('PART="${PART:-all}"', script)

    def test_release_gate_workflows_run_on_every_main_push(self):
        # release-staging waits for quick, CI and backend on the exact main
        # commit; a path filter on push would leave the gate closed forever.
        for name in ('quick', 'ci', 'backend'):
            workflow = (ROOT / f'.github/workflows/{name}.yml').read_text()
            with self.subTest(workflow=name):
                push = workflow.split('  push:\n', 1)[1].split('\n  pull_request:', 1)[0]
                self.assertNotIn('paths:', push)
                self.assertNotIn('paths-ignore:', push)
        release = (ROOT / '.github/workflows/release-staging.yml').read_text()
        for name in ('quick', 'ci', 'backend'):
            self.assertIn(f'.github/workflows/{name}.yml', release)


    def test_ios_reuses_a_result_only_for_the_files_that_start_it(self):
        workflow = (ROOT / '.github/workflows/ios.yml').read_text()
        events, found = workflow.split('\npermissions:', 1)[0], jobs(workflow)
        paths = [re.findall(r"(?m)^      - '(.*)'$", part) for part in events.split('\n  push:\n')]
        self.assertEqual(paths[0], paths[1])
        script = (ROOT / 'scripts/ci-verified-tree.py').read_text()
        only = re.findall(r'"([^"]+)"', script.split('ONLY = {"ios": (', 1)[1].split(')}', 1)[0])
        self.assertEqual(sorted(only), sorted(path.removesuffix('**') for path in paths[0]))
        self.assertNotIn('*', ''.join(only))
        self.assertEqual(set(found), {'scope', 'xcode', 'archive', 'devices', 'record'})
        self.assertIn(SCOPE + '\n', found['scope'])
        self.assertIn('run: python3 scripts/ci-verified-tree.py check --workflow ios\n', found['scope'])
        for check in ('xcode', 'archive', 'devices'):
            self.assertIn('    needs: scope\n' + CHECKS + '\n', found[check])
        self.assertIn('    needs: [xcode, archive, devices]\n', found['record'])
        self.assertNotRegex(found['record'], r'(?m)^    if:')
        self.assertNotIn('continue-on-error', workflow)
        # Five macOS jobs run at a time; a sixth would wait for one to end.
        legs = re.search(r'(?m)^        leg: \[(.*?)\]$', workflow).group(1).split(', ')
        self.assertLessEqual(len(legs) + 2, 5)

    def test_the_device_tests_are_repeated_only_for_other_android_files(self):
        workflow = (ROOT / '.github/workflows/android-device.yml').read_text()
        found = jobs(workflow)
        self.assertEqual(set(found), {'scope', 'phone', 'record'})
        self.assertIn(SCOPE + '\n', found['scope'])
        self.assertIn('run: python3 scripts/ci-verified-tree.py check --workflow android-device\n', found['scope'])
        self.assertIn('    needs: scope\n' + CHECKS + '\n', found['phone'])
        # Without a condition the record is skipped unless every phone passed.
        self.assertIn('    needs: phone\n', found['record'])
        self.assertNotRegex(found['record'], r'(?m)^    if:')
        self.assertIn('run: python3 scripts/ci-verified-tree.py record --workflow android-device\n', found['record'])
        self.assertNotIn('continue-on-error', workflow)
        # The weekly run finds what changed outside the repository, so it never reuses a result.
        self.assertIn('  schedule:\n', workflow)
        self.assertNotIn('schedule', re.search(r'(?m)^REUSED_ON = .*$', (ROOT / 'scripts/ci-verified-tree.py').read_text()).group())

    def test_ios_legs_cover_every_test_once(self):
        workflow = (ROOT / '.github/workflows/ios.yml').read_text()
        legs = re.search(r'(?m)^        leg: \[(.*?)\]$', workflow).group(1).split(', ')
        listed = {}
        for leg in legs:
            flags = subprocess.run([sys.executable, str(ROOT / 'scripts/ios-test-leg.py'), leg], check=True, capture_output=True, text=True).stdout.split()
            listed[leg] = flags
        rest = [flag.removeprefix('-skip-testing:') for flag in listed.pop('rest')]
        chosen = [flag.removeprefix('-only-testing:') for flags in listed.values() for flag in flags]
        self.assertTrue(all(listed.values()))
        # Every test a leg names runs there alone, and "rest" skips exactly those.
        self.assertEqual(len(chosen), len(set(chosen)))
        self.assertEqual(sorted(rest), sorted(chosen))
        for name in chosen:
            target, suite, test = name.split('/')
            source = (ROOT / f'iosApp/Tests/{target}/{suite}.swift').read_text()
            self.assertIn(f'    func {test}() throws {{\n', source)
        self.assertIn('      fail-fast: false\n', workflow)


class PanelBrowserTests(unittest.TestCase):
    """Each browser test runs in a job that offers what the test needs."""

    def setUp(self):
        spec = importlib.util.spec_from_file_location('panel_browser_tests', ROOT / 'scripts/panel-browser-tests.py')
        self.script = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(self.script)
        self.panels = (ROOT / '.github/workflows/panels.yml').read_text()

    @staticmethod
    def imports(path):
        for node in ast.walk(ast.parse(path.read_text())):
            if isinstance(node, ast.Import):
                yield from (alias.name.split('.')[0] for alias in node.names)
            elif isinstance(node, ast.ImportFrom):
                yield node.module.split('.')[0]

    def test_a_test_that_needs_the_database_is_not_in_the_job_without_one(self):
        # browser.py refuses to load without the disposable database.
        for path in self.script.selected('company'):
            with self.subTest(test=path.name):
                self.assertNotIn('browser', set(self.imports(path)))

    def test_every_test_that_runs_elsewhere_has_its_leg(self):
        legs = re.findall(r'(?m)^          - \{ leg: (\w+), run: (.+?) \}$', self.panels)
        for name, place in self.script.COMPANY_ELSEWHERE.items():
            if found := re.search(r'the (\w+) leg of panels\.yml', place):
                with self.subTest(test=name):
                    runs = dict(legs)[found.group(1)]
                    self.assertTrue(name in runs or f'panel-browser-tests.py {found.group(1)}' in runs, runs)
        self.assertEqual([path.name for path in self.script.selected('fiscal')],
                         sorted(name for name, place in self.script.COMPANY_ELSEWHERE.items() if 'fiscal leg' in place))
        self.assertIn('        run: \'"$PANEL_PYTHON" -B ${{ matrix.run }}\'\n', self.panels)

    def test_the_fiscal_tests_get_the_database_and_no_other_service(self):
        # They refuse a service setting that they did not ask for.
        given = {'ANPFUEL_TEST_DATABASE_URL': 'x', 'ANPFUEL_TEST_STORAGE_ENDPOINT': 'y', 'PATH': 'z'}
        self.assertEqual(self.script.environment('fiscal', given), {'ANPFUEL_TEST_DATABASE_URL': 'x', 'PATH': 'z'})
        self.assertEqual(self.script.environment('company', given), given)
        # They build the API with the module proxy off, and the restored cache
        # may be older than go.sum. The printed page is read with poppler.
        before = self.panels.split('      - name: The real API behind the panel\n', 1)[0]
        for step in ('cd backend && go build ./cmd/migrate ./cmd/api', 'poppler-utils'):
            self.assertRegex(before, rf"(?m)^        if: matrix\.leg == 'fiscal'\n        run: .*{re.escape(step)}$")

    def test_the_public_site_is_built_with_the_page_that_its_test_opens(self):
        sites = (ROOT / '.github/workflows/sites.yml').read_text()
        self.assertIn('fiscal_browser.py', [path.name for path in self.script.selected('sites')])
        self.assertRegex(sites, r"(?m)^    env:\n(?:      .*\n)*      ABASTEVO_FISCAL: '1'\n    steps:$")

    def test_the_app_cards_open_search_with_the_real_price_portal(self):
        name = 'app_channels_browser.py'
        self.assertNotIn(name, [path.name for path in self.script.selected('sites')])
        runner = (ROOT / 'scripts/market-browser-tests.py').read_text()
        portal = runner.split('with server(', 1)[1].split('with database()', 1)[0]
        self.assertIn(f'TESTS / "{name}"', portal)

    def test_the_tools_of_every_test_are_pinned(self):
        for group, requirements in (('company', 'business-web'), ('fiscal', 'business-web'), ('sites', 'landing')):
            pinned = (ROOT / requirements / 'tests/requirements.txt').read_text()
            if requirements == 'landing':
                pinned += (ROOT / 'business-web/tests/requirements.txt').read_text()
            for path in self.script.selected(group):
                local = {file.stem for file in path.parent.glob('*.py')}
                for name in set(self.imports(path)) - local - set(sys.stdlib_module_names):
                    with self.subTest(test=path.name, tool=name):
                        package = {'cv2': 'opencv-python-headless'}.get(name, name)
                        self.assertRegex(pinned, rf'(?m)^{re.escape(package)}==')


class UptimeTests(unittest.TestCase):
    WORKFLOW = ROOT / '.github/workflows/uptime.yml'

    def probe(self, answers):
        """Run the step of the workflow against a site that gives these answers in order."""
        seen = []

        class Site(BaseHTTPRequestHandler):
            def log_message(self, *_):
                pass

            def do_GET(self):
                seen.append((self.path, self.headers['User-Agent']))
                queue = answers[self.path.split('?')[0]]
                status, body = queue.pop(0) if len(queue) > 1 else queue[0]
                self.send_response(status)
                self.end_headers()
                self.wfile.write(body)

        server = ThreadingHTTPServer(('127.0.0.1', 0), Site)
        threading.Thread(target=server.serve_forever, daemon=True).start()
        self.addCleanup(server.server_close)
        self.addCleanup(server.shutdown)
        script = textwrap.dedent(self.WORKFLOW.read_text().split('        run: |\n', 1)[1])
        done = subprocess.run(['bash', '-eo', 'pipefail', '-c', script], capture_output=True, text=True, timeout=60,
                              env={**os.environ, 'SITE': f'http://127.0.0.1:{server.server_port}', 'PAUSE': '0'})
        return done, seen

    HEALTHY = {'/health/ready': [(200, b'{"status":"ready"}')], '/': [(200, b'<title>Abastevo</title>')]}

    def test_a_site_that_answers_costs_two_uncached_requests(self):
        done, seen = self.probe(self.HEALTHY)
        self.assertEqual(done.returncode, 0, done.stdout + done.stderr)
        self.assertEqual(len(seen), 2)
        self.assertEqual(len({path.split('?')[1] for path, _ in seen}), 2, 'every address is new to the edge')
        self.assertEqual({agent for _, agent in seen}, {'abastevo-uptime/1'})

    def test_one_bad_answer_is_not_an_outage(self):
        done, seen = self.probe({**self.HEALTHY, '/health/ready': [(503, b''), (200, b'{"status":"ready"}')]})
        self.assertEqual(done.returncode, 0, done.stdout + done.stderr)
        self.assertEqual(len(seen), 3)

    def test_an_outage_fails_the_run_and_names_the_address(self):
        for path, bad in (('/health/ready', (503, b'{"status":"not_ready"}')), ('/', (502, b'')),
                          ('/', (200, b'another site')), ('/health/ready', (200, b'<title>Abastevo</title>'))):
            with self.subTest(path=path, answer=bad):
                done, seen = self.probe({**self.HEALTHY, path: [bad]})
                self.assertEqual(done.returncode, 1)
                self.assertIn(f'::error::{path} gave no healthy answer in 3 attempts (last status {bad[0]})', done.stdout)
                self.assertEqual(len(seen), 4)

    def test_it_runs_on_a_schedule_without_secrets_or_rights(self):
        workflow = self.WORKFLOW.read_text()
        self.assertEqual(len(re.search(r"cron: '([\d,]+) \* \* \* \*'", workflow).group(1).split(',')), 4)
        self.assertIn('permissions: {}\n', workflow)
        self.assertNotIn('uses:', workflow)
        self.assertNotIn('secrets.', workflow)
        self.assertNotIn('pull_request', workflow)


if __name__ == '__main__':
    unittest.main()
