import json
import unittest

from scripts.ios_association import association


class AssociationTests(unittest.TestCase):
    def setUp(self):
        self.entitlements = {
            "application-identifier": "A123456789.com.anpfuel.app",
            "com.apple.developer.associated-domains": ["applinks:abastevo.com.br"],
            "get-task-allow": False,
        }

    def test_public_links_use_the_signed_app_only(self):
        output = association(self.entitlements)
        details, = output["applinks"]["details"]
        self.assertEqual(details["appIDs"], ["A123456789.com.anpfuel.app"])
        paths = [item["/"] for item in details["components"] if not item.get("exclude")]
        self.assertIn("/precos/??/*/", paths)
        self.assertIn("/precos/gasolina-comum/??/*", paths)
        self.assertIn("/postos/????????-????-????-????-????????????/", paths)
        self.assertNotIn("/*", paths)
        self.assertNotIn("/precos/*", paths)
        self.assertNotIn("get-task-allow", json.dumps(output))

    def test_refuse_missing_identity_wrong_domain_debug_and_unrelated_bundle(self):
        for change in [
            {"application-identifier": ""},
            {"application-identifier": "A123456789.com.anpfuel.app.debug"},
            {"application-identifier": "com.anpfuel.app"},
            {"com.apple.developer.associated-domains": ["applinks:example.org"]},
            {"com.apple.developer.associated-domains": "applinks:abastevo.com.br"},
            {"get-task-allow": True},
        ]:
            with self.subTest(change=change), self.assertRaises(ValueError):
                association(self.entitlements | change)
