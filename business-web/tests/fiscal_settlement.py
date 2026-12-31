"""Synthetic settlements in Chrome against the real loopback API and disposable PostGIS."""
import argparse
import os
import uuid
from functools import partial
from pathlib import Path

from browser import EXPORT_STORAGE, answer_json, answer_text, disposable_database, run
from fiscal_api import setup
from fiscal_cash import checks
from fiscal_review import capture
from playwright.sync_api import expect


def exercise(page, origin, dsn, shots):
    base, headers = setup(page, origin, dsn)

    def create(kind, amount):
        operation = str(uuid.uuid4())
        result = page.context.request.post(base + "entries/post", headers=headers, max_redirects=0, data={
            "schema_version": 1, "operation_id": operation, "kind": kind, "amount_centavos": amount,
            "occurred_on": "2026-12-20"})
        assert result.status == 200
        return operation

    def field(key):
        return page.locator("#fiscal-" + key)

    def ready():
        expect(field("panel")).to_have_attribute("aria-busy", "false")

    def expand(key):
        if not field(key).evaluate("el => el.open"):
            field(key).locator(":scope > summary").click()

    def layout(key, label):
        page.emulate_media(media="print")
        expect(field(key)).to_be_hidden()
        page.emulate_media(media="screen")
        for width in (390, 1440):
            page.set_viewport_size({"width": width, "height": 900})
            assert page.evaluate("document.documentElement.scrollWidth <= innerWidth")
        if shots:
            capture(page, shots, key, label)

    def response(observed):
        result = observed.value
        assert result.status == 200 and result.headers["cache-control"] == "no-store"
        assert "reference" not in answer_text(result) and "digest" not in answer_text(result)
        return answer_json(result)

    def submit(button, kind):
        with (page.expect_response(base + "cash/record") as posted,
              page.expect_response(base + "cash/read") as refreshed,
              page.expect_event("dialog") as consent):
            button.click()
        assert "Nenhum dinheiro" in consent.value.message
        assert not response(posted)["replayed"]
        body = posted.value.request.post_data_json
        assert body["kind"] == kind
        updated = response(refreshed)
        ready()
        return body, updated

    def account(key):
        row = field("cash-items").locator("li").filter(has_text=key[-8:])
        with page.expect_response(base + "cash/history") as history:
            row.get_by_role("button", name="Ver conta").click()
        ready()
        answer = response(history)
        assert answer["item"]["entry_id"] == key
        return answer

    print("Checking two allocations and one observed receipt", flush=True)
    first, second, bill = create("SERVICE", 1000), create("SERVICE", 500), create("EXPENSE", 500)
    field("load").click()
    ready()
    expand("cash")
    field("cash-month").fill("2026-12")
    field("cash-load").click()
    ready()
    expand("allocation")
    box = field("allocation-form")
    field("allocation-direction").select_option("IN")
    field("allocation-day").fill("2026-12-21")
    field("allocation-method").select_option("PIX")
    field("allocation-reference").fill("TEST-SPLIT")
    field("allocation-bank").fill("15,20")
    expect(box.get_by_role("checkbox")).to_have_count(2)
    for entry, amount in ((first, "10"), (second, "5")):
        account_row = box.locator("fieldset").filter(has_text=entry)
        account_row.get_by_role("checkbox").check()
        account_row.get_by_label("Principal").fill(amount)
        if entry == first:
            for label, value in [("Juros", "0,50"), ("Desconto", "0,20"), ("Tarifa", "0,10")]:
                account_row.get_by_label(label).fill(value)
    expect(field("allocation-summary")).to_contain_text("15,20")
    expect(field("allocation-summary")).to_contain_text("0,00")
    layout("allocation", "baixas")
    sent, receipt = submit(field("allocation-submit"), "ALLOCATE")
    assert sent["amount_centavos"] == 1520 and len(sent["allocations"]) == 2
    assert {row["entry_id"] for row in sent["allocations"]} == {first, second}
    assert receipt["receivable_centavos"] == "0" and receipt["inflow_centavos"] == "1520"
    assert receipt["financial_income_centavos"] == "50" and receipt["financial_expense_centavos"] == "30"
    expect(field("cash-financial")).to_contain_text("0,50")

    print("Checking that a divided transaction needs individual evidence", flush=True)
    expand("cash-batch")
    rows = ("<OFX><BANKMSGSRSV1><STMTTRNRS><STMTRS><BANKTRANLIST>"
            "<STMTTRN><TRNTYPE>CREDIT</TRNTYPE><TRNAMT>15.20</TRNAMT><FITID>TEST-SPLIT</FITID></STMTTRN>"
            "<STMTTRN><TRNTYPE>CREDIT</TRNTYPE><TRNAMT>1.11</TRNAMT><FITID>PRIVATE-OTHER</FITID></STMTTRN>"
            "</BANKTRANLIST></STMTRS></STMTTRNRS></BANKMSGSRSV1></OFX>")
    file = {"name": "private.ofx", "mimeType": "application/x-ofx", "buffer": rows.encode()}
    field("cash-batch-file").set_input_files(file)
    expect(field("cash-batch").locator("input:checked")).to_have_count(0)
    field("cash-batch-pick-2").check()
    with page.expect_response(base + "cash/compare") as compared:
        field("cash-batch-compare").click()
    assert response(compared) == {"items": [{"status": "UNRESOLVED"}]}
    assert compared.value.request.post_data_json == {
        "lines": [{"reference": "TEST-SPLIT", "amount_centavos": 1520, "direction": "IN"}]}
    expect(field("cash-batch-lines")).to_contain_text("Sem correspondência")
    field("cash-batch-cancel").click()
    for entry in (first, second):
        history = account(entry)
        assert history["events"][0]["transaction_centavos"] == 1520
        expect(field("cash-events")).to_contain_text("Principal")
        field("cash-events").get_by_role("button", name="Conferir no extrato").click()
        field("cash-check").get_by_text("Conferir com CSV ou OFX", exact=True).click()
        field("cash-statement").set_input_files(file)
        expect(field("cash-line")).to_have_value("")
        field("cash-line").select_option("2")
        expect(field("cash-check-amount")).to_have_value("15,20")
        sent, _ = submit(field("cash-match"), "MATCH")
        assert sent["amount_centavos"] == 1520 and sent["entry_id"] == entry
        expect(field("cash-events").get_by_role("button", name="Conferir no extrato")).to_have_count(0)
        field("cash-back").click()

    print("Checking no-cash closure, retained reason and reversal", flush=True)
    account(bill)
    expand("write-off")
    expect(field("write-off-reason")).to_have_value("")
    field("write-off-reason").select_option("FORGIVEN")
    field("write-off-day").fill("2026-12-22")
    layout("write-off", "baixa-sem-caixa")
    sent, closed = submit(field("write-off-submit"), "WRITE_OFF")
    assert sent["amount_centavos"] == 500 and sent["write_off_reason"] == "FORGIVEN"
    assert not set(sent).intersection({"method", "reference", "direction"})
    assert closed["payable_centavos"] == "0" and closed["net_centavos"] == "1520" and closed["unmatched"] == 0
    assert closed["financial_income_centavos"] == "550"
    expect(field("cash-events")).to_contain_text("Dívida perdoada")
    expect(field("cash-events").get_by_role("button", name="Conferir no extrato")).to_have_count(0)
    sent, undone = submit(field("cash-events").get_by_role("button", name="Estornar registro"), "REVERSE")
    assert undone["payable_centavos"] == "500" and undone["net_centavos"] == "1520"
    expect(field("cash-events").locator("li").filter(has_text="Dívida perdoada")).to_have_count(2)
    assert page.evaluate("localStorage.length + sessionStorage.length") == 0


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
    scenario = partial(exercise, shots=args.screenshots)
    with disposable_database() as dsn:
        run(dsn, partial(checks, channel="chrome" if args.chrome else None, scenario=scenario))
    print("PASS: bank allocation, financial effects, local OFX, separate matching, write-off and reversal")


if __name__ == "__main__":
    try:
        main()
    except Exception as exc:
        trace, lines = exc.__traceback__, []
        while trace:
            if trace.tb_frame.f_code.co_filename == __file__:
                lines.append(str(trace.tb_lineno))
            trace = trace.tb_next
        raise SystemExit(f"Settlement check failed ({type(exc).__name__}, local lines {', '.join(lines)})") from None
