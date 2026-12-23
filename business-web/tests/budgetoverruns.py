#!/usr/bin/env python3
"""Local-only Chromium check of the budget overrun rule and of an approval above a line, with synthetic data."""
import argparse
import threading
from functools import partial
from http.server import ThreadingHTTPServer
from pathlib import Path

from playwright.sync_api import expect, sync_playwright

from checkpanel import AT, DIST, VEHICLE, Dist, session, uid
from expensereviews import EXPENSE, ExpenseSession
from fuelamendments import Amendments
from tripreviews import BASE, DATA, FUEL, event, viewport_checks
from panels import offered, open_section

COMPANY_LINE, VEHICLE_LINE, AMENDMENT = uid(130), uid(131), uid(132)
WHY = "Pneu estourou na estrada"
TYRE = dict(category="MAINTENANCE", payer="COMPANY", paid_centavos="35000", company_centavos="35000")


def over(line, amount):
    target = VEHICLE if line == VEHICLE_LINE else ""
    return dict(line_id=line, period_start="2026-11-01", period_end="2026-12-01", dimension="ASSET" if target else "ORGANIZATION", target_id=target,
                category="MAINTENANCE", limit_centavos="20000", over_centavos=str(amount))


def exceeded(code=None, budget=None):
    details = [dict(field="budget_exception", code=code, **(dict(budget=budget) if budget else {}))] if code else []
    return 409, dict(error=dict(code="BUDGET_EXCEEDED", message="Organization request unavailable or refused", details=details, trace_id=""))


class Budget:
    """The rule of the company, the amount above each line and what passed it."""

    def __init__(self):
        self.rule, self.over, self.passed, self.saved = dict(policy_revision=0, allowed=False, maximum_centavos="0"), {COMPANY_LINE: 15000, VEHICLE_LINE: 5000}, [], []

    def answer(self, path, body):
        if path == BASE + "budgets/overrun/read":
            return 200, self.rule
        if path == BASE + "budgets/overrun/save":
            assert body["policy_revision"] == self.rule["policy_revision"], body
            self.saved.append((body["allowed"], body["maximum_centavos"]))
            self.rule = dict(policy_revision=self.rule["policy_revision"] + 1, allowed=body["allowed"], maximum_centavos=body["maximum_centavos"], changed_at=AT)
            return 200, dict(policy_revision=self.rule["policy_revision"], replayed=False)
        if path == BASE + "budgets/lines/list":
            spent = 35000 if self.passed else 0
            return 200, dict(**DATA, next_cursor="", lines=[dict(line_id=COMPANY_LINE, period_start="2026-11-01", period_end="2026-12-01", dimension="ORGANIZATION", category="MAINTENANCE", limit_centavos="20000",
                             consumed_centavos=str(spent), pending_centavos="0", held_centavos="0", available_centavos=str(20000 - spent), over_committed=spent > 20000, exception_count=len(self.passed))])
        if path == BASE + f"budgets/lines/{COMPANY_LINE}/exceptions/list":
            return 200, dict(**DATA, items=self.passed, next_cursor="")
        return None

    def decide(self, body, record, kind):
        """None accepts the approval."""
        if not self.rule["allowed"]:
            return exceeded()
        lines = [over(line, amount) for line, amount in self.over.items()]
        facts = dict(policy_revision=self.rule["policy_revision"], maximum_centavos=self.rule["maximum_centavos"], lines=lines)
        if self.rule["maximum_centavos"] != "0" and any(amount > int(self.rule["maximum_centavos"]) for amount in self.over.values()):
            return exceeded("ABOVE_MAXIMUM", facts)
        sent = body.get("budget_exception")
        if not sent or sent["policy_revision"] != facts["policy_revision"] or sent["lines"] != [dict(line_id=v["line_id"], over_centavos=v["over_centavos"]) for v in lines]:
            return exceeded("AVAILABLE", facts)
        self.passed.append(dict(operation_id=body["operation_id"], record_kind=kind, record_id=record, sequence=3, over_centavos=str(self.over[COMPANY_LINE]), reason=sent["reason"], recorded_at=AT))
        return None


class Finance(ExpenseSession):
    def __init__(self, budget):
        super().__init__(False, [event(1, "SUBMIT", "SUBMITTED", revision=1, **TYRE)])
        self.permissions = self.permissions + ["budg.budget.manage", "org.settings.read"]
        self.budget, self.sent = budget, []

    def answer(self, path, body, csrf):
        known = self.budget.answer(path, body)
        if known:
            self.calls.append(path)
            return known
        if path == BASE + f"expenses/{EXPENSE}/review/decide" and body["decision"] == "APPROVE":
            assert body["operation_id"] not in [v["operation_id"] for v in self.sent], "an operation was sent twice"
            self.sent.append(body)
            refused = self.budget.decide(body, EXPENSE, "EXPENSE")
            if refused:
                return refused
            self.history.append(event(len(self.history) + 1, "APPROVE", "APPROVED", body["reason"], revision=1, **TYRE))
            return 200, dict(state="APPROVED", revision=1, sequence=len(self.history), replayed=False)
        status, reply = super().answer(path, body, csrf)
        if path.startswith(BASE + "expenses/") and "/review/decide" in path and status == 200:
            self.history[-1].update(TYRE)
        return status, reply


class Fuels(Amendments):
    """A correction that somebody else proposed. This person manages no budget, or finds the line above the maximum."""

    def __init__(self, code, budget=None):
        super().__init__()
        self.mine, self.reply = False, exceeded(code, budget)
        self.proposals = [dict(amendment_id=AMENDMENT, state="PENDING", sequence=6, quantity="158000", paid_centavos="106052", fill="FULL", reason="O comprovante mostra 158 litros", recorded_at=AT,
                               decision_reason="", warnings=[], similar=[])]

    def answer(self, path, body, csrf):
        if path == BASE + f"fuelings/{FUEL}/amendments/decide":
            self.commands.append(body)
            return self.reply
        return super().answer(path, body, csrf)


def shots(page, scope, screenshots, name):
    if screenshots:
        (screenshots / name).mkdir(parents=True, exist_ok=True)
    viewport_checks(page, scope, screenshots and screenshots / name)


def exercise(browser, origin, screenshots):
    budget, errors = Budget(), []
    api = Finance(budget)
    context, page = session(browser, origin, api, errors, section="expenses")
    part = lambda name: page.locator("#expenses-" + name)
    box, status, decide = part("overrun"), part("status"), part("decision").get_by_role("button")
    part("load").click()
    part("list").get_by_role("button").click()
    part("begin").click()
    # Without a rule the refusal is the one of today.
    part("action").select_option("APPROVE")
    decide.click()
    expect(status).to_contain_text("Saldo insuficiente no orçamento")
    expect(box).to_be_hidden()

    # Finance allows an exception up to R$ 100,00 above a line.
    rule = lambda name="": page.locator("#budgets-overrun" + name)
    open_section(page, "budgets")
    rule().locator("summary").click()
    expect(rule("-form")).to_be_hidden()
    rule("-load").click()
    expect(rule("-now")).to_have_text("Hoje nenhum gasto passa do limite.")
    expect(rule("-maximum")).to_be_hidden()
    page.get_by_label("Aprovação acima do limite").select_option("yes")
    rule("-maximum").fill("1.000,00")
    rule("-save").click()
    expect(page.locator("#budgets-status")).to_contain_text("Informe o máximo em reais")
    assert not budget.saved, "a wrong amount was sent"
    rule("-maximum").fill("100")
    rule("-maximum").press("Enter")
    expect(page.locator("#budgets-status")).to_contain_text("Regra salva")
    expect(rule("-now")).to_contain_text("até R$ 100,00 acima. Última mudança em")
    expect(rule("-maximum")).to_have_value("100,00")
    shots(page, "budgets", screenshots, "rule")

    # R$ 150,00 is more than that, so nobody is offered an exception.
    open_section(page, "expenses")
    decide.click()
    expect(page.locator("#expenses-overrun-title")).to_be_focused()
    expect(box).to_contain_text("até R$ 100,00 acima de cada limite. Para aprovar este gasto, é preciso mudar essa regra")
    expect(part("overrun-form")).to_be_hidden()
    open_section(page, "budgets")
    rule("-maximum").fill("500,00")
    rule("-save").click()
    expect(rule("-now")).to_contain_text("R$ 500,00")
    assert budget.saved == [(True, "10000"), (True, "50000")], budget.saved

    open_section(page, "expenses")
    decide.click()
    expect(part("overrun-form")).to_be_visible()
    lines = part("overrun-lines").locator("> li")
    expect(lines).to_have_count(2)
    expect(lines.first).to_contain_text("Toda a empresa · Manutenção")
    expect(lines.first).to_contain_text("De 01/11/2026 até antes de 01/12/2026")
    expect(lines.first).to_contain_text("R$ 150,00")
    expect(lines.last).to_contain_text("Veículo ou equipamento · Caminhão de teste · FR-001")
    # Another choice in the form is another decision.
    part("action").select_option("REJECT")
    expect(box).to_be_hidden()
    part("action").select_option("APPROVE")
    decide.click()
    expect(box).to_be_visible()
    page.get_by_role("button", name="Aprovar como exceção").click()
    expect(part("overrun-reason")).to_be_focused()
    assert len(api.sent) == 4, "an exception without a reason was sent"
    shots(page, "expenses", screenshots, "exception")
    # The line moved before the confirmation.
    budget.over[COMPANY_LINE] = 23000
    box.get_by_label("Motivo da exceção").fill(WHY)
    part("overrun-reason").press("Enter")
    expect(status).to_contain_text("O orçamento ou a regra mudou, e a exceção não foi registrada.")
    expect(lines.first).to_contain_text("R$ 230,00")
    expect(part("overrun-reason")).to_have_value(WHY)
    assert not budget.passed
    page.get_by_role("button", name="Aprovar como exceção").click()
    expect(status).to_contain_text("registrada como exceção")
    expect(part("fields")).to_contain_text("Aprovada")
    expect(box).to_be_hidden()
    expect(part("overrun-reason")).to_have_value("")
    assert api.sent[-1]["budget_exception"] == dict(policy_revision=2, reason=WHY, lines=[dict(line_id=COMPANY_LINE, over_centavos="23000"), dict(line_id=VEHICLE_LINE, over_centavos="5000")]), api.sent[-1]

    open_section(page, "budgets")
    page.locator("#budgets-load").click()
    row = page.locator("#budgets-list > li")
    expect(row).to_contain_text("Limite ultrapassado")
    expect(row).to_contain_text("Uma aprovação passou deste limite como exceção.")
    row.get_by_role("button", name="Ver exceções").click()
    expect(row.get_by_role("list", name="Exceções deste limite")).to_contain_text("O limite ficou R$ 230,00 acima. Motivo: " + WHY)
    expect(row).to_contain_text("Despesa · Referência " + EXPENSE[-8:])
    shots(page, "budgets", screenshots, "line")
    context.close()

    # A correction of a fueling, by who manages no budget and by who finds the line above the maximum.
    facts = dict(policy_revision=2, maximum_centavos="10000", lines=[over(COMPANY_LINE, 15000)])
    for name, api, text in [("other", Fuels("OTHER_PERSON"), "cuide do orçamento de toda a empresa"), ("maximum", Fuels("ABOVE_MAXIMUM", facts), "R$ 150,00")]:
        context, page = session(browser, origin, api, errors, section="fuels")
        assert not offered(page, "budgets")
        page.locator("#fuels-all").click()
        page.locator("#fuels-list").get_by_role("button").click()
        page.locator("#fuels-amend-action").select_option("APPROVE")
        page.locator("#fuels-amend-decision").get_by_role("button").click()
        box = page.locator("#fuels-overrun")
        expect(box).to_contain_text(text)
        expect(page.locator("#fuels-overrun-title")).to_be_focused()
        expect(page.locator("#fuels-overrun-form")).to_be_hidden()
        assert box.evaluate("e => e.previousElementSibling.id") == "fuels-amend-decision"
        shots(page, "fuels", screenshots, name)
        page.locator("#fuels-amend-action").select_option("REFUSE")
        expect(box).to_be_hidden()
        assert len(api.commands) == 1
        context.close()
    assert not errors, errors


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--screenshots", type=Path)
    args = parser.parse_args()
    server = ThreadingHTTPServer(("127.0.0.1", 0), partial(Dist, directory=str(DIST)))
    threading.Thread(target=server.serve_forever, daemon=True).start()
    try:
        with sync_playwright() as playwright:
            browser = playwright.chromium.launch()
            exercise(browser, f"http://127.0.0.1:{server.server_port}", args.screenshots)
            browser.close()
    finally:
        server.shutdown()
    print("PASS: the overrun rule, an approval above two lines, amounts that moved and who may not decide")


if __name__ == "__main__":
    main()
