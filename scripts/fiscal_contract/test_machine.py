"""The machine view contains only signed, metered Fiscal operations."""

import json
import unittest
from copy import deepcopy

import export
import machine

PREFIX = "/v1/fiscal/organizations/{org_id}/"
ROUTES = {
    "overview/read": "ledger.read",
    "report/read": "ledger.read",
    "entries/post": "ledger.write",
    "drafts/create": "ledger.write",
    "cash/read": "cash.read",
    "cash/history": "cash.read",
    "cash/record": "cash.write",
}


class FiscalMachineSpec(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.source = export.load()
        cls.spec = machine.project(cls.source)

    def test_separate_authentication_and_scope(self):
        spec = self.spec
        self.assertFalse(any(path.startswith(PREFIX) for path in self.source["paths"]))
        self.assertEqual(spec["openapi"], "3.1.0")
        self.assertEqual(set(spec["paths"]), {PREFIX + name for name in ROUTES})
        self.assertNotIn("servers", spec)
        security = spec["components"]["securitySchemes"]
        self.assertEqual(set(security), {"FiscalEd25519"})
        scheme = security["FiscalEd25519"]
        self.assertEqual(
            (scheme["type"], scheme["in"], scheme["name"]),
            ("apiKey", "header", "Authorization"),
        )
        self.assertIn(
            "Fiscal-Ed25519 CLIENT_ID.UNIX_SECONDS.REQUEST_ID.SIGNATURE",
            scheme["description"],
        )
        self.assertIn(
            "abastevo-fiscal-v1\nCLIENT_ID\nUNIX_SECONDS\nREQUEST_ID\nPOST\nHTTPS_ORIGIN\nEXACT_PATH\nEXACT_JSON_BYTES",
            scheme["description"],
        )
        for text in (
            "/v1/orgs/",
            "CompanySession",
            "x-abastevo-organization",
            "clients/",
            "EnterpriseFiscalClient",
            "EnterpriseFiscalCheckout",
            "EnterpriseFiscalBilling",
            "portal_url",
            "stripe.com",
            "fiscal.ledger.manage",
            "EnterprisePrivateError",
            "EnterpriseError",
            "webhook",
        ):
            self.assertNotIn(text, json.dumps(spec))
        for name, scope in ROUTES.items():
            item = spec["paths"][PREFIX + name]
            self.assertEqual(set(item), {"post"})
            op = item["post"]
            self.assertEqual(op["security"], [{"FiscalEd25519": []}])
            self.assertEqual(op["x-fiscal-scope"], scope)
            self.assertEqual(
                op["parameters"], [{"$ref": "#/components/parameters/EnterpriseOrgID"}]
            )
            self.assertEqual(op["requestBody"]["x-max-bytes"], 8192)

    def test_same_envelopes_without_billing(self):
        source = export.project(self.source)
        machine_schemas = self.spec["components"]["schemas"]
        canonical = source["components"]["schemas"]
        for name in ROUTES:
            op = self.spec["paths"][PREFIX + name]["post"]
            private = source["paths"][export.BASE + name]["post"]
            self.assertTrue(op["requestBody"]["required"])
            self.assertEqual(
                op["requestBody"]["content"], private["requestBody"]["content"]
            )
            if name != "overview/read":
                self.assertEqual(
                    op["responses"]["200"]["content"],
                    private["responses"]["200"]["content"],
                )
        for key, schema in machine_schemas.items():
            if key != "FiscalMachineOverview":
                self.assertEqual(schema, canonical[key])
        name = PREFIX + "overview/read"
        media = self.spec["paths"][name]["post"]["responses"]["200"]["content"][
            "application/json"
        ]
        self.assertEqual(
            media["schema"], {"$ref": "#/components/schemas/FiscalMachineOverview"}
        )
        schema = machine_schemas["FiscalMachineOverview"]
        expected = {"items", "entries", "drafts", "more", "next_cursor"}
        self.assertEqual(set(schema["properties"]), expected)
        self.assertEqual(set(schema["required"]), expected)
        self.assertEqual(set(media["example"]), expected)
        self.assertEqual(schema["example"], media["example"])
        self.assertFalse(schema["additionalProperties"])
        self.assertEqual(
            schema["oneOf"], canonical["EnterpriseFiscalOverview"]["oneOf"]
        )
        self.assertIn("billing", canonical["EnterpriseFiscalOverview"]["properties"])
        self.assertEqual(self.spec, machine.project(self.source))

    def test_meter_headers_and_errors(self):
        errors = {
            "400": {"MALFORMED"},
            "401": {"UNAUTHORIZED"},
            "403": {"FORBIDDEN"},
            "404": {"NOT_FOUND"},
            "409": {"CONFLICT", "OPERATION_ID_REUSED", "PERIOD_LOCKED"},
            "422": {"VALIDATION_FAILED"},
            "429": {"RATE_LIMITED", "QUOTA_EXCEEDED"},
            "503": {"UNAVAILABLE"},
        }
        for item in self.spec["paths"].values():
            responses = item["post"]["responses"]
            self.assertEqual(set(responses), {"200", *errors})
            headers = responses["200"]["headers"]
            self.assertEqual(
                headers["Cache-Control"], {"$ref": "#/components/headers/FiscalNoStore"}
            )
            self.assertEqual(
                self.spec["components"]["headers"]["FiscalNoStore"]["schema"]["enum"],
                ["private, no-store"],
            )
            for key in ("X-Fiscal-Limit", "X-Fiscal-Used", "X-Fiscal-Term-End"):
                header = self.spec["components"]["headers"][
                    headers[key]["$ref"].split("/")[-1]
                ]
                self.assertTrue(header["required"])
                self.assertEqual(header["schema"]["type"], "integer")
                self.assertEqual(
                    header["schema"]["minimum"], 0 if key == "X-Fiscal-Used" else 1
                )
            for status, allowed in errors.items():
                err = self.spec["components"]["responses"][
                    responses[status]["$ref"].split("/")[-1]
                ]
                self.assertEqual(
                    err["headers"]["Cache-Control"], headers["Cache-Control"]
                )
                self.assertEqual("Retry-After" in err["headers"], status == "429")
                if status == "429":
                    self.assertEqual(
                        err["headers"]["Retry-After"]["schema"]["enum"], [1, 60]
                    )
                schema = err["content"]["application/json"]["schema"]
                self.assertEqual(schema["required"], ["code"])
                self.assertEqual(set(schema["properties"]), {"code"})
                self.assertFalse(schema["additionalProperties"])
                self.assertEqual(set(schema["properties"]["code"]["enum"]), allowed)

    def test_machine_rejects_private_shape_drift(self):
        path = export.BASE + "overview/read"
        for field in ("request", "response", "headers", "projection"):
            spec = {**self.source, "paths": dict(self.source["paths"])}
            spec["paths"][path] = deepcopy(self.source["paths"][path])
            op = spec["paths"][path]["post"]
            success = op["responses"]["200"]
            if field in ("request", "response"):
                body = op["requestBody"] if field == "request" else success
                media = body["content"]["application/json"]
                media["schema"] = {
                    "$ref": "#/components/schemas/EnterpriseFiscalClientList"
                }
            elif field == "headers":
                success["headers"]["Set-Cookie"] = {"schema": {"type": "string"}}
            else:
                success["content"]["application/json"]["example"]["owner"] = "SYNTHETIC"
            with self.assertRaises(ValueError):
                machine.project(spec)

    def test_local_references_only(self):
        def visit(node):
            if isinstance(node, dict):
                if "$ref" in node:
                    match = export.LOCAL.fullmatch(node["$ref"])
                    self.assertIsNotNone(match)
                    group, key = match.groups()
                    self.assertIn(key, self.spec["components"][group])
                for value in node.values():
                    visit(value)
            elif isinstance(node, list):
                for value in node:
                    visit(value)

        visit(self.spec)
        for ref in (
            "file:///secret",
            "https://invalid.example/schema",
            "#/components/schemas/Missing",
            "#/components/schemas/EnterpriseFiscalBilling",
        ):
            key = "EnterpriseFiscalEntry"
            components = self.source["components"]
            schema = deepcopy(components["schemas"][key])
            schema["properties"]["sku"] = {"$ref": ref}
            changed = {**components, "schemas": {**components["schemas"], key: schema}}
            with self.assertRaises(ValueError):
                machine.project({**self.source, "components": changed})
