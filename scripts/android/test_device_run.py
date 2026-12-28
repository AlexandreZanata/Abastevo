"""A part never loses a class, and output that stops early is never a pass."""
import contextlib
import io
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest import mock

sys.path.insert(0, str(Path(__file__).resolve().parent))
import device_run
import device_tests


def status(code, test='t', cls='a.One', total=1, extra=''):
    return (f'INSTRUMENTATION_STATUS: class={cls}\nINSTRUMENTATION_STATUS: numtests={total}\n'
            f'INSTRUMENTATION_STATUS: test={test}\n{extra}INSTRUMENTATION_STATUS_CODE: {code}\n')


END = 'INSTRUMENTATION_RESULT: stream=\n\nOK (1 test)\n\n\nINSTRUMENTATION_CODE: -1\n'


class ShareTests(unittest.TestCase):
    def test_every_class_is_in_exactly_one_part(self):
        counts = device_run.counts()
        self.assertEqual(set(counts), set(device_tests.APP))
        self.assertTrue(all(counts.values()), 'a chosen class has no test in its source')
        for parts in (1, 2, 3, 7):
            with self.subTest(parts=parts):
                chosen = [device_run.share(part, parts, counts) for part in range(1, parts + 1)]
                self.assertCountEqual([name for part in chosen for name in part], device_tests.APP)

    def test_the_parts_last_about_the_same(self):
        counts = device_run.counts()
        loads = [sum(device_run.cost(name, counts[name]) for name in device_run.share(part, 3, counts)) for part in (1, 2, 3)]
        self.assertLess(max(loads) - min(loads), 0.1 * max(loads))

    def test_a_part_that_does_not_exist_is_refused(self):
        for part in (0, 4):
            with self.assertRaises(SystemExit):
                device_run.share(part, 3, {'a.One': 1})

    def test_the_workflow_runs_every_part(self):
        workflow = (device_tests.ROOT / '.github/workflows/android-device.yml').read_text()
        parts = sorted(line.split()[-1].strip("'") for line in workflow.splitlines() if 'share:' in line)
        self.assertEqual(parts, [f'{n}/{len(parts)}' for n in range(1, len(parts) + 1)])

    def test_a_class_with_its_own_process_per_test_is_a_chosen_one(self):
        self.assertLessEqual(device_run.OWN_PROCESS, set(device_tests.APP))
        self.assertLessEqual(set(device_tests.APP_JOURNEYS), device_run.OWN_PROCESS)


class ResultTests(unittest.TestCase):
    def test_a_test_that_passed(self):
        self.assertEqual(device_run.results(status(1) + status(0) + END), ([('a.One', 't', 'passed', '')], None))

    def test_a_failure_keeps_its_whole_trace(self):
        trace = 'INSTRUMENTATION_STATUS: stack=java.lang.AssertionError: no\n\tat a.One.t(One.kt:3)\n'
        cases, stopped = device_run.results(status(1) + status(-2, extra=trace) + END)
        self.assertIsNone(stopped)
        self.assertEqual(cases, [('a.One', 't', 'failure', 'java.lang.AssertionError: no\n\tat a.One.t(One.kt:3)')])

    def test_an_ignored_test_and_a_failed_assumption_are_skipped(self):
        for code in (-3, -4):
            self.assertEqual(device_run.results(status(1) + status(code) + END)[0][0][2], 'skipped')

    def test_a_crash_names_the_test_that_was_running(self):
        crash = 'INSTRUMENTATION_RESULT: shortMsg=Process crashed.\nINSTRUMENTATION_CODE: 0\n'
        cases, stopped = device_run.results(status(1, 'first', total=3) + status(0, 'first', total=3) + status(1, 'second', total=3) + crash)
        self.assertEqual([case[1:3] for case in cases], [('first', 'passed'), ('second', 'error')])
        self.assertIn('Process crashed', stopped)

    def test_tests_that_were_announced_and_did_not_run(self):
        self.assertEqual(device_run.results(status(1, total=2) + status(0, total=2) + END)[1], '1 of 2 tests ran')

    def test_output_that_ends_early_is_empty_or_names_no_instrumentation(self):
        for output in ('', status(1) + status(0), 'INSTRUMENTATION_FAILED: com.x/Runner\n', END, 'error: device offline\n'):
            with self.subTest(output=output):
                self.assertIsNotNone(device_run.results(output)[1])

    def test_a_failure_after_the_last_test_is_not_a_pass(self):
        ran = status(1) + status(0)
        for summary in ('There was 1 failure:\n1) a.One\njava.lang.AssertionError: left open\n\nFAILURES!!!\nTests run: 1,  Failures: 1',
                        'Fatal exception when running tests\njava.lang.Error', ''):
            with self.subTest(summary=summary):
                cases, stopped = device_run.results(f'{ran}INSTRUMENTATION_RESULT: stream=\n\nTime: 1.2\n{summary}\n\nINSTRUMENTATION_CODE: -1\n')
                self.assertEqual(cases, [('a.One', 't', 'passed', '')])
                self.assertIn(summary, stopped)

    def test_a_class_that_stopped_fails_the_run_even_when_a_test_passed(self):
        cases, stopped = device_run.results(status(1, total=2) + status(0, total=2) + END)
        with tempfile.TemporaryDirectory() as folder:
            path = Path(folder) / 'TEST-a.One.xml'
            device_run.ElementTree.ElementTree(device_run.report('a.One', cases, stopped, 1)).write(path)
            self.assertEqual(device_tests.problems({'a.One'}, [path]), (1, ['failed: a.One#(the whole class)']))

    def test_a_trace_with_control_characters_still_makes_a_report(self):
        for cases, stopped in (([('a.One', 't', 'failure', 'bad \x00\x1b text')], None), ([], 'bad \x00\x1b text')):
            suite = device_run.report('a.One', cases, stopped, 1)
            self.assertEqual(device_run.ElementTree.fromstring(device_run.ElementTree.tostring(suite))[0][0].text, 'bad ?? text')


class ProcessTests(unittest.TestCase):
    def test_a_class_that_hangs_is_stopped_and_fails(self):
        def adb(*command, **_):
            if 'instrument' in command:
                raise subprocess.TimeoutExpired('adb', 1, output=status(1).encode())
            return ''
        with mock.patch.object(device_run, 'adb', side_effect=adb):
            cases, stopped = device_run.run_class('a.One')
        self.assertEqual(cases[0][2], 'error')
        self.assertIn('no result after', stopped)

    def test_data_is_cleared_before_each_class_and_each_test_with_its_own_process(self):
        own = next(iter(device_run.OWN_PROCESS))

        def adb(*command, **_):
            called.append(command)
            if 'instrument' not in command:
                return ''
            tests = ('x', 'y') if 'log' in command else (command[-2].partition('#')[2] or 't',)
            return ''.join(status(1, t, total=len(tests)) + status(0, t, total=len(tests)) for t in tests) + END

        for name, starts, tests in (('a.One', 1, 1), (own, 3, 2)):
            called = []
            with mock.patch.object(device_run, 'adb', side_effect=adb), contextlib.redirect_stdout(io.StringIO()):
                cases, stopped = device_run.run_class(name)
            self.assertIsNone(stopped)
            self.assertEqual(len(cases), tests)
            self.assertEqual(['clear' if 'clear' in c else 'run' for c in called], ['clear', 'run'] * starts)


if __name__ == '__main__':
    unittest.main()
