"""The selection names real tests, and a run that skipped or lost one is not a pass."""
from pathlib import Path
import sys
import tempfile
import unittest
from unittest import mock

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

    def test_offline_route_and_accessibility_screens_run_on_the_phone(self):
        for name in ('map.HomeRouteHandoffTest', 'map.CompanyAddressRouteTest', 'map.MapRouteOverlayInstrumentedTest',
                     'map.EvTripSectionAccessibilityTest', 'map.RouteSearchSectionInstrumentedTest',
                     'settings.MapEngineCreditsTest'):
            self.assertIn('com.anpfuel.app.ui.' + name, device_tests.APP)

    def test_emulator_exercises_platform_map_signing_and_offline_verification(self):
        for name in ('MapNativeLayoutInstrumentedTest', 'MapPersistenceInstrumentedTest', 'MonocypherEd25519InstrumentedTest'):
            self.assertIn('com.anpfuel.data.map.' + name, device_tests.selected('data'))

    def test_every_device_test_class_is_chosen_or_left_out_with_a_reason(self):
        self.assertEqual(device_tests.unplanned(), [])
        self.assertEqual(set(device_tests.EXCLUDED), {'app', 'data', 'maps/engine'})
        self.assertEqual(device_tests.selected('maps/engine'), set())

    def test_a_class_without_a_place_is_named(self):
        with tempfile.TemporaryDirectory() as folder:
            root = Path(folder)

            def add(module, name, language='kotlin'):
                path = root / module / 'src/androidTest' / language / name
                path.parent.mkdir(parents=True, exist_ok=True)
                path.write_text('package a.b\n@Test fun t() {}\n')

            add('app', 'NewScreenTest.kt')
            add('data', 'NewStoreTest.kt')
            add('maps/engine', 'NewHostTest.kt')
            add('maps/other', 'LostTest.kt', 'java')
            found = device_tests.unplanned(root)
            self.assertIn('app: a.b.NewScreenTest is neither chosen nor left out', found)
            self.assertIn('maps/engine: a.b.NewHostTest is neither chosen nor left out', found)
            self.assertIn('maps/other: a.b.LostTest is neither chosen nor left out', found)
            self.assertFalse([line for line in found if 'NewStoreTest' in line], 'data runs what is not left out')

    def test_a_reason_is_required_and_no_class_is_in_both_lists(self):
        chosen, left_out = device_tests.APP[0], next(iter(device_tests.APP_EXCLUDED))
        with mock.patch.dict(device_tests.APP_EXCLUDED, {chosen: 'a reason', left_out: ' '}):
            self.assertCountEqual(device_tests.unplanned(), [
                f'app: {chosen} is chosen and left out',
                f'app: {left_out} is left out without a reason'])
        with mock.patch.dict(device_tests.DATA_EXCLUDED, {'a.b.Gone': 'a reason'}):
            self.assertEqual(device_tests.unplanned(), ['data: a.b.Gone is not a device test'])

    def test_the_arguments_choose_app_classes_and_leave_data_classes_out(self):
        self.assertTrue(device_tests.argument('app').startswith('-Pandroid.testInstrumentationRunnerArguments.class=com.anpfuel.app.'))
        self.assertTrue(device_tests.argument('data').startswith('-Pandroid.testInstrumentationRunnerArguments.notClass=com.anpfuel.data.'))


class ReportTests(unittest.TestCase):
    def check(self, *cases):
        with tempfile.TemporaryDirectory() as folder:
            return device_tests.problems({'a.One', 'a.Two'}, report(folder, *cases))

    def test_a_repeated_first_launch_cannot_hide_a_missing_returning_driver(self):
        journey = 'com.anpfuel.app.startup.AppJourneyDeviceTest'
        first = 'theFirstStartAsksForTheTermsAndThenIntroducesTheApp'
        returning = 'aReturningDriverReachesHomeAStationAndTheContributionWithoutNetwork'
        with tempfile.TemporaryDirectory() as folder:
            xml = Path(folder) / 'TEST-phone.xml'

            def check(second, result=''):
                xml.write_text(f'<testsuite><testcase classname="{journey}" name="{first}"/>'
                               f'<testcase classname="{journey}" name="{second}">{result}</testcase></testsuite>')
                return device_tests.problems({journey}, [xml])

            self.assertEqual(check(first), (2, [f'did not run: {journey}#{returning}']))
            self.assertEqual(check(returning), (2, []))
            self.assertEqual(check(returning, '<skipped/>'), (1, [f'skipped: {journey}#{returning}']))
            self.assertEqual(check(returning, '<failure/>'), (1, [f'failed: {journey}#{returning}']))

    def test_each_named_journey_must_appear_under_its_own_class(self):
        journeys = device_tests.APP_JOURNEYS
        expected = set(journeys)
        self.assertLessEqual(expected, device_tests.selected('app'))
        with tempfile.TemporaryDirectory() as folder:
            xml = Path(folder) / 'TEST-phone.xml'
            for cls, methods in journeys.items():
                for missing in methods:
                    with self.subTest(cls=cls, missing=missing):
                        body = ''.join(f'<testcase classname="{c}" name="{m}"/>'
                                       for c, names in journeys.items() for m in names if (c, m) != (cls, missing))
                        xml.write_text(f'<testsuite>{body}<testcase classname="{cls}" name="different"/>'
                                       f'<testcase classname="wrong.Class" name="{missing}"/></testsuite>')
                        self.assertEqual(device_tests.problems(expected, [xml])[1], [f'did not run: {cls}#{missing}'])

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
