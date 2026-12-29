#!/usr/bin/env python3
"""Financial reviews with the same local company fixtures as the command tests."""
import threading
from functools import partial
from http.server import ThreadingHTTPServer

from playwright.sync_api import expect, sync_playwright

from advances import Ledger
from budgetoverruns import Budget, Finance
from checkpanel import DIST, Dist, session, uid
from consumption import Consumed
from payables import Bills, WORKSHOP, TOLL
from tripreviews import BASE, Reviews
from workspace import check_layout


class Claims(Reviews):
    def __init__(self):
        super().__init__()
        self.permissions = ["fin.payment.record"]

    def answer(self, path, body, csrf):
        if path == BASE + "reimbursements/list":
            return 200, dict(data_mode="SYNTHETIC", items=[
                dict(expense_id=uid(11+i), employee_id=uid(31+i//2), employee_name="Ana",
                     asset_id=uid(41), source="DIRECT", category="TOLL", reporting_day="2026-12-10",
                     revision=1, due_centavos="1200", paid_centavos="0", remaining_centavos="1200", state="OPEN")
                for i in range(3)], next_cursor="more", open_records=4, open_centavos="4800")
        return super().answer(path, body, csrf)


class Limits(Budget):
    def answer(self, path, body):
        response = super().answer(path, body)
        if path == BASE + "budgets/lines/list":
            response[1]["lines"][0]["pending_centavos"] = "23000"
        return response


def exercise(browser, origin, capture=lambda *_: None):
    bills = Bills()
    bills.append(uid(322), WORKSHOP, [TOLL], "OS 88", "2026-12-15")
    for key, api in [("payables", bills), ("reimbursements", Claims()), ("advances", Ledger()),
                     ("budgets", Finance(Limits())), ("consumption", Consumed())]:
        errors = []
        context, page = session(browser, origin, api, errors, now="2026-12-12T15:00:00Z", section=key)
        q = page.locator
        q("#"+key+"-load").click()
        panel = "#"+key+"-panel"

        def show(name):
            card = q("#"+name)
            card.locator("summary").first.click()
            return card

        if key == "payables":
            card = show("cash-plan")
            expect(card).to_contain_text("R$ 1.500,00")
            card.locator("input").fill("2026-12-15")
            expect(card.locator(".money-result")).to_contain_text("1.597,35")
            capture(page, "cash-plan", "#cash-plan input")
            duplicate = show("duplicate-bills")
            expect(duplicate.locator("button")).to_have_count(2)
            capture(page, "duplicate-bills", "#duplicate-bills button")
        elif key == "reimbursements":
            card = show("claim-review")
            expect(card).to_contain_text("Consulta parcial")
            expect(card.locator("li")).to_have_count(2)
            expect(card.locator("li").first).to_contain_text("R$ 24,00")
            card.locator("li summary").first.click()
            capture(page, "claim-review", "#claim-review li summary")
        elif key == "advances":
            card = show("advance-age")
            expect(card).to_contain_text("11 dias")
            card.locator("input").fill("12")
            expect(card.locator("li")).to_have_count(0)
            card.locator("input").fill("11")
            expect(card.locator("li")).to_have_count(1)
            capture(page, "advance-age", "#advance-age input")
        elif key == "budgets":
            pressure = show("budget-pressure")
            expect(pressure).to_contain_text("Faltam R$ 30,00")
            capture(page, "budget-pressure", "#budget-pressure summary")
            card = show("budget-scenario")
            card.locator("input[type=checkbox]").check()
            card.locator("input[type=text]").fill("100,15")
            expect(card).to_contain_text("Restam R$ 99,85")
            expect(card).to_contain_text("Faltam R$ 130,15")
            capture(page, "budget-scenario", "#budget-scenario input[type=text]")
            card.locator("input[type=checkbox]").uncheck()
            expect(card.locator("li")).to_have_count(0)
        else:
            card = show("fleet-average")
            card.locator("details summary").first.click()
            expect(card).to_contain_text("Custo médio")
            capture(page, "fleet-average", "#fleet-average details summary")
            gaps = show("fuel-gaps")
            expect(gaps).to_contain_text("Veículos a conferir")
            capture(page, "fuel-gaps", "#fuel-gaps summary")
        check_layout(page, panel)
        page.locator("#logout-button").click()
        expect(q(panel)).to_be_hidden()
        assert not q(panel + " .money-review li").count()
        assert not errors, errors
        context.close()
        print("PASS: review, layout and session cleanup for " + key)


def run(capture=lambda *_: None):
    server = ThreadingHTTPServer(("127.0.0.1", 0), partial(Dist, directory=str(DIST)))
    threading.Thread(target=server.serve_forever, daemon=True).start()
    try:
        with sync_playwright() as pw:
            browser = pw.chromium.launch()
            exercise(browser, f"http://127.0.0.1:{server.server_port}", capture)
            browser.close()
    finally:
        server.shutdown()


if __name__ == "__main__":
    run()
