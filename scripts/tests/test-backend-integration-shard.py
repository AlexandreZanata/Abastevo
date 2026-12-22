"""The sharded backend integration gate runs every test exactly once.

Static and pure checks only (standard library): the partition, the run pattern,
the package exclusion of the rest legs, the report, and the matrix in
backend.yml.
"""
from pathlib import Path
import contextlib
import importlib.util
import io
import json
import random
import re
import sys
import unittest

ROOT = Path(__file__).resolve().parents[2]
spec = importlib.util.spec_from_file_location('shard', ROOT / 'scripts/backend-integration-shard.py')
shard = importlib.util.module_from_spec(spec)
spec.loader.exec_module(shard)


class PartitionTests(unittest.TestCase):
    def names(self):
        rng = random.Random(20261116)
        return sorted({'Test' + ''.join(rng.choice('ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789_') for _ in range(rng.randint(3, 60))) for _ in range(800)})

    def test_every_test_is_selected_by_exactly_one_shard(self):
        names = self.names()
        for shards in (1, 2, 3, 4, 6):
            chosen = [shard.select(names, i, shards) for i in range(shards)]
            flat = [n for part in chosen for n in part]
            self.assertEqual(sorted(flat), names)
            self.assertEqual(len(flat), len(set(flat)))
            if shards > 1:
                self.assertTrue(all(chosen), 'an empty shard for a large package')

    def test_partition_is_stable_and_ignores_order(self):
        names = self.names()
        shuffled = list(reversed(names))
        for i in range(4):
            self.assertEqual(shard.select(names, i, 4), shard.select(shuffled, i, 4))

    def test_measured_times_balance_and_never_drop_a_name(self):
        names = self.names()
        rng = random.Random(7)
        weights = {n: rng.uniform(0.1, 30) for n in names[:600]}
        weights['TestThatWasDeleted'] = 900
        parts = [shard.select(names, i, 4, weights) for i in range(4)]
        self.assertEqual(sorted(n for part in parts for n in part), names)
        totals = [sum(weights.get(n, 0) for n in part) for part in parts]
        self.assertLess(max(totals) / min(totals), 1.25)

    def test_the_recorded_weights_are_usable(self):
        weights = shard.load_weights()
        self.assertEqual(set(weights), {'packages', 'tests'})
        self.assertLessEqual(set(weights['tests']), set(shard.SHARDED))
        self.assertTrue(all(s >= 0 for s in weights['packages'].values()))

    def test_out_of_range_shard_is_refused(self):
        for i, n in ((4, 4), (-1, 2), (0, 0)):
            with self.assertRaises(ValueError):
                shard.select(['TestA'], i, n)

    def test_run_pattern_is_anchored_so_prefixes_never_widen_a_shard(self):
        pattern = re.compile(shard.run_pattern(['TestA', 'ExampleB', 'FuzzC']))
        self.assertTrue(pattern.match('TestA'))
        self.assertTrue(pattern.match('FuzzC'))
        self.assertFalse(pattern.match('TestAB'))
        self.assertFalse(pattern.match('XTestA'))

    def test_listing_keeps_tests_examples_and_fuzz_seeds_only(self):
        for good in ('TestX', 'Example_y', 'FuzzZ'):
            self.assertTrue(shard.NAME.match(good))
        for bad in ('ok  \tpkg', 'BenchmarkX', '', 'PASS'):
            self.assertFalse(shard.NAME.match(bad))

    def test_the_sequential_packages_run_their_goroutines_under_the_detector(self):
        # Reading the sources keeps the reason for the exception true: the
        # package itself starts no goroutine and imports no lock beyond Once.
        for package, tests in shard.SEQUENTIAL.items():
            directory, concurrent = ROOT / 'backend' / package, set()
            for source in directory.glob('*.go'):
                current = None
                for line in source.read_text().splitlines():
                    if found := re.match(r'func (?:\([^)]*\) )?(\w+)', line):
                        current = found.group(1)
                    if re.match(r'\s*go (func\b|[\w.]+\()', line) or re.search(r'\b(errgroup|sync\.WaitGroup|ListenAndServe|httptest\.NewServer)\b', line):
                        self.assertTrue(source.name.endswith('_test.go'), f'{source.name}: {package} now starts goroutines; race-check all of it')
                        concurrent.add(current)
            self.assertEqual(concurrent, set(tests))

    def test_rest_leg_excludes_exactly_the_sharded_packages(self):
        listed = ['m/a', 'm/internal/modules/organization/adapters', 'm/b', 'm/internal/platform/apicontract']
        rest = shard.rest_packages(listed, {'m/internal/modules/organization/adapters', 'm/internal/platform/apicontract'})
        self.assertEqual(rest, ['m/a', 'm/b'])
        self.assertEqual(shard.GO_TEST, ['go', 'test', '-race', '-count=1', '-timeout=45m', '-tags=integration'])


    def test_the_processes_of_a_leg_run_every_chosen_test_once(self):
        names = self.names()[:101]
        commands = shard.split_commands('./cmd/api', '/tmp/x.test', names, {names[0]: 90}, 4)
        self.assertEqual(len(commands), 4)
        ran = [n for n in names for command, directory in commands if re.match(command[-1], n) and directory == './cmd/api']
        self.assertEqual(ran, names)
        self.assertEqual(len(shard.split_commands('./cmd/api', '/tmp/x.test', names[:2], {}, 4)), 2)
        for command, _ in commands:
            self.assertIn('-test.timeout=45m', command)
            self.assertIn(shard.MODULE + 'cmd/api', command)


class ProcessTests(unittest.TestCase):
    def run_all(self, *scripts):
        with contextlib.redirect_stdout(io.StringIO()) as out:
            code = shard.run_all([([sys.executable, '-c', script], None) for script in scripts])
        return code, out.getvalue()

    def test_every_process_finishes_and_any_failure_fails_the_leg(self):
        good = "print('from the good one')"
        self.assertEqual(self.run_all(good, good)[0], 0)
        for scripts in ((good, 'raise SystemExit(3)'), ('raise SystemExit(3)', good), ('import os; os.kill(os.getpid(), 9)', good)):
            code, text = self.run_all(*scripts)
            self.assertNotEqual(code, 0)
            self.assertIn('from the good one', text)


class ReportTests(unittest.TestCase):
    def report(self, *events):
        out = io.StringIO()
        report = shard.Report(out)
        for event in events:
            report.line(event if isinstance(event, str) else json.dumps(event) + '\n')
        report.finish()
        return report, out.getvalue()

    def test_failures_and_results_are_printed_and_times_kept(self):
        package = shard.MODULE + 'internal/a'
        report, text = self.report(
            {'Action': 'output', 'Package': package, 'Test': 'TestGood', 'Output': 'quiet\n'}, {'Action': 'pass', 'Package': package, 'Test': 'TestGood', 'Elapsed': 2.5},
            {'Action': 'output', 'Package': package, 'Test': 'TestBad/case', 'Output': 'wrong value\n'}, {'Action': 'fail', 'Package': package, 'Test': 'TestBad/case', 'Elapsed': 1},
            {'Action': 'fail', 'Package': package, 'Test': 'TestBad', 'Elapsed': 1}, {'Action': 'output', 'Package': package, 'Output': 'FAIL\tinternal/a\t3.5s\n'},
            {'Action': 'fail', 'Package': package, 'Elapsed': 3.5})
        self.assertNotIn('quiet', text)
        self.assertIn('wrong value', text)
        self.assertIn('FAIL\tinternal/a', text)
        self.assertEqual(report.tests, {'internal/a': {'TestGood': 2.5, 'TestBad': 1}})
        self.assertEqual(report.packages, {'internal/a': 3.5})
        # Two processes of one package: the longer one is the package's time.
        report, _ = self.report({'Action': 'pass', 'Package': package, 'Elapsed': 9}, {'Action': 'pass', 'Package': package, 'Elapsed': 4})
        self.assertEqual(report.packages, {'internal/a': 9})

    def test_a_crash_a_race_and_a_build_error_stay_visible(self):
        _, text = self.report({'Action': 'output', 'Package': 'a', 'Test': 'TestCrash', 'Output': 'panic: boom\n'}, 'go: cannot find toolchain\n',
                              {'Action': 'build-output', 'ImportPath': 'b', 'Output': 'undefined: x\n'}, {'Action': 'skip', 'Package': 'a', 'Test': 'TestSkipped', 'Elapsed': 0})
        for expected in ('panic: boom', 'cannot find toolchain', 'undefined: x'):
            self.assertIn(expected, text)


class WorkflowTests(unittest.TestCase):
    def setUp(self):
        raw = (ROOT / '.github/workflows/backend.yml').read_text()
        self.integration = raw.split('\n  integration:\n', 1)[1]

    def legs(self):
        return re.findall(r'(?m)^          - \{ leg: "([^"]+)", package: "([^"]*)", shard: (\d+), shards: (\d+) \}$', self.integration)

    def test_matrix_covers_every_configured_shard_once_and_every_rest_leg(self):
        legs = self.legs()
        self.assertTrue(legs)
        seen = {}
        for _, package, index, total in legs:
            seen.setdefault((package, int(total)), []).append(int(index))
        expected = {(p, n): list(range(n)) for p, n in shard.SHARDED.items()}
        expected[('', shard.REST)] = list(range(shard.REST))
        self.assertEqual({k: sorted(v) for k, v in seen.items()}, expected)
        self.assertIn('fail-fast: false', self.integration)

    def test_every_leg_runs_the_shard_script_with_real_services_and_no_direct_package_run(self):
        self.assertIn('scripts/backend-integration-shard.py', self.integration)
        commands = '\n'.join(line for line in self.integration.splitlines() if not line.lstrip().startswith('#'))
        self.assertNotRegex(commands, r'go test [^\n]*\./\.\.\.')
        for service in ('postgres:', 'storage:', 'go run ./cmd/migrate'):
            self.assertIn(service, self.integration)

    def test_rust_preparers_are_built_for_the_rest_legs(self):
        rust = self.integration.split('- name: Build locked Rust source preparers', 1)[1].split('\n      - name:', 1)[0]
        self.assertIn("if: matrix.package == ''", rust)


if __name__ == '__main__':
    unittest.main()
