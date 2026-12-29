"""Real local Fiscal cash and matching checks using Chrome, HTTPS, Go and disposable PostGIS.

Require the built company panel and browser.py's explicit loopback test database.
Use synthetic references only. No bank services, external requests or funds.
"""
import argparse
import os
import secrets
import sys
import uuid
from datetime import datetime, timedelta, timezone
from urllib.parse import urlparse
from zoneinfo import ZoneInfo

import psycopg
from browser import EXPORT_STORAGE, disposable_database, run, synthetic_client
from fiscal_api import ZONE, setup
from panels import open_section
from playwright.sync_api import expect, sync_playwright
from tripreviews import viewport_checks


def delegate_to_admin(page, origin, dsn, org, headers):
    """Give a synthetic administrator a temporary finance role via the owner API."""
    assert urlparse(dsn).path.startswith("/emp_web_browser_")
    client = page.context.request
    created = client.post(origin + "/v1/accounts/keys", headers=synthetic_client(), max_redirects=0,
                          data={"username": "cash" + secrets.token_hex(6)})
    assert created.status == 201
    account = created.json()
    identity = client.post(origin + "/v1/accounts/keys/login", data={"account_key": account["account_key"]}, max_redirects=0)
    assert identity.status == 200
    account_id = identity.json()["account"]["account_id"]
    # Same disposable membership fixture as browser.py. All authorization
    # decisions after this setup go through the normal company API.
    employee, admin, assignment = (str(uuid.uuid4()) for _ in range(3))
    with psycopg.connect(dsn) as db:
        db.execute("SELECT set_config('anpfuel.org_id',%s,true)", (org,))
        source, owner = db.execute("SELECT id,membership_id FROM org_role_assignments WHERE org_id=%s AND role='OWNER'",
                                   (org,)).fetchone()
        db.execute("INSERT INTO org_employee_identities(org_id,id,state) VALUES(%s,%s,'ACTIVE')", (org, employee))
        db.execute("INSERT INTO org_employee_profiles(org_id,employee_id,display_name) VALUES(%s,%s,%s)",
                   (org, employee, "Administrador sintético"))
        db.execute("""INSERT INTO org_memberships(org_id,id,employee_id,account_id,access_model,state)
                      VALUES(%s,%s,%s,%s,'EXISTING_ACCOUNT','INVITED')""", (org, admin, employee, account_id))
        db.execute("""INSERT INTO org_role_assignments(org_id,id,membership_id,role,scope_type,scope_target,valid_from,assigned_by,reason)
                      VALUES(%s,%s,%s,'ADMIN','ORG',%s,clock_timestamp(),%s,'Synthetic cash administrator')""",
                   (org, assignment, admin, org, owner))
        db.execute("UPDATE org_memberships SET state='ACTIVE',revision=revision+1 WHERE org_id=%s AND id=%s", (org, admin))
    until = (datetime.now(timezone.utc) + timedelta(hours=12)).isoformat().replace("+00:00", "Z")
    grant = client.post(origin + "/v1/orgs/" + org + "/delegations/create", headers=headers, max_redirects=0, data={
        "schema_version": 1, "operation_id": str(uuid.uuid4()), "assignment_id": str(source), "membership_id": admin,
        "role": "FINANCE", "scope": "ORG", "target_id": org, "valid_to": until, "reason": "Teste de substituição"})
    assert grant.status == 201
    page.goto(origin + "/empresas/")
    expect(page.locator("#login-button")).to_be_enabled()
    page.locator("#account-key").fill(account["account_key"])
    page.locator("#login-button").click()
    expect(page.locator("#organization-open")).to_be_enabled()
    page.locator("#organization-select").select_option(org)
    page.locator("#organization-open").click()
    open_section(page, "fiscal")


def select_statement_line(page, field, expected):
    """Keep synthetic files in memory and prove that the operator chooses the line."""
    field("cash-check").get_by_text("Conferir com uma planilha CSV", exact=True).click()
    statement = field("cash-statement")
    expect(statement).to_be_visible()
    status, choice = field("cash-file-status"), field("cash-line")
    filename = "private-fixture.csv"
    header = "referencia;sentido;valor_centavos"
    requests = []

    def observe(request):
        if request.method != "GET" or request.resource_type in ("fetch", "xhr"):
            requests.append(request.resource_type)

    def choose(text):
        statement.set_input_files({"name": filename, "mimeType": "text/csv", "buffer": text.encode("utf-8")})

    def blank():
        for key in ("cash-check-amount", "cash-check-reference", "cash-direction"):
            expect(field(key)).to_have_value("")

    page.on("request", observe)
    try:
        choose(f"{header}\nPRIVATE-001;ENTRADA;2500;EXTRA-COLUMN\n")
        expect(status).to_contain_text("Arquivo inválido")
        assert not any(value in status.inner_text() for value in (filename, "PRIVATE-001", "EXTRA-COLUMN", "2500"))
        blank()
        # The original line numbers survive filtering. Wrong direction and
        # wrong amount must never be offered, even with valid references.
        choose(f"{header}\r\nTEST-WRONG;SAIDA;2500\r\n{expected};ENTRADA;2500\r\nTEST-OTHER;ENTRADA;2501\r\n")
        expect(status).to_contain_text("1 linha compatível")
        expect(choice).to_be_visible()
        expect(choice).to_have_value("")
        expect(choice.locator("option[value='2'], option[value='4']")).to_have_count(0)
        expect(choice.locator("option[value='3']")).to_have_count(1)
        blank()
        choice.select_option("3")
        expect(field("cash-check-amount")).to_have_value("25,00")
        expect(field("cash-direction")).to_have_value("IN")
        expect(field("cash-check-reference")).to_have_value(expected)
        assert not requests
    finally:
        page.remove_listener("request", observe)


def exercise(page, origin, dsn):
    base, headers = setup(page, origin, dsn)

    def field(key):
        return page.locator("#fiscal-" + key)

    def response(observed, status=200):
        r = observed.value
        assert r.status == status and r.request.method == "POST" and r.headers.get("cache-control") == "no-store"
        assert "reference" not in r.text() and "digest" not in r.text()
        return r.json()

    def refresh():
        with page.expect_response(base + "overview/read") as read:
            field("load").click()
        response(read)
        expect(field("status")).to_have_text("Dados atualizados.")

    def ledger(button):
        with page.expect_response(base + "overview/read") as read, page.expect_response(base + "entries/post") as post:
            button.click()
        receipt = response(post)
        data = response(read)
        expect(field("panel")).to_have_attribute("aria-busy", "false")
        return next(e for e in data["entries"] if e["operation_id"] == receipt["operation_id"])

    def cash(entry):
        at = datetime.fromisoformat(entry["recorded_at"].replace("Z", "+00:00"))
        month = at.astimezone(ZoneInfo(ZONE)).strftime("%Y-%m")
        if not field("cash").evaluate("element => element.open"):
            page.locator("#fiscal-cash > summary").click()
        field("cash-month").fill(month)
        with page.expect_response(base + "cash/read") as read:
            field("cash-load").click()
        result = response(read)
        assert result["month"] == month
        expect(field("cash-summary")).to_be_visible()
        row = field("cash-items").locator("li").filter(has_text=entry["operation_id"][-8:])
        with page.expect_response(base + "cash/history") as history:
            row.get_by_role("button").click()
        detail = response(history)
        assert detail["item"]["entry_id"] == entry["operation_id"]
        expect(field("cash-title")).to_contain_text(entry["operation_id"][-8:])
        return result, detail

    def reference():
        return "TEST-" + secrets.token_hex(8).upper()

    def fill(amount, ref):
        field("cash-amount").fill(amount)
        field("cash-method").select_option("PIX")
        field("cash-reference").fill(ref)

    def record(button, kind, revision):
        with (
            page.expect_response(base + "cash/history") as history,
            page.expect_response(base + "cash/read") as read,
            page.expect_response(base + "cash/record") as posted,
            page.expect_event("dialog") as consent,
        ):
            button.click()
        result = response(posted)
        assert not result["replayed"]
        body = posted.value.request.post_data_json
        assert body["kind"] == kind and body["revision"] == revision
        if kind == "MATCH":
            assert set(body) == {"schema_version", "operation_id", "kind", "entry_id", "revision",
                                 "original_id", "amount_centavos", "direction", "reference"}
        assert "revisão " + str(revision) in consent.value.message
        assert "TEST-" not in consent.value.message and "Nenhum dinheiro" in consent.value.message
        totals, detail = response(read), response(history)
        assert detail["item"]["revision"] == revision + 1
        assert detail["events"][0]["operation_id"] == result["operation_id"]
        expect(field("cash-status")).to_contain_text("Registro confirmado")
        expect(field("cash-reference")).to_have_value("")
        expect(field("cash-check-reference")).to_have_value("")
        assert "TEST-" not in page.url and "TEST-" not in field("cash").inner_text()
        return totals, detail

    print("Checking receivables, payables and accessible layouts", flush=True)
    refresh()
    field("kind").select_option("SERVICE")
    field("amount").fill("120,00")
    service = ledger(field("post"))
    field("kind").select_option("EXPENSE")
    field("amount").fill("40,00")
    expense = ledger(field("post"))
    totals, history = cash(service)
    assert history["item"]["state"] == "OPEN" and totals["receivable_centavos"] == "12000"
    expect(field("cash-facts")).to_contain_text("A receber")
    viewport_checks(page, "fiscal", None)

    print("Checking partial settlement and manual statement matching", flush=True)
    first = reference()
    fill("25,00", first)
    totals, history = record(field("cash-post"), "SETTLE", 1)
    assert totals["receivable_centavos"] == "9500" and totals["unmatched"] == 1
    assert history["item"]["state"] == "PARTIAL" and history["events"][0]["direction"] == "IN"
    field("cash-events").get_by_role("button", name="Conferir no extrato").click()
    expect(field("cash-check-amount")).to_have_value("")
    expect(field("cash-direction")).to_have_value("")
    viewport_checks(page, "fiscal", None)
    field("cash-check-amount").fill("25,00")
    field("cash-direction").select_option("OUT")
    field("cash-check-reference").fill(first)
    field("cash-match").click()
    expect(field("cash-status")).to_contain_text("Confira o valor")
    print("Checking local CSV filtering, privacy and explicit selection", flush=True)
    field("cash-cancel").click()
    field("cash-events").get_by_role("button", name="Conferir no extrato").click()
    select_statement_line(page, field, first)
    totals, history = record(field("cash-match"), "MATCH", 2)
    expect(field("cash-statement")).to_have_value("")
    expect(field("cash-file-status")).to_have_text("")
    assert totals["unmatched"] == 0 and history["events"][1]["matched"]
    expect(field("cash-events")).to_contain_text("Conferido manualmente")
    totals, history = record(field("cash-events").get_by_role("button", name="Estornar registro"), "REVERSE", 3)
    assert history["events"][-1]["reversed"] and not history["events"][-1]["matched"]
    assert totals["receivable_centavos"] == "12000" and totals["unmatched"] == 0

    print("Checking stale revision refusal and independent balance recovery", flush=True)
    fill("120,00", reference())
    other = page.context.request.post(base + "cash/record", headers=headers, max_redirects=0, data={
        "schema_version": 1, "operation_id": str(uuid.uuid4()), "entry_id": service["operation_id"],
        "revision": 4, "kind": "SETTLE", "amount_centavos": 10000, "method": "PIX", "reference": reference()})
    assert other.status == 200
    with page.expect_response(base + "cash/record") as attempt:
        field("cash-post").click()
    assert response(attempt, 409)["error"]["code"] == "CONFLICT"
    expect(field("status")).to_contain_text("Atualize")
    expect(field("retry")).to_be_hidden()
    refresh()
    totals, history = cash(service)
    assert totals["receivable_centavos"] == "2000" and history["item"]["revision"] == 5
    fill("20,00", reference())
    totals, history = record(field("cash-post"), "SETTLE", 5)
    assert history["item"]["state"] == "SETTLED" and totals["receivable_centavos"] == "0"
    expect(field("cash-payment")).to_be_hidden()

    print("Checking a supplier payment and a refund after correcting the source", flush=True)
    totals, history = cash(expense)
    assert totals["payable_centavos"] == "4000" and history["item"]["direction"] == "OUT"
    outgoing = reference()
    fill("40,00", outgoing)
    totals, history = record(field("cash-post"), "SETTLE", 1)
    assert history["item"]["state"] == "SETTLED" and totals["payable_centavos"] == "0"
    # A separate manual match remains available without an uploaded file.
    field("cash-events").get_by_role("button", name="Conferir no extrato").click()
    field("cash-check-amount").fill("40,00")
    field("cash-direction").select_option("OUT")
    field("cash-check-reference").fill(outgoing)
    totals, history = record(field("cash-match"), "MATCH", 2)
    assert history["events"][1]["matched"] and totals["payable_centavos"] == "0"
    field("history").locator("summary").click()
    ledger(field("entries").get_by_role("button", name="Registrar devolução de serviço"))
    totals, history = cash(service)
    assert history["item"]["state"] == "OVERPAID" and totals["payable_centavos"] == "12000"
    expect(field("cash-post")).to_have_text("Confirmar devolução")
    fill("120,00", reference())
    totals, history = record(field("cash-post"), "REFUND", 7)
    assert history["item"]["state"] == "CANCELLED" and totals["payable_centavos"] == "0"
    assert history["events"][0]["direction"] == "OUT"
    # Avoid assuming every event belongs to the same month at local midnight.
    if len({datetime.fromisoformat(e["recorded_at"].replace("Z", "+00:00")).astimezone(ZoneInfo(ZONE)).strftime("%Y-%m")
            for e in history["events"] + [expense, service]} | {totals["month"]}) == 1:
        assert (totals["inflow_centavos"], totals["outflow_centavos"], totals["net_centavos"]) == ("14500", "18500", "-4000")
    assert page.evaluate("localStorage.length + sessionStorage.length") == 0

    print("Checking a real ADMIN with delegated FINANCE, refusal and ledger recovery", flush=True)
    delegate_to_admin(page, origin, dsn, base.split("/")[-3], headers)
    refresh()
    expect(field("create")).to_be_visible()
    page.locator("#fiscal-cash > summary").click()
    expect(field("cash-access")).to_contain_text("delegação temporária")
    field("cash-month").fill(totals["month"])
    with page.expect_response(base + "cash/read") as denied:
        field("cash-load").click()
    assert response(denied, 403)["error"]["code"] == "FORBIDDEN"
    expect(field("status")).to_contain_text("Acesso ao caixa recusado")
    expect(field("retry")).to_be_hidden()
    expect(field("cash-items")).to_have_text("")
    refresh()
    expect(field("cash")).to_be_hidden()
    expect(field("create")).to_be_visible()


def checks(origin, dsn, channel, scenario=exercise):
    with sync_playwright() as playwright:
        browser = playwright.chromium.launch(channel=channel, headless=True, args=[
            "--disable-background-networking", "--no-proxy-server",
            "--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE localhost, EXCLUDE 127.0.0.1"])
        try:
            context = browser.new_context(ignore_https_errors=True, service_workers="block", locale="pt-BR")
            errors = []

            def restrict(route):
                if route.request.url.startswith(origin + "/") and "TEST-" not in route.request.url:
                    route.continue_()
                else:
                    errors.append("external request or reference in URL")
                    route.abort()

            context.route("**/*", restrict)
            page = context.new_page()
            page.on("pageerror", lambda _: errors.append("page error"))
            page.on("dialog", lambda d: d.accept())
            expect.set_options(timeout=20_000)
            scenario(page, origin, dsn)
            assert not errors
            context.close()
        finally:
            browser.close()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--chrome", action="store_true")
    args = parser.parse_args()
    if not __debug__ or EXPORT_STORAGE or any(key.startswith("ANPFUEL_") and key != "ANPFUEL_TEST_DATABASE_URL"
                                             or key in {"PWDEBUG", "DEBUG", "PGHOSTADDR", "PGSERVICE"} for key in os.environ):
        raise SystemExit("Require a clean local environment, assertions enabled, tracing and services disabled")
    with disposable_database() as dsn:
        run(dsn, lambda host, db: checks(host, db, "chrome" if args.chrome else None))
    print("PASS: Fiscal cash, real local Chrome, Go, PostGIS, partial settlement, CSV and manual matches, reversal, conflict, refund and delegation denial")


def private_error(kind, _value, trace):
    # Browser diagnostics can contain private fields. Report only the failing local lines.
    lines = []
    while trace:
        if trace.tb_frame.f_code.co_filename == __file__:
            lines.append(str(trace.tb_lineno))
        trace = trace.tb_next
    print(f"Fiscal cash check failed ({kind.__name__}, local lines {', '.join(lines)})", file=sys.stderr)


if __name__ == "__main__":
    sys.excepthook = private_error
    main()
