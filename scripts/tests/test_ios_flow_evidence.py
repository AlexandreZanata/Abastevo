import unittest

from scripts.ios_flow_evidence import ANDROID_ONLY, TESTS, matrix, outcomes, test_results as parse_xcode


class FlowEvidenceTests(unittest.TestCase):
    def test_matches_files_for_current_checkout(self):
        screens, rows = matrix()
        self.assertEqual(set(screens), set(rows) | ANDROID_ONLY)
        self.assertFalse(set(rows) & ANDROID_ONLY)
        self.assertTrue(all(paths and manual for paths, _, manual in rows.values()))

    def test_serial_parallel_skipped_and_retries(self):
        cases = parse_xcode("""
        Test Suite 'VehicleBackupTests' started
        Test Case '-[AnpFuelCoreTests.VehicleBackupTests testOwner]' failed (0.04 seconds)
        Test case 'VehicleBackupTests.testOwner()' passed on 'iPhone 17' (0.04 seconds)
        Test case 'VehicleBackupTests.testStop()' skipped on 'iPhone 17'
        Test Case '-[AnpFuelCoreTests.VehicleBackupTests testNew]' passed (0.04 seconds)
        Test case 'VehicleBackupTests.testNew()' passed on 'iPhone 17' (0.03 seconds)
        Test Case '-[AnpFuelUITests.FirstLaunchUITests testStartup]' passed (15 seconds)
        """)
        self.assertEqual(cases["VehicleBackupTests"]["testOwner"], {"failed", "passed"})
        self.assertEqual(cases["FirstLaunchUITests"]["testStartup"], {"passed"})
        self.assertEqual(outcomes(cases, [TESTS / "VehicleBackupTests.swift"]),
                         "Sucesso 1 · Falha 1 · Ignorados 1")
        self.assertEqual(outcomes({}, [TESTS / "VehicleBackupTests.swift"]), "Sem execução identificada")
        self.assertEqual(outcomes(cases, []), "Sem suíte específica mapeada")
