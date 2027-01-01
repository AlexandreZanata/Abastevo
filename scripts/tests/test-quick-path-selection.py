#!/usr/bin/env python3
"""Execute the real quick gate classifier without running the aggregate gate."""
import os
from pathlib import Path
import re
import subprocess
import unittest

ROOT = Path(__file__).resolve().parents[2]
SOURCE = (ROOT / 'scripts/quick-verify.sh').read_text()
CLASSIFIER = re.search(r'case "\$f" in\n.*?\n        esac', SOURCE, re.S).group()
# Every part of the gate at once, as `make quick-verify` runs locally.
PARTS = 'runs() { :; }\n'


def classify(path):
    return subprocess.run(
        ['bash', '-c', 'set -euo pipefail\nf=$1\nDOCS_ONLY=1\n' + CLASSIFIER +
         '\nprintf "%s\\n" "$DOCS_ONLY"\n', 'quick-path-fixture', path],
        capture_output=True, text=True,
    )


def pattern(glob):
    """GitHub's path syntax: ** crosses directories, * does not."""
    return re.compile(''.join('.*' if part == '**' else '[^/]*' if part == '*' else re.escape(part)
                              for part in re.split(r'(\*\*|\*)', glob)) + r'\Z')


def starts(workflow, path):
    """Whether a pull request that changes only this path starts the workflow."""
    text = (ROOT / f'.github/workflows/{workflow}.yml').read_text()
    pull = re.search(r'(?ms)^  pull_request:\n(.*?)(?=^\S)', text).group(1)
    entries = re.findall(r"(?m)^      - '?([^'\n]+?)'?$", pull.split('    paths:\n', 1)[1])
    chosen = False
    for entry in entries:
        if pattern(entry.removeprefix('!')).match(path):
            chosen = not entry.startswith('!')
    return chosen


class WorkflowPaths(unittest.TestCase):
    """A shared file that a test reads must start that test before the merge."""

    def check(self, workflow, yes, no):
        for expected, paths in ((True, yes), (False, no)):
            for path in paths:
                with self.subTest(workflow=workflow, path=path):
                    self.assertTrue(not expected or (ROOT / path).exists(), 'the example must exist')
                    self.assertEqual(expected, starts(workflow, path))

    def test_panels_start_for_the_header_styles_and_server_they_use(self):
        self.check('panels', [
            'business-web/src/app.ts', 'admin-web/scripts/build.mjs', 'backend/go.mod', 'infra/db/runtime-role.sql',
            'contracts/i18n/locales.json', 'landing/scripts/site-chrome.mjs', 'landing/scripts/content/layouts.mjs',
            'landing/static/index.html', 'landing/static/assets/styles.css', 'landing/static/assets/fonts/provenance.json',
            'infra/caddy/staging-web.Caddyfile', '.github/actions/panel-browser/action.yml',
            'docs/operations/enterprise-support.md'],
            # A change of text alone does not start four browser jobs.
            ['landing/static/termos/index.html', 'landing/tests/build.test.mjs', 'docs/README.md', 'app/build.gradle.kts'])
        text = '\n'.join(p.read_text() for p in (ROOT / 'landing/content').rglob('*') if p.suffix == '.json')
        self.assertTrue(text and starts('panels', 'landing/content/site.json'))

    def test_android_starts_for_the_contracts_and_legal_texts_it_reads(self):
        fixtures = [p.relative_to(ROOT).as_posix() for p in sorted((ROOT / 'contracts/testdata').rglob('*.json'))[:3]]
        legal = [p.relative_to(ROOT).as_posix() for p in sorted((ROOT / 'backend/internal/platform/legalterms/text').rglob('*.*'))[:2]]
        self.assertTrue(fixtures and legal)
        self.check('ci', ['app/build.gradle.kts', 'contracts/i18n/locales.json', '.github/workflows/ci.yml', *fixtures, *legal],
                   ['docs/README.md', 'infra/README.md', 'backend/go.mod', 'contracts/openapi/v1.yaml', 'README.md',
                    '.github/workflows/backend.yml'])

    def test_backend_starts_for_the_site_and_panel_files_it_reads(self):
        self.check('backend', ['backend/go.mod', 'contracts/openapi/v1.yaml', 'landing/static/index.html',
                               'business-web/tests/native_mission.py'],
                   ['landing/scripts/build.mjs', 'business-web/src/app.ts', 'docs/README.md'])


class QuickPathSelection(unittest.TestCase):
    def selection(self, name, changed):
        """The case list of one block of the gate, run by the shell itself."""
        case = re.search(rf'    {name}=0\n.*?(        case "\$f" in\n.*?\n        esac)', SOURCE, re.S).group(1)
        done = subprocess.run(['bash', '-c', f'set -euo pipefail\nf=$1\n{name}=0\nwhile :; do\n{case}\nbreak\ndone\n'
                               f'printf "%s" "${name}"', 'selection-fixture', changed], capture_output=True, text=True)
        self.assertEqual(0, done.returncode, done.stderr)
        return done.stdout == '1'

    def test_every_web_part_follows_its_shared_inputs(self):
        for name, yes, no in (
            ('LANDING_CHANGED', ['contracts/i18n/locales.json', 'backend/internal/modules/enterpriseexport/portalgen/assets/portal.css',
                                 'backend/internal/modules/coins/domain/policy.go', 'backend/internal/modules/coins/domain/presence.go',
                                 'domain/src/main/kotlin/com/anpfuel/domain/coins/CoinsWallet.kt', 'app/src/main/res/values-pt-rBR/coins.xml',
                                 'infra/caddy/staging-web.Caddyfile', 'landing/static/index.html'],
             ['backend/internal/modules/enterpriseexport/portalgen/render.go', 'contracts/openapi/v1.yaml']),
            ('BUSINESS_WEB_CHANGED', ['contracts/i18n/locales.json', 'contracts/testdata/enterprise/expense/split-equal-v1.json'],
             ['contracts/openapi/v1.yaml', 'infra/caddy/Caddyfile']),
            ('DEVELOPER_WEB_CHANGED', ['contracts/i18n/locales.json'], ['contracts/openapi/v1.yaml']),
            ('HOST_EDGE_CHANGED', ['infra/caddy/host/abastevo.caddy', 'infra/caddy/host/test_host_edge.py'],
             ['infra/caddy/staging-web.Caddyfile', 'backend/go.mod']),
        ):
            for expected, paths in ((True, yes), (False, no)):
                for path in paths:
                    with self.subTest(part=name, path=path):
                        self.assertEqual(expected, self.selection(name, path))

    def test_the_mercado_auditor_runs_with_its_real_reader(self):
        found = re.search(r"(?ms)^# The offline auditor of Mercado.*?^if [^\n]*\n.*?^fi$", SOURCE)
        self.assertIsNotNone(found, 'no part of the gate runs the tests of tools/market-audit')
        # A document alone selects the short gate, and these tests read their own README.
        self.assertLess(found.start(), SOURCE.index('if [[ "$SELECTION" == "docs-only" ]]; then'))
        self.assertRegex(found.group(), r'(?m)^if runs rust && ')
        for changed, expected in [
            ('tools/market-audit/market_audit/verify.py', True),
            ('tools/market-audit/README.md', True),
            ('tools/market-prep/models.py', True),
            ('tools/station-prep/src/market.rs', True),
            ('backend/internal/platform/municipalities/ibge-municipalities.json', True),
            ('scripts/quick-verify.sh', True),
            ('tools/market-reports/README.md', False),
            ('landing/static/index.html', False),
            ('docs/product/market-rust.md', False),
        ]:
            with self.subTest(changed=changed):
                done = subprocess.run(
                    ['bash', '-c', 'set -euo pipefail\nROOT=/checkout\nCHANGED_ALL=$1\n' + PARTS +
                     'cargo() { printf "cargo %s\\n" "$*"; }\n'
                     'python3() { printf "python3 %s reader=%s\\n" "$*" "${MARKET_READER:-none}"; }\n' + found.group(),
                     'auditor-selection-fixture', changed], capture_output=True, text=True)
                self.assertEqual(0, done.returncode, done.stderr)
                self.assertEqual(expected, 'cargo build --locked' in done.stdout)
                self.assertEqual(expected, '-s /checkout/tools/market-audit/tests reader=/checkout/tools/station-prep/target/debug/prepare_market'
                                 in done.stdout)

    def test_docker_build_filter_runs_full_gate(self):
        result = classify('.dockerignore')
        self.assertEqual(0, result.returncode, result.stderr)
        self.assertEqual('0', result.stdout.strip())

    def test_existing_code_and_document_selection_is_preserved(self):
        for path in ['backend/internal/sample.go', 'infra/docker/Dockerfile',
                     'tools/station-prep/src/lib.rs', 'app/src/main/Sample.kt',
                     'maps/engine/src/main/MapEngine.kt',
                     'release/android/channel.json', 'release/android/signing-certificate.pem',
                     'business-web/src/main.ts', 'developer-web/.gitignore', 'chat-web/src/app.js',
                     'developer-web/scripts/build.mjs']:
            with self.subTest(path=path):
                result = classify(path)
                self.assertEqual((0, '0'), (result.returncode, result.stdout.strip()))
        for path in ['docs/architecture/overview.md', 'README.md']:
            with self.subTest(path=path):
                result = classify(path)
                self.assertEqual((0, '1'), (result.returncode, result.stdout.strip()))

    def test_unknown_path_still_refuses(self):
        result = classify('unclassified-new-area/implementation.txt')
        self.assertNotEqual(0, result.returncode)
        self.assertIn('unclassified changed path', result.stderr + result.stdout)

    def test_company_selection_executes_all_checks_and_tracks_landing_inputs(self):
        block = SOURCE.split('    BUSINESS_WEB_CHANGED=0', 1)[1].split('    # Bounded Rust selection', 1)[0]
        for changed, expected in [
            ('business-web/src/model.ts', True),
            ('landing/static/assets/styles.css', True),
            ('backend/cmd/api/main.go', False),
            ('docs/enterprise/README.md', False),
        ]:
            result = subprocess.run(
                ['bash', '-c',
                 'set -euo pipefail\nCHANGED_ALL=$1\nBUSINESS_WEB_CHANGED=0\n'
                 + PARTS + 'npm() { printf "%s\\n" "$*"; }\npython3() { :; }\ndocker() { :; }\n' + block,
                 'company-selection-fixture', changed], capture_output=True, text=True)
            self.assertEqual(0, result.returncode, result.stderr)
            for command in ['run typecheck', 'run build', 'run check', 'business-web test']:
                self.assertEqual(expected, command in result.stdout)

    def test_company_selection_runs_actual_caddy_policy_where_docker_exists(self):
        block = SOURCE.split('    BUSINESS_WEB_CHANGED=0', 1)[1].split('    # Bounded Rust selection', 1)[0]

        def run(changed, docker, ci):
            script = ('set -euo pipefail\nCHANGED_ALL=$1\nBUSINESS_WEB_CHANGED=0\nnpm() { :; }\n' + PARTS +
                      'python3() { printf "python3 %s\\n" "$*"; }\n'
                      + ('docker() { :; }\n' if docker else 'docker() { return 1; }\n') + block)
            env = {k: v for k, v in os.environ.items() if k != 'CI'}
            if ci:
                env['CI'] = 'true'
            return subprocess.run(['bash', '-c', script, 'caddy-selection-fixture', changed],
                                  capture_output=True, text=True, env=env)

        for changed, expected in [
            ('infra/caddy/staging-web.Caddyfile', True),
            ('infra/k8s/staging/web-caddy-configmap.yaml', True),
            ('business-web/static/assets/business.css', True),
            ('infra/caddy/Caddyfile', False),
            ('backend/cmd/api/main.go', False),
        ]:
            with self.subTest(changed=changed):
                result = run(changed, True, True)
                self.assertEqual(0, result.returncode, result.stderr)
                self.assertEqual(expected, 'python3 business-web/tests/caddy.py' in result.stdout)
        refused = run('business-web/src/app.ts', False, True)
        self.assertNotEqual(0, refused.returncode)
        self.assertIn('needs Docker in CI', refused.stderr)
        local = run('business-web/src/app.ts', False, False)
        self.assertEqual(0, local.returncode, local.stderr)
        self.assertNotIn('caddy.py', local.stdout)
        self.assertIn('not run locally', local.stderr)

    def test_developer_selection_executes_build_and_tests_for_its_inputs(self):
        block = SOURCE.split('    DEVELOPER_WEB_CHANGED=0', 1)[1].split('\nfi\n\nEND_EPOCH=', 1)[0]
        for changed, expected in [
            ('developer-web/scripts/build.mjs', True),
            ('developer-web/.gitignore', True),
            ('contracts/openapi/commercial-v1.yaml', True),
            ('backend/internal/modules/commercialapi/domain/terms.go', True),
            ('landing/static/index.html', True),
            ('landing/static/assets/styles.css', True),
            ('landing/scripts/site-chrome.mjs', True),
            ('landing/tests/build.test.mjs', False),
            ('backend/cmd/api/main.go', False),
            ('docs/enterprise/README.md', False),
        ]:
            with self.subTest(changed=changed):
                result = subprocess.run(
                    ['bash', '-c',
                     'set -euo pipefail\nCHANGED_ALL=$1\nDEVELOPER_WEB_CHANGED=0\n'
                     'npm() { printf "%s\\n" "$*"; }\n' + PARTS + block,
                     'developer-selection-fixture', changed], capture_output=True, text=True)
                self.assertEqual(0, result.returncode, result.stderr)
                for command in ['run build', 'developer-web test']:
                    self.assertEqual(expected, command in result.stdout)


if __name__ == '__main__':
    unittest.main(verbosity=2)
