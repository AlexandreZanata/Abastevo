"""Check the figures for the accountant and their files on synthetic loopback data."""
import argparse
import threading
from functools import partial
from http.server import ThreadingHTTPServer
from pathlib import Path

from checkpanel import CSRF, DIST, Dist, session
from fiscal import Ledger
from fiscal_archive import capture
from panels import open_section
from playwright.sync_api import expect, sync_playwright
from tripreviews import BASE, SECOND, viewport_checks

PATH = BASE + "fiscal/accountant/"
BUCKETS = ("NOT_DUE", "DAYS_1_30", "DAYS_31_60", "DAYS_61_90", "OVER_90", "UNDATED")
AS_OF = "2026-12-29T12:00:00.5Z"


def figures(gross, returned, cost, expense, adjustment, entries):
    profit = gross - returned - cost
    values = {"gross_revenue": gross, "returned": returned, "reversed": 0, "revenue": gross - returned, "cost": cost,
              "gross_profit": profit, "expense": expense, "adjustment": adjustment, "result": profit - expense + adjustment}
    return {**{name + "_centavos": str(value) for name, value in values.items()}, "entries": entries}


def side(*amounts):
    return {"total_centavos": str(sum(amounts)), "buckets": [
        {"bucket": name, "amount_centavos": str(value), "parts": 1 if value else 0} for name, value in zip(BUCKETS, amounts, strict=True)]}


class Accountant(Ledger):
    def __init__(self):
        super().__init__()
        self.permissions = ["fiscal.ledger.manage", "fiscal.ledger.read", "fin.payment.record", "rpt.export.run"]
        self.asked = []

    def answer(self, path, body, csrf):
        if not path.startswith(PATH):
            return super().answer(path, body, csrf)
        assert self.features and csrf == CSRF
        self.asked.append(path.removeprefix(PATH))
        if path == PATH + "ageing":
            assert body == {}
            return 200, {"as_of": AS_OF, "today": "2026-12-29", "receivable": side(400000, 150000, 0, 50000, 0, 80000), "payable": side(0, 0, 0, 0, 0, 1200000)}
        assert path == PATH + "income" and body == {"from": "2026-11", "to": "2026-12"}
        return 200, {"as_of": AS_OF, **body, "months": [{"month": "2026-11", **figures(1234567890, 0, 200000, 50000, 0, 9)},
                                                       {"month": "2026-12", **figures(100000, 300000, -50000, 0, -1500, 3)}],
                     "total": figures(1234667890, 300000, 150000, 50000, -1500, 12)}


def exercise(browser, origin, screenshots):
    errors, api = [], Accountant()
    context, page = session(browser, origin, api, errors, section="fiscalaccountant", locale="pt-BR", timezone_id="America/Cuiaba")

    def field(key):
        return page.locator("#fiscalaccountant-" + key)

    expect(field("title")).to_have_text("Resultado e saldos")
    scope = "toda a empresa, mesmo quando um estabelecimento está selecionado"
    expect(field("panel")).to_contain_text(scope)
    assert api.asked == [], "Nothing is asked before a period is chosen"
    # The files are named by the section of the menu that holds them.
    exports = page.locator('#workspace-nav a[href="#exports"]')
    expect(exports).to_be_attached()
    expect(field("panel")).to_contain_text("Os arquivos ficam em " + exports.text_content() + ",")
    # B-BR-FIS-146 and 257: the declared day decides, and the result has no financial line.
    expect(field("panel")).to_contain_text("O mês é o da data informada no lançamento.")
    expect(field("panel")).to_contain_text("Juros, descontos, tarifas e saldos baixados sem pagamento não entram neste resultado.")
    field("from").fill("2026-12")
    field("to").fill("2026-11")
    field("income-load").click()
    expect(field("status")).to_contain_text("de 1 a 12 meses")
    assert api.asked == []
    field("from").fill("2026-11")
    field("to").fill("2026-12")
    field("income-load").click()
    statement = field("statement")
    expect(statement.locator("h4")).to_have_text("Total de 11/2026 a 12/2026")
    expect(statement.locator("> dl")).to_contain_text("R$\xa012.346.678,90")
    expect(statement.locator("details")).to_have_count(2)
    statement.locator("summary").last.click()
    expect(statement.locator("details").last).to_contain_text("-R$\xa02.000,00")
    expect(field("income-cutoff")).to_contain_text("29/12/2026")
    field("ageing-load").click()
    balances = field("balances")
    expect(balances).to_contain_text("A receber · R$\xa06.800,00")
    expect(balances).to_contain_text("A pagar · R$\xa012.000,00")
    expect(balances).to_contain_text("Idade em 29/12/2026")
    expect(statement.locator("details")).to_have_count(2)
    viewport_checks(page, "fiscalaccountant", None)
    capture(page, screenshots, "contador")
    field("to").fill("2026-11")
    expect(statement).to_be_hidden()
    assert api.asked == ["income", "ageing"]

    open_section(page, "exports")
    for kind in ("entries", "income_statement", "open_balance", "cash"):
        page.locator("#exports-kind").select_option("fiscal." + kind + ".csv")
        expect(page.locator("#exports-help")).to_contain_text(scope)
    expect(page.locator("#exports-help")).to_contain_text("inclui as baixas sem pagamento")
    assert api.asked == ["income", "ageing"]
    page.locator("#organization-select").select_option(SECOND)
    page.locator("#organization-open").click()
    expect(page.locator("#selected-company")).to_have_text("Entregas Modelo")
    expect(field("from")).to_have_value("")
    expect(balances.locator("dl")).to_have_count(0)
    assert not errors
    context.close()

    # B-BR-FIS-256: without the finance right there is no balance to ask for.
    api = Accountant()
    api.permissions = ["fiscal.ledger.manage", "fiscal.ledger.read"]
    context, page = session(browser, origin, api, errors, section="fiscalaccountant", locale="pt-BR", timezone_id="America/Cuiaba")
    expect(page.locator("#fiscalaccountant-income-load")).to_be_visible()
    expect(page.locator("#fiscalaccountant-ageing-load")).to_be_hidden()
    context.close()

    # B-BR-FIS-190: a server without Fiscal shows no entry and gets no request.
    api = Accountant()
    api.features = []
    context, page = session(browser, origin, api, errors, locale="pt-BR", timezone_id="America/Cuiaba")
    expect(page.locator("#workspace-nav a").first).to_be_attached()
    expect(page.locator('#workspace-nav a[href="#fiscalaccountant"]')).to_be_hidden()
    expect(page.locator("#fiscalaccountant-panel")).to_be_hidden()
    expect(page.locator('#exports-kind option[value^="fiscal."]')).to_have_count(0)
    assert not errors and not api.asked
    context.close()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--screenshots", type=Path)
    parser.add_argument("--chrome", action="store_true")
    args = parser.parse_args()
    server = ThreadingHTTPServer(("127.0.0.1", 0), partial(Dist, directory=str(DIST)))
    threading.Thread(target=server.serve_forever, daemon=True).start()
    try:
        with sync_playwright() as playwright:
            browser = playwright.chromium.launch(channel="chrome" if args.chrome else None, args=[
                "--disable-background-networking", "--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE localhost, EXCLUDE 127.0.0.1"])
            exercise(browser, f"http://127.0.0.1:{server.server_port}", args.screenshots)
            browser.close()
    finally:
        server.shutdown()
    print("PASS: period, exact figures, balances, company switch, missing right and closed switch")


if __name__ == "__main__":
    main()
