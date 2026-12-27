"""The selection names real tests, and a run that skipped or lost one is not a pass."""
from pathlib import Path
import sys
import tempfile
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parent))
import device_tests
import release_start


def report(folder, *cases):
    body = ''.join(f'<testcase classname="{name}" name="t">{inner}</testcase>' for name, inner in cases)
    path = Path(folder) / 'TEST-phone.xml'
    path.write_text(f'<testsuites><testsuite>{body}</testsuite></testsuites>')
    return [path]


class SelectionTests(unittest.TestCase):
    def test_every_name_is_a_device_test_of_the_module(self):
        self.assertEqual(set(device_tests.APP) - device_tests.classes('app'), set())
        self.assertEqual(set(device_tests.DATA_EXCLUDED) - device_tests.classes('data'), set())

    def test_the_selection_covers_the_start_the_screens_and_every_migration(self):
        self.assertIn('com.anpfuel.app.startup.AppJourneyDeviceTest', device_tests.APP)
        migrations = {name for name in device_tests.classes('data') if 'Migration' in name}
        self.assertGreater(len(migrations), 20)
        self.assertLessEqual(migrations, device_tests.selected('data'))

    def test_emulator_exercises_platform_map_signing_and_offline_verification(self):
        for name in ('MapNativeLayoutInstrumentedTest', 'MapPersistenceInstrumentedTest', 'MonocypherEd25519InstrumentedTest'):
            self.assertIn('com.anpfuel.data.map.' + name, device_tests.selected('data'))

    def test_the_arguments_choose_app_classes_and_leave_data_classes_out(self):
        self.assertTrue(device_tests.argument('app').startswith('-Pandroid.testInstrumentationRunnerArguments.class=com.anpfuel.app.'))
        self.assertTrue(device_tests.argument('data').startswith('-Pandroid.testInstrumentationRunnerArguments.notClass=com.anpfuel.data.'))


class ReportTests(unittest.TestCase):
    def check(self, *cases):
        with tempfile.TemporaryDirectory() as folder:
            return device_tests.problems({'a.One', 'a.Two'}, report(folder, *cases))

    def test_all_classes_passed(self):
        self.assertEqual(self.check(('a.One', ''), ('a.Two', '')), (2, []))

    def test_a_failure_a_skip_and_a_lost_class_are_problems(self):
        self.assertEqual(self.check(('a.One', '<failure/>'), ('a.Two', '')), (1, ['failed: a.One#t', 'did not run: a.One']))
        self.assertEqual(self.check(('a.One', '<skipped/>'), ('a.Two', '')), (1, ['skipped: a.One#t', 'did not run: a.One']))
        self.assertEqual(self.check(('a.One', '')), (1, ['did not run: a.Two']))
        self.assertEqual(device_tests.problems({'a.One'}, []), (0, ['did not run: a.One']))

    def test_a_skip_beside_a_pass_of_the_same_class_is_a_problem(self):
        self.assertEqual(self.check(('a.One', ''), ('a.One', '<skipped/>'), ('a.Two', '')), (2, ['skipped: a.One#t']))


class ReleaseStartTests(unittest.TestCase):
    SCREEN = ('<hierarchy><node text="Other" checkable="false" bounds="[0,0][9,9]"/><node text="" checkable="true" bounds="[10,20][30,60]"/>'
              '<node text="Go" checkable="false" bounds="[100,200][300,400]"/></hierarchy>')

    def test_a_node_is_found_by_its_text_or_as_the_check_box(self):
        self.assertEqual(release_start.center(self.SCREEN, 'Go'), (200, 300))
        self.assertEqual(release_start.center(self.SCREEN, '', checkable=True), (20, 40))
        self.assertIsNone(release_start.center(self.SCREEN, 'Missing'))

    def test_only_a_crash_of_the_app_counts(self):
        crash = 'E AndroidRuntime: FATAL EXCEPTION: main\nE AndroidRuntime: Process: %s, PID: 1\nE AndroidRuntime: java.lang.Error'
        self.assertIn('java.lang.Error', release_start.crash('I boot\n' + crash % 'com.anpfuel.app'))
        self.assertIsNone(release_start.crash(crash % 'com.android.other'))
        self.assertIn('ANR', release_start.crash('E ActivityManager: ANR in com.anpfuel.app (com.anpfuel.app/.MainActivity)'))

    def test_the_labels_are_texts_of_the_app(self):
        for name in ('terms_gate_accept', 'onboarding_take_tour'):
            self.assertTrue(release_start.label(name))


if __name__ == '__main__':
    unittest.main()
