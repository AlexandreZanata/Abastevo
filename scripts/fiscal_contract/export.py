"""Build the offline Fiscal beta API view from the canonical OpenAPI source."""

import json
import re
import sys
from pathlib import Path

import yaml

SOURCE = Path(__file__).resolve().parents[2] / "contracts/openapi/v1.yaml"
BASE = "/v1/orgs/{org_id}/fiscal/"
ROUTES = {
    "overview/read": False,
    "report/read": False,
    "stock/read": False,
    "stock/history": False,
    "cash/read": False,
    "cash/history": False,
    "cash/movements": False,
    "cash/record": True,
    "cash/compare": False,
    "cash/reconcile": True,
    "cash/terms": False,
    "cash/schedule": True,
    "cash/agenda": False,
    "entries/post": True,
    "establishments/read": False,
    "establishments/default": True,
    "products/read": False,
    "products/save": True,
    "codes/search": False,
    "parties/list": False,
    "parties/read": False,
    "parties/save": True,
    "parties/erase": True,
    "parties/draft": False,
    "parties/choose": True,
    "drafts/create": True,
    "drafts/review": False,
    "drafts/preview": False,
    "drafts/goods-preview": False,
    "journal/read": False,
    "checkout/start": True,
    "clients/list": False,
    "clients/grant": True,
    "clients/revoke": True,
    "archive/list": False,
    "archive/open": False,
    "archive/hold": True,
    "accountant/income": False,
    "accountant/ageing": False,
}
SECONDARY = {
    "drafts/preview": "org.legal_entity.manage",
    "drafts/goods-preview": "org.legal_entity.manage",
    "cash/movements": "fiscal.ledger.manage",
    "cash/compare": "fiscal.ledger.manage",
    "cash/reconcile": "fiscal.ledger.manage",
    "accountant/ageing": "fiscal.ledger.manage",
}
LOCAL = re.compile(
    r"#/components/(headers|responses|parameters|schemas)/([A-Za-z0-9_.-]+)"
)


def load():
    with SOURCE.open("rb") as src:
        return yaml.load(src, Loader=getattr(yaml, "CSafeLoader", yaml.SafeLoader))


def project(source):
    paths = {
        key: value for key, value in source["paths"].items() if key.startswith(BASE)
    }
    if source["openapi"] != "3.1.0" or set(paths) != {BASE + name for name in ROUTES}:
        raise ValueError("review the set of Fiscal operations")
    for name, write in ROUTES.items():
        item = paths[BASE + name]
        op = item.get("post", {})
        auth = op.get("x-abastevo-organization", {})
        revision = name in ("cash/record", "cash/schedule")
        role = "fiscal.ledger.manage"
        if name == "checkout/start" or name.startswith("clients/"):
            role = "subs.plan.manage"
        elif name.startswith("cash/") or name == "accountant/ageing":
            role = "fin.payment.record"
        elif name == "accountant/income":
            role = "fiscal.ledger.read"
        elif name.startswith("archive/"):
            # B-BR-FIS-250: a hold belongs to who approves a document.
            role = "fiscal.document.approve" if write else "fiscal.document.read"
        if name.startswith(("products/", "parties/")) and (
            op.get("requestBody", {}).get("x-max-bytes") != 8192
        ):
            raise ValueError("review the private product or party body limit")
        # B-BR-FIS-250: preparing a document is a right of its own.
        if name == "drafts/create" and op.get(
            "x-abastevo-additional-permissions"
        ) != ["fiscal.document.prepare"]:
            raise ValueError("review the permission to prepare")
        stock = name in ("stock/read", "stock/history")
        if stock and (
            "x-abastevo-additional-permissions" in op
            or "404" not in op.get("responses", {})
        ):
            raise ValueError("review the stock permission and missing-item response")
        if name in SECONDARY and op.get("x-abastevo-additional-permissions") != [
            SECONDARY[name]
        ]:
            raise ValueError("review the secondary permission")
        if stock or name in SECONDARY or name.startswith(("archive/", "accountant/")):
            responses = op.get("responses", {})
            headers = responses.get("200", {}).get("headers", {})
            no_store = (
                source["components"].get("headers", {}).get("EnterpriseNoStore", {})
            )
            if (
                op.get("requestBody", {}).get("x-max-bytes") != 8192
                or "403" not in responses
                or headers.get("Cache-Control")
                != {"$ref": "#/components/headers/EnterpriseNoStore"}
                or no_store.get("schema") != {"type": "string", "enum": ["no-store"]}
            ):
                raise ValueError("review private body and response controls")
        if (
            set(item) != {"post"}
            or auth.get("permission") != role
            or auth.get("write") is not write
            or auth.get("fresh") is not (write or name == "clients/list")
            or auth.get("company_only") is not True
            or auth.get("require_revision") is not revision
            or auth.get("success") != 200
            or op.get("requestBody", {}).get("required") is not True
            or op.get("security") != [{"CompanySessionCookie": []}]
            or op.get("parameters")
            != [
                {"$ref": "#/components/parameters/" + ref}
                for ref in (
                    "CompanySessionOrigin",
                    "CompanySessionCSRF",
                    "EnterpriseOrgID",
                )
            ]
        ):
            raise ValueError("review the company's access controls")
    scheme = source["components"]["securitySchemes"]["CompanySessionCookie"]
    if (
        scheme.get("type") != "apiKey"
        or scheme.get("in") != "cookie"
        or scheme.get("name") != "__Host-empresas-session"
    ):
        raise ValueError("review the company session")
    return {
        "openapi": source["openapi"],
        "info": {
            "title": "Abastevo Fiscal",
            "version": "1.0.0-beta",
            "description": "Private Empresas session. Synthetic beta only. No issuance or live payments.",
        },
        "tags": [tag for tag in source["tags"] if tag["name"] == "enterprise-finance"],
        "paths": paths,
        "components": collect(source, paths, {"CompanySessionCookie": scheme}),
    }


def collect(source, paths, schemes):
    """Only keep local components reachable from the selected operations."""
    components = {"securitySchemes": schemes}

    def visit(node):
        if isinstance(node, list):
            for value in node:
                visit(value)
        elif isinstance(node, dict):
            if set(node) & {
                "servers",
                "callbacks",
                "externalValue",
                "externalDocs",
                "operationRef",
                "$id",
                "$dynamicRef",
                "$schema",
            }:
                raise ValueError("review external bindings")
            if "$ref" in node:
                match = LOCAL.fullmatch(node["$ref"])
                if not match:
                    raise ValueError("refusing an external reference")
                group, key = match.groups()
                entry = source["components"].get(group, {}).get(key)
                if entry is None:
                    raise ValueError("missing component")
                selected = components.setdefault(group, {})
                if key not in selected:
                    selected[key] = entry
                    visit(entry)
            for value in node.values():
                visit(value)

    visit(paths)
    visit(schemes)
    # Only propagate examples down references actually present in each
    # selected payload. Keep separate path examples on shared receipts.
    schemas = components["schemas"]
    sampled = set()

    def include_example(binding, example):
        if "$ref" in binding:
            key = binding["$ref"].split("/")[-1]
            if key not in sampled:
                sampled.add(key)
                schemas[key] = include_example(schemas[key], example)
            return binding
        result = {"example": example, **binding}
        if isinstance(example, dict) and "properties" in binding:
            properties = dict(binding["properties"])
            for field, child in properties.items():
                # Preview XML is already complete on the media and object
                # examples. Keep the scalar schema without a third copy.
                if field == "xml" and field in example:
                    if child.get("example") == example[field]:
                        properties[field] = {
                            k: v for k, v in child.items() if k != "example"
                        }
                    continue
                if field in example:
                    properties[field] = include_example(child, example[field])
            result["properties"] = properties
        # An explicit array example already illustrates its items. Preserve
        # that example instead of copying its first row to a shared schema.
        elif (
            isinstance(example, list)
            and example
            and "items" in binding
            and "example" not in binding
        ):
            result["items"] = include_example(binding["items"], example[0])
        return result

    for item in paths.values():
        operation = item["post"]
        for body in (operation["requestBody"], operation["responses"]["200"]):
            media = body["content"]["application/json"]
            include_example(media["schema"], media["example"])
    return components


if __name__ == "__main__":
    json.dump(project(load()), sys.stdout, ensure_ascii=False, indent=2, sort_keys=True)
    print()
