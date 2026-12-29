"""The generated client view must retain the reviewed private boundary."""
from copy import deepcopy
import json
import unittest

from export import ROUTES, BASE, load, project


class FiscalSpec(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.source = load()

    def test_standalone(self):
        spec = project(self.source)
        self.assertEqual(spec["openapi"], "3.1.0")
        self.assertEqual(set(spec["paths"]), {BASE + path for path in ROUTES})
        self.assertNotIn("servers", spec)
        self.assertNotIn("/v1/fiscal/webhook", json.dumps(spec))
        self.assertEqual(set(spec["components"]["securitySchemes"]), {"CompanySessionCookie"})
        self.assertIn("EnterpriseFiscalPost", spec["components"]["schemas"])
        self.assertEqual(spec["components"]["schemas"]["EnterpriseFiscalOverviewRequest"]["example"], {})
        self.assertNotIn("servers", spec["paths"][BASE + "overview/read"]["post"])
        self.assertIn("EnterprisePrivateError", spec["components"]["responses"])
        self.assertIn("EnterpriseFiscalReport", spec["components"]["schemas"])
        self.assertLess(len(json.dumps(spec)), 128 * 1024)

    def test_unreviewed(self):
        path = BASE + "checkout/start"
        for change in (
            {"security": []}, {"servers": [{"url": "https://invalid.example"}]},
            {"x-abastevo-organization": {}}, {"requestBody": {"$ref": "file:///private"}},
            {"requestBody": {"$ref": "#/components/schemas/Missing"}},
        ):
            spec = {**self.source, "paths": dict(self.source["paths"])}
            spec["paths"][path] = deepcopy(self.source["paths"][path])
            spec["paths"][path]["post"].update(change)
            with self.assertRaises(ValueError):
                project(spec)
        for unexpected in ({BASE + "issue": {}}, {path: {"get": {}}}):
            with self.assertRaises(ValueError):
                project({**self.source, "paths": {**self.source["paths"], **unexpected}})
