#!/usr/bin/env python3
"""B-BR-FIS-005 / BUC-FIS-SUBSCRIBE through the local company browser and Go API.

Build business-web and supply browser.py's disposable loopback PostgreSQL
URL. Run with --chrome for installed Chrome. This test exercises the actual
webhook endpoint using signed, synthetic sandbox data. No Stripe account,
listener, provider connection or external payment is involved.
"""
import argparse
import hmac
import json
import os
import re
import secrets
import time
import uuid

from playwright.sync_api import expect, sync_playwright

from browser import EXPORT_STORAGE, disposable_database, run
from fiscal_api import setup
from panels import open_section

# Match the pinned Go SDK and the endpoint version in infra/stripe/revendas.py.
API_VERSION = "2026-09-30.endive"
PREFIX = "ANPFUEL_FISCAL_"
AMOUNT = 29990


def token(prefix):
    return prefix + secrets.token_hex(16)


def catalog():
    settings = {"MODE": "test", "SALES": "true", "WEBHOOK_SECRET": token("whsec_"),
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
    meta = dict(app="abastevo", abastevo_billing_scope="fiscal")

    def event(kind, **obj):
        return dict(id=token("evt_"), object="event", api_version=API_VERSION, type=kind, created=now,
                    pending_webhooks=1, livemode=False, data=dict(object=dict(obj, livemode=False, currency="brl")))

    checkout = event("checkout.session.completed", object="checkout.session", id=token("cs_test_"),
                     customer=customer, subscription=subscription, invoice=invoice, client_reference_id=reference,
                     status="complete", mode="subscription", payment_status="paid", payment_method_types=["card"],
                     payment_link=config[PREFIX + "STARTER_LINK_ID"], amount_total=AMOUNT, metadata=meta)
    item = dict(subscription=subscription, current_period_start=now, current_period_end=end, quantity=1,
                price=dict(id=price, unit_amount=AMOUNT, currency="brl",
                           recurring=dict(interval="month", interval_count=1, usage_type="licensed")))
    sub = event("customer.subscription.created", object="subscription", id=subscription, customer=customer,
                collection_method="charge_automatically", status="active", latest_invoice=invoice,
                metadata=meta, items=dict(has_more=False, data=[item]))
    line = dict(currency="brl", quantity=1, amount=AMOUNT, period=dict(start=now, end=end),
                pricing=dict(type="price_details", price_details=dict(price=price)),
                parent=dict(type="subscription_item_details",
                            subscription_item_details=dict(subscription=subscription, proration=False)))
    paid = event("invoice.paid", object="invoice", id=invoice, customer=customer,
                 collection_method="charge_automatically", billing_reason="subscription_create",
                 amount_due=AMOUNT, amount_paid=AMOUNT, amount_remaining=0, amount_paid_off_stripe=0,
                 status="paid", status_transitions=dict(paid_at=now), lines=dict(has_more=False, data=[line]),
                 parent=dict(type="subscription_details",
                             subscription_details=dict(subscription=subscription, metadata=meta)))
    payment = event("invoice_payment.paid", object="invoice_payment", id=token("inpay_"), invoice=invoice,
                    payment=dict(type="payment_intent", payment_intent=intent), amount_paid=AMOUNT,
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


def exercise(page, origin, dsn, webhook, config, attempts):
    def field(name):
        return page.locator("#fiscal-" + name)

    def overview(state, label, sales=False):
        with page.expect_response(base + "overview/read") as observed:
            field("load").click()
        response = observed.value
        assert response.status == 200 and response.headers.get("cache-control") == "no-store"
        data = response.json()
        billing = data["billing"]
        assert billing["state"] == state and billing["sales"] is sales
        assert billing["can_write"] is (state == "ACTIVE")
        expect(field("status")).to_have_text("Dados atualizados.")
        expect(field("billing")).to_contain_text(label)
        expect(field("create")).to_be_visible(visible=state == "ACTIVE")
        expect(field("checkout-STARTER")).to_have_count(1 if sales else 0)
        return data

    def denied():
        result = page.context.request.post(base + "entries/post", max_redirects=0, headers=headers, data={
            "schema_version": 1, "operation_id": str(uuid.uuid4()), "kind": "SERVICE", "amount_centavos": 2300})
        assert result.status == 403 and result.json()["error"]["code"] == "ENTITLEMENT_REQUIRED"

    print("Checking owner checkout and blocked navigation", flush=True)
    base, owner_key = setup(page, origin, dsn, return_key=True)
    overview("UNPAID", "Sem assinatura ativa", sales=True)
    with page.expect_event("requestfailed", predicate=lambda r: not r.url.startswith(origin + "/")):
        with page.expect_response(base + "checkout/start") as checkout:
            field("checkout-STARTER").click()
    assert checkout.value.status == 200 and checkout.value.headers.get("cache-control") == "no-store"
    payload = checkout.value.request.post_data_json
    assert payload == dict(schema_version=1, operation_id=str(uuid.UUID(payload["operation_id"])), plan="STARTER")
    assert len(attempts) == 1 and attempts[0] == checkout.value.json()["url"]
    match = re.fullmatch(re.escape(config[PREFIX + "STARTER_LINK_URL"]) + r"\?client_reference_id=(fiscal_[a-f0-9]{64})",
                         attempts[0])
    assert match

    # A fresh navigation to the company after the blocked checkout discards
    # the in-memory CSRF. The same owner must sign in and open the company again.
    print("Checking unpaid return after fresh login", flush=True)
    page.goto(origin + "/empresas/")
    expect(page.locator("#login-button")).to_be_enabled()
    page.locator("#account-key").fill(owner_key)
    with page.expect_response(origin + "/v1/org-access/session/login") as login:
        page.locator("#login-button").click()
    assert login.value.status == 200
    headers = {"Origin": origin, "X-CSRF": login.value.json()["csrf_token"]}
    expect(page.locator("#page-title")).to_have_text("Escolha sua empresa")
    page.locator("#organization-select").select_option(base.split("/")[-3])
    page.locator("#organization-open").click()
    open_section(page, "fiscal")
    assert not overview("UNPAID", "Somente consulta")["entries"]
    denied()

    print("Checking signed events, incomplete evidence and duplicate delivery", flush=True)
    secret = config[PREFIX + "WEBHOOK_SECRET"]
    session, sub, invoice, payment, refund = evidence(config, match[1])
    deliver(webhook, secret, session)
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
    with page.expect_response(base + "overview/read") as refreshed:
        with page.expect_response(base + "entries/post") as posted:
            field("post").click()
    assert posted.value.status == 200 and posted.value.json()["replayed"] is False
    saved = refreshed.value.json()["entries"]
    assert len(saved) == 1 and saved[0]["operation_id"] == posted.value.json()["operation_id"]
    assert saved[0]["kind"] == "SERVICE" and saved[0]["revenue_centavos"] == 2300
    expect(field("summary")).to_contain_text("Receita de serviçosR$ 23,00")
    deliver(webhook, secret, refund)
    denied()
    assert overview("REVIEW", "Somente consulta")["entries"] == saved
    expect(field("summary")).to_contain_text("Receita de serviçosR$ 23,00")


def checks(origin, dsn, channel, config):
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
                    route.continue_()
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
            exercise(page, origin, dsn, webhook, config, attempts)
            assert len(attempts) == 1 and not errors
            context.close()
            webhook.dispose()
        finally:
            browser.close()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--chrome", action="store_true")
    args = parser.parse_args()
    if (not __debug__ or EXPORT_STORAGE or any(
            key.startswith(("ANPFUEL_", "STRIPE_", "FISCAL_")) and key != "ANPFUEL_TEST_DATABASE_URL"
            or key in {"PGHOSTADDR", "PGSERVICE", "PGSERVICEFILE", "PWDEBUG", "DEBUG"} for key in os.environ)):
        raise SystemExit("Use a clean test environment with assertions, no inherited services and no tracing")
    os.environ.update(GOPROXY="off", GOFLAGS="-p=2", GOMAXPROCS="2", NO_PROXY="localhost,127.0.0.1")
    config = catalog()
    with disposable_database() as dsn:
        run(dsn, lambda host, db: checks(host, db, "chrome" if args.chrome else None, config), settings=config)
    print("PASS: local checkout, unpaid return, signed activation, service revenue and refund lock")


if __name__ == "__main__":
    try:
        main()
    except Exception as exc:
        # Browser exceptions can contain a URL, a credential or a rendered company name.
        trace = exc.__traceback__
        lines = []
        while trace:
            if trace.tb_frame.f_code.co_filename == __file__:
                lines.append(str(trace.tb_lineno))
            trace = trace.tb_next
        raise SystemExit(f"Fiscal billing check failed ({type(exc).__name__}, local lines {', '.join(lines)})") from None
