"""Cross-check the source inventory used for the Play Console review."""

from pathlib import Path
import re
import unittest
from xml.etree import ElementTree


ROOT = Path(__file__).resolve().parents[2]
ANDROID = "{http://schemas.android.com/apk/res/android}"


class PlayLocationInventory(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.manifest = ElementTree.parse(ROOT / "app/src/main/AndroidManifest.xml").getroot()
        cls.review = (ROOT / "docs/store/play-readiness.md").read_text(encoding="utf-8")

    def test_every_foreground_location_use_case_is_listed_for_review(self):
        services = [
            service.attrib[ANDROID + "name"].rsplit(".", 1)[-1]
            for service in self.manifest.findall("application/service")
            if "location" in service.get(ANDROID + "foregroundServiceType", "").split("|")
        ]
        self.assertTrue(services)
        rows = [line for line in self.review.splitlines() if line.startswith("| 2.7 |")]
        self.assertEqual(1, len(rows))
        self.assertCountEqual(services, re.findall(r"`(\w+Service)`", rows[0]))

    def test_foreground_only_location_matches_the_store_inventory(self):
        names = {item.get(ANDROID + "name") for item in self.manifest if item.tag.startswith("uses-permission")}
        self.assertIn("android.permission.FOREGROUND_SERVICE_LOCATION", names)
        self.assertNotIn("android.permission.ACCESS_BACKGROUND_LOCATION", names)
        self.assertIn("no `ACCESS_BACKGROUND_LOCATION`", self.review)
