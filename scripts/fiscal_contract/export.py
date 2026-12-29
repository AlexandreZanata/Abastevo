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
    "cash/read": False,
    "cash/history": False,
    "cash/record": True,
    "entries/post": True,
    "drafts/create": True,
    "checkout/start": True,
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
        role = "fiscal.ledger.manage"
        if name == "checkout/start":
            role = "subs.plan.manage"
        elif name.startswith("cash/"):
            role = "fin.payment.record"
        if (
            set(item) != {"post"}
            or auth.get("permission") != role
            or auth.get("write") is not write
            or auth.get("fresh") is not write
            or auth.get("company_only") is not True
            or auth.get("require_revision") is not (name == "cash/record")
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
    components = {"securitySchemes": {"CompanySessionCookie": scheme}}

    def visit(node):
        if isinstance(node, list):
            for value in node:
                visit(value)
        elif isinstance(node, dict):
            if set(node) & {
                "servers",
                "callbacks",
                "externalValue",
                "$id",
                "$dynamicRef",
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
    visit(scheme)
    # Keep the same canonical examples visible to generators that render
    # the schema catalog separately from each operation's media type.
    for item in paths.values():
        operation = item["post"]
        for body in (operation["requestBody"], operation["responses"]["200"]):
            media = body["content"]["application/json"]
            key = media["schema"]["$ref"].split("/")[-1]
            schema = components["schemas"][key]
            example = media["example"]
            # Commands share a receipt schema but use distinct operation IDs.
            # Preserve the individual example on every path.
            if "example" not in schema:
                components["schemas"][key] = {**schema, "example": example}
    return {
        "openapi": source["openapi"],
        "info": {
            "title": "Abastevo Fiscal",
            "version": "1.0.0-beta",
            "description": "Private Empresas session. Synthetic beta only. No issuance or live payments.",
        },
        "tags": [tag for tag in source["tags"] if tag["name"] == "enterprise-finance"],
        "paths": paths,
        "components": components,
    }


if __name__ == "__main__":
    json.dump(project(load()), sys.stdout, ensure_ascii=False, indent=2, sort_keys=True)
    print()
