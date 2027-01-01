"""The benchmark must not silently measure a hot resume or operate on a phone."""
import unittest
from unittest.mock import patch

from scripts.android.exploration_performance import launch_time, run


class ExplorationGuardTest(unittest.TestCase):
    def test_refuses_physical_or_implicit_devices_before_adb(self):
        with patch("subprocess.check_output") as adb:
            for serial in ("", "device", "01234567890", "emulator-5588;anything"):
                with self.assertRaises(RuntimeError):
                    run(serial)
            adb.assert_not_called()

    def test_only_a_confirmed_launch_inside_budget_counts(self):
        launch = "Status: ok\nLaunchState: WARM\nTotalTime: 400"
        self.assertEqual(400, launch_time(launch, "WARM", 400))
        for output in (launch.replace("WARM", "HOT"), launch.replace("ok", "failed"),
                       launch.replace("400", "401"), launch.replace("400", "0"), ""):
            with self.assertRaises(RuntimeError):
                launch_time(output, "WARM", 400)
