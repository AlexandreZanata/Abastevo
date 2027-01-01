"""The generated client view must retain the reviewed private boundary."""

import base64
import calendar
import hashlib
import json
import re
import unittest
import xml.etree.ElementTree as ET
from copy import deepcopy

from export import BASE, ROUTES, load, project

REFUSALS = {
    "STOCK_INSUFFICIENT",
    "STOCK_CHANGED",
    "STOCK_PRODUCT_MISMATCH",
    "OPENING_UNAVAILABLE",
    "DRAFT_RESERVED",
    "BANK_REFERENCE_IN_USE",
}


ESTABLISHMENT_CODES = {
    "ESTABLISHMENT_REQUIRED",
    "ESTABLISHMENT_DEFAULT_REQUIRED",
    "ESTABLISHMENT_CLOSED",
    "ESTABLISHMENT_PAIR_REFUSED",
}
CHOOSERS = {
    # B-BR-FIS-204. Only these reads may ask for the company as a whole.
    "ReportRequest": True,
    "CashOverviewRequest": True,
    "CashMovementsRequest": True,
    "CashAgendaRequest": True,
    "CashCompareRequest": True,
    "OverviewRequest": False,
    "StockReadRequest": False,
    "StockHistoryRequest": False,
    "Post": False,
}


def without_quantity_returns(spec):
    """Remove only B-BR-FIS-275..277 before measuring the earlier blocks."""
    result = deepcopy(spec)
    schemas = result["components"]["schemas"]
    kinds = ["CUSTOMER_RETURN", "SUPPLIER_RETURN"]
    post = schemas["EnterpriseFiscalPost"]
    post["oneOf"] = [
        branch for branch in post["oneOf"]
        if branch["properties"]["kind"]["enum"] != kinds
    ]
    entry = schemas["EnterpriseFiscalEntry"]
    del entry["properties"]["returned"]
    del entry["allOf"][0]["oneOf"][2]
    del entry["allOf"][1]
    item = schemas["EnterpriseFiscalCashItem"]
    del item["properties"]["returned"]
    del item["allOf"][0]

    def drop(node):
        if isinstance(node, dict):
            if "enum" in node:
                node["enum"] = [k for k in node["enum"] if k not in kinds]
            for value in node.values():
                drop(value)
        elif isinstance(node, list):
            for value in node:
                drop(value)

    for key in ("Post", "Entry", "StockMovement"):
        drop(schemas["EnterpriseFiscal" + key])
    return result


def without_establishments(spec):
    """Drop the establishments, B-BR-FIS-200 to 209, from a copy."""
    result = deepcopy(spec)
    for name in ("read", "default"):
        del result["paths"][BASE + "establishments/" + name]
    schemas = result["components"]["schemas"]
    for name in (
        "EstablishmentID",
        "EstablishmentChoice",
        "EstablishmentsRequest",
        "Establishments",
        "Establishment",
        "EstablishmentDefault",
        "ClientEstablishments",
        "CashBalances",
    ):
        del schemas["EnterpriseFiscal" + name]
    for suffix in CHOOSERS:
        del schemas["EnterpriseFiscal" + suffix]["properties"]["establishment_id"]
    del schemas["EnterpriseFiscalPost"]["properties"]["destination_id"]
    del schemas["EnterpriseFiscalPost"]["allOf"][0]
    del schemas["EnterpriseFiscalPost"]["oneOf"][0]
    del schemas["EnterpriseFiscalEntry"]["properties"]["transfer_id"]
    del schemas["EnterpriseFiscalCashOverview"]["properties"]["balances"]
    for suffix in ("Client", "ClientGrant"):
        del schemas["EnterpriseFiscal" + suffix]["properties"]["establishment_ids"]
    error = schemas["EnterpriseError"]["allOf"][1]["properties"]["error"]
    codes = error["properties"]["code"]
    codes["enum"] = [c for c in codes["enum"] if c not in ESTABLISHMENT_CODES]
    for suffix in ("Post", "Entry", "StockMovement"):
        without_transfer(schemas["EnterpriseFiscal" + suffix])
    return result


def without_transfer(node):
    if isinstance(node, dict):
        if isinstance(node.get("enum"), list) and "TRANSFER" in node["enum"]:
            node["enum"].remove("TRANSFER")
        for value in node.values():
            without_transfer(value)
    elif isinstance(node, list):
        for value in node:
            without_transfer(value)


def without_everyday(spec):
    """Drop the everyday corrections, B-BR-FIS-130 to 149, from a copy."""
    result = deepcopy(spec)
    schemas = result["components"]["schemas"]
    added = {
        "Post": {
            "corrects_id",
            "quantity_delta_milli",
            "value_delta_centavos",
            "occurred_on",
            "expected_acquired_quantity_milli",
            "expected_acquired_value_centavos",
        },
        "Entry": {
            "corrects_id",
            "acquired_quantity_milli",
            "acquired_value_centavos",
            "opening_centavos",
            "occurred_on",
        },
        "StockMovement": {"corrects_id", "unit"},
        "CashOverview": {"balance"},
        "Prepare": {"replaces_id"},
        "CashRecord": {"transaction_centavos", "occurred_on"},
        "CashEvent": {"transaction_centavos", "occurred_on"},
        "CashItem": {"occurred_on"},
    }
    for suffix, fields in added.items():
        schema = schemas["EnterpriseFiscal" + suffix]
        for field in fields & schema["properties"].keys():
            del schema["properties"][field]
        # These rules only relate the fields removed above.
        if suffix != "CashItem":
            schema.pop("allOf", None)
        for rule in ("oneOf", "anyOf"):
            if rule in schema:
                schema[rule] = [
                    branch
                    for branch in schema[rule]
                    if not fields & set(branch.get("required", ()))
                ]
    del schemas["EnterpriseFiscalCashBalance"]
    error = schemas["EnterpriseError"]["allOf"][1]["properties"]["error"]
    codes = error["properties"]["code"]
    codes["enum"] = [code for code in codes["enum"] if code not in REFUSALS]
    for schema in schemas.values():
        without_openings(schema)
    return result


def without_parties(spec):
    """Drop the registry of customers and suppliers, B-BR-FIS-230 to 236."""
    result = deepcopy(spec)
    for path in ("list", "read", "save", "erase", "draft", "choose"):
        del result["paths"][BASE + "parties/" + path]
    schemas = result["components"]["schemas"]
    for name in [key for key in schemas if key.startswith("EnterpriseFiscalPart")]:
        del schemas[name]
    error = schemas["EnterpriseError"]["allOf"][1]["properties"]["error"]
    error["properties"]["code"]["enum"].remove("PARTY_DOCUMENT_TAKEN")
    return result


def without_openings(node):
    """Drop the correction and opening kinds, and branches only about them."""
    if isinstance(node, dict):
        if isinstance(node.get("enum"), list):
            node["enum"] = [
                value
                for value in node["enum"]
                if value != "CORRECTION" and not str(value).startswith("OPENING")
            ]
        for value in node.values():
            without_openings(value)
        if "oneOf" in node:
            node["oneOf"] = [
                branch
                for branch in node["oneOf"]
                if branch.get("properties", {}).get("kind", {}).get("enum") != []
            ]
    elif isinstance(node, list):
        for value in node:
            without_openings(value)


class FiscalSpec(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.source = load()

    def test_standalone(self):
        spec = project(self.source)
        self.assertEqual(spec["openapi"], "3.1.0")
        self.assertEqual(set(spec["paths"]), {BASE + path for path in ROUTES})
        self.assertEqual(len(spec["paths"]), 39)
        self.assertNotIn("/v1/fiscal/organizations", json.dumps(spec))
        self.assertNotIn("servers", spec)
        self.assertNotIn("/v1/fiscal/webhook", json.dumps(spec))
        self.assertEqual(
            set(spec["components"]["securitySchemes"]), {"CompanySessionCookie"}
        )
        self.assertIn("EnterpriseFiscalPost", spec["components"]["schemas"])
        self.assertEqual(
            spec["components"]["schemas"]["EnterpriseFiscalOverviewRequest"]["example"],
            {},
        )
        self.assertNotIn("servers", spec["paths"][BASE + "overview/read"]["post"])
        self.assertIn("EnterprisePrivateError", spec["components"]["responses"])
        self.assertIn("EnterpriseFiscalReport", spec["components"]["schemas"])
        # Budget each extension separately so growth in one cannot mask
        # regressions in the original 20 operations or statement review.
        spec = deepcopy(spec)
        # B-BR-FIS-281..282. Keep a separate budget for the two panel
        # commands and the public shape of their recorded components.
        with_settlements = len(json.dumps(spec))
        schemas = spec["components"]["schemas"]
        for suffix in ("Allocation", "Reason", "Component"):
            del schemas["EnterpriseFiscalSettlement" + suffix]
        record = schemas["EnterpriseFiscalCashRecord"]
        for field in ("establishment_id", "allocations", "write_off_reason"):
            del record["properties"][field]
        record["required"].insert(2, "entry_id")
        for kind in ("ALLOCATE", "WRITE_OFF"):
            record["properties"]["kind"]["enum"].remove(kind)
            record["allOf"][1]["anyOf"][1]["properties"]["kind"]["enum"].remove(kind)
        del record["oneOf"][-2:], record["allOf"][-1]
        event = schemas["EnterpriseFiscalCashEvent"]
        event["properties"]["kind"]["enum"].remove("WRITE_OFF")
        for key in ("principal_centavos", "interest_centavos", "discount_centavos",
                    "fee_centavos", "write_off_reason"):
            del event["properties"][key]
        event["properties"]["amount_centavos"] = {
            "$ref": "#/components/schemas/EnterpriseFiscalCashAmount"
        }
        del event["oneOf"][-1], event["allOf"][-2:]
        del schemas["EnterpriseFiscalCashMovementEvent"]["allOf"][1]["properties"]["amount_centavos"]
        overview = schemas["EnterpriseFiscalCashOverview"]
        for key in ("financial_income_centavos", "financial_expense_centavos"):
            del overview["properties"][key]
        del overview["allOf"]
        with_orders = len(json.dumps(spec))
        self.assertLess(with_settlements - with_orders, 8 * 1024)
        schemas = spec["components"]["schemas"]
        for name in [k for k in schemas if k.startswith("EnterpriseFiscalCommercial")]:
            del schemas[name]
        for key in ("GoodsDraft", "GoodsPreview", "Post"):
            del schemas["EnterpriseFiscal" + key]["properties"]["document"]
        preview = schemas["EnterpriseFiscalGoodsPreviewRequest"]
        del preview["properties"]["document_items"]
        del preview["oneOf"][1]["anyOf"]
        post = schemas["EnterpriseFiscalPost"]
        post["properties"]["kind"]["enum"].remove("COMMERCIAL")
        post["oneOf"] = [b for b in post["oneOf"] if b.get("required") != ["document"]]
        del post["allOf"][-1]
        for key in ("Entry", "Draft"):
            del schemas["EnterpriseFiscal" + key]["properties"]["document_id"]
        del schemas["EnterpriseFiscalEntry"]["properties"]["line_number"]
        del schemas["EnterpriseFiscalEntry"]["allOf"][-1]
        with_returns = len(json.dumps(spec))
        self.assertLess(with_orders - with_returns, 8 * 1024)
        spec = without_quantity_returns(spec)
        before_accountant = len(json.dumps(spec))
        self.assertLess(with_returns - before_accountant, 2 * 1024)
        # B-BR-FIS-257 and 258: the income statement and the open balance.
        for name in [n for n in spec["paths"] if n.startswith(BASE + "accountant/")]:
            del spec["paths"][name]
        figures = spec["components"]["schemas"]
        for name in [
            n
            for n in figures
            if n.startswith(("EnterpriseFiscalIncome", "EnterpriseFiscalAgeing"))
        ]:
            del figures[name]
        before_archive = len(json.dumps(spec))
        self.assertLess(before_accountant - before_archive, 14 * 1024)
        # B-BR-FIS-250 to 253: the right to prepare, the stored documents and
        # their holds.
        prepare = spec["paths"][BASE + "drafts/create"]["post"]
        del prepare["x-abastevo-additional-permissions"]
        for name in [n for n in spec["paths"] if n.startswith(BASE + "archive/")]:
            del spec["paths"][name]
        archived = spec["components"]["schemas"]
        for name in [n for n in archived if n.startswith("EnterpriseFiscalArchive")]:
            del archived[name]
        after_archive = len(json.dumps(spec))
        self.assertLess(before_archive - after_archive, 12 * 1024)
        whole = len(json.dumps(spec))
        spec = without_parties(spec)
        self.assertLess(whole - len(json.dumps(spec)), 26 * 1024)
        one_place = without_establishments(spec)
        before_places = len(json.dumps(one_place))
        self.assertLess(len(json.dumps(spec)) - before_places, 12 * 1024)
        # B-BR-FIS-269: the candidate search is a block of its own.
        del one_place["paths"][BASE + "codes/search"]
        for name in ("Search", "Candidates"):
            del one_place["components"]["schemas"]["EnterpriseFiscalCode" + name]
        before_codes = len(json.dumps(one_place))
        self.assertLess(before_places - before_codes, 5 * 1024)
        existing = without_everyday(one_place)
        before_everyday = len(json.dumps(existing))
        # The whole block of rules 130 to 149 shares this one.
        self.assertLess(before_codes - before_everyday, 8 * 1024)
        schemas = existing["components"]["schemas"]
        # B-BR-FIS-246: the redacted state of the private journals.
        del existing["paths"][BASE + "journal/read"]
        for suffix in ("JournalRequest", "JournalStatus", "JournalCounts"):
            del schemas["EnterpriseFiscal" + suffix]
        del schemas["EnterpriseFiscalDocumentUse"]
        before_journal = before_everyday
        before_everyday = len(json.dumps(existing))
        self.assertLess(before_journal - before_everyday, 6 * 1024)
        # B-BR-FIS-112: the short renewal grace of the subscription.
        state = schemas["EnterpriseFiscalBilling"]["properties"]["state"]
        del state["description"]
        state["enum"].remove("GRACE")
        before_grace = len(json.dumps(existing))
        self.assertLess(before_everyday - before_grace, 128)
        # B-BR-FIS-264: the wider service preview.
        service = schemas["EnterpriseFiscalPreviewRequest"]
        fields = service["properties"]
        del service["anyOf"], fields["variant"]
        fields["profile"]["enum"].remove("DOMESTIC_SIMPLES_SERVICE_V1")
        fields["buyer_cnpj"]["pattern"] = "^[A-Z0-9]{12}[0-9]{2}$"
        del fields["buyer_city"]["pattern"]
        fields["buyer_city"]["enum"] = ["5107925"]
        before_variant = len(json.dumps(existing))
        self.assertLess(before_grace - before_variant, 2 * 1024)
        # B-BR-FIS-100/101: the scenario periods and the consumer on model 65.
        goods = schemas["EnterpriseFiscalGoodsPreviewRequest"]
        del goods["anyOf"], goods["properties"]["consumer_document"]
        del goods["oneOf"][0]["not"], goods["properties"]["scenario"]["description"]
        del schemas["EnterpriseFiscalGoodsPreview"]["oneOf"][2]
        before_goods = len(json.dumps(existing))
        self.assertLess(before_variant - before_goods, 2 * 1024)
        for suffix in ("ExpenseCategory", "ExpenseBreakdownRow"):
            del schemas["EnterpriseFiscal" + suffix]
        for suffix, field in (
            ("Post", "expense_category"),
            ("Entry", "expense_category"),
            ("ReportRequest", "include_expenses"),
            ("Report", "expense_breakdown"),
        ):
            schema = schemas["EnterpriseFiscal" + suffix]
            del schema["properties"][field]
            schema["example"].pop(field, None)
        before_expenses = len(json.dumps(existing))
        self.assertLess(before_goods - before_expenses, 5 * 1024)
        del existing["paths"][BASE + "stock/read"]
        del existing["components"]["schemas"]["EnterpriseFiscalStockReadRequest"]
        before_lookup = len(json.dumps(existing))
        self.assertLess(before_expenses - before_lookup, 4 * 1024)
        del existing["paths"][BASE + "cash/movements"]
        for name in ("MovementsRequest", "Movements", "Movement", "MovementEvent"):
            del existing["components"]["schemas"]["EnterpriseFiscalCash" + name]
        previous = len(json.dumps(existing))
        self.assertLess(before_lookup - previous, 12 * 1024)
        for path in ("cash/compare", "cash/reconcile"):
            del existing["paths"][BASE + path]
        for name in (
            "Reference",
            "CompareLine",
            "CompareRequest",
            "CompareResult",
            "Compare",
            "ReconcileLine",
            "Reconcile",
        ):
            del existing["components"]["schemas"]["EnterpriseFiscalCash" + name]
        size = len(json.dumps(existing))
        self.assertLess(size, 144 * 1024)
        self.assertLess(previous - size, 16 * 1024)

    def test_establishments_are_optional_and_the_sum_is_read_only(self):
        spec = project(self.source)
        schemas = spec["components"]["schemas"]
        prefix = "EnterpriseFiscal"
        for suffix, total in CHOOSERS.items():
            shape = schemas[prefix + suffix]
            name = "EstablishmentChoice" if total else "EstablishmentID"
            self.assertEqual(
                shape["properties"]["establishment_id"],
                {"$ref": "#/components/schemas/" + prefix + name},
            )
            self.assertNotIn("establishment_id", shape.get("required", ()))
        choice = schemas[prefix + "EstablishmentChoice"]["pattern"]
        place = "7b0e2a54-0000-4000-8000-000000002331"
        for valid in ("ALL", place):
            self.assertRegex(valid, choice)
        for invalid in (
            "",
            "all",
            "ALL ",
            place.upper(),
            "00000000-" + place[9:] + "0",
        ):
            self.assertNotRegex(invalid, choice)
        # Only a transfer has a destination, and it never carries a price.
        post = schemas[prefix + "Post"]
        transfer = next(
            branch
            for branch in post["oneOf"]
            if branch["properties"]["kind"]["enum"] == ["TRANSFER"]
        )
        self.assertCountEqual(
            transfer["required"],
            [
                "establishment_id",
                "destination_id",
                "sku",
                "quantity_milli",
                "expected_revision",
            ],
        )
        self.assertIn({"required": ["amount_centavos"]}, transfer["not"]["anyOf"])
        self.assertIn(
            {"not": {"type": "object", "required": ["destination_id"]}},
            post["allOf"][0]["anyOf"],
        )
        listed = schemas[prefix + "Establishment"]["properties"]
        self.assertNotIn("cnpj", listed)
        self.assertEqual(listed["cnpj_suffix"]["pattern"], "^[0-9A-Z]{4}[0-9]{2}$")
        errors = schemas["EnterpriseError"]["allOf"][1]["properties"]["error"]
        self.assertLess(ESTABLISHMENT_CODES, set(errors["properties"]["code"]["enum"]))

    def test_expense_category_is_optional_only_on_direct_expenses(self):
        schemas = project(self.source)["components"]["schemas"]
        prefix = "EnterpriseFiscalExpense"
        labels = schemas[prefix + "Category"]
        self.assertEqual(labels["type"], "string")
        self.assertCountEqual(
            labels["enum"],
            [
                "RENT",
                "UTILITIES",
                "PAYROLL",
                "TAXES",
                "SERVICES",
                "MAINTENANCE",
                "TRANSPORT",
                "OTHER",
            ],
        )
        for key in ("EnterpriseFiscalPost", "EnterpriseFiscalEntry"):
            schema = schemas[key]
            self.assertFalse(schema["additionalProperties"])
            self.assertNotIn("expense_category", schema["required"])
            self.assertEqual(
                schema["properties"]["expense_category"],
                {"$ref": "#/components/schemas/" + prefix + "Category"},
            )
            absent, direct = schema["anyOf"]
            self.assertEqual(
                absent, {"not": {"type": "object", "required": ["expense_category"]}}
            )
            self.assertEqual(
                direct,
                {"properties": {"kind": {"type": "string", "enum": ["EXPENSE"]}}},
            )
        self.assertNotIn(
            "expense_category", schemas["EnterpriseFiscalStockMovement"]["properties"]
        )

    def test_commercial_post_is_closed_and_bounded(self):
        schemas = project(self.source)["components"]["schemas"]
        post = schemas["EnterpriseFiscalPost"]
        self.assertIn("COMMERCIAL", post["properties"]["kind"]["enum"])
        for suffix in ("Input", "Line", "PreviewPayment"):
            obj = schemas["EnterpriseFiscalCommercial" + suffix]
            self.assertFalse(obj["additionalProperties"])
            self.assertCountEqual(obj["properties"], obj["required"])
        fields = schemas["EnterpriseFiscalCommercialInput"]["properties"]
        for key, upper in (("items", 20), ("payments", 4)):
            self.assertEqual(fields[key]["minItems"], 1)
            self.assertEqual(fields[key]["maxItems"], upper)
        self.assertEqual(
            schemas["EnterpriseFiscalCommercialPreviewPayment"]["properties"]["method"]["enum"],
            ["CASH", "PIX", "CREDIT_CARD", "DEBIT_CARD"],
        )

    def test_quantity_returns_bind_a_stock_revision_and_the_source(self):
        schemas = project(self.source)["components"]["schemas"]
        kinds = ["CUSTOMER_RETURN", "SUPPLIER_RETURN"]
        for key in ("Post", "Entry", "StockMovement"):
            allowed = schemas["EnterpriseFiscal" + key]["properties"]["kind"]["enum"]
            self.assertTrue(set(kinds) <= set(allowed))
        for key in ("Entry", "CashItem"):
            flag = schemas["EnterpriseFiscal" + key]["properties"]["returned"]
            self.assertEqual(flag["enum"], [True])
        post = schemas["EnterpriseFiscalPost"]
        rule, = [r for r in post["oneOf"] if r["properties"]["kind"]["enum"] == kinds]
        self.assertEqual(set(rule["required"]), {"corrects_id", "quantity_milli", "expected_revision"})
        for field in ("expected_revision", "quantity_milli"):
            self.assertEqual(rule["properties"][field]["minimum"], 1)
        forbidden = {r["required"][0] for r in rule["not"]["anyOf"]}
        self.assertEqual(forbidden, {"sku", "unit", "amount_centavos", "original_id",
                                     "quantity_delta_milli", "value_delta_centavos"})

    def test_expense_detail_is_an_opt_in_closed_report_extension(self):
        schemas = project(self.source)["components"]["schemas"]
        request = schemas["EnterpriseFiscalReportRequest"]
        self.assertEqual(request["required"], ["month"])
        self.assertEqual(
            set(request["properties"]),
            {"month", "include_expenses", "establishment_id"},
        )
        option = request["properties"]["include_expenses"]
        self.assertEqual(option["type"], "boolean")
        self.assertNotIn("enum", option)
        self.assertFalse(option.get("nullable", False))
        report = schemas["EnterpriseFiscalReport"]
        self.assertFalse(
            request["additionalProperties"] or report["additionalProperties"]
        )
        self.assertEqual(
            set(report["properties"]) - set(report["required"]), {"expense_breakdown"}
        )
        rows = report["properties"]["expense_breakdown"]
        self.assertEqual(rows["type"], "array")
        self.assertEqual((rows.get("minItems", 0), rows["maxItems"]), (0, 10))
        self.assertTrue(rows["uniqueItems"])
        name = "EnterpriseFiscalExpenseBreakdownRow"
        self.assertEqual(rows["items"], {"$ref": "#/components/schemas/" + name})
        row = schemas[name]
        self.assertFalse(row["additionalProperties"])
        fields = row["properties"]
        self.assertCountEqual(row["required"], fields)
        self.assertEqual(
            set(fields),
            {"category", "charges_centavos", "reversed_centavos", "net_centavos"},
        )
        self.assertEqual(fields["category"]["type"], "string")
        self.assertCountEqual(
            fields["category"]["enum"],
            schemas["EnterpriseFiscalExpenseCategory"]["enum"]
            + ["STOCK_CONSUMPTION", "UNCLASSIFIED"],
        )
        for key in ("charges_centavos", "reversed_centavos", "net_centavos"):
            suffix = "Amount" if key == "net_centavos" else "CashTotal"
            self.assertEqual(
                fields[key], {"$ref": "#/components/schemas/EnterpriseFiscal" + suffix}
            )

    def test_xml_examples_stay_complete_without_a_third_copy(self):
        schemas = project(self.source)["components"]["schemas"]
        for name in ("EnterpriseFiscalPreview", "EnterpriseFiscalGoodsPreview"):
            example = schemas[name]["example"]
            self.assertEqual(
                hashlib.sha256(example["xml"].encode()).hexdigest(), example["sha256"]
            )
            self.assertNotIn("example", schemas[name]["properties"]["xml"])

    def test_checkout_resume_is_optional_and_local_to_billing(self):
        schemas = project(self.source)["components"]["schemas"]
        name = "EnterpriseFiscalBilling"
        self.assertEqual(
            schemas["EnterpriseFiscalOverview"]["properties"]["billing"],
            {"$ref": "#/components/schemas/" + name},
        )
        billing = schemas[name]
        field = "resume_operation_id"
        self.assertFalse(billing["additionalProperties"])
        self.assertEqual(set(billing["properties"]) - set(billing["required"]), {field})
        self.assertEqual(
            billing["properties"][field],
            schemas["EnterpriseFiscalCheckout"]["properties"]["operation_id"],
        )
        self.assertEqual(
            billing["oneOf"], self.source["components"]["schemas"][name]["oneOf"]
        )
        absent, pending = billing["oneOf"]
        self.assertEqual(absent, {"not": {"type": "object", "required": [field]}})
        self.assertEqual(pending["required"], [field])
        conditions = pending["properties"]
        self.assertEqual(conditions["state"]["enum"], ["UNPAID", "ENDED"])
        self.assertEqual(
            conditions["plan"]["enum"],
            schemas["EnterpriseFiscalCheckout"]["properties"]["plan"]["enum"],
        )
        for flag in ("sales", "can_write"):
            self.assertEqual(conditions[flag], {"type": "boolean", "enum": [False]})
        for key, schema in schemas.items():
            if key != name:
                self.assertNotIn(field, json.dumps(schema))

    def test_stock_read_returns_only_the_current_item_even_when_depleted(self):
        spec = project(self.source)
        op = spec["paths"][BASE + "stock/read"]["post"]
        history = spec["paths"][BASE + "stock/history"]["post"]
        self.assertEqual(op["operationId"], "enterpriseFiscalStockRead")
        for field in ("security", "parameters", "x-abastevo-organization"):
            self.assertEqual(op[field], history[field])
        self.assertNotIn("x-abastevo-additional-permissions", op)
        self.assertEqual(op["requestBody"]["x-max-bytes"], 8192)
        self.assertEqual(set(op["responses"]), set(history["responses"]))
        self.assertEqual(
            op["responses"]["200"]["headers"], history["responses"]["200"]["headers"]
        )
        body = op["requestBody"]["content"]["application/json"]
        result = op["responses"]["200"]["content"]["application/json"]
        schemas = spec["components"]["schemas"]
        for media, name, fields in (
            (body, "EnterpriseFiscalStockReadRequest", {"sku"}),
            (
                result,
                "EnterpriseFiscalItem",
                {"sku", "unit", "quantity_milli", "value_centavos", "revision"},
            ),
        ):
            self.assertEqual(media["schema"], {"$ref": "#/components/schemas/" + name})
            shape = schemas[name]
            self.assertFalse(shape["additionalProperties"])
            self.assertCountEqual(shape["required"], fields)
            self.assertEqual(set(shape["properties"]) - {"establishment_id"}, fields)
            self.assertEqual(set(media["example"]), fields)
        code = schemas["EnterpriseFiscalStockReadRequest"]["properties"]["sku"]
        self.assertEqual(code["type"], "string")
        self.assertEqual(
            code["pattern"],
            schemas["EnterpriseFiscalItem"]["properties"]["sku"]["pattern"],
        )
        for valid in (body["example"]["sku"], "1", "A.-_09", "X" * 40):
            self.assertRegex(valid, code["pattern"])
        for invalid in ("", " ", "x", ".ITEM", "A/B", "a123", "A ", "X" * 41):
            self.assertNotRegex(invalid, code["pattern"])
        item = result["example"]
        self.assertEqual(body["example"], {"sku": item["sku"]})
        self.assertGreater(item["revision"], 0)
        self.assertEqual((item["quantity_milli"], item["value_centavos"]), (0, 0))

    def test_stock_history(self):
        path = BASE + "stock/history"
        spec = project(self.source)
        op = spec["paths"][path]["post"]
        self.assertEqual(
            op["x-abastevo-organization"],
            {
                "permission": "fiscal.ledger.manage",
                "company_only": True,
                "write": False,
                "fresh": False,
                "require_revision": False,
                "success": 200,
            },
        )
        request = op["requestBody"]
        response = op["responses"]["200"]
        self.assertEqual(request["x-max-bytes"], 8192)
        self.assertEqual(
            response["headers"]["Cache-Control"]["$ref"],
            "#/components/headers/EnterpriseNoStore",
        )
        schemas = spec["components"]["schemas"]
        for suffix in ("StockHistoryRequest", "StockHistory", "StockMovement"):
            shape = schemas["EnterpriseFiscal" + suffix]
            self.assertFalse(shape["additionalProperties"])
            optional = {
                "StockHistoryRequest": {"cursor", "establishment_id"},
                "StockMovement": {"corrects_id", "unit"},
            }.get(suffix, set())
            self.assertCountEqual(
                shape["required"], shape["properties"].keys() - optional
            )
        query = request["content"]["application/json"]["example"]
        page = response["content"]["application/json"]["example"]
        self.assertEqual(query, {"sku": page["sku"], "revision": page["revision"]})
        self.assertEqual(
            schemas["EnterpriseFiscalStockHistory"]["properties"]["movements"][
                "example"
            ],
            page["movements"],
        )
        self.assertFalse(page["more"])
        self.assertEqual(page["next_cursor"], "")
        self.assertEqual(page["movements"][0]["revision"], page["revision"])
        quantity = value = 0
        for revision, movement in enumerate(reversed(page["movements"]), 1):
            self.assertEqual(movement["revision"], revision)
            quantity += movement["quantity_delta_milli"]
            value += movement["value_delta_centavos"]
            self.assertEqual(
                (quantity, value),
                (movement["quantity_after_milli"], movement["value_after_centavos"]),
            )
        self.assertEqual(
            (quantity, value),
            (page["closing_quantity_milli"], page["closing_value_centavos"]),
        )

    def test_stock_read_and_history_keep_the_same_access_boundary(self):
        for path in (BASE + "stock/history", BASE + "stock/read"):
            op = self.source["paths"][path]["post"]
            auth = op["x-abastevo-organization"]
            responses = op["responses"]
            for change in (
                {"requestBody": {**op["requestBody"], "x-max-bytes": 8193}},
                {"x-abastevo-additional-permissions": ["org.legal_entity.manage"]},
                {"x-abastevo-organization": {**auth, "write": True}},
                {"x-abastevo-organization": {**auth, "permission": "subs.plan.manage"}},
                {"responses": {k: v for k, v in responses.items() if k != "404"}},
                {
                    "responses": {
                        **responses,
                        "200": {**responses["200"], "headers": {}},
                    }
                },
            ):
                source = {**self.source, "paths": dict(self.source["paths"])}
                source["paths"][path] = {"post": {**op, **change}}
                with self.assertRaises(ValueError):
                    project(source)

    def test_private_draft_review(self):
        spec = project(self.source)
        op = spec["paths"][BASE + "drafts/review"]["post"]
        auth = op["x-abastevo-organization"]
        self.assertEqual(auth["permission"], "fiscal.ledger.manage")
        self.assertFalse(auth["write"] or auth["fresh"] or auth["require_revision"])
        schemas = spec["components"]["schemas"]
        model = schemas["EnterpriseFiscalReview"]
        self.assertEqual(model["properties"]["issuance"]["enum"], ["BLOCKED"])
        for shape in (model, schemas["EnterpriseFiscalReviewRequest"]):
            self.assertFalse(shape["additionalProperties"])
            self.assertEqual(set(shape["required"]), set(shape["properties"]))

    def test_private_product_profiles(self):
        spec = project(self.source)
        bodies = {}
        for action in ("read", "save"):
            path = BASE + "products/" + action
            op = spec["paths"][path]["post"]
            guard = op["x-abastevo-organization"]
            write = action == "save"
            self.assertEqual(
                guard,
                {
                    "permission": "fiscal.ledger.manage",
                    "company_only": True,
                    "write": write,
                    "fresh": write,
                    "require_revision": False,
                    "success": 200,
                },
            )
            request, response = op["requestBody"], op["responses"]["200"]
            self.assertEqual(request["x-max-bytes"], 8192)
            self.assertEqual(
                response["headers"]["Cache-Control"]["$ref"],
                "#/components/headers/EnterpriseNoStore",
            )
            bodies[action] = [
                item["content"]["application/json"]["example"]
                for item in (request, response)
            ]
            for change in (
                {"requestBody": {**request, "x-max-bytes": 8193}},
                {"x-abastevo-organization": {**guard, "fresh": not write}},
                {
                    "x-abastevo-organization": {
                        **guard,
                        "permission": "subs.plan.manage",
                    }
                },
            ):
                source = {**self.source, "paths": dict(self.source["paths"])}
                source["paths"][path] = {"post": {**op, **change}}
                with self.assertRaises(ValueError):
                    project(source)

        lookup, product = bodies["read"]
        command, receipt = bodies["save"]
        self.assertEqual(lookup, {"draft_id": product["draft"]["draft_id"]})
        self.assertEqual(
            (product["status"], product["issuance"]), ("DECLARED", "BLOCKED")
        )
        self.assertEqual(product["sku"], command["sku"])
        self.assertEqual(product["revision"], command["expected_revision"] + 1)
        self.assertEqual(product["profile"]["ncm"], "84212300")
        self.assertEqual(
            product["ncm_reference"], {"edition": "2026-12-10", "listed": True}
        )
        self.assertNotIn("ncm_reference", json.dumps(command))
        schemas = spec["components"]["schemas"]
        self.assertEqual(
            schemas["EnterpriseFiscalProduct"]["properties"]["ncm_reference"],
            {"$ref": "#/components/schemas/EnterpriseFiscalNCMReference"},
        )
        reference = schemas["EnterpriseFiscalNCMReference"]
        self.assertEqual(reference["properties"]["edition"]["enum"], ["2026-12-10"])
        self.assertEqual(reference["properties"]["listed"]["type"], "boolean")
        self.assertEqual(product["profile"], command["profile"])
        self.assertEqual(
            receipt, {"operation_id": command["operation_id"], "replayed": False}
        )
        for suffix in (
            "ProductRead",
            "Product",
            "ProductSave",
            "ProductProfile",
            "NCMReference",
            "GoodsDraft",
        ):
            shape = spec["components"]["schemas"]["EnterpriseFiscal" + suffix]
            self.assertFalse(shape["additionalProperties"])
            if suffix not in ("ProductRead", "Product"):
                expected = shape["properties"].keys()
                if suffix == "GoodsDraft":
                    self.assertIn("document", expected)
                    expected = expected - {"document"}
                self.assertCountEqual(shape["required"], expected)

    def check_private_preview(self, action, schema_name):
        path = BASE + "drafts/" + action
        spec = project(self.source)
        op = spec["paths"][path]["post"]
        auth = op["x-abastevo-organization"]
        self.assertEqual(auth["permission"], "fiscal.ledger.manage")
        self.assertTrue(auth["company_only"])
        self.assertFalse(auth["write"] or auth["fresh"] or auth["require_revision"])
        secondary = "x-abastevo-additional-permissions"
        self.assertEqual(op[secondary], ["org.legal_entity.manage"])
        self.assertEqual(op["requestBody"]["x-max-bytes"], 8192)
        response = op["responses"]["200"]
        self.assertEqual(
            response["headers"]["Cache-Control"]["$ref"],
            "#/components/headers/EnterpriseNoStore",
        )
        for name in (schema_name + "Request", schema_name):
            schema = spec["components"]["schemas"][name]
            self.assertFalse(schema["additionalProperties"])
            optional = {
                "EnterpriseFiscalGoodsPreviewRequest": {
                    "include_qr_preview",
                    "document_items",
                    "consumer_document",
                },
                "EnterpriseFiscalGoodsPreview": {"document"},
                "EnterpriseFiscalPreviewRequest": {"variant"},
            }.get(name, set())
            self.assertCountEqual(
                schema["required"], schema["properties"].keys() - optional
            )
        request = op["requestBody"]["content"]["application/json"]["example"]
        result = response["content"]["application/json"]["example"]
        for change in (
            {secondary: []},
            {"responses": {"200": response}},
            {"responses": {**op["responses"], "200": {**response, "headers": {}}}},
            {secondary: ["fiscal.ledger.manage"]},
            {"requestBody": {**op["requestBody"], "x-max-bytes": 8193}},
        ):
            source = {**self.source, "paths": dict(self.source["paths"])}
            source["paths"][path] = {"post": {**op, **change}}
            with self.assertRaises(ValueError):
                project(source)
        source = {**self.source, "components": dict(self.source["components"])}
        source["components"]["headers"] = {
            **self.source["components"]["headers"],
            "EnterpriseNoStore": {"schema": {"type": "string", "enum": ["public"]}},
        }
        with self.assertRaises(ValueError):
            project(source)
        return request, result

    def test_private_goods_preview(self):
        request, result = self.check_private_preview(
            "goods-preview", "EnterpriseFiscalGoodsPreview"
        )
        self.assertEqual((len(request), len(result)), (24, 19))
        self.assertEqual(
            set(request) & set(result),
            {
                "draft_id",
                "sale_id",
                "legal_entity_id",
                "entity_revision",
                "establishment_id",
                "establishment_revision",
                "sku",
                "product_revision",
                "model",
            },
        )
        for field in request.keys() & result.keys():
            self.assertEqual(request[field], result[field])
        self.assertEqual(request["scenario"], "SIMPLES_RESALE_CASH_2026")
        self.assertEqual(result["issuance"], "BLOCKED")
        self.assertIs(result["signed"], False)
        self.assertIs(result["reserved"], False)
        self.assertEqual(result["environment"], 2)
        xml = result["xml"].encode("utf-8")
        self.assertEqual(hashlib.sha256(xml).hexdigest(), result["sha256"])
        root = ET.fromstring(xml)
        ns = "{http://www.portalfiscal.inf.br/nfe}"
        self.assertEqual(root.tag, ns + "NFe")
        self.assertEqual([e.tag for e in root], [ns + "infNFe"])
        self.assertEqual(root[0].get("versao"), result["layout"])
        self.assertEqual(result["layout"], "4.00")
        for field, expected in {
            "tpAmb": "2",
            "mod": request["model"],
            "dhEmi": request["issued_at"],
            "serie": str(request["series"]),
            "nNF": str(request["number"]),
            "cNF": request["numeric_code"],
        }.items():
            self.assertEqual(root[0].findtext(f"{ns}ide/{ns}{field}"), expected)
        self.assertIsNone(root.find(".//{*}Signature"))
        self.assertIsNone(root.find(".//{*}infNFeSupl"))

    def test_goods_qr_preview_is_optional_only_on_the_private_request(self):
        schemas = project(self.source)["components"]["schemas"]
        field = "include_qr_preview"
        name = "EnterpriseFiscalGoodsPreview"
        request = schemas[name + "Request"]
        document = "consumer_document"
        self.assertEqual(
            set(request["properties"]) - set(request["required"]), {field, document, "document_items"}
        )
        self.assertNotIn(document, request["example"])
        self.assertNotIn(document, schemas[name]["properties"])
        self.assertEqual(request["oneOf"][0]["not"], {"required": [document]})
        self.assertNotIn(field, request["example"])
        flag = request["properties"][field]
        self.assertEqual(flag["type"], "boolean")
        self.assertIs(flag["default"], False)
        invoice, consumer = (case["properties"] for case in request["oneOf"])
        self.assertEqual(invoice["model"]["enum"], ["55"])
        self.assertEqual(invoice[field], {"type": "boolean", "enum": [False]})
        self.assertEqual(consumer["model"]["enum"], ["65"])
        self.assertNotIn(field, consumer)
        self.assertNotIn(field, schemas[name]["properties"])
        # Probe only the exported envelope patterns. Go checks both serializers.
        shape = schemas[name]["properties"]["xml"]
        key = "512612ZZTEST00000101650010000000071482615370"
        xml = (
            '<NFe xmlns="http://www.portalfiscal.inf.br/nfe">'
            f'<infNFe versao="4.00" Id="NFe{key}"><ide><mod>65</mod>'
            "<tpAmb>2</tpAmb></ide></infNFe><infNFeSupl>"
            f"<qrCode>https://example.invalid/qr?p={key}|3|2</qrCode>"
            "<urlChave>https://example.invalid/consulta</urlChave></infNFeSupl></NFe>"
        )
        self.assertRegex(xml, shape["pattern"])
        self.assertNotRegex(xml, shape["not"]["pattern"])
        for part in ("example.invalid/qr", "example.invalid/consulta", "|3|2"):
            self.assertNotRegex(xml.replace(part, "other"), shape["pattern"])

    def test_goods_scenarios_cover_their_own_dates(self):
        name = "EnterpriseFiscalGoodsPreviewRequest"
        request = project(self.source)["components"]["schemas"][name]
        day = request["properties"]["issued_at"]["pattern"]
        found = {}
        for case in request["anyOf"]:
            (scenario,) = case["properties"]["scenario"]["enum"]
            period = case["properties"]["issued_at"]["pattern"]
            found[scenario] = [
                value
                for value in (
                    "2025-12-31",
                    "2026-01-01",
                    "2026-12-31",
                    "2027-01-01",
                    "2027-02-28",
                    "2027-03-01",
                )
                if re.search(day, value + "T00:00:00-04:00")
                and re.search(period, value)
            ]
        self.assertEqual(
            found,
            {
                "SIMPLES_RESALE_CASH_2026": ["2026-01-01", "2026-12-31"],
                "SIMPLES_RESALE_CASH_2027_PRE_RTC": ["2027-01-01", "2027-02-28"],
            },
        )
        self.assertEqual(set(request["properties"]["scenario"]["enum"]), found.keys())

    def test_private_dps_preview(self):
        request, result = self.check_private_preview(
            "preview", "EnterpriseFiscalPreview"
        )
        self.assertFalse({"provider_cnpj", "xml", "amount_centavos"} & request.keys())
        self.assertEqual(result["issuance"], "BLOCKED")
        self.assertIs(result["signed"], False)
        self.assertIs(result["reserved"], False)
        self.assertEqual(result["environment"], 2)
        xml = result["xml"].encode("utf-8")
        self.assertEqual(hashlib.sha256(xml).hexdigest(), result["sha256"])
        root = ET.fromstring(xml)
        ns = "{http://www.sped.fazenda.gov.br/nfse}"
        self.assertEqual((root.tag, root.get("versao")), (ns + "DPS", "1.02"))
        self.assertEqual([e.tag for e in root], [ns + "infDPS"])
        self.assertEqual(root[0].findtext(ns + "tpAmb"), "2")
        self.assertEqual(root[0].findtext(ns + "dCompet"), request["competence"])
        self.assertEqual(root[0].findtext(ns + "dhEmi"), request["issued_at"])
        self.assertIsNone(root.find(".//{*}Signature"))

    def test_client_management(self):
        spec = project(self.source)
        for action in ("list", "grant", "revoke"):
            path = BASE + "clients/" + action
            op = spec["paths"][path]["post"]
            guard = op["x-abastevo-organization"]
            self.assertEqual(
                guard,
                {
                    "permission": "subs.plan.manage",
                    "write": action != "list",
                    "fresh": True,
                    "company_only": True,
                    "require_revision": False,
                    "success": 200,
                },
            )
            for field, invalid in (
                ("permission", "fiscal.ledger.manage"),
                ("write", action == "list"),
                ("fresh", False),
                ("company_only", False),
                ("require_revision", True),
            ):
                source = {**self.source, "paths": dict(self.source["paths"])}
                source["paths"][path] = deepcopy(self.source["paths"][path])
                source["paths"][path]["post"]["x-abastevo-organization"][field] = (
                    invalid
                )
                with self.assertRaises(ValueError):
                    project(source)
        schemas = spec["components"]["schemas"]
        grant = schemas["EnterpriseFiscalClientGrant"]
        self.assertTrue(grant["properties"]["public_key"]["writeOnly"])
        public_key = grant["example"]["public_key"]
        self.assertTrue(public_key.startswith("ed25519:"))
        raw = base64.urlsafe_b64decode(public_key[8:] + "=")
        self.assertEqual(len(raw), 32)
        self.assertFalse(schemas["EnterpriseFiscalClientList"]["example"]["enabled"])
        response = spec["paths"][BASE + "clients/list"]["post"]["responses"]["200"]
        client = response["content"]["application/json"]["example"]["clients"][0]
        self.assertEqual(client["fingerprint"], hashlib.sha256(raw).hexdigest())
        self.assertEqual(client["client_id"], grant["example"]["operation_id"])
        self.assertNotIn("public_key", schemas["EnterpriseFiscalClient"]["properties"])

    def test_owner_activity_is_opt_in(self):
        spec = project(self.source)
        schemas = spec["components"]["schemas"]
        request = schemas["EnterpriseFiscalClientListRequest"]
        self.assertEqual(
            request["properties"],
            {"include_activity": {"type": "boolean", "example": True}},
        )
        self.assertFalse(request.get("required"))
        response = schemas["EnterpriseFiscalClientList"]
        self.assertNotIn("activity", response["required"])
        fields = {"since", "replays", "refusals", "quota_exceeded", "rate_limited"}
        counts = response["properties"]["activity"]
        self.assertFalse(counts["additionalProperties"])
        self.assertEqual(set(counts["required"]), fields)
        self.assertEqual(set(counts["properties"]), fields)
        op = spec["paths"][BASE + "clients/list"]["post"]
        self.assertEqual(
            op["requestBody"]["content"]["application/json"]["example"],
            {"include_activity": True},
        )
        sample = op["responses"]["200"]["content"]["application/json"]["example"]
        self.assertEqual(set(sample["activity"]), fields)
        self.assertTrue(
            sample["term_start"] <= sample["activity"]["since"] < sample["term_end"]
        )

    def test_schedule_grants_are_explicit_and_independent(self):
        schemas = project(self.source)["components"]["schemas"]
        for name in ("EnterpriseFiscalClientGrant", "EnterpriseFiscalClient"):
            self.assertEqual(
                schemas[name]["properties"]["scopes"],
                {"$ref": "#/components/schemas/EnterpriseFiscalClientScopes"},
            )
        scopes = schemas["EnterpriseFiscalClientScopes"]
        self.assertIs(scopes["uniqueItems"], True)
        self.assertEqual((scopes["minItems"], scopes["maxItems"]), (1, 6))
        self.assertCountEqual(
            scopes["items"]["enum"],
            [
                "ledger.read",
                "ledger.write",
                "cash.read",
                "cash.write",
                "schedule.read",
                "schedule.write",
            ],
        )

    def test_cash_bindings_and_examples(self):
        spec = project(self.source)
        schemas = spec["components"]["schemas"]
        for path, request, response in (
            (
                "cash/read",
                "EnterpriseFiscalCashOverviewRequest",
                "EnterpriseFiscalCashOverview",
            ),
            (
                "cash/history",
                "EnterpriseFiscalCashHistoryRequest",
                "EnterpriseFiscalCashHistory",
            ),
            (
                "cash/movements",
                "EnterpriseFiscalCashMovementsRequest",
                "EnterpriseFiscalCashMovements",
            ),
            ("cash/record", "EnterpriseFiscalCashRecord", "EnterpriseFiscalReceipt"),
            (
                "cash/compare",
                "EnterpriseFiscalCashCompareRequest",
                "EnterpriseFiscalCashCompare",
            ),
            (
                "cash/reconcile",
                "EnterpriseFiscalCashReconcile",
                "EnterpriseFiscalReceipt",
            ),
            (
                "cash/terms",
                "EnterpriseFiscalCashTermsRequest",
                "EnterpriseFiscalCashTerms",
            ),
            (
                "cash/schedule",
                "EnterpriseFiscalCashSchedule",
                "EnterpriseFiscalReceipt",
            ),
            (
                "cash/agenda",
                "EnterpriseFiscalCashAgendaRequest",
                "EnterpriseFiscalCashAgenda",
            ),
        ):
            op = spec["paths"][BASE + path]["post"]
            revision = path in ("cash/record", "cash/schedule")
            command = revision or path == "cash/reconcile"
            self.assertEqual(
                op["x-abastevo-organization"],
                {
                    "permission": "fin.payment.record",
                    "company_only": True,
                    "write": command,
                    "fresh": command,
                    "require_revision": revision,
                    "success": 200,
                },
            )
            self.assertTrue(op["requestBody"]["required"])
            if path not in ("cash/read", "cash/history", "cash/record"):
                self.assertEqual(op["requestBody"]["x-max-bytes"], 8192)
            examples = {}
            for key, body in (
                (request, op["requestBody"]),
                (response, op["responses"]["200"]),
            ):
                media = body["content"]["application/json"]
                self.assertEqual(media["schema"]["$ref"], "#/components/schemas/" + key)
                self.assertIsInstance(media["example"], dict)
                examples[key] = media["example"]
                self.assertIsInstance(schemas[key]["example"], dict)
            if command:
                self.assertEqual(
                    examples[response]["operation_id"],
                    examples[request]["operation_id"],
                )
        self.assertTrue(schemas["EnterpriseFiscalCashRecord"]["oneOf"])
        self.assertNotIn(
            "reference", schemas["EnterpriseFiscalCashEvent"]["properties"]
        )

    def test_cash_guards_cannot_be_relaxed(self):
        for suffix in (
            "cash/history",
            "cash/read",
            "cash/movements",
            "cash/record",
            "cash/compare",
            "cash/reconcile",
            "cash/terms",
            "cash/schedule",
            "cash/agenda",
        ):
            path = BASE + suffix
            revision = suffix in ("cash/record", "cash/schedule")
            command = revision or suffix == "cash/reconcile"
            for field, wrong in (
                ("company_only", False),
                ("permission", "fiscal.ledger.manage"),
                ("write", not command),
                ("fresh", not command),
                ("success", 201),
                ("require_revision", not revision),
            ):
                spec = {**self.source, "paths": dict(self.source["paths"])}
                spec["paths"][path] = deepcopy(self.source["paths"][path])
                spec["paths"][path]["post"]["x-abastevo-organization"][field] = wrong
                with self.assertRaises(ValueError):
                    project(spec)

    def test_cash_movements_filters_and_history_shape(self):
        spec = project(self.source)
        op = spec["paths"][BASE + "cash/movements"]["post"]
        self.assertEqual(op["operationId"], "enterpriseFiscalCashMovements")
        prefix = "EnterpriseFiscalCash"
        ref = "#/components/schemas/" + prefix
        schemas = spec["components"]["schemas"]
        request = schemas[prefix + "MovementsRequest"]
        page = schemas[prefix + "Movements"]
        row = schemas[prefix + "Movement"]
        for schema in (request, page, row):
            self.assertFalse(schema["additionalProperties"])
        self.assertEqual(request["required"], ["month"])
        fields = request["properties"]
        self.assertEqual(
            set(fields),
            {"month", "cursor", "status", "method", "direction", "establishment_id"},
        )
        for key in ("month", "cursor", "establishment_id"):
            self.assertEqual(
                fields[key], schemas[prefix + "OverviewRequest"]["properties"][key]
            )
        self.assertEqual(fields["status"], {"type": "string", "enum": ["PENDING"]})
        for key, choices in (
            ("direction", ["IN", "OUT"]),
            ("method", ["PIX", "CASH", "CARD", "TRANSFER", "OTHER"]),
        ):
            self.assertEqual(fields[key], {"$ref": ref + key.title()})
            shape = schemas[prefix + key.title()]
            self.assertEqual(shape["type"], "string")
            self.assertCountEqual(shape["enum"], choices)
        self.assertCountEqual(row["required"], row["properties"])
        self.assertEqual(
            set(row["properties"]),
            {"entry_id", "entry_kind", "sku", "origin_day", "reporting_day", "event"},
        )
        for day in ("origin_day", "reporting_day"):
            self.assertEqual(row["properties"][day], {"$ref": ref + "DueDate"})
        self.assertEqual(row["properties"]["event"], {"$ref": ref + "MovementEvent"})
        history, constraint = schemas[prefix + "MovementEvent"]["allOf"]
        self.assertEqual(history, {"$ref": ref + "Event"})
        self.assertCountEqual(
            constraint["properties"]["kind"]["enum"], ["SETTLE", "REFUND", "REVERSE"]
        )
        self.assertCountEqual(page["required"], page["properties"])
        overview = schemas[prefix + "Overview"]
        self.assertEqual(page["oneOf"], overview["oneOf"])
        pair = ["financial_income_centavos", "financial_expense_centavos"]
        self.assertEqual(overview["allOf"][0]["anyOf"][0]["required"], pair)
        for field in pair:
            self.assertEqual(overview["properties"][field],
                             {"$ref": "#/components/schemas/EnterpriseFiscalAmount"})
            self.assertNotIn(field, page["properties"])
        self.assertEqual(
            set(page["properties"]),
            set(overview["properties"])
            - {"receivable_centavos", "payable_centavos", "balance", "balances",
               "financial_income_centavos", "financial_expense_centavos"},
        )
        items = page["properties"]["items"]
        self.assertEqual(items["maxItems"], 50)
        self.assertEqual(items["items"], {"$ref": ref + "Movement"})
        for field in (
            "inflow_centavos",
            "outflow_centavos",
            "net_centavos",
            "unmatched",
        ):
            for key, value in overview["properties"][field].items():
                if key != "example":
                    self.assertEqual(page["properties"][field][key], value)

    def test_private_statement_review(self):
        spec = project(self.source)
        schemas = spec["components"]["schemas"]
        prefix = "EnterpriseFiscalCash"
        token = schemas[prefix + "Reference"]
        self.assertTrue(token["writeOnly"])
        for key in ("type", "writeOnly", "pattern"):
            self.assertEqual(
                token[key], schemas[prefix + "Record"]["properties"]["reference"][key]
            )
        bindings = {}
        for action in ("compare", "reconcile", "movements"):
            path = BASE + "cash/" + action
            op = spec["paths"][path]["post"]
            secondary = "x-abastevo-additional-permissions"
            self.assertEqual(op[secondary], ["fiscal.ledger.manage"])
            response = op["responses"]["200"]
            self.assertEqual(
                response["headers"]["Cache-Control"],
                {"$ref": "#/components/headers/EnterpriseNoStore"},
            )
            bindings[action] = [
                body["content"]["application/json"]["example"]
                for body in (op["requestBody"], response)
            ]
            for change in (
                {secondary: []},
                {secondary: ["org.legal_entity.manage"]},
                {"requestBody": {**op["requestBody"], "x-max-bytes": 8193}},
                {"responses": {**op["responses"], "200": {**response, "headers": {}}}},
            ):
                source = {**self.source, "paths": dict(self.source["paths"])}
                source["paths"][path] = {"post": {**op, **change}}
                with self.assertRaises(ValueError):
                    project(source)
        query, results = bindings["compare"]
        command, receipt = bindings["reconcile"]
        self.assertEqual(set(query), {"lines"})
        self.assertEqual(set(command), {"schema_version", "operation_id", "lines"})
        self.assertEqual(
            receipt, {"operation_id": command["operation_id"], "replayed": False}
        )
        self.assertEqual(set(results), {"items"})
        self.assertNotIn("reference", json.dumps(results))
        self.assertIn({"status": "UNRESOLVED"}, results["items"])
        self.assertEqual(len(query["lines"]), len(results["items"]))
        reviewed = []
        for line, result in zip(query["lines"], results["items"]):
            if result["status"] == "READY":
                item, event = result["item"], result["event"]
                self.assertFalse(event["matched"] or event["reversed"])
                self.assertIn(event["kind"], ("SETTLE", "REFUND"))
                for key in ("direction", "amount_centavos"):
                    self.assertEqual(line[key], event[key])
                reviewed.append(
                    {
                        **line,
                        "entry_id": item["entry_id"],
                        "original_id": event["operation_id"],
                        "revision": item["revision"],
                    }
                )
        self.assertTrue(reviewed)
        self.assertEqual(command["lines"], reviewed)
        for shape, field in (
            ("CompareRequest", "lines"),
            ("Reconcile", "lines"),
            ("Compare", "items"),
        ):
            rows = schemas[prefix + shape]["properties"][field]
            self.assertEqual((rows["minItems"], rows["maxItems"]), (1, 20))
            self.assertEqual(rows.get("uniqueItems", False), field == "lines")
        result = schemas[prefix + "CompareResult"]
        for field in ("item", "event"):
            self.assertEqual(
                result["properties"][field],
                {"$ref": "#/components/schemas/" + prefix + field.title()},
            )

    def test_schedule_dates_follow_the_company_calendar(self):
        schema = project(self.source)["components"]["schemas"][
            "EnterpriseFiscalCashDueDate"
        ]
        self.assertEqual(schema["format"], "date")
        valid = re.compile(schema["pattern"])
        for year in range(2000, 2100):
            for month in range(1, 13):
                last = calendar.monthrange(year, month)[1]
                for day in range(33):
                    value = f"{year:04d}-{month:02d}-{day:02d}"
                    self.assertEqual(
                        bool(valid.fullmatch(value)), 1 <= day <= last, value
                    )

    def test_unreviewed(self):
        path = BASE + "checkout/start"
        for change in (
            {"security": []},
            {"servers": [{"url": "https://invalid.example"}]},
            {"x-abastevo-organization": {}},
            {"requestBody": {"required": True, "$ref": "file:///private"}},
            {"requestBody": {"required": True, "$ref": "#/components/schemas/Missing"}},
            {"requestBody": {"required": False}},
        ):
            spec = {**self.source, "paths": dict(self.source["paths"])}
            spec["paths"][path] = deepcopy(self.source["paths"][path])
            spec["paths"][path]["post"].update(change)
            with self.assertRaises(ValueError):
                project(spec)
        for unexpected in ({BASE + "issue": {}}, {path: {"get": {}}}):
            with self.assertRaises(ValueError):
                project(
                    {**self.source, "paths": {**self.source["paths"], **unexpected}}
                )
