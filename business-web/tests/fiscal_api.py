#!/usr/bin/env python3
"""Exercise Fiscal through Chrome, the real Go API and one disposable PostGIS database.

Build business-web first, then supply the explicit disposable loopback
ANPFUEL_TEST_DATABASE_URL required by browser.py. No provider credentials,
external browser requests, mocked responses or pre-existing businesses.
"""
import argparse
import re
import secrets
import uuid
from datetime import datetime
from zoneinfo import ZoneInfo

from playwright.sync_api import expect, sync_playwright

from browser import (EXPORT_STORAGE, ROOT, disposable_database, enable_test_operator_capability,
                     run, synthetic_client)
from panels import open_section

ZONE = "America/Cuiaba"


def setup(page, origin, dsn, *, return_key=False):
    """Use the standard owner onboarding APIs and an explicit local operator grant."""
    client = page.context.request
    created = client.post(origin + "/v1/accounts/keys", data={"username": "fiscal" + secrets.token_hex(6)},
                          headers=synthetic_client(), max_redirects=0)
    assert created.status == 201, "Synthetic owner creation failed"
    page.goto(origin + "/empresas/")
    expect(page.locator("#login-button")).to_be_enabled()
    page.locator("#account-key").fill(created.json()["account_key"])
    with page.expect_response(origin + "/v1/org-access/session/login") as login:
        page.locator("#login-button").click()
    assert login.value.status == 200, "Owner sign-in failed"
    headers = {"Origin": origin, "X-CSRF": login.value.json()["csrf_token"]}
    expect(page.locator("#page-title")).to_have_text("Nenhuma empresa por aqui ainda")
    source = (ROOT / "backend/internal/modules/organization/domain/onboarding.go").read_text()
    terms = {name.lower(): re.search(r'SyntheticTerms' + name + r' = "([^"]+)"', source)[1]
             for name in ("Version", "Digest")}
    company = client.post(origin + "/v1/org-access/organizations/create", headers=headers, max_redirects=0, data={
        "schema_version": 1, "operation_id": str(uuid.uuid4()), "name": "Fiscal sintética " + secrets.token_hex(3),
        "time_zone": ZONE, "kinds": ["OTHER"], "unit_name": "Unidade de teste",
        "terms": {**terms, "accepted": True}})
    assert company.status == 201, f"Company creation failed (HTTP {company.status})"
    org = company.json()["organization_id"]
    enable_test_operator_capability(dsn, org)
    base = origin + "/v1/orgs/" + org + "/"
    activated = client.post(base + "organization/activate", headers=headers, max_redirects=0, data={
        "schema_version": 1, "operation_id": str(uuid.uuid4()), "revision": company.json()["revision"]})
    assert activated.status == 200, f"Company activation failed (HTTP {activated.status})"
    page.locator("#retry-button").click()
    expect(page.locator("#page-title")).to_have_text("Escolha sua empresa")
    page.locator("#organization-select").select_option(org)
    page.locator("#organization-open").click()
    open_section(page, "fiscal")
    # A full checkout navigation loses the in-memory company session.
    if return_key:
        return base + "fiscal/", created.json()["account_key"]
    return base + "fiscal/", headers


def exercise(page, base, headers):
    def field(key):
        return page.locator("#fiscal-" + key)

    def response(observed, expected=200):
        req = observed.value
        assert req.status == expected, f"Fiscal {req.url.split('/')[-2]} returned HTTP {req.status}"
        assert req.request.method == "POST" and req.headers.get("cache-control") == "no-store"
        return req.json()

    def overview():
        with page.expect_response(base + "overview/read") as read:
            field("load").click()
        data = response(read)
        expect(field("status")).to_have_text("Dados atualizados.")
        return data

    def submit(action, endpoint):
        with page.expect_response(base + "overview/read") as read:
            with page.expect_response(base + endpoint) as posted:
                field(action).click()
            result = response(posted)
            assert result["replayed"] is False
        data = response(read)
        expect(field("panel")).to_have_attribute("aria-busy", "false")
        return result["operation_id"], data

    def record(kind, amount, quantity=None):
        field("kind").select_option(kind)
        if quantity is not None:
            field("sku").fill("FILTRO-01")
            expect(field("unit")).to_have_value("UN")
            field("quantity").fill(quantity)
        else:
            expect(field("sku")).to_be_hidden()
        field("amount").fill(amount)
        return submit("post", "entries/post")

    initial = overview()
    assert initial["items"] == initial["entries"] == initial["drafts"] == []
    assert initial["billing"]["state"] == "DISABLED" and not initial["billing"]["sales"]
    expect(field("beta")).to_contain_text("Sorriso")
    purchase, data = record("PURCHASE", "100,01", "2")
    assert data["items"][0]["revision"] == 1
    assert data["items"][0]["value_centavos"] == 10001
    assert data["entries"][0]["expense_centavos"] == 0
    sale, data = record("SALE", "75,00", "1")
    assert data["items"] == [dict(sku="FILTRO-01", unit="UN", quantity_milli=1000, value_centavos=5000, revision=2)]
    expect(field("summary")).to_contain_text("Margem bruta de mercadoriasR$ 24,99")
    service, data = record("SERVICE", "165,00")
    assert data["items"][0]["quantity_milli"] == 1000
    expect(field("summary")).to_contain_text("Receita de serviçosR$ 165,00")
    field("documents").locator("summary").click()
    field("sale").select_option(service)
    expect(field("model").locator("option")).to_have_count(2)
    field("model").select_option("NFSE")
    draft, data = submit("draft", "drafts/create")
    expect(field("drafts")).to_contain_text("NFS-e · serviços · SEM VALOR FISCAL")
    expense, data = record("EXPENSE", "10,15")
    expected = {purchase: (0, 0, 0), sale: (7500, 5001, 0), service: (16500, 0, 0), expense: (0, 0, 1015)}
    assert len(expected) == 4
    expect(field("summary")).to_contain_text("DespesasR$ 10,15")

    # Re-read the durable API state. A local paint alone cannot prove posting.
    stored = overview()
    assert len(stored["entries"]) == 4 and len(stored["drafts"]) == 1
    assert stored["items"] == data["items"] and stored["items"][0]["value_centavos"] == 5000
    doc = stored["drafts"][0]
    assert (doc["operation_id"], doc["sale_id"], doc["model"]) == (draft, service, "NFSE")
    assert {e["operation_id"]: (e["revenue_centavos"], e["cost_centavos"], e["expense_centavos"])
            for e in stored["entries"]} == expected

    # Choose the company's month, even if the browser clock is in another zone
    # or the test crossed midnight at a monthly boundary.
    def month_of(entry):
        instant = datetime.fromisoformat(entry["recorded_at"].replace("Z", "+00:00"))
        return instant.astimezone(ZoneInfo(ZONE)).strftime("%Y-%m")

    month = month_of(doc)
    lines = [e for e in stored["entries"] if month_of(e) == month]
    revenue, cost, expenses = (sum(expected[e["operation_id"]][n] for e in lines) for n in range(3))
    field("monthly").locator("summary").click()
    field("month").fill(month)
    with page.expect_response(base + "report/read") as read:
        field("report-load").click()
    report = response(read)
    assert report == dict(month=month, revenue_centavos=str(revenue), cost_centavos=str(cost),
                          expense_centavos=str(expenses), adjustment_centavos="0",
                          result_centavos=str(revenue - cost - expenses), entries=len(lines),
                          sales=sum(e["kind"] in ("SALE", "SERVICE") for e in lines), open_drafts=1)
    expect(field("report-values")).to_contain_text("Rascunhos criados no mês ainda em aberto1")
    if len(lines) == 4:
        expect(field("report-values")).to_contain_text("Resultado gerencial após ajustesR$ 179,84")

    # A rejected oversale must leave every posting and draft intact.
    field("kind").select_option("SALE")
    field("sku").fill("FILTRO-01")
    field("quantity").fill("2")
    field("amount").fill("30,00")
    with page.expect_response(base + "entries/post") as attempted:
        field("post").click()
    response(attempted, 409)
    expect(field("panel")).to_have_attribute("aria-busy", "false")
    assert overview() == stored, "Refused sale changed the ledger"

    # Another write during a physical count must not be silently overwritten.
    field("kind").select_option("COUNT")
    field("sku").fill("FILTRO-01")
    field("quantity").fill("0")
    expect(field("available")).to_contain_text("revisão 2")
    parallel = page.context.request.post(base + "entries/post", headers=headers, max_redirects=0, data={
        "schema_version": 1, "operation_id": str(uuid.uuid4()), "kind": "PURCHASE", "sku": "FILTRO-01",
        "unit": "UN", "quantity_milli": 1000, "amount_centavos": 5000})
    assert parallel.status == 200
    with page.expect_response(base + "entries/post") as stale, page.expect_event("dialog") as prompt:
        field("post").click()
    assert "revisão 2" in prompt.value.message and "Saldo consultado" in prompt.value.message
    assert response(stale, 409)["error"]["code"] == "CONFLICT"
    assert stale.value.request.post_data_json["expected_revision"] == 2
    expect(field("status")).to_contain_text("Atualize")
    expect(field("retry")).to_be_hidden()
    expect(field("create")).to_be_hidden()
    fresh = overview()
    assert fresh["items"] == [dict(sku="FILTRO-01", unit="UN", quantity_milli=2000, value_centavos=10000, revision=3)]
    assert len(fresh["entries"]) == 5
    count, after = record("COUNT", "", "1")
    assert after["items"] == [dict(sku="FILTRO-01", unit="UN", quantity_milli=1000, value_centavos=5000, revision=4)]
    assert after["entries"][0]["operation_id"] == count and after["entries"][0]["adjustment_centavos"] == -5000

    field("kind").select_option("COUNT")
    field("sku").fill("FILTRO-02")
    field("quantity").fill("3")
    field("amount").fill("18,00")
    field("initial").check()
    _, first = submit("post", "entries/post")
    assert dict(sku="FILTRO-02", unit="UN", quantity_milli=3000, value_centavos=1800, revision=1) in first["items"]


def checks(origin, dsn, channel):
    with sync_playwright() as playwright:
        browser = playwright.chromium.launch(channel=channel, headless=True, args=[
            "--disable-background-networking", "--no-proxy-server",
            "--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE localhost, EXCLUDE 127.0.0.1"])
        try:
            context = browser.new_context(ignore_https_errors=True, service_workers="block", locale="pt-BR",
                                          timezone_id="America/Sao_Paulo")
            errors = []

            def local_only(route):
                if route.request.url.startswith(origin + "/"):
                    route.continue_()
                else:
                    errors.append("external request blocked")
                    route.abort()

            context.route("**/*", local_only)
            page = context.new_page()
            page.on("pageerror", lambda _: errors.append("page script error"))
            page.on("requestfailed", lambda req: errors.append("failed script request") if req.resource_type == "script" else None)
            page.on("dialog", lambda d: d.accept())
            expect.set_options(timeout=20_000)
            try:
                exercise(page, *setup(page, origin, dsn))
            finally:
                assert not errors, errors
            context.close()
        finally:
            browser.close()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--chrome", action="store_true", help="Use an installed Chrome instead of Playwright Chromium")
    args = parser.parse_args()
    if EXPORT_STORAGE:
        raise SystemExit("Disable EMP_EXPORT_BROWSER for the local Fiscal test")
    with disposable_database() as dsn:
        run(dsn, lambda origin, db: checks(origin, db, "chrome" if args.chrome else None))
    print("PASS: local Chrome, Go API, disposable PostGIS, inventory, stale and initial counts, service draft, expense, monthly result and rollback")


if __name__ == "__main__":
    main()
