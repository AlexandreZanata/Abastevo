"""B-BR-FIS-005 / BUC-FIS-SUBSCRIBE through the local company browser and Go API.

Build business-web and supply browser.py's disposable loopback PostgreSQL
URL. Run with --chrome for installed Chrome. This test exercises the actual
webhook endpoint using signed, synthetic sandbox data. No Stripe account,
listener, provider connection or external payment is involved.
"""
import argparse
import base64
import hashlib
import hmac
import json
import os
import re
import secrets
import subprocess
import sys
import tempfile
import time
import uuid
from pathlib import Path

from browser import EXPORT_STORAGE, answer_json, capture_panel_login, disposable_database, let_through, run
from fiscal_api import setup
from panels import open_section
from playwright.sync_api import expect, sync_playwright

# Match the pinned Go SDK and the endpoint version in infra/stripe/revendas.py.
API_VERSION = "2026-09-30.endive"
PREFIX = "ANPFUEL_FISCAL_"
AMOUNT = 29990
NO_ACTIVITY = {"since": 0, "replays": 0, "refusals": 0, "quota_exceeded": 0, "rate_limited": 0}
SCOPE_LABELS = {
    "ledger.read": "Consultar lançamentos, estoque e relatórios",
    "ledger.write": "Registrar lançamentos e criar rascunhos",
    "cash.read": "Consultar contas e histórico de caixa",
    "cash.write": "Registrar baixas, devoluções, estornos e conferências",
    "schedule.read": "Consultar agenda, parcelas e saldos das contas",
    "schedule.write": "Criar, substituir e remover planos de vencimento",
}


def openssl(*command, **options):
    return subprocess.run(["openssl", *command], check=True, capture_output=True, timeout=30, **options).stdout


def key_pair():
    """An Ed25519 private key and its 32 public bytes, which end the DER form."""
    private = openssl("genpkey", "-algorithm", "ed25519")
    return private, openssl("pkey", "-pubout", "-outform", "DER", input=private)[-32:]


def sign(private, message):
    # OpenSSL signs a whole file. The key goes through the pipe, never to a file.
    with tempfile.NamedTemporaryFile() as file:
        file.write(message)
        file.flush()
        return openssl("pkeyutl", "-sign", "-rawin", "-inkey", "/dev/stdin", "-in", file.name, input=private)


def token(prefix):
    return prefix + secrets.token_hex(16)


def catalog():
    settings = {"MODE": "test", "SALES": "true", "LINK_POLICY": "single_use_v1", "WEBHOOK_SECRET": token("whsec_"),
                "PORTAL_URL": token("https://billing.stripe.com/p/login/test_")}
    for plan in ("STARTER", "BUSINESS", "SCALE"):
        settings[plan + "_PRICE_ID"] = token("price_")
        settings[plan + "_LINK_ID"] = token("plink_")
        settings[plan + "_LINK_URL"] = token("https://buy.stripe.com/test_")
    return {PREFIX + key: value for key, value in settings.items()}


def evidence(config, reference):
    """Create one synthetic monthly subscription with a linked payment and partial refund."""
    now = int(time.time())
    end = now + 30 * 86400
    customer, subscription, invoice, intent = token("cus_"), token("sub_"), token("in_"), token("pi_")
    price = config[PREFIX + "STARTER_PRICE_ID"]
    meta = {"app": "abastevo", "abastevo_billing_scope": "fiscal"}

    def event(kind, **obj):
        return {"id": token("evt_"), "object": "event", "api_version": API_VERSION, "type": kind, "created": now,
                    "pending_webhooks": 1, "livemode": False, "data": {"object": dict(obj, livemode=False, currency="brl")}}

    checkout = event("checkout.session.completed", object="checkout.session", id=token("cs_test_"),
                     customer=customer, subscription=subscription, invoice=invoice, client_reference_id=reference,
                     status="complete", mode="subscription", payment_status="paid", payment_method_types=["card"],
                     payment_link=config[PREFIX + "STARTER_LINK_ID"], amount_total=AMOUNT,
                     metadata=dict(meta, abastevo_fiscal_link_policy="single_use_v1", abastevo_fiscal_slot="starter_01"))
    item = {"subscription": subscription, "current_period_start": now, "current_period_end": end, "quantity": 1,
                "price": {"id": price, "unit_amount": AMOUNT, "currency": "brl",
                           "recurring": {"interval": "month", "interval_count": 1, "usage_type": "licensed"}}}
    sub = event("customer.subscription.created", object="subscription", id=subscription, customer=customer,
                collection_method="charge_automatically", status="active", latest_invoice=invoice,
                metadata=meta, items={"has_more": False, "data": [item]})
    line = {"currency": "brl", "quantity": 1, "amount": AMOUNT, "period": {"start": now, "end": end},
                "pricing": {"type": "price_details", "price_details": {"price": price}},
                "parent": {"type": "subscription_item_details",
                            "subscription_item_details": {"subscription": subscription, "proration": False}}}
    paid = event("invoice.paid", object="invoice", id=invoice, customer=customer,
                 collection_method="charge_automatically", billing_reason="subscription_create",
                 amount_due=AMOUNT, amount_paid=AMOUNT, amount_remaining=0, amount_paid_off_stripe=0,
                 status="paid", status_transitions={"paid_at": now}, lines={"has_more": False, "data": [line]},
                 parent={"type": "subscription_details",
                             "subscription_details": {"subscription": subscription, "metadata": meta}})
    payment = event("invoice_payment.paid", object="invoice_payment", id=token("inpay_"), invoice=invoice,
                    payment={"type": "payment_intent", "payment_intent": intent}, amount_paid=AMOUNT,
                    amount_requested=AMOUNT, is_default=True, status="paid")
    refund = event("charge.refunded", object="charge", id=token("ch_"), payment_intent=intent,
                   amount=AMOUNT, amount_refunded=500)
    return checkout, sub, paid, payment, refund


def deliver(client, secret, event, expected=200):
    """Sign the exact bytes sent, with a cookie-free client restricted to the loopback base."""
    payload = json.dumps(event, separators=(",", ":")).encode()
    stamp = str(int(time.time()))
    signature = hmac.digest(secret.encode(), stamp.encode() + b"." + payload, "sha256").hex()
    result = client.post("/v1/fiscal/webhook", data=payload, max_redirects=0, headers={
        "Content-Type": "application/json", "Stripe-Signature": f"t={stamp},v1={signature}"})
    assert result.status == expected and result.headers.get("cache-control") == "no-store"


def schedule_scopes(grant, refresh, entry_id):
    """BUC-FIS-TERMS / BUC-FIS-AGENDA. The prior ledger read consumed one call."""
    reference = {"entry_id": entry_id}
    undated = {"period": "UNDATED"}

    def plan():
        return dict(reference, schema_version=1, operation_id=str(uuid.uuid4()), revision=1, schedule_revision=0,
                    installments=[{"due_date": "2028-02-29", "amount_centavos": 2300}])

    def forbidden(machine, action, payload):
        result = machine("cash/" + action, payload)
        assert result.status == 403 and answer_json(result)["code"] == "FORBIDDEN"

    def allowed(machine, action, payload, used):
        result = machine("cash/" + action, payload)
        assert result.status == 200 and result.headers["x-fiscal-used"] == str(used)
        return answer_json(result)

    print("Checking that cash permissions grant no schedule access", flush=True)
    cash, _ = grant(["cash.read", "cash.write"], 1)
    forbidden(cash, "terms", reference)
    forbidden(cash, "agenda", undated)
    forbidden(cash, "schedule", plan())

    print("Checking schedule read access without cash or schedule write permission", flush=True)
    reader, _ = grant(["schedule.read"], 1)
    original = allowed(reader, "terms", reference, 2)
    assert original["installments"] == [] and original["schedule_revision"] == 0 and original["item"]["revision"] == 1
    assert allowed(reader, "agenda", undated, 3)["receivable_centavos"] == "2300"
    forbidden(reader, "schedule", plan())
    forbidden(reader, "read", {"month": "2026-12"})

    print("Checking schedule write access without permission to read balances", flush=True)
    writer, _ = grant(["schedule.write"], 3)
    forbidden(writer, "terms", reference)
    forbidden(writer, "agenda", undated)
    command = plan()
    assert allowed(writer, "schedule", command, 4) == {"operation_id": command["operation_id"], "replayed": False}
    updated = allowed(reader, "terms", reference, 5)
    assert updated["schedule_revision"] == 1 and updated["installments"][0]["due_date"] == "2028-02-29"
    assert allowed(reader, "agenda", {"period": "2028-02"}, 6)["receivable_centavos"] == "2300"

    print("Checking all six explicit scopes and no charge for rejected requests", flush=True)
    grant(list(SCOPE_LABELS), 6)
    assert len(refresh(6)["clients"]) == 4

    print("Checking free recoveries and a verified refusal against the same paid term", flush=True)
    for _ in range(2):
        assert allowed(writer, "schedule", command, 6) == {"operation_id": command["operation_id"], "replayed": True}
    refused = writer("cash/schedule", command)
    assert refused.status == 429 and answer_json(refused) == {"code": "RATE_LIMITED"}
    assert refused.headers["retry-after"] == "60" and "x-fiscal-used" not in refused.headers
    refresh(6, replays=2, limited=1)


def machine_access(page, origin, base, client, saved):
    """BUC-FIS-GRANT, BUC-FIS-CALL and BUC-FIS-METER on the same active test term."""
    org = str(uuid.UUID(base.split("/")[-3]))
    since = 0

    def encode(raw):
        return base64.urlsafe_b64encode(raw).rstrip(b"=").decode("ascii")

    def field(name):
        return page.locator("#fiscal-clients-" + name)

    def read(observed, used, replays=0, limited=0):
        nonlocal since
        response = observed.value
        assert response.status == 200 and response.headers.get("cache-control") == "no-store"
        assert response.request.post_data_json == {"include_activity": True}
        data = answer_json(response)
        assert data["enabled"] and data["plan"] == "STARTER"
        assert data["used"] == used and data["limit"] == 25000
        expect(field("usage")).to_have_attribute("value", str(used))
        expect(field("usage")).to_have_attribute("max", "25000")
        if used:
            if not since:
                since = data["activity"]["since"]
            assert data["term_start"] <= since < data["term_end"]
            expect(field("since")).to_contain_text("Contagem desde")
            expect(field("replays")).to_have_text(str(replays))
            expect(field("refusals")).to_have_text(str(limited))
            expect(field("rate-limited")).to_have_text(str(limited))
            expect(field("quota-exceeded")).to_have_text("0")
            expect(field("other-refusals")).to_have_text("0")
        else:
            expect(field("since")).to_contain_text("Ainda não há dados")
            expect(field("refusals")).to_have_count(0)
        assert data["activity"] == dict(NO_ACTIVITY, since=since, replays=replays, refusals=limited, rate_limited=limited)
        return data

    def refresh(used, replays=0, limited=0):
        with page.expect_response(base + "clients/list") as listed:
            field("load").click()
        return read(listed, used, replays, limited)

    def signed(client_id, private, action, payload):
        # The private signing key exists only in this independent test process.
        # This API request context has no owner cookies, CSRF or browser Origin.
        body = json.dumps(payload, separators=(",", ":")).encode()
        path = f"/v1/fiscal/organizations/{org}/{action}"
        stamp, request_id = str(int(time.time())), str(uuid.uuid4())
        preamble = f"abastevo-fiscal-v1\n{client_id}\n{stamp}\n{request_id}\nPOST\n{origin}\n{path}\n"
        signature = encode(sign(private, preamble.encode() + body))
        proof = f"Fiscal-Ed25519 {client_id}.{stamp}.{request_id}.{signature}"
        result = client.post(path, max_redirects=0, data=body,
                             headers={"Content-Type": "application/json", "Authorization": proof})
        assert result.url == origin + path
        assert result.headers.get("cache-control") == "private, no-store"
        return result

    def grant(scopes, used):
        private, public = key_pair()
        fingerprint = hashlib.sha256(public).hexdigest()
        field("key").fill("ed25519:" + encode(public))
        field("days").fill("30")
        expect(field("scopes").locator("input:checked")).to_have_count(0)
        for scope in scopes:
            field("scope-" + scope.replace(".", "-")).check()
        with page.expect_response(base + "clients/list") as listed:
            with page.expect_response(base + "clients/grant") as granted:
                with page.expect_event("dialog") as consent:
                    field("grant").click()
                assert fingerprint in consent.value.message
                for name, label in SCOPE_LABELS.items():
                    assert (label in consent.value.message) == (name in scopes)
            assert granted.value.status == 200 and not answer_json(granted.value)["replayed"]
        client_id = str(uuid.UUID(answer_json(granted.value)["operation_id"]))
        data = read(listed, used)
        row = next(row for row in data["clients"] if row["client_id"] == client_id)
        assert sorted(row["scopes"]) == sorted(scopes)
        assert row["fingerprint"] == fingerprint and "public_key" not in row
        expect(field("key")).to_have_value("")

        def machine(action, payload):
            return signed(client_id, private, action, payload)

        return machine, data

    print("Checking a public-key grant and the shared term allowance", flush=True)
    page.locator("#fiscal-clients > summary").click()
    assert not refresh(0)["clients"]
    machine, data = grant(["ledger.read"], 0)
    assert len(data["clients"]) == 1
    client_id, fingerprint = data["clients"][0]["client_id"], data["clients"][0]["fingerprint"]
    expect(field("id-1")).to_have_value(client_id)

    # Scope refusals are free. A successful page costs one shared call.
    denied = machine("cash/read", {"month": "2026-12"})
    assert denied.status == 403 and answer_json(denied)["code"] == "FORBIDDEN"
    refresh(0)
    response = machine("overview/read", {})
    assert response.status == 200 and response.headers["x-fiscal-used"] == "1"
    assert response.headers["x-fiscal-limit"] == "25000"
    assert response.headers["x-fiscal-term-end"] == str(data["term_end"])
    assert "billing" not in answer_json(response) and answer_json(response)["entries"] == saved
    assert refresh(1)["clients"] == data["clients"]

    print("Checking revocation and refusal without consuming another call", flush=True)
    with page.expect_response(base + "clients/list") as listed:
        with page.expect_response(base + "clients/revoke") as revoked:
            with page.expect_event("dialog") as consent:
                field("list").get_by_text("Revogar acesso").click()
            assert fingerprint in consent.value.message and client_id in consent.value.message
        assert revoked.value.status == 200 and not answer_json(revoked.value)["replayed"]
    assert not read(listed, 1)["clients"]
    expect(field("id-1")).to_have_count(0)
    refused = machine("overview/read", {})
    assert refused.status == 401 and answer_json(refused)["code"] == "UNAUTHORIZED"
    assert not refresh(1)["clients"]
    schedule_scopes(grant, refresh, saved[0]["operation_id"])


def inspect_resume(page, screenshots):
    """Check only the synthetic subscription panel. Keep session and company details out of captures."""
    panel = page.locator("#fiscal-billing").locator("..")
    original = page.viewport_size
    named = re.search(r"use “([^”]+)”", panel.get_by_text("Se já concluiu o teste").inner_text())[1]
    for width in (390, 1440):
        page.set_viewport_size({"width": width, "height": 920})
        # The hint names the button as it is on the screen now.
        expect(page.locator("#fiscal-load")).to_be_visible()
        expect(page.locator("#fiscal-load")).to_have_text(named)
        panel.evaluate("p => p.scrollIntoView({block: 'center'})")
        box = panel.bounding_box()
        assert box["x"] >= 0 and box["x"] + box["width"] <= width
        assert panel.evaluate("p => p.scrollWidth <= p.clientWidth")
        expect(panel.get_by_role("button", name="Retomar pagamento de teste")).to_be_visible()
        assert not panel.locator("a, input, textarea").count()
        # The two allowances never read as one phrase.
        calls = panel.get_by_text("25.000 chamadas assinadas da API por mês", exact=True).bounding_box()
        documents = panel.get_by_text("Até 100 documentos de teste por mês, sem valor fiscal", exact=True).bounding_box()
        assert documents["y"] >= calls["y"] + calls["height"] and documents["x"] == calls["x"]
        if screenshots:
            screenshots.mkdir(parents=True, exist_ok=True)
            panel.screenshot(path=screenshots / f"empresas-fiscal-pagamento-{width}.png", animations="disabled")
    page.set_viewport_size(original)


def exercise(page, origin, dsn, webhook, config, attempts, screenshots):
    def field(name):
        return page.locator("#fiscal-" + name)

    def overview(state, label, sales=False):
        with page.expect_response(base + "overview/read") as observed:
            field("load").click()
        response = observed.value
        assert response.status == 200 and response.headers.get("cache-control") == "no-store"
        data = answer_json(response)
        billing = data["billing"]
        assert billing["state"] == state and billing["sales"] is sales
        assert billing["can_write"] is (state == "ACTIVE")
        expect(field("status")).to_have_text("Dados atualizados.")
        expect(field("billing")).to_contain_text(label)
        expect(field("create")).to_be_visible(visible=state == "ACTIVE")
        expect(field("checkout-STARTER")).to_have_count(1 if sales else 0)
        if sales or state != "UNPAID":
            assert "resume_operation_id" not in billing
            expect(field("checkout-resume")).to_have_count(0)
        return data

    def denied():
        result = page.context.request.post(base + "entries/post", max_redirects=0, headers=headers, data={
            "schema_version": 1, "operation_id": str(uuid.uuid4()), "kind": "SERVICE", "amount_centavos": 2300})
        assert result.status == 403 and answer_json(result)["error"]["code"] == "ENTITLEMENT_REQUIRED"

    print("Checking owner checkout and blocked navigation", flush=True)
    base, owner_key = setup(page, origin, dsn, return_key=True)
    overview("UNPAID", "Sem assinatura ativa", sales=True)
    with (
        page.expect_event("requestfailed", predicate=lambda r: not r.url.startswith(origin + "/")),
        page.expect_response(base + "checkout/start") as checkout,
    ):
        field("checkout-STARTER").click()
    assert checkout.value.status == 200 and checkout.value.headers.get("cache-control") == "no-store"
    payload = checkout.value.request.post_data_json
    assert payload == {"schema_version": 1, "operation_id": str(uuid.UUID(payload["operation_id"])), "plan": "STARTER"}
    assert len(attempts) == 1 and attempts[0] == answer_json(checkout.value)["url"]
    match = re.fullmatch(re.escape(config[PREFIX + "STARTER_LINK_URL"]) + r"\?client_reference_id=(fiscal_[a-f0-9]{64})",
                         attempts[0])
    assert match

    # B-BR-FIS-040. Browser navigation discards the in-memory CSRF.
    # Only the initial owner may confirm the interrupted checkout again.
    def return_to_company():
        page.goto(origin + "/empresas/")
        expect(page.locator("#login-button")).to_be_enabled()
        page.locator("#account-key").fill(owner_key)
        headers = {"Origin": origin, "X-CSRF": capture_panel_login(page, page.locator("#login-button").click)}
        expect(page.locator("#page-title")).to_have_text("Escolha sua empresa")
        page.locator("#organization-select").select_option(base.split("/")[-3])
        page.locator("#organization-open").click()
        open_section(page, "fiscal")
        data = overview("UNPAID", "Somente consulta")
        assert not data["entries"] and data["billing"]["resume_operation_id"] == payload["operation_id"]
        assert "buy.stripe.com" not in json.dumps(data) and match[1] not in json.dumps(data)
        expect(field("checkout-resume")).to_be_visible()
        expect(field("checkout-BUSINESS")).to_have_count(0)
        expect(field("checkout-SCALE")).to_have_count(0)
        assert payload["operation_id"] not in page.locator("body").inner_text()
        return headers

    print("Checking an unpaid return and exact checkout recovery after fresh login", flush=True)
    headers = return_to_company()
    denied()
    assert len(attempts) == 1
    inspect_resume(page, screenshots)
    with (
        page.expect_event("requestfailed", predicate=lambda r: not r.url.startswith(origin + "/")),
        page.expect_response(base + "checkout/start") as resumed,
        page.expect_event("dialog") as confirmation,
    ):
        field("checkout-resume").click()
    assert "Starter" in confirmation.value.message and "299,90" in confirmation.value.message
    assert "25.000 chamadas assinadas da API por mês" in confirmation.value.message
    assert "Até 100 documentos de teste por mês, sem valor fiscal" in confirmation.value.message
    assert resumed.value.status == 200 and resumed.value.headers.get("cache-control") == "no-store"
    assert resumed.value.request.post_data_json == payload and answer_json(resumed.value)["url"] == attempts[0]
    assert attempts == [attempts[0], attempts[0]]
    headers = return_to_company()
    denied()

    print("Checking signed events, incomplete evidence and duplicate delivery", flush=True)
    secret = config[PREFIX + "WEBHOOK_SECRET"]
    session, sub, invoice, payment, refund = evidence(config, match[1])
    deliver(webhook, secret, session)
    # The owner is still looking at the old button in a second tab. The
    # authenticated checkout fact wins even before the invoice arrives.
    with (
        page.expect_response(base + "overview/read") as updated,
        page.expect_response(base + "checkout/start") as stale,
    ):
        field("checkout-resume").click()
    assert stale.value.status == 409 and answer_json(stale.value)["error"]["code"] == "CONFLICT"
    assert stale.value.request.post_data_json == payload
    assert updated.value.status == 200 and answer_json(updated.value)["billing"]["state"] == "REVIEW"
    expect(field("checkout-resume")).to_have_count(0)
    expect(field("billing")).to_contain_text("Assinatura em análise")
    assert len(attempts) == 2
    print("Stale recovery refused after signed completion. No third navigation.", flush=True)
    deliver(webhook, secret, sub)
    deliver(webhook, secret, invoice)
    deliver(webhook, token("whsec_"), payment, expected=400)
    overview("REVIEW", "Assinatura em análise")
    denied()
    deliver(webhook, secret, payment)
    deliver(webhook, secret, dict(payment, pending_webhooks=0))
    assert overview("ACTIVE", "Assinatura ativa")["billing"]["plan"] == "STARTER"
    expect(field("portal")).to_be_visible()

    print("Checking a service entry before refund and read-only history after refund", flush=True)
    field("kind").select_option("SERVICE")
    field("amount").fill("23,00")
    with (
        page.expect_response(base + "overview/read") as refreshed,
        page.expect_response(base + "entries/post") as posted,
    ):
        field("post").click()
    assert posted.value.status == 200 and answer_json(posted.value)["replayed"] is False
    saved = answer_json(refreshed.value)["entries"]
    assert len(saved) == 1 and saved[0]["operation_id"] == answer_json(posted.value)["operation_id"]
    assert saved[0]["kind"] == "SERVICE" and saved[0]["revenue_centavos"] == 2300
    expect(field("summary")).to_contain_text("Receita de serviçosR$ 23,00")
    # B-BR-FIS-246: the paid test term with no document yet.
    field("documents").locator("summary").first.click()
    with page.expect_response(base + "journal/read") as counted:
        field("journal-load").click()
    assert counted.value.status == 200 and counted.value.headers.get("cache-control") == "no-store"
    assert answer_json(counted.value)["term"]["limit"] == 100 and answer_json(counted.value)["goods"]["matched"] == 0
    expect(field("journal")).to_contain_text("0 de 100 documentos de teste")
    machine_access(page, origin, base, webhook, saved)
    legacy = page.context.request.post(base + "clients/list", headers=headers, data={}, max_redirects=0)
    assert legacy.status == 200 and set(answer_json(legacy)) == {"enabled", "plan", "term_start", "term_end", "limit", "used", "clients"}
    assert answer_json(legacy)["used"] == 6
    deliver(webhook, secret, refund)
    denied()
    assert overview("REVIEW", "Somente consulta")["entries"] == saved
    expect(field("summary")).to_contain_text("Receita de serviçosR$ 23,00")
    expect(field("clients-activity")).to_be_empty()
    expect(field("clients-list")).to_be_empty()
    with page.expect_response(base + "clients/list") as disabled:
        field("clients-load").click()
    assert disabled.value.status == 200 and disabled.value.request.post_data_json == {"include_activity": True}
    inactive = answer_json(disabled.value)
    assert not inactive["enabled"] and inactive["used"] == 0 and inactive["activity"] == NO_ACTIVITY
    expect(field("clients-limit")).to_contain_text("Sem assinatura ativa")
    expect(field("clients-activity")).to_be_empty()


def checks(origin, dsn, channel, config, screenshots):
    assert re.fullmatch(r"https://localhost:[0-9]+", origin)
    with sync_playwright() as playwright:
        browser = playwright.chromium.launch(channel=channel, headless=True, args=[
            "--disable-background-networking", "--no-proxy-server",
            "--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE localhost, EXCLUDE 127.0.0.1"])
        try:
            context = browser.new_context(ignore_https_errors=True, service_workers="block", locale="pt-BR")
            webhook = playwright.request.new_context(base_url=origin, ignore_https_errors=True)
            errors, attempts = [], []

            def local_only(route):
                request = route.request
                if request.url.startswith(origin + "/"):
                    let_through(route)
                    return
                if request.is_navigation_request() and request.method == "GET":
                    attempts.append(request.url)
                else:
                    errors.append("external request blocked")
                route.abort("aborted")

            context.route("**/*", local_only)
            page = context.new_page()
            page.on("pageerror", lambda _: errors.append("page script error"))
            page.on("dialog", lambda dialog: dialog.accept())
            expect.set_options(timeout=20_000)
            exercise(page, origin, dsn, webhook, config, attempts, screenshots)
            assert len(attempts) == 2 and attempts[0] == attempts[1] and not errors
            context.close()
            webhook.dispose()
        finally:
            browser.close()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--chrome", action="store_true")
    parser.add_argument("--screenshots", type=Path)
    args = parser.parse_args()
    if (not __debug__ or EXPORT_STORAGE or any(
            key.startswith(("ANPFUEL_", "STRIPE_", "FISCAL_")) and key != "ANPFUEL_TEST_DATABASE_URL"
            or key in {"PGHOSTADDR", "PGSERVICE", "PGSERVICEFILE", "PWDEBUG", "DEBUG"} for key in os.environ)):
        raise SystemExit("Use a clean test environment with assertions, no inherited services and no tracing")
    os.environ.update(GOPROXY="off", GOFLAGS="-p=2", GOMAXPROCS="2", NO_PROXY="localhost,127.0.0.1")
    config = catalog()
    with disposable_database() as dsn:
        run(dsn, lambda host, db: checks(host, db, "chrome" if args.chrome else None, config, args.screenshots), settings=config)
    print("PASS: local checkout, same owner recovery, unpaid return, signed activation, service, API grants, scopes, metering, recoveries, refusal, revocation and refund lock")


def private_failure(kind, _value, trace):
    # A browser error may contain a URL, credential or private company data.
    # Let the process fail, displaying only the class and our own line numbers.
    lines = []
    while trace:
        if trace.tb_frame.f_code.co_filename == __file__:
            lines.append(str(trace.tb_lineno))
        trace = trace.tb_next
    print(f"Fiscal billing check failed ({kind.__name__}, local lines {', '.join(lines)})", file=sys.stderr)


if __name__ == "__main__":
    sys.excepthook = private_failure
    main()
