"""Export the standalone signed Fiscal beta OpenAPI document to stdout."""

import json
import sys
from copy import deepcopy

import export

BASE = "/v1/fiscal/organizations/{org_id}/"
OPERATIONS = {
    # Required grant, request schema, response schema in the source contract.
    "overview/read": ("ledger.read", "OverviewRequest", "Overview"),
    "report/read": ("ledger.read", "ReportRequest", "Report"),
    "stock/read": ("ledger.read", "StockReadRequest", "Item"),
    "stock/history": ("ledger.read", "StockHistoryRequest", "StockHistory"),
    "entries/post": ("ledger.write", "Post", "Receipt"),
    "drafts/create": ("ledger.write", "Prepare", "Receipt"),
    "cash/read": ("cash.read", "CashOverviewRequest", "CashOverview"),
    "cash/history": ("cash.read", "CashHistoryRequest", "CashHistory"),
    "cash/movements": ("cash.read", "CashMovementsRequest", "CashMovements"),
    "cash/record": ("cash.write", "CashRecord", "Receipt"),
    "cash/terms": ("schedule.read", "CashTermsRequest", "CashTerms"),
    "cash/schedule": ("schedule.write", "CashSchedule", "Receipt"),
    "cash/agenda": ("schedule.read", "CashAgendaRequest", "CashAgenda"),
}
STATUS = "operations/read"
UUID = {"$ref": "#/components/schemas/EnterpriseUUID"}
WRITES = ["entries/post", "drafts/create", "cash/record", "cash/schedule"]
# B-BR-FIS-193. This operation has no company session counterpart.
STATUS_SCHEMAS = {
    "FiscalMachineOperationRequest": {
        "type": "object",
        "additionalProperties": False,
        "required": ["operation_id"],
        "properties": {"operation_id": UUID},
    },
    "FiscalMachineOperationStatus": {
        "type": "object",
        "additionalProperties": False,
        "required": ["operation_id", "state", "checked_at"],
        "properties": {
            "operation_id": UUID,
            "state": {
                "type": "string",
                "enum": ["RECORDED", "USED_ELSEWHERE", "NOT_RECORDED"],
            },
            "action": {"type": "string", "enum": WRITES},
            "recorded_at": {"type": "string", "format": "date-time"},
            "same_client": {
                "type": "boolean",
                "description": "This client recorded it and can replay the original command.",
            },
            "checked_at": {"type": "string", "format": "date-time"},
        },
        "if": {"properties": {"state": {"const": "RECORDED"}}},
        "then": {"required": ["action", "recorded_at", "same_client"]},
        "else": {
            "not": {
                "anyOf": [
                    {"required": [name]}
                    for name in ("action", "recorded_at", "same_client")
                ]
            }
        },
    },
}
# Refuse new transitive dependencies until their exposure has been reviewed.
SHARED = {
    "Amount",
    "CashAgendaItem",
    "CashAgendaPeriod",
    "CashAmount",
    "CashBalance",
    "CashBalances",
    "CashDirection",
    "CashDueDate",
    "CashEvent",
    "CashInstallment",
    "CashItem",
    "CashMethod",
    "CashMovement",
    "CashMovementEvent",
    "CashRevision",
    "CashScheduleLine",
    "CashScheduleRevision",
    "CashTotal",
    "SettlementComponent",
    "SettlementReason",
    "Draft",
    "Entry",
    "EstablishmentChoice",
    "EstablishmentID",
    "ExpenseCategory",
    "ExpenseBreakdownRow",
    "Item",
    "Month",
    "StockMovement",
}
ERRORS = {
    "400": ["MALFORMED"],
    "401": ["UNAUTHORIZED"],
    "403": ["FORBIDDEN"],
    "404": ["NOT_FOUND"],
    "409": [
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
    ],
    "422": ["VALIDATION_FAILED", "STOCK_PRODUCT_MISMATCH"],
    "429": ["RATE_LIMITED", "QUOTA_EXCEEDED"],
    "503": ["UNAVAILABLE"],
}
METERS = {
    "Limit": "Company call allowance for this paid term.",
    "Used": "Company calls consumed through this result.",
    "Term-End": "End of the paid term in Unix seconds.",
    "Key-End": "Latest end of the signing key in Unix seconds.",
}

PROOF = """Send exactly one Authorization header with the complete value
`Fiscal-Ed25519 CLIENT_ID.UNIX_SECONDS.REQUEST_ID.SIGNATURE`. Generate a new
proof for each request. Use the registered client ID and a fresh request ID,
both canonical lowercase UUIDs. Use positive decimal Unix seconds without
leading zeroes and stay within 60 seconds of the database clock.

SIGNATURE is the unpadded base64url encoding of an Ed25519 signature over
the following bytes. Separate lines with a single LF. The origin includes
https:// with no trailing slash. Use the exact absolute path starting with
/ without escapes or a query. Sign and send the identical JSON bytes with
no appended newline.

```text
abastevo-fiscal-v1
CLIENT_ID
UNIX_SECONDS
REQUEST_ID
POST
HTTPS_ORIGIN
EXACT_PATH
EXACT_JSON_BYTES
```"""

USAGE = """Server-to-server Fiscal beta for synthetic operations. Drafts have
no legal effect. Use a current owner grant and active test subscription.
Send HTTPS POST with exactly one Content-Type header set to application/json
and at most 8192 UTF-8 body bytes. Disable redirects. Omit cookies, browser
Origin, content encoding and X-HTTP-Method-Override.

Each operation requires its stated scope. Existing cash.read grants can
list monthly cash movements. Installment reads require schedule.read and
changing a plan requires schedule.write. Grant each scope independently.

Each accepted page or command counts once against the company's shared term
allowance. Failed calls and identical command replays consume no units.
Keep cursors private to the same client and scope. After a failure, sign
again with a new request ID. When retrying an uncertain write, preserve the
operation ID and the complete original body, or ask operations/read first.
Another client of the company can ask too. The server limits uncharged
command replays to 120 per client and two per organization and operation ID
in a rolling minute. Respect Retry-After on both 429 codes. At full quota an
admitted read can return QUOTA_EXCEEDED before business validation. That
refusal alone also carries the four X-Fiscal headers. Its Retry-After ends
with the paid term, and a delayed renewal can take longer. For a short time
after a paid term, calls may continue on its remaining allowance while the
renewal is confirmed. X-Fiscal-Term-End is then in the past. Warn the operator
before X-Fiscal-Key-End. After that second every call answers 401.
A new write stops before journal access. A write can still recover a prior
command subject to both replay limits using the original client."""


def meter_headers():
    return {
        "Fiscal" + name.replace("-", ""): {
            "description": description,
            "required": True,
            "schema": {
                "type": "integer",
                "format": "int64",
                "minimum": 0 if name == "Used" else 1,
            },
        }
        for name, description in METERS.items()
    }


def failures():
    responses = {
        "FiscalFailure" + status: {
            "description": "Possible error codes are " + " or ".join(codes) + ".",
            "headers": {
                "Cache-Control": {"$ref": "#/components/headers/FiscalNoStore"}
            },
            "content": {
                "application/json": {
                    "schema": {
                        "type": "object",
                        "additionalProperties": False,
                        "required": ["code"],
                        "properties": {
                            "code": {
                                "type": "string",
                                "enum": codes,
                                "example": codes[0],
                            }
                        },
                    },
                    "example": {"code": codes[0]},
                },
            },
        }
        for status, codes in ERRORS.items()
    }
    responses["FiscalFailure429"]["headers"]["Retry-After"] = {
        "description": "Wait this many seconds. After RATE_LIMITED, one comes from the network budget, two from the limit of simultaneous journal reads and 60 from the replay limit. After QUOTA_EXCEEDED, the time to the end of the paid term and at least 60.",
        "schema": {"type": "integer", "minimum": 1},
    }
    for name, description in METERS.items():
        responses["FiscalFailure429"]["headers"]["X-Fiscal-" + name] = {
            "description": description + " Sent only with QUOTA_EXCEEDED.",
            "schema": {"type": "integer", "format": "int64", "minimum": 1},
        }
    return responses


def overview(schema):
    fields = {"items", "entries", "drafts", "billing", "more", "next_cursor"}
    if (
        set(schema["properties"]) != fields
        or set(schema["required"]) != fields
        or schema["additionalProperties"] is not False
        or set(schema["example"]) != fields
    ):
        raise ValueError("review the machine overview")
    result = deepcopy(schema)
    del result["properties"]["billing"], result["example"]["billing"]
    result["required"].remove("billing")
    return result


def bounds(success):
    success["headers"] = {
        "Cache-Control": {"$ref": "#/components/headers/FiscalNoStore"},
        **{
            "X-Fiscal-" + meter: {
                "$ref": "#/components/headers/Fiscal" + meter.replace("-", "")
            }
            for meter in METERS
        },
    }
    return {
        "200": success,
        **{
            status: {"$ref": "#/components/responses/FiscalFailure" + status}
            for status in ERRORS
        },
    }


def status_operation():
    asked = "7b0e2a54-0000-4000-8000-000000002301"
    ref = "#/components/schemas/FiscalMachineOperation"
    return {
        "tags": ["fiscal"],
        "operationId": "fiscalMachineOperationRead",
        "summary": "Confirm one operation without sending it again",
        "description": "Accepts any current grant and spends no unit. RECORDED means that "
        "the company committed the operation, by this client or another one. "
        "USED_ELSEWHERE means that the identifier is taken by something outside "
        "the areas of this grant. NOT_RECORDED is final only when checked_at is "
        "more than 61 seconds after the timestamp of the last signed attempt. "
        "Before that, a delayed request can still arrive. Status reads share the "
        "limit of 120 uncharged calls per client in a rolling minute.",
        "x-fiscal-scope": "any",
        "security": [{"FiscalEd25519": []}],
        "parameters": [{"$ref": "#/components/parameters/EnterpriseOrgID"}],
        "requestBody": {
            "x-max-bytes": 8192,
            "required": True,
            "description": "The operation identifier of the original command.",
            "content": {
                "application/json": {
                    "schema": {"$ref": ref + "Request"},
                    "example": {"operation_id": asked},
                }
            },
        },
        "responses": bounds(
            {
                "description": "What the company recorded under this identifier.",
                "content": {
                    "application/json": {
                        "schema": {"$ref": ref + "Status"},
                        "example": {
                            "operation_id": asked,
                            "state": "RECORDED",
                            "action": "entries/post",
                            "recorded_at": "2027-01-15T12:00:00Z",
                            "same_client": False,
                            "checked_at": "2027-01-15T12:01:30Z",
                        },
                    }
                },
            }
        ),
    }


def operation(private, name, scope, request, response):
    source = private["paths"][export.BASE + name]["post"]
    body = source["requestBody"]
    success = deepcopy(source["responses"]["200"])
    for envelope, expected in ((body, request), (success, response)):
        content = envelope["content"]
        schema = {"$ref": "#/components/schemas/EnterpriseFiscal" + expected}
        if (
            set(content) != {"application/json"}
            or content["application/json"]["schema"] != schema
        ):
            raise ValueError("review machine schema binding")
    if success.get("headers") != {
        "Cache-Control": {"$ref": "#/components/headers/EnterpriseNoStore"}
    }:
        raise ValueError("review machine response headers")
    if name == "overview/read":
        media = success["content"]["application/json"]
        media["schema"] = {"$ref": "#/components/schemas/FiscalMachineOverview"}
        del media["example"]["billing"]
    # The private company permission is separate from the grant scope.
    description = source["description"].removesuffix(
        " The transaction also requires fiscal.ledger.manage for the same company."
    )
    return {
        "tags": ["fiscal"],
        "operationId": source["operationId"].replace(
            "enterpriseFiscal", "fiscalMachine"
        ),
        "summary": source["summary"],
        "description": f"Requires the {scope} scope. " + description,
        "x-fiscal-scope": scope,
        "security": [{"FiscalEd25519": []}],
        "parameters": [{"$ref": "#/components/parameters/EnterpriseOrgID"}],
        "requestBody": {**body, "x-max-bytes": 8192},
        "responses": bounds(success),
    }


def signed_post(source):
    """B-BR-FIS-278 requires a company session for a paid sale."""
    post = deepcopy(source)
    if post["properties"].pop("document") != {
        "$ref": "#/components/schemas/EnterpriseFiscalCommercialInput"
    }:
        raise ValueError("review commercial post schema")
    post["properties"]["kind"]["enum"].remove("COMMERCIAL")
    branch = {"properties": {"kind": {"type": "string", "enum": ["COMMERCIAL"]}}}
    post["allOf"].remove({"anyOf": [{"not": {"required": ["document"]}}, branch]})
    orders = [s for s in post["oneOf"] if s.get("required") == ["document"]]
    if len(orders) != 1 or orders[0].get("properties") != branch["properties"]:
        raise ValueError("review commercial post variant")
    post["oneOf"].remove(orders[0])
    return post


def signed_cash(source):
    """Only the panel can review multiple accounts or a write-off."""
    result = deepcopy(source)
    fields = result["properties"]
    for key in ("establishment_id", "allocations", "write_off_reason"):
        del fields[key]
    result["required"].insert(2, "entry_id")
    variants = result["oneOf"]
    kinds = ["ALLOCATE", "WRITE_OFF"]
    if sorted(v["properties"]["kind"]["enum"][0] for v in variants[-2:]) != kinds:
        raise ValueError("review panel settlement variants")
    del variants[-2:]
    for key in kinds:
        fields["kind"]["enum"].remove(key)
        result["allOf"][1]["anyOf"][1]["properties"]["kind"]["enum"].remove(key)
    del result["allOf"][-1]
    return result


def project(source):
    private = export.project(source)
    paths = {
        BASE + name: {"post": operation(private, name, *contract)}
        for name, contract in OPERATIONS.items()
    }
    paths[BASE + STATUS] = {"post": status_operation()}
    components = private["components"]
    schemas = components["schemas"]
    catalog = {
        "headers": {
            "FiscalNoStore": {
                "description": "Keep the response private and do not cache it.",
                "required": True,
                "schema": {"type": "string", "enum": ["private, no-store"]},
            },
            **meter_headers(),
        },
        "parameters": {"EnterpriseOrgID": components["parameters"]["EnterpriseOrgID"]},
        "responses": failures(),
        "schemas": {
            "FiscalMachineOverview": overview(schemas["EnterpriseFiscalOverview"]),
            **deepcopy(STATUS_SCHEMAS),
        },
    }
    allowed = SHARED | {
        key for _, req, res in OPERATIONS.values() for key in (req, res)
    }
    for suffix in allowed - {"Overview"}:
        key = "EnterpriseFiscal" + suffix
        schema = schemas[key]
        if suffix == "Post":
            schema = signed_post(schema)
        elif suffix == "CashRecord":
            schema = signed_cash(schema)
        catalog["schemas"][key] = schema
    catalog["schemas"]["EnterpriseUUID"] = schemas["EnterpriseUUID"]
    # An apiKey header scheme keeps the entire custom proof intact in clients.
    auth = {
        "FiscalEd25519": {
            "type": "apiKey",
            "in": "header",
            "name": "Authorization",
            "description": PROOF,
        }
    }
    result = {
        "openapi": private["openapi"],
        "info": {
            "title": "Abastevo Fiscal integration API",
            "version": private["info"]["version"],
            "description": USAGE,
        },
        "tags": [
            {
                "name": "fiscal",
                "description": "Signed ledger, draft and cash operations.",
            }
        ],
        "paths": paths,
        "components": export.collect({"components": catalog}, paths, auth),
    }
    # B-BR-FIS-040. Also guard shared schemas, examples and operation text
    # against a private checkout field appearing outside the removed billing object.
    if "resume_operation_id" in json.dumps(result):
        raise ValueError("private checkout identity in machine contract")
    return result


if __name__ == "__main__":
    json.dump(
        project(export.load()), sys.stdout, ensure_ascii=False, indent=2, sort_keys=True
    )
    print()
