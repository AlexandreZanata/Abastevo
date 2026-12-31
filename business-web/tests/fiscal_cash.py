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
from pathlib import Path
from urllib.parse import urlparse
from zoneinfo import ZoneInfo

import psycopg
from browser import EXPORT_STORAGE, answer_json, answer_text, disposable_database, let_through, run, synthetic_client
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
    field("cash-check").get_by_text("Conferir com CSV ou OFX", exact=True).click()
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
        sample = ("<OFX><BANKMSGSRSV1><STMTTRNRS><STMTRS><BANKTRANLIST>"
                  "<STMTTRN><TRNTYPE>DEBIT</TRNTYPE><TRNAMT>-25.00</TRNAMT><FITID>PRIVATE-001</FITID></STMTTRN>"
                  f"<STMTTRN><TRNTYPE>CREDIT</TRNTYPE><TRNAMT>25.00</TRNAMT><FITID>{expected}</FITID></STMTTRN>"
                  "</BANKTRANLIST></STMTRS></STMTTRNRS></BANKMSGSRSV1></OFX>")
        statement.set_input_files({"name": "private-fixture.ofx", "mimeType": "application/x-ofx", "buffer": sample.encode()})
        expect(status).to_contain_text("1 linha compatível")
        expect(choice).to_have_value("")
        expect(choice.locator("option[value='2']")).to_have_count(0)
        blank()
        choice.select_option("3")
        expect(field("cash-check-reference")).to_have_value(expected)
        expect(statement).to_have_value("")
        assert not requests and "PRIVATE-001" not in page.content()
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


def batch_review(page, field, base, headers, response, before, payments, shots, drop_ack):
    """Compare across local pages, race a manual match, then re-review both flows."""
    field("cash-back").click()
    batch = field("cash-batch")
    file = field("cash-batch-file")
    submit = field("cash-batch-reconcile")
    lines = field("cash-batch-lines")
    filename = "private-fixture.csv"
    selected = [{"reference": ref, "direction": sign, "amount_centavos": amount}
                for ref, sign, amount in payments]
    source = ["referencia;sentido;valor_centavos"]
    for index, (ref, sign, amount) in enumerate(payments):
        if index == 3:
            source.extend(f"PRIVATE-{i};ENTRADA;77" for i in range(7))
        source.append(f"{ref};{'ENTRADA' if sign == 'IN' else 'SAIDA'};{amount}")

    def load():
        file.set_input_files({"name": filename, "mimeType": "text/csv", "buffer": "\n".join(source).encode("utf-8")})
        expect(field("cash-batch-status")).to_contain_text("11 linhas lidas")
        expect(file).to_have_value("")
        expect(field("cash-batch-compare")).to_be_hidden()
        expect(batch.locator("input:checked")).to_have_count(0)
        assert filename not in batch.inner_text() and all(p["reference"] not in batch.inner_text() for p in selected)

    sent, lost = [], []
    for stale, revision in [(True, 8), (False, 9)]:
        batch.locator("summary").click()
        sent.clear()

        def observe(request):
            if request.method == "POST":
                sent.append(request.url)

        page.on("request", observe)
        try:
            if stale:
                load()
                field("cash-batch-pick-2").check()
                field("cash-batch-cancel").click()
                expect(lines).to_be_empty()
            load()
            for number in (2, 3, 4):
                field(f"cash-batch-pick-{number}").check()
            field("cash-batch-next").click()
            field("cash-batch-pick-12").check()
            field("cash-batch-prev").click()
            expect(field("cash-batch-pick-2")).to_be_checked()
            assert not sent
            with page.expect_response(base + "cash/compare") as compared:
                field("cash-batch-compare").click()
            items = response(compared)["items"]
            assert compared.value.request.post_data_json == {"lines": selected}
            assert [r["status"] for r in items] == ["READY", "READY" if stale else "UNRESOLVED", "UNRESOLVED", "READY"]
            assert items[2] == {"status": "UNRESOLVED"}
            expect(lines).to_contain_text("Sem correspondência")
            expect(batch.locator("input:checked")).to_have_count(0)
            expect(field("cash-batch-match-4")).to_have_count(0)
            expect(submit).to_be_hidden()
            for number in (12, 2):
                field(f"cash-batch-match-{number}").check()
            expect(field("cash-batch-totals")).to_contain_text("Selecionadas 2")
            expect(submit).to_be_visible()
            assert sent == [base + "cash/compare"]
        finally:
            page.remove_listener("request", observe)
        if stale:
            # A separate confirmation changes the common revision after comparison.
            other = page.context.request.post(base + "cash/record", headers=headers, max_redirects=0, data={
                "schema_version": 1, "operation_id": str(uuid.uuid4()), "kind": "MATCH", **selected[1],
                "entry_id": items[1]["item"]["entry_id"], "original_id": items[1]["event"]["operation_id"],
                "revision": revision})
            assert other.status == 200
        else:
            if shots:
                from fiscal_review import capture
                capture(page, shots, "cash-batch", "lote")
            viewport_checks(page, "fiscal", None)
            page.emulate_media(media="print")
            expect(batch).to_be_hidden()
            page.emulate_media(media="screen")
        interrupted = drop_ack and not stale
        lost.clear()

        def lose_ack(route):
            # Exact same-origin test path only. Complete a genuine request
            # to the loopback API but withhold its receipt from the browser.
            try:
                result = route.fetch(max_redirects=0, max_retries=0)
                lost.append((route.request.post_data_buffer, result.status, result.json(),
                             result.headers.get("cache-control")))
            finally:
                route.abort("failed")

        if interrupted:
            print("Withholding the committed batch receipt, then retrying the identical request", flush=True)
            page.route(base + "cash/reconcile", lose_ack, times=1)
        with (
            page.expect_response(base + "cash/read") as refreshed,
            page.expect_response(base + "cash/reconcile") as posted,
            page.expect_event("dialog") as consent,
        ):
            submit.click()
            if interrupted:
                expect(field("retry")).to_be_visible()
                expect(lines).to_be_empty()
                assert len(lost) == 1 and lost[0][1] == 200 and lost[0][3] == "no-store"
                field("retry").click()
        outcome = response(posted, 409 if stale else 200)
        body = posted.value.request.post_data_json
        assert set(body) == {"schema_version", "operation_id", "lines"} and body["schema_version"] == 1
        assert body["lines"] == [{**selected[i], "entry_id": items[i]["item"]["entry_id"],
                                  "original_id": items[i]["event"]["operation_id"], "revision": revision} for i in (0, 3)]
        assert "TEST-" not in consent.value.message and "Nenhum dinheiro" in consent.value.message
        current = response(refreshed)
        assert current["unmatched"] == (2 if stale else 0)
        for name in ("receivable_centavos", "payable_centavos", "inflow_centavos", "outflow_centavos", "net_centavos"):
            assert current[name] == before[name]
        if stale:
            assert outcome["error"]["code"] == "CONFLICT"
            expect(field("cash-status")).to_contain_text("compare novamente")
        else:
            if interrupted:
                assert posted.value.request.post_data_buffer == lost[0][0]
                assert lost[0][2] == {"operation_id": body["operation_id"], "replayed": False}
            assert outcome == {"operation_id": body["operation_id"], "replayed": interrupted}
            expect(field("cash-status")).to_contain_text("Conferências registradas")
        expect(field("retry")).to_be_hidden()
        expect(lines).to_be_empty()
        expect(file).to_have_value("")
        assert all(r["reference"] not in page.url for r in selected)


def movement_review(page, field, dsn, base, headers, response, shots):
    """A closed account from a different month still needs statement review."""
    assert urlparse(dsn).path.startswith("/emp_web_browser_")
    print("Checking movement month, cross-month account, filters and navigation", flush=True)
    org = base.split("/")[-3]
    entry = str(uuid.uuid4())
    client = page.context.request
    sale = client.post(base + "entries/post", headers=headers, max_redirects=0, data={
        "schema_version": 1, "operation_id": entry, "kind": "SERVICE", "amount_centavos": 8350})
    assert sale.status == 200
    # Seed a previous reporting month only in the disposable database. The
    # API deliberately does not allow clients to change a posting date.
    with psycopg.connect(dsn) as db:
        db.execute("SELECT set_config('anpfuel.org_id',%s,true)", (org,))
        origin_day = db.execute("""UPDATE org_fiscal_entries SET
            recorded_at = (date_trunc('month',reporting_day::timestamp)-interval '15 days') AT TIME ZONE reporting_zone,
            reporting_day = (date_trunc('month',reporting_day::timestamp)-interval '15 days')::date
            WHERE org_id=%s AND operation_id=%s RETURNING reporting_day""", (org, entry)).fetchone()[0]
    operation = str(uuid.uuid4())
    ref = "TEST-" + secrets.token_hex(8).upper()
    posted = client.post(base + "cash/record", headers=headers, max_redirects=0, data={
        "schema_version": 1, "operation_id": operation, "entry_id": entry, "revision": 1,
        "kind": "SETTLE", "amount_centavos": 8350, "method": "PIX", "reference": ref})
    assert posted.status == 200
    with psycopg.connect(dsn) as db:
        db.execute("SELECT set_config('anpfuel.org_id',%s,true)", (org,))
        day = db.execute("SELECT reporting_day FROM org_fiscal_cash WHERE org_id=%s AND operation_id=%s",
                         (org, operation)).fetchone()[0]
    month = day.strftime("%Y-%m")
    assert origin_day.strftime("%Y-%m") != month
    field("cash-back").click()
    field("cash-month").fill(month)
    with page.expect_response(base + "cash/read") as previous:
        field("cash-load").click()
    totals = response(previous)
    assert all(row["entry_id"] != entry for row in totals["items"]) and totals["unmatched"] == 0
    field("cash-view").select_option("MOVEMENTS")
    field("cash-month").fill(month)

    def load(query, button="cash-load"):
        with page.expect_response(base + "cash/movements") as read:
            field(button).click()
        assert read.value.request.post_data_json == {"month": month, **query}
        data = response(read)
        expect(field("movements-items").get_by_role("button")).to_have_count(len(data["items"]))
        assert "TEST-" not in field("movements").inner_text()
        return data

    rows = load({})
    for key in ("inflow_centavos", "outflow_centavos", "net_centavos"):
        assert rows[key] == totals[key]
    assert rows["unmatched"] == 1 and all(item["event"]["kind"] != "MATCH" for item in rows["items"])
    assert rows["items"][0]["entry_id"] == entry
    if shots:
        from fiscal_review import capture
        capture(page, shots, "cash", "movimentos")
    viewport_checks(page, "fiscal", None)
    page.emulate_media(media="print")
    expect(field("movements")).to_be_hidden()
    page.emulate_media(media="screen")
    field("movement-status").select_option("PENDING")
    field("movement-method").select_option("PIX")
    field("movement-direction").select_option("IN")
    query = {"status": "PENDING", "method": "PIX", "direction": "IN"}
    filtered = load(query)
    assert filtered["net_centavos"] == "8350" and len(filtered["items"]) == 1
    row = filtered["items"][0]
    assert row["origin_day"] == origin_day.isoformat() and row["reporting_day"] == day.isoformat()
    assert row["event"]["operation_id"] == operation
    with page.expect_response(base + "cash/history") as opened:
        field("movements-items").get_by_role("button").click()
    current = response(opened)["item"]
    assert current["entry_id"] == entry and current["state"] == "SETTLED" and current["unmatched"] == 1
    expect(field("cash-events")).to_contain_text("Conferir no extrato")
    field("cash-back").click()
    expect(field("movements-title")).to_be_focused()
    assert load(query, "movements-refresh") == filtered
    # Confirm against the same account and prove that only the pending
    # selection changes. No MATCH amount may enter the unfiltered flow.
    field("movements-items").get_by_role("button").click()
    field("cash-events").get_by_role("button", name="Conferir no extrato").click()
    field("cash-check-amount").fill("83,50")
    field("cash-direction").select_option("IN")
    field("cash-check-reference").fill(ref)
    with (
        page.expect_response(base + "cash/record") as matched,
        page.expect_response(base + "cash/movements") as updated,
        page.expect_response(base + "cash/history") as detail,
    ):
        field("cash-match").click()
    assert response(matched)["replayed"] is False
    assert matched.value.request.post_data_json["original_id"] == operation
    assert updated.value.request.post_data_json == {"month": month, **query}
    cleared = response(updated)
    assert cleared["unmatched"] == 0 and cleared["items"] == [] and cleared["net_centavos"] == "0"
    assert response(detail)["item"]["unmatched"] == 0
    expect(field("cash-events")).to_contain_text("Conferido manualmente")
    field("cash-back").click()
    expect(field("movements-items")).to_contain_text("Nenhum movimento com esses filtros")
    for key in ("movement-method", "movement-status", "movement-direction"):
        field(key).select_option("")
    after = load({})
    assert after["unmatched"] == 0 and after["items"][0]["event"]["matched"] is True
    for key in ("inflow_centavos", "outflow_centavos", "net_centavos"):
        assert after[key] == rows[key]
    assert page.evaluate("localStorage.length + sessionStorage.length") == 0


def exercise(page, origin, dsn, shots=None, drop_ack=False):
    base, headers = setup(page, origin, dsn)

    def field(key):
        return page.locator("#fiscal-" + key)

    def response(observed, status=200):
        r = observed.value
        assert r.status == status and r.request.method == "POST" and r.headers.get("cache-control") == "no-store"
        assert "reference" not in answer_text(r) and "digest" not in answer_text(r)
        return answer_json(r)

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
    page.emulate_media(media="print")
    expect(field("cash-payment")).to_be_hidden()
    page.emulate_media(media="screen")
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
    page.emulate_media(media="print")
    expect(field("cash-check")).to_be_hidden()
    page.emulate_media(media="screen")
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
    first_payment, last_payment, refund = reference(), reference(), reference()
    other = page.context.request.post(base + "cash/record", headers=headers, max_redirects=0, data={
        "schema_version": 1, "operation_id": str(uuid.uuid4()), "entry_id": service["operation_id"],
        "revision": 4, "kind": "SETTLE", "amount_centavos": 10000, "method": "PIX", "reference": first_payment})
    assert other.status == 200
    with page.expect_response(base + "cash/record") as attempt:
        field("cash-post").click()
    assert response(attempt, 409)["error"]["code"] == "CONFLICT"
    expect(field("status")).to_contain_text("Atualize")
    expect(field("retry")).to_be_hidden()
    refresh()
    totals, history = cash(service)
    assert totals["receivable_centavos"] == "2000" and history["item"]["revision"] == 5
    fill("20,00", last_payment)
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
    expect(field("cash-notice")).to_contain_text("O lançamento foi corrigido")
    fill("120,00", refund)
    totals, history = record(field("cash-post"), "REFUND", 7)
    assert history["item"]["state"] == "CANCELLED" and totals["payable_centavos"] == "0"
    assert history["events"][0]["direction"] == "OUT"
    # Avoid assuming every event belongs to the same month at local midnight.
    if len({datetime.fromisoformat(e["recorded_at"].replace("Z", "+00:00")).astimezone(ZoneInfo(ZONE)).strftime("%Y-%m")
            for e in history["events"] + [expense, service]} | {totals["month"]}) == 1:
        assert (totals["inflow_centavos"], totals["outflow_centavos"], totals["net_centavos"]) == ("14500", "18500", "-4000")
    print("Checking private statement batches, stale review and atomic matching", flush=True)
    batch_review(page, field, base, headers, response, totals, [
        (first_payment, "IN", 10000), (last_payment, "IN", 2000), (outgoing, "OUT", 4000), (refund, "OUT", 12000)], shots, drop_ack)
    totals, history = cash(service)
    assert history["item"]["revision"] == 11 and history["item"]["unmatched"] == 0
    assert all(e["matched"] for e in history["events"] if e["kind"] in ("SETTLE", "REFUND") and not e["reversed"])
    assert page.evaluate("localStorage.length + sessionStorage.length") == 0

    movement_review(page, field, dsn, base, headers, response, shots)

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
            "--disable-background-networking", "--no-proxy-server", "--lang=pt-BR",
            "--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE localhost, EXCLUDE 127.0.0.1"])
        try:
            context = browser.new_context(ignore_https_errors=True, service_workers="block", locale="pt-BR")
            errors = []

            def restrict(route):
                if route.request.url.startswith(origin + "/") and "TEST-" not in route.request.url:
                    let_through(route)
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
    parser.add_argument("--screenshots", type=Path)
    parser.add_argument("--drop-ack", action="store_true", help="Lose the HTTP reply after a real local batch commit")
    args = parser.parse_args()
    if not __debug__ or EXPORT_STORAGE or any(key.startswith(("ANPFUEL_", "STRIPE_", "FISCAL_")) and key != "ANPFUEL_TEST_DATABASE_URL"
                                             or key in {"PWDEBUG", "DEBUG", "PGHOSTADDR", "PGSERVICE", "PGSERVICEFILE"} for key in os.environ):
        raise SystemExit("Require a clean local environment, assertions enabled, tracing and services disabled")
    os.environ.update(GOPROXY="off", GOFLAGS="-p=2", GOMAXPROCS="2")
    with disposable_database() as dsn:
        run(dsn, lambda host, db: checks(host, db, "chrome" if args.chrome else None,
                                       lambda page, origin, target: exercise(page, origin, target, args.screenshots, args.drop_ack)))
    print("PASS: Fiscal cash, real local Chrome, Go, PostGIS, partial settlement, CSV, manual and batch matches, reversal, conflict, refund, cross-month movements and delegation denial")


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
