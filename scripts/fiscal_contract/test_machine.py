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
    "stock/read": "ledger.read",
    "stock/history": "ledger.read",
    "entries/post": "ledger.write",
    "drafts/create": "ledger.write",
    "cash/read": "cash.read",
    "cash/history": "cash.read",
    "cash/movements": "cash.read",
    "cash/record": "cash.write",
    "cash/terms": "schedule.read",
    "cash/schedule": "schedule.write",
    "cash/agenda": "schedule.read",
}
STATUS = "operations/read"


class FiscalMachineSpec(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.source = export.load()
        cls.spec = machine.project(cls.source)

    def test_signed_recovery_and_quota(self):
        text = " ".join(self.spec["info"]["description"].split())
        self.assertIn("120 per client", text)
        self.assertIn("two per organization and operation ID", text)
        self.assertIn("before business validation", text)
        self.assertIn("Retry-After", text)

    def test_separate_authentication_and_scope(self):
        spec = self.spec
        self.assertFalse(any(path.startswith(PREFIX) for path in self.source["paths"]))
        self.assertEqual(spec["openapi"], "3.1.0")
        self.assertEqual(
            set(spec["paths"]), {PREFIX + name for name in (*ROUTES, STATUS)}
        )
        self.assertEqual(len(spec["paths"]), 14)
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
            "EnterpriseFiscalProduct",
            "EnterpriseFiscalNCMReference",
            "ncm_reference",
            "EnterpriseFiscalCommercial",
            "COMMERCIAL",
            "EnterpriseFiscalGoodsDraft",
            "EnterpriseFiscalGoodsPreview",
            "drafts/goods-preview",
            "SIMPLES_RESALE_CASH_2026",
            "issuer_ie",
            "products/",
            "codes/",
            "EnterpriseFiscalCode",
            "EnterpriseFiscalPreview",
            "drafts/preview",
            "org.legal_entity.manage",
            "EnterpriseFiscalCheckout",
            "EnterpriseFiscalBilling",
            "portal_url",
            "resume_operation_id",
            "stripe.com",
            "fiscal.ledger.manage",
            "EnterprisePrivateError",
            "EnterpriseError",
            "webhook",
        ):
            self.assertNotIn(text, json.dumps(spec))
        for name, scope in {**ROUTES, STATUS: "any"}.items():
            item = spec["paths"][PREFIX + name]
            self.assertEqual(set(item), {"post"})
            op = item["post"]
            self.assertEqual(op["security"], [{"FiscalEd25519": []}])
            self.assertEqual(op["x-fiscal-scope"], scope)
            self.assertTrue(
                op["description"].startswith(
                    "Accepts any current grant"
                    if name == STATUS
                    else f"Requires the {scope} scope. "
                )
            )
            self.assertEqual(
                op["parameters"], [{"$ref": "#/components/parameters/EnterpriseOrgID"}]
            )
            self.assertEqual(op["requestBody"]["x-max-bytes"], 8192)

    def test_same_envelopes_without_billing(self):
        source = export.project(self.source)
        machine_schemas = self.spec["components"]["schemas"]
        canonical = deepcopy(source["components"]["schemas"])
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
        # Only the panel can record a document with payments. Everything
        # else in the signed ledger schema must still be an exact copy.
        post = canonical["EnterpriseFiscalPost"]
        self.assertEqual(post["properties"].pop("document"), {
            "$ref": "#/components/schemas/EnterpriseFiscalCommercialInput"
        })
        post["properties"]["kind"]["enum"].remove("COMMERCIAL")
        self.assertEqual(post["oneOf"].pop(-3)["required"], ["document"])
        self.assertEqual(post["allOf"].pop(), {"anyOf": [
            {"not": {"required": ["document"]}},
            {"properties": {"kind": {"type": "string", "enum": ["COMMERCIAL"]}}},
        ]})
        cash = canonical["EnterpriseFiscalCashRecord"]
        self.assertNotIn("entry_id", cash["required"])
        cash["required"].insert(2, "entry_id")
        for name in ("allocations", "establishment_id", "write_off_reason"):
            del cash["properties"][name]
        for name in ("ALLOCATE", "WRITE_OFF"):
            cash["properties"]["kind"]["enum"].remove(name)
            cash["allOf"][1]["anyOf"][1]["properties"]["kind"]["enum"].remove(name)
        self.assertEqual(len(cash["oneOf"]), 5)
        self.assertEqual(len(cash["allOf"]), 3)
        del cash["oneOf"][3:], cash["allOf"][2]
        self.assertNotIn("ALLOCATE", json.dumps(machine_schemas["EnterpriseFiscalCashRecord"]))
        self.assertNotIn("WRITE_OFF", json.dumps(machine_schemas["EnterpriseFiscalCashRecord"]))
        self.assertNotIn("EnterpriseFiscalSettlementAllocation", machine_schemas)
        for key, schema in machine_schemas.items():
            if not key.startswith("FiscalMachine"):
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

    def test_signed_expense_detail_reconciles_charges_and_prior_month_reversals(self):
        schemas = self.spec["components"]["schemas"]
        for key in ("Post", "Entry"):
            schema = schemas["EnterpriseFiscal" + key]
            self.assertNotIn("expense_category", schema["required"])
            self.assertEqual(
                schema["properties"]["expense_category"],
                {"$ref": "#/components/schemas/EnterpriseFiscalExpenseCategory"},
            )
        op = self.spec["paths"][PREFIX + "report/read"]["post"]
        query = op["requestBody"]["content"]["application/json"]["example"]
        report = op["responses"]["200"]["content"]["application/json"]["example"]
        self.assertEqual(query["month"], report["month"])
        self.assertIs(query["include_expenses"], True)
        rows = report["expense_breakdown"]
        labels = [row["category"] for row in rows]
        self.assertEqual(labels, sorted(set(labels)))
        self.assertIn("UNCLASSIFIED", labels)
        self.assertIn("STOCK_CONSUMPTION", labels)
        self.assertTrue(any(int(row["net_centavos"]) < 0 for row in rows))
        self.assertTrue(any(row["net_centavos"] == "0" for row in rows))
        total = 0
        for row in rows:
            net = int(row["charges_centavos"]) - int(row["reversed_centavos"])
            self.assertEqual(row["net_centavos"], str(net))
            total += net
        self.assertEqual(report["expense_centavos"], str(total))
        result = (
            int(report["revenue_centavos"])
            - int(report["cost_centavos"])
            - total
            + int(report["adjustment_centavos"])
        )
        self.assertEqual(report["result_centavos"], str(result))

    def test_stock_read_only_accepts_sku_and_returns_the_overview_item(self):
        op = self.spec["paths"][PREFIX + "stock/read"]["post"]
        self.assertEqual(op["operationId"], "fiscalMachineStockRead")
        success = op["responses"]["200"]["content"]["application/json"]
        overview = self.spec["components"]["schemas"]["FiscalMachineOverview"]
        self.assertEqual(success["schema"], overview["properties"]["items"]["items"])
        path = export.BASE + "stock/read"
        for envelope, other in (
            ("request", "EnterpriseFiscalStockHistoryRequest"),
            ("response", "EnterpriseFiscalProduct"),
        ):
            source = {**self.source, "paths": dict(self.source["paths"])}
            source["paths"][path] = deepcopy(self.source["paths"][path])
            operation = source["paths"][path]["post"]
            body = (
                operation["requestBody"]
                if envelope == "request"
                else operation["responses"]["200"]
            )
            body["content"]["application/json"]["schema"] = {
                "$ref": "#/components/schemas/" + other
            }
            with self.assertRaisesRegex(ValueError, "machine schema binding"):
                machine.project(source)

    def test_status_confirms_an_operation_without_a_company_counterpart(self):
        self.assertNotIn(export.BASE + STATUS, self.source["paths"])
        op = self.spec["paths"][PREFIX + STATUS]["post"]
        schemas = self.spec["components"]["schemas"]
        request = schemas["FiscalMachineOperationRequest"]
        self.assertEqual(request["required"], list(request["properties"]))
        self.assertFalse(request["additionalProperties"])
        schema = schemas["FiscalMachineOperationStatus"]
        example = op["responses"]["200"]["content"]["application/json"]["example"]
        self.assertEqual(set(example), set(schema["properties"]))
        self.assertIn(example["state"], schema["properties"]["state"]["enum"])
        writes = {name for name, scope in ROUTES.items() if scope.endswith(".write")}
        self.assertEqual(set(schema["properties"]["action"]["enum"]), writes)
        self.assertLess(example["recorded_at"], example["checked_at"])
        self.assertIn("61 seconds", op["description"])
        other = self.spec["paths"][PREFIX + "stock/read"]["post"]["responses"]
        self.assertEqual(set(op["responses"]), set(other))
        self.assertEqual(op["responses"]["200"]["headers"], other["200"]["headers"])

    def test_owner_resume_never_reaches_machine_clients(self):
        path = export.BASE + "overview/read"
        source = {**self.source, "paths": dict(self.source["paths"])}
        source["paths"][path] = deepcopy(self.source["paths"][path])
        response = source["paths"][path]["post"]["responses"]["200"]
        billing = response["content"]["application/json"]["example"]["billing"]
        billing.update(
            state="UNPAID",
            plan="STARTER",
            can_write=False,
            resume_operation_id="7b0e2a54-0000-4000-8000-000000002399",
        )
        self.assertEqual(machine.project(source), self.spec)
        # A new path to a private field through a shared schema must stop
        # the export, even when the top-level overview shape has not changed.
        components = self.source["components"]
        key = "EnterpriseFiscalEntry"
        schema = deepcopy(components["schemas"][key])
        schema["properties"]["resume_operation_id"] = {
            "$ref": "#/components/schemas/EnterpriseUUID"
        }
        changed = {**components, "schemas": {**components["schemas"], key: schema}}
        with self.assertRaises(ValueError):
            machine.project({**self.source, "components": changed})

    def test_cash_movements_count_flows_across_origin_months(self):
        op = self.spec["paths"][PREFIX + "cash/movements"]["post"]
        self.assertEqual(op["operationId"], "fiscalMachineCashMovements")
        request = op["requestBody"]["content"]["application/json"]["example"]
        page = op["responses"]["200"]["content"]["application/json"]["example"]
        self.assertEqual(request, {"month": page["month"]})
        self.assertFalse(page["more"])
        self.assertEqual(page["next_cursor"], "")
        totals = {"IN": 0, "OUT": 0}
        order = []
        events = {}
        pending = 0
        for row in page["items"]:
            self.assertEqual(row["reporting_day"][:7], page["month"])
            event = row["event"]
            self.assertNotIn(event["operation_id"], events)
            events[event["operation_id"]] = event
            order.append(
                (row["reporting_day"], event["recorded_at"], event["operation_id"])
            )
            self.assertIn(event["kind"], ("SETTLE", "REFUND", "REVERSE"))
            totals[event["direction"]] += event["amount_centavos"]
            if event["kind"] != "REVERSE" and not (
                event["matched"] or event["reversed"]
            ):
                pending += 1
        self.assertTrue(
            any(row["origin_day"][:7] < page["month"] for row in page["items"])
        )
        self.assertEqual(order, sorted(order, reverse=True))
        self.assertTrue(any(event["matched"] for event in events.values()))
        reverse = next(event for event in events.values() if event["kind"] == "REVERSE")
        original = events[reverse["original_id"]]
        self.assertTrue(original["reversed"])
        self.assertFalse(original["matched"])
        for key in ("method", "amount_centavos"):
            self.assertEqual(reverse[key], original[key])
        self.assertNotEqual(reverse["direction"], original["direction"])
        self.assertEqual(page["inflow_centavos"], str(totals["IN"]))
        self.assertEqual(page["outflow_centavos"], str(totals["OUT"]))
        self.assertEqual(page["net_centavos"], str(totals["IN"] - totals["OUT"]))
        self.assertGreater(pending, 0)
        self.assertEqual(page["unmatched"], pending)

    def test_scheduled_cash_examples(self):
        def example(name, request=False):
            op = self.spec["paths"][PREFIX + "cash/" + name]["post"]
            body = op["requestBody"] if request else op["responses"]["200"]
            return body["content"]["application/json"]["example"]

        schedule = example("schedule", request=True)
        terms = example("terms")
        agenda = example("agenda")
        self.assertEqual(
            example("terms", request=True)["entry_id"], schedule["entry_id"]
        )
        self.assertEqual(terms["item"]["entry_id"], schedule["entry_id"])
        self.assertEqual(terms["item"]["revision"], schedule["revision"])
        self.assertEqual(terms["schedule_revision"], schedule["schedule_revision"] + 1)
        installments = schedule["installments"]
        dates = [row["due_date"] for row in installments]
        self.assertEqual(dates, sorted(set(dates)))
        self.assertEqual(
            sum(row["amount_centavos"] for row in installments),
            terms["item"]["face_centavos"],
        )
        self.assertEqual(
            sum(row["paid_centavos"] for row in terms["installments"]),
            terms["item"]["paid_centavos"],
        )
        self.assertEqual(agenda["period"], example("agenda", request=True)["period"])
        self.assertEqual(agenda["today"], terms["today"])
        self.assertEqual(
            agenda["payable_centavos"], str(terms["item"]["balance_centavos"])
        )
        for row in agenda["items"]:
            line = terms["installments"][row["number"] - 1]
            for field in ("state", "balance_centavos", "due_date"):
                self.assertEqual(row[field], line[field])
            self.assertEqual(row["due_date"][:7], agenda["period"])

    def test_overview_retains_historical_draft_on_corrected_entry(self):
        schemas = self.spec["components"]["schemas"]
        entry = schemas["EnterpriseFiscalEntry"]
        for key in ("corrected", "draft_model"):
            self.assertNotIn(key, entry["required"])
        self.assertEqual(entry["properties"]["corrected"]["enum"], [True])
        self.assertCountEqual(
            entry["properties"]["draft_model"]["enum"], ["55", "65", "NFSE"]
        )
        overview = schemas["FiscalMachineOverview"]["example"]
        reversal, sale = overview["entries"]
        self.assertEqual(reversal["original_id"], sale["operation_id"])
        self.assertNotIn("corrected", reversal)
        self.assertNotIn("draft_model", reversal)
        self.assertIs(sale["corrected"], True)
        self.assertEqual(sale["draft_model"], "NFSE")
        self.assertEqual(overview["drafts"], [])

    def test_meter_headers_and_errors(self):
        errors = {
            "400": {"MALFORMED"},
            "401": {"UNAUTHORIZED"},
            "403": {"FORBIDDEN"},
            "404": {"NOT_FOUND"},
            "409": {
                "CONFLICT",
                "OPERATION_ID_REUSED",
                "PERIOD_LOCKED",
                "STOCK_INSUFFICIENT",
                "STOCK_CHANGED",
                "OPENING_UNAVAILABLE",
                "DRAFT_RESERVED",
                "BANK_REFERENCE_IN_USE",
                "ESTABLISHMENT_REQUIRED",
                "ESTABLISHMENT_DEFAULT_REQUIRED",
                "ESTABLISHMENT_CLOSED",
                "ESTABLISHMENT_PAIR_REFUSED",
            },
            "422": {"VALIDATION_FAILED", "STOCK_PRODUCT_MISMATCH"},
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
            for key in ("X-Fiscal-Limit", "X-Fiscal-Used", "X-Fiscal-Term-End", "X-Fiscal-Key-End"):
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
                        err["headers"]["Retry-After"]["schema"],
                        {"type": "integer", "minimum": 1},
                    )
                for key in ("X-Fiscal-Limit", "X-Fiscal-Used", "X-Fiscal-Term-End", "X-Fiscal-Key-End"):
                    self.assertEqual(key in err["headers"], status == "429")
                    if status == "429":
                        self.assertNotIn("required", err["headers"][key])
                        self.assertIn(
                            "only with QUOTA_EXCEEDED",
                            err["headers"][key]["description"],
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
