"""Run the Fiscal calendar and installment flow through Chrome, Go and disposable PostGIS."""
import argparse
import os
import secrets
import uuid

from browser import EXPORT_STORAGE, answer_json, answer_text, disposable_database, run
from fiscal_api import setup
from fiscal_cash import checks
from playwright.sync_api import expect


def exercise(page, origin, dsn):
    base, headers = setup(page, origin, dsn)

    def field(name):
        return page.locator("#fiscal-" + name)

    def response(result, status=200):
        reply = result.value
        assert reply.request.method == "POST" and reply.status == status
        assert reply.headers.get("cache-control") == "no-store"
        assert "reference" not in answer_text(reply) and "digest" not in answer_text(reply)
        return answer_json(reply)

    def overview():
        field("load").click()
        expect(field("status")).to_have_text("Dados atualizados.")

    def post(kind, amount):
        field("kind").select_option(kind)
        field("amount").fill(amount)
        with page.expect_response(base + "entries/post") as posted:
            field("post").click()
        expect(field("panel")).to_have_attribute("aria-busy", "false")
        return response(posted)["operation_id"]

    def agenda(period):
        if not field("cash").evaluate("box=>box.open"):
            page.locator("#fiscal-cash > summary").click()
        month = "-" in period
        field("cash-view").select_option("MONTH" if month else period)
        if month:
            field("cash-month").fill(period)
        else:
            expect(field("cash-month")).to_be_hidden()
        with page.expect_response(base + "cash/agenda") as listed:
            field("cash-load").click()
        data = response(listed)
        assert data["period"] == period
        expect(field("agenda")).to_be_visible()
        expect(field("panel")).to_have_attribute("aria-busy", "false")
        return data

    def account(entry):
        row = field("agenda-items").locator("li").filter(has_text=entry[-8:]).first
        with page.expect_response(base + "cash/history") as history, page.expect_response(base + "cash/terms") as terms:
            row.get_by_role("button").click()
        data = response(terms)
        assert data["item"]["entry_id"] == entry and data["item"] == response(history)["item"]
        expect(field("terms-title")).to_contain_text("revisão " + str(data["schedule_revision"]))
        return data

    def generate(first, count):
        field("terms-edit").click()
        field("schedule-first").fill(first)
        field("schedule-count").fill(str(count))
        field("schedule-generate").click()
        expect(field("schedule-difference")).to_contain_text("Total conferido")

    def change(button, revision, plan, action="schedule"):
        with (page.expect_response(base + "cash/agenda") as listed, page.expect_response(base + "cash/terms") as terms,
              page.expect_response(base + "cash/" + action) as command, page.expect_event("dialog") as consent):
            field(button).click()
        receipt = response(command)
        assert not receipt["replayed"]
        body = command.value.request.post_data_json
        assert body["entry_id"] == sale and body["revision"] == revision
        if action == "schedule":
            assert body["schedule_revision"] == plan and "Revisão do plano " + str(plan) in consent.value.message
        data = response(terms)
        assert data["item"]["revision"] == revision + int(action == "record")
        assert data["schedule_revision"] == plan + int(action == "schedule")
        expect(field("panel")).to_have_attribute("aria-busy", "false")
        expect(field("terms-title")).to_contain_text("revisão " + str(data["schedule_revision"]))
        return response(listed), data, body

    print("Checking undated balances and a leap-year plan for a synthetic service", flush=True)
    overview()
    sale = post("SERVICE", "100,00")
    post("EXPENSE", "19,50")
    balances = agenda("UNDATED")
    assert balances["receivable_centavos"] == "10000" and balances["payable_centavos"] == "1950"
    assert len(balances["items"]) == 2
    assert not account(sale)["installments"]
    generate("2020-01-31", 3)
    expect(field("schedule-date-2")).to_have_value("2020-02-29")
    expect(field("schedule-date-3")).to_have_value("2020-03-31")
    remaining, terms, submitted = change("schedule-save", 1, 0)
    assert remaining["receivable_centavos"] == "0" and remaining["payable_centavos"] == "1950"
    assert [row["amount_centavos"] for row in terms["installments"]] == [3334, 3333, 3333]
    repeated = page.context.request.post(base + "cash/schedule", max_redirects=0, headers=headers, data=submitted)
    assert repeated.status == 200 and answer_json(repeated)["replayed"]

    print("Checking an independently selected due month and earliest-first settlement", flush=True)
    assert agenda("2020-02")["receivable_centavos"] == "3333"
    assert account(sale)["schedule_revision"] == 1
    field("cash-amount").fill("40,00")
    field("cash-method").select_option("PIX")
    field("cash-reference").fill("TEST-" + secrets.token_hex(6).upper())
    remaining, terms, _ = change("cash-post", 1, 1, "record")
    assert remaining["receivable_centavos"] == "2667"
    assert [row["paid_centavos"] for row in terms["installments"]] == [3334, 666, 0]
    assert [row["state"] for row in terms["installments"]] == ["PAID", "OVERDUE", "OVERDUE"]
    expect(field("terms-lines")).to_contain_text("Saldo R$ 26,67")
    expect(field("cash-reference")).to_have_value("")
    overdue = agenda("OVERDUE")
    assert overdue["receivable_centavos"] == "6000" and len(overdue["items"]) == 2
    account(sale)

    print("Checking edited dates, reallocation, removal and stale plan refusal", flush=True)
    generate("2020-05-31", 2)
    field("schedule-date-2").fill("2020-07-01")
    field("schedule-amount-1").fill("55,00")
    field("schedule-amount-2").fill("45,00")
    _, terms, _ = change("schedule-save", 2, 1)
    assert [row["balance_centavos"] for row in terms["installments"]] == [1500, 4500]
    assert terms["installments"][1]["due_date"] == "2020-07-01"
    remaining, terms, removed = change("terms-remove", 2, 2)
    assert remaining["receivable_centavos"] == "0" and not removed["installments"] and not terms["installments"]
    assert agenda("UNDATED")["receivable_centavos"] == "6000"
    account(sale)
    generate("2020-11-01", 1)
    competing = page.context.request.post(base + "cash/schedule", headers=headers, max_redirects=0, data={
        "schema_version": 1, "entry_id": sale, "operation_id": str(uuid.uuid4()), "revision": 2, "schedule_revision": 3,
        "installments": [{"due_date": "2020-11-02", "amount_centavos": 10000}]})
    assert competing.status == 200
    with page.expect_response(base + "cash/schedule") as refused:
        field("schedule-save").click()
    assert response(refused, 409)["error"]["code"] == "CONFLICT"
    expect(field("status")).to_contain_text("Atualize")
    expect(field("retry")).to_be_hidden()
    expect(field("schedule-date-1")).to_have_count(0)
    overview()
    assert agenda("2020-11")["items"][0]["due_date"] == "2020-11-02"
    assert account(sale)["schedule_revision"] == 4

    print("Checking that a corrected source creates only an undated refund", flush=True)
    field("history").locator("summary").click()
    with page.expect_response(base + "entries/post") as correction:
        field("entries").get_by_role("button", name="Registrar devolução de serviço").click()
    response(correction)
    expect(field("panel")).to_have_attribute("aria-busy", "false")
    assert not agenda("OVERDUE")["items"]
    refunds = agenda("UNDATED")
    assert refunds["payable_centavos"] == "5950" and refunds["receivable_centavos"] == "0"
    corrected = account(sale)
    assert corrected["item"]["state"] == "OVERPAID"
    assert corrected["installments"][0]["state"] == "CANCELLED"
    expect(field("terms-edit")).to_be_hidden()
    expect(field("cash-post")).to_have_text("Confirmar devolução")
    assert page.evaluate("localStorage.length + sessionStorage.length") == 0


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--chrome", action="store_true")
    args = parser.parse_args()
    if not __debug__ or EXPORT_STORAGE or any(
            key.startswith(("ANPFUEL_", "STRIPE_", "FISCAL_")) and key != "ANPFUEL_TEST_DATABASE_URL"
            or key in {"PWDEBUG", "DEBUG", "PGHOSTADDR", "PGSERVICE", "PGSERVICEFILE"} for key in os.environ):
        raise SystemExit("Require clean local settings, tracing off, disposable PostGIS and assertions enabled")
    os.environ.update(GOPROXY="off", GOFLAGS="-p=2", GOMAXPROCS="2")
    with disposable_database() as dsn:
        run(dsn, lambda host, db: checks(host, db, "chrome" if args.chrome else None, exercise))
    print("PASS: local calendar, terms, cash allocation, revision conflicts, explicit removal and correction")


if __name__ == "__main__":
    try:
        main()
    except Exception as exc:
        trace, lines = exc.__traceback__, []
        while trace:
            if trace.tb_frame.f_code.co_filename == __file__:
                lines.append(str(trace.tb_lineno))
            trace = trace.tb_next
        raise SystemExit(f"Schedule check failed ({type(exc).__name__}, local lines {', '.join(lines)})") from None
