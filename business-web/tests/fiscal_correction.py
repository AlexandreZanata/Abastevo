"""Correct everyday Fiscal records in Chrome over the real local API and a disposable PostGIS."""
import argparse
import os
import uuid
from datetime import datetime, timedelta
from pathlib import Path
from zoneinfo import ZoneInfo

from browser import EXPORT_STORAGE, answer_json, answer_text, disposable_database, run
from fiscal_api import ZONE, setup
from fiscal_cash import checks
from fiscal_review import capture
from playwright.sync_api import expect


def exercise(page, origin, dsn, shots):
    base, headers = setup(page, origin, dsn)
    history = page.locator("#fiscal-history")

    def field(key):
        return page.locator("#fiscal-" + key)

    def post(kind, status=200, **fields):
        op = str(uuid.uuid4())
        body = dict(fields, kind=kind, operation_id=op, schema_version=1)
        r = page.context.request.post(base + "entries/post", headers=headers, data=body, max_redirects=0)
        assert r.status == status, answer_text(r)
        return op

    def refresh():
        with page.expect_response(base + "overview/read") as view:
            field("load").click()
        assert view.value.status == 200
        expect(field("panel")).to_have_attribute("aria-busy", "false")
        if not history.evaluate("host => host.open"):
            history.locator("summary").first.click()

    def fits(locator):
        for width in (360, 390, 1440):
            page.set_viewport_size({"width": width, "height": 900})
            assert locator.evaluate("c => c.scrollWidth <= c.clientWidth + 1")

    print("Correcting a purchase after a sale", flush=True)
    sku = "FILTRO-AR-01"
    buy = post("PURCHASE", sku=sku, unit="UN", quantity_milli=100000, amount_centavos=10000)
    post("SALE", sku=sku, unit="UN", quantity_milli=40000, amount_centavos=9000)
    refresh()
    row = field("entries").locator("li", has_text=buy)
    form = field("correction")
    expect(form).to_be_hidden()
    row.get_by_role("button", name="Corrigir compra").click()
    expect(field("correction-title")).to_be_focused()
    expect(field("correction-quantity")).to_have_value("100")
    expect(field("correction-amount")).to_have_value("100,00")
    fits(form)
    if shots:
        capture(page, shots, "correction", "correcao-compra")
    page.emulate_media(media="print")
    expect(form).to_be_hidden()
    page.emulate_media(media="screen")
    field("correction-cancel").click()
    expect(form).to_be_hidden()
    expect(row.get_by_role("button", name="Corrigir compra")).to_be_focused()
    row.get_by_role("button", name="Corrigir compra").click()
    field("correction-save").click()
    expect(field("status")).to_contain_text("Confira a quantidade")
    field("correction-amount").fill("10,00")
    with page.expect_response(base + "entries/post") as sent:
        field("correction-save").click()
    assert sent.value.status == 200
    body = sent.value.request.post_data_json
    assert body["corrects_id"] == buy and body["quantity_delta_milli"] == 0
    assert body["value_delta_centavos"] == -9000 and body["expected_revision"] == 2
    assert body["expected_acquired_quantity_milli"] == 100000 and body["expected_acquired_value_centavos"] == 10000
    expect(field("status")).to_contain_text("Lançamento registrado")
    expect(form).to_be_hidden()
    refresh()
    row = field("entries").locator("li", has_text="Compra corrigida para")
    expect(row).to_contain_text("10,00")
    expect(row.get_by_role("button", name="Estornar")).to_have_count(0)
    expect(field("entries").locator("li").first).to_contain_text("Correção de compra")
    expect(field("entries").locator("li").first).to_contain_text("36,00")
    fits(field("entries"))

    print("Recording again in another unit", flush=True)
    oil = "OLEO-15W40"
    wrong = post("PURCHASE", sku=oil, unit="UN", quantity_milli=20000, amount_centavos=60000)
    refresh()
    field("kind").select_option("PURCHASE")
    field("sku").fill(oil)
    expect(field("unit")).to_have_value("UN")
    expect(field("unit")).to_be_disabled()
    expect(field("unit-help")).to_be_hidden()
    post("REVERSAL", original_id=wrong)
    refresh()
    field("sku").fill("")
    field("sku").fill(oil)
    expect(field("unit")).to_be_enabled()
    expect(field("unit-help")).to_be_visible()
    fits(field("create"))
    field("unit").select_option("L")
    field("quantity").fill("20")
    field("amount").fill("600,00")
    with page.expect_response(base + "entries/post") as sent:
        field("post").click()
    assert sent.value.status == 200 and sent.value.request.post_data_json["unit"] == "L"
    expect(field("panel")).to_have_attribute("aria-busy", "false")
    inventory = field("inventory")
    if not inventory.evaluate("host => host.open"):
        inventory.locator("summary").first.click()
    with page.expect_response(base + "stock/history") as card:
        page.locator(f'#fiscal-items button[data-stock-sku="{oil}"]').click()
    assert card.value.status == 200
    rows = field("stock-card").locator("li")
    expect(rows).to_have_count(3)
    expect(rows.first).to_contain_text("20 L")
    expect(rows.last).to_contain_text("20 un")

    print("Counting an item that changed unit", flush=True)
    refresh()
    field("kind").select_option("COUNT")
    field("sku").fill(oil)
    with page.expect_response(base + "stock/read") as lookup:
        field("count-find").click()
    assert lookup.value.status == 200
    expect(field("quantity")).to_be_focused()
    expect(field("available")).to_contain_text("Saldo consultado")
    expect(field("help")).to_contain_text("último lançamento do produto")
    fits(field("create"))
    field("quantity").fill("20")
    today = datetime.now(ZoneInfo(ZONE))
    field("occurred").fill((today.replace(day=1) - timedelta(days=1)).strftime("%Y-%m-%d"))
    with page.expect_response(base + "entries/post") as sent:
        field("post").click()
    assert sent.value.status == 422 and sent.value.request.post_data_json["kind"] == "COUNT"
    expect(field("status")).to_contain_text("último lançamento do produto")

    print("Finding a forgotten sale after the count", flush=True)
    counted = post("COUNT", sku=oil, unit="L", quantity_milli=19000, expected_revision=3)
    refresh()
    field("kind").select_option("SALE")
    field("sku").fill(oil)
    field("quantity").fill("1.500")
    field("amount").fill("40")
    field("post").click()
    expect(field("status")).to_contain_text("omita os pontos de milhar")
    field("quantity").fill("1")
    field("occurred").fill((today.replace(day=1) - timedelta(days=1)).strftime("%Y-%m-%d"))
    with page.expect_response(base + "entries/post") as sent:
        field("post").click()
    assert sent.value.status == 422 and sent.value.request.post_data_json["quantity_milli"] == 1000
    expect(field("status")).to_contain_text("já inclui o que aconteceu antes")
    fits(field("status"))
    post("REVERSAL", original_id=counted)
    post("SALE", sku=oil, unit="L", quantity_milli=1000, amount_centavos=4000)

    print("Dividing one bank transaction between two accounts", flush=True)
    freight = post("EXPENSE", amount_centavos=3000)
    parts = post("EXPENSE", amount_centavos=5000)
    refresh()
    if not field("cash").evaluate("host => host.open"):
        field("cash").locator("summary").first.click()
    field("cash-month").fill(datetime.now(ZoneInfo(ZONE)).strftime("%Y-%m"))

    def account(entry, period=None):
        if period:
            field("cash-month").fill(period)
        with page.expect_response(base + "cash/read") as listed:
            field("cash-load").click()
        assert listed.value.status == 200
        page.wait_for_function("document.querySelector('#fiscal-panel').getAttribute('aria-busy') === 'false'")
        row = next(i for i, item in enumerate(answer_json(listed.value)["items"]) if item["entry_id"] == entry)
        with page.expect_response(base + "cash/history") as opened:
            field("cash-items").locator("li").nth(row).get_by_role("button").click()
        assert opened.value.status == 200
        expect(field("panel")).to_have_attribute("aria-busy", "false")

    def settle(amount, whole, reference="SYNTHETIC-5001"):
        field("cash-amount").fill(amount)
        field("cash-method").select_option("TRANSFER")
        field("cash-reference").fill(reference)
        field("cash-whole").fill(whole)
        with page.expect_response(base + "cash/record") as sent:
            field("cash-post").click()
        assert sent.value.status == 200
        expect(field("panel")).to_have_attribute("aria-busy", "false")
        return sent.value.request.post_data_json

    account(freight)
    expect(field("cash-notice")).to_contain_text("A data informada define o mês")
    fits(field("cash-payment"))
    if shots:
        capture(page, shots, "cash-payment", "transacao-dividida")
    assert settle("30,00", "80,00")["transaction_centavos"] == 8000
    expect(field("cash-events").locator("li")).to_contain_text("de uma transação de")
    fits(field("cash-events"))
    account(parts)
    settle("50,00", "80,00")
    field("cash-events").get_by_role("button", name="Conferir no extrato").click()
    field("cash-check-amount").fill("80,00")
    field("cash-direction").select_option("OUT")
    field("cash-check-reference").fill("SYNTHETIC-5001")
    with page.expect_response(base + "cash/record") as sent:
        field("cash-match").click()
    assert sent.value.status == 200 and sent.value.request.post_data_json["amount_centavos"] == 8000

    print("Starting with stock, debts and cash that already existed", flush=True)
    launch = field("create")

    def start(kind, **values):
        field("kind").select_option(kind)
        for name, value in values.items():
            control = field(name)
            control.select_option(value) if name == "unit" else control.fill(value)
        fits(launch)
        with page.expect_response(base + "entries/post") as sent:
            field("post").click()
        assert sent.value.status == 200
        expect(field("panel")).to_have_attribute("aria-busy", "false")
        return sent.value.request.post_data_json

    opened = start("OPENING", sku="JA-TINHA-01", unit="UN", quantity="10", amount="50")
    assert opened["quantity_milli"] == 10000 and opened["amount_centavos"] == 5000
    start("OPENING_PAYABLE", amount="12,34")
    expect(field("entries").locator("li").first).to_contain_text("Saldo anterior ao uso")
    if not field("cash").evaluate("host => host.open"):
        field("cash").locator("summary").first.click()
    field("cash-month").fill(datetime.now(ZoneInfo(ZONE)).strftime("%Y-%m"))
    with page.expect_response(base + "cash/read"):
        field("cash-load").click()
    field("cash-opening-amount").fill("1500,00")
    if shots:
        capture(page, shots, "cash-opening", "saldo-inicial")
    with page.expect_response(base + "entries/post") as sent:
        field("cash-opening-post").click()
    assert sent.value.status == 200 and sent.value.request.post_data_json["kind"] == "OPENING_CASH"
    expect(field("panel")).to_have_attribute("aria-busy", "false")
    if not field("cash").evaluate("host => host.open"):
        field("cash").locator("summary").first.click()
    with page.expect_response(base + "cash/read") as listed:
        field("cash-load").click()
    assert answer_json(listed.value)["balance"]["closing_centavos"] == "150000"
    expect(field("cash-balance")).to_contain_text("1.500,00")
    fits(field("cash-balance"))
    if shots:
        capture(page, shots, "cash-balance", "saldo-caixa")

    print("Recording last month in its own month", flush=True)
    month = datetime.now(ZoneInfo(ZONE)).replace(day=1)
    past = (month - timedelta(days=1)).strftime("%Y-%m-%d")
    dated = start("EXPENSE", amount="70", occurred=past)
    assert dated["occurred_on"] == past
    expect(field("entries").locator("li").first).to_contain_text("Aconteceu em " + "/".join(reversed(past.split("-"))))
    monthly = field("monthly")
    if not monthly.evaluate("host => host.open"):
        monthly.locator("summary").first.click()
    field("month").fill(past[:7])
    with page.expect_response(base + "report/read") as listed:
        field("report-load").click()
    assert answer_json(listed.value)["expense_centavos"] == "7000" and answer_json(listed.value)["entries"] == 1
    field("kind").select_option("EXPENSE")
    field("amount").fill("1")
    field("occurred").fill((month + timedelta(days=62)).strftime("%Y-%m-%d"))
    field("post").click()
    expect(field("occurred")).to_have_attribute("aria-invalid", "true")
    if shots:
        capture(page, shots, "create", "data-ocorrencia")
    field("occurred").fill("")
    account(dated["operation_id"], past[:7])
    field("cash-occurred").fill(past)
    paid = settle("70,00", "", "SYNTHETIC-5002")
    assert paid["occurred_on"] == past and "transaction_centavos" not in paid
    expect(field("cash-events").locator("li")).to_contain_text("/".join(reversed(past.split("-"))))
    field("cash-view").select_option("MOVEMENTS")
    field("cash-month").fill(past[:7])
    with page.expect_response(base + "cash/movements") as listed:
        field("cash-load").click()
    assert answer_json(listed.value)["items"][0]["event"]["occurred_on"] == past
    expect(field("movements-items").locator("li")).to_contain_text("Baixa em " + "/".join(reversed(past.split("-"))))

    print("Changing the model of a draft", flush=True)
    drafts = field("drafts")
    drafts_section = page.locator("details", has=drafts)
    sold = post("SALE", sku=sku, unit="UN", quantity_milli=1000, amount_centavos=500)
    first = str(uuid.uuid4())
    r = page.context.request.post(base + "drafts/create", headers=headers, max_redirects=0,
                                  data={"schema_version": 1, "operation_id": first, "sale_id": sold, "model": "55"})
    assert r.status == 200
    refresh()
    if not drafts_section.evaluate("host => host.open"):
        drafts_section.locator("summary").first.click()
    expect(drafts.locator("li")).to_contain_text("NF-e")
    fits(drafts)
    if shots:
        drafts.screenshot(path=shots / "empresas-fiscal-rascunho-troca.png")
    with page.expect_response(base + "drafts/create") as sent:
        drafts.get_by_role("button", name="Trocar para NFC-e").click()
    assert sent.value.status == 200
    body = sent.value.request.post_data_json
    assert body["replaces_id"] == first and body["model"] == "65" and body["sale_id"] == sold
    expect(field("panel")).to_have_attribute("aria-busy", "false")
    if not drafts_section.evaluate("host => host.open"):
        drafts_section.locator("summary").first.click()
    expect(drafts.locator("li")).to_have_count(1)
    expect(drafts.locator("li")).to_contain_text("NFC-e")
    expect(drafts.get_by_role("button", name="Trocar para NF-e")).to_be_visible()


    print("B-BR-FIS-275 to 277: partial customer and supplier returns", flush=True)
    code = "RETORNO-TESTE"
    purchase = post("PURCHASE", sku=code, unit="UN", quantity_milli=3000, amount_centavos=41)
    sale = post("SALE", sku=code, unit="UN", quantity_milli=3000, amount_centavos=100)
    refresh()
    today = datetime.now(ZoneInfo(ZONE)).date().isoformat()

    def give_back(source, units, revision, label=None):
        action = "Devolução do cliente" if source == sale else "Devolução ao fornecedor"
        if not history.evaluate("host => host.open"):
            history.locator("summary").first.click()
        button = field("entries").locator("li", has_text=source).get_by_role("button", name=action)
        button.click()
        expect(field("return-title")).to_be_focused()
        expect(field("return-facts")).to_contain_text(code)
        if label:
            field("return-cancel").click()
            expect(button).to_be_focused()
            button.click()
            field("return-quantity").fill("3,001")
            field("return-save").click()
            expect(field("status")).to_contain_text("quantidade restante")
        field("return-quantity").fill(str(units))
        field("return-occurred").fill(today)
        if label:
            fits(field("return"))
            page.emulate_media(media="print")
            expect(field("return")).to_be_hidden()
            page.emulate_media(media="screen")
            if shots:
                capture(page, shots, "return", label)
        with page.expect_response(base + "overview/read") as fresh, page.expect_response(base + "entries/post") as sent, page.expect_event("dialog") as consent:
            field("return-save").click()
        assert sent.value.status == fresh.value.status == 200
        assert code in consent.value.message and source in consent.value.message
        body = sent.value.request.post_data_json
        assert body == {"schema_version": 1, "operation_id": body["operation_id"], "corrects_id": source, "quantity_milli": units * 1000,
                        "expected_revision": revision, "occurred_on": today, "kind": "CUSTOMER_RETURN" if source == sale else "SUPPLIER_RETURN"}
        expect(field("panel")).to_have_attribute("aria-busy", "false")
        expect(field("return")).to_be_hidden()
        entries = {row["operation_id"]: row for row in answer_json(fresh.value)["entries"]}
        assert entries[source]["returned"] and "corrected" not in entries[source]
        return entries[body["operation_id"]], entries[source]

    for index, (revenue, cost, balance) in enumerate(((33, 14, 67), (34, 13, 33), (33, 14, 0))):
        movement, source = give_back(sale, 1, index + 2, "devolucao-cliente" if not index else None)
        assert movement["revenue_centavos"] == -revenue and movement["cost_centavos"] == -cost
        assert source["acquired_quantity_milli"] == (2 - index) * 1000 and source["acquired_value_centavos"] == balance
        expect(field("sale").locator(f'option[value="{sale}"]')).to_have_count(0)
    expect(field("entries").locator("li", has_text=sale).get_by_role("button")).to_have_count(0)
    post("PURCHASE", sku=code, unit="UN", quantity_milli=3000, amount_centavos=59)
    refresh()
    movement, source = give_back(purchase, 1, 6, "devolucao-fornecedor")
    assert (movement["value_delta_centavos"], movement["adjustment_centavos"], source["acquired_value_centavos"]) == (-17, -3, 27)
    expect(field("entries").locator("li").first).to_contain_text("Crédito do fornecedor")
    movement, source = give_back(purchase, 2, 7)
    assert (movement["value_delta_centavos"], movement["adjustment_centavos"]) == (-33, -6)
    assert source["acquired_quantity_milli"] == source["acquired_value_centavos"] == 0
    expect(field("entries").locator("li", has_text=purchase).get_by_role("button")).to_have_count(0)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--chrome", action="store_true")
    parser.add_argument("--screenshots", type=Path)
    args = parser.parse_args()
    if not __debug__ or EXPORT_STORAGE or any(
            key.startswith(("ANPFUEL_", "STRIPE_", "FISCAL_")) and key != "ANPFUEL_TEST_DATABASE_URL"
            or key in {"PWDEBUG", "DEBUG", "PGHOSTADDR", "PGSERVICE", "PGSERVICEFILE"} for key in os.environ):
        raise SystemExit("Require clean local settings, tracing off, disposable PostGIS and assertions enabled")
    os.environ.update(GOPROXY="off", GOFLAGS="-p=2", GOMAXPROCS="2")
    with disposable_database() as dsn:
        run(dsn, lambda host, db: checks(host, db, "chrome" if args.chrome else None,
                                       lambda page, origin, target: exercise(page, origin, target, args.screenshots)))
    print("PASS: everyday corrections on mobile and desktop")


if __name__ == "__main__":
    try:
        main()
    except Exception as exc:  # noqa: BLE001 - keep credentials and private responses out of diagnostics
        trace, lines = exc.__traceback__, []
        while trace:
            if trace.tb_frame.f_code.co_filename == __file__:
                lines.append(str(trace.tb_lineno))
            trace = trace.tb_next
        raise SystemExit(f"Correction check failed ({type(exc).__name__}, local lines {', '.join(lines)})") from None
