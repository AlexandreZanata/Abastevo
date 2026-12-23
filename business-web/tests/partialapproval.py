#!/usr/bin/env python3
"""Local-only Chromium check of an expense that is approved in part, by two people, and of what its author sees."""
import argparse
import threading
from functools import partial
from http.server import ThreadingHTTPServer
from pathlib import Path

from playwright.sync_api import expect, sync_playwright

from checkpanel import AT, DIST, Dist, error, session
from expensereviews import EXPENSE, ORIGINAL, ExpenseSession
from tripreviews import BASE, SECOND, event, viewport_checks

WHY = "Duas horas foram particulares"
AGAIN = "Duas das três horas foram particulares"


class Case:
    """One expense of R$ 60,10 that needs two people, shared by every session."""

    def __init__(self):
        self.history, self.given = [event(1, "SUBMIT", "SUBMITTED", revision=1, **ORIGINAL)], []


class Partial(ExpenseSession):
    def __init__(self, case, name, mine=False):
        super().__init__(mine, case.history)
        self.case, self.name, self.bodies = case, name, []

    def answer(self, path, body, csrf):
        tail = path[len(BASE + "expenses/"):] if path.startswith(BASE + "expenses/") else ""
        state = self.history[-1]["state"]
        if tail == f"{EXPENSE}/mine/read":
            assert body == dict(include_approved_amount=True), body
        if tail == f"{EXPENSE}/review/decide" and body["decision"] == "APPROVE":
            self.bodies.append(body)
            amount = body.get("approved_company_centavos")
            lowest = min([int(ORIGINAL["company_centavos"])] + [int(s["approved_company_centavos"]) for s, _ in self.case.given if "approved_company_centavos" in s])
            if int(amount or ORIGINAL["company_centavos"]) > lowest:
                return error(409, "CONFLICT")
            part = dict(approved_company_centavos=amount) if amount else {}
            if not self.case.given:
                self.case.given.append((dict(recorded_at=AT, reason=body["reason"], warning_notes={}, **part), self.name))
                return 200, dict(sequence=len(self.history), revision=1, state="IN_REVIEW", approval_step=1, replayed=False)
            self.history.append(event(len(self.history) + 1, "APPROVE", "APPROVED", body["reason"], revision=1, **ORIGINAL, **part))
            return 200, dict(sequence=len(self.history), revision=1, state="APPROVED", replayed=False)
        status, reply = super().answer(path, body, csrf)
        if tail == f"{EXPENSE}/review/read":
            pending = state in ("SUBMITTED", "IN_REVIEW")
            reply["approvals"] = dict(given=[s for s, _ in self.case.given], open_to_you=pending and self.name not in [n for _, n in self.case.given], **(dict(required=2) if pending else {}))
        return status, reply


def exercise(browser, origin, screenshots):
    case, errors = Case(), []
    first, second, author = Partial(case, "first"), Partial(case, "second"), Partial(case, "author", mine=True)
    one_context, one = session(browser, origin, first, errors, section="expenses")
    two_context, two = session(browser, origin, second, errors, section="expenses")
    asked = []
    one.on("dialog", lambda dialog: asked.append(dialog.message))
    amount, reason, status, action = (one.locator("#expenses-" + x) for x in ("approved", "reason", "status", "action"))
    send = one.locator("#expenses-decision button")
    one.locator("#expenses-load").click()
    one.locator("#expenses-list button").click()
    one.locator("#expenses-begin").click()
    # The amount belongs to an approval only.
    expect(amount).to_be_hidden()
    action.select_option("RETURN")
    expect(amount).to_be_hidden()
    action.select_option("APPROVE")
    expect(one.get_by_label("Valor aprovado para a empresa (R$)")).to_have_value("60,10")
    expect(one.locator("#expenses-approved-help")).to_have_text("Até R$ 60,10, a parte enviada. Um valor menor precisa de motivo.")
    assert not reason.evaluate("e => e.required"), "an approval in full asks for a reason"
    # The second person opens it now and keeps an old page.
    two.locator("#expenses-load").click()
    two.locator("#expenses-list button").click()
    expect(two.locator("#expenses-action")).to_be_visible()
    for wrong, message in [("40,001", "até duas casas"), ("", None), ("1.040,00", "até duas casas"), ("60,11", "não pode passar de R$ 60,10"), ("0", "maior que zero")]:
        amount.fill(wrong)
        reason.fill(WHY)
        send.click()
        expect(amount).to_be_focused()
        if message:
            expect(status).to_contain_text(message)
    amount.fill("40,00")
    expect(status).to_be_empty()
    reason.fill("")
    send.click()
    expect(reason).to_be_focused()
    assert not first.bodies and not asked, "a wrong amount was sent"
    reason.fill(WHY)
    viewport_checks(one, "expenses", screenshots)
    if screenshots:
        for width in (360, 768, 1440):
            (screenshots / f"expenses-{width}-{'dark' if width == 768 else 'light'}.png").rename(screenshots / f"partial-decision-{width}.png")
    send.press("Enter")
    expect(status).to_contain_text("depois da aprovação de outra pessoa")
    assert first.bodies[0]["approved_company_centavos"] == "4000" and first.bodies[0]["reason"] == WHY, first.bodies
    assert "Valor aprovado para a empresa: R$ 40,00" in asked[-1].replace("\xa0", " "), asked
    expect(one.locator("#expenses-history > li").last).to_contain_text("1ª aprovação · Aprovou R$ 40,00 para a empresa · " + WHY)
    expect(one.locator("#expenses-fields")).to_contain_text("Parte da empresa em análiseR$ 60,10")

    # The old page approves in full: the server refuses and the panel shows why.
    two.locator("#expenses-action").select_option("APPROVE")
    expect(two.locator("#expenses-approved")).to_have_value("60,10")
    two.locator("#expenses-decision button").click()
    expect(two.locator("#expenses-status")).to_contain_text("O registro mudou")
    assert "approved_company_centavos" not in second.bodies[0], second.bodies
    expect(two.locator("#expenses-history")).to_contain_text("Aprovou R$ 40,00 para a empresa")
    two.locator("#expenses-action").select_option("APPROVE")
    expect(two.locator("#expenses-approved")).to_have_value("40,00")
    expect(two.locator("#expenses-approved-help")).to_have_text("Até R$ 40,00, o menor valor já aprovado. Explique o motivo: quem enviou a despesa lê só o da última aprovação.")
    two.locator("#expenses-approved").fill("40,01")
    two.locator("#expenses-reason").fill(AGAIN)
    two.locator("#expenses-decision button").click()
    expect(two.locator("#expenses-status")).to_contain_text("não pode passar de R$ 40,00")
    two.locator("#expenses-approved").fill("40,00")
    two.locator("#expenses-decision button").click()
    expect(two.locator("#expenses-status")).to_contain_text("Decisão registrada")
    assert [b.get("approved_company_centavos") for b in second.bodies] == [None, "4000"], second.bodies
    two.locator("#expenses-all").click()
    expect(two.locator("#expenses-list li")).to_contain_text("Parte da empresa enviada R$ 60,10 · Valor aprovado para a empresa R$ 40,00 · Aprovada")

    # The author reads what was sent, what was approved and why.
    own_context, own = session(browser, origin, author, errors, section="expenses")
    own.locator("#expenses-submitted").click()
    own.locator("#expenses-list button").click()
    fields = own.locator("#expenses-fields")
    for text in ("Valor pagoR$ 60,10", "Parte da empresa enviadaR$ 60,10", "Valor aprovado para a empresaR$ 40,00", "Motivo do valor menor" + AGAIN):
        expect(fields).to_contain_text(text)
    expect(own.locator("#expenses-history")).to_contain_text("Aprovado R$ 40,00 de R$ 60,10 da parte da empresa")
    expect(own.locator("#expenses-history")).not_to_contain_text("1ª aprovação")
    expect(own.locator("#expenses-decision")).to_be_hidden()
    viewport_checks(own, "expenses", screenshots)
    if screenshots:
        for width in (360, 768, 1440):
            (screenshots / f"expenses-{width}-{'dark' if width == 768 else 'light'}.png").rename(screenshots / f"partial-author-{width}.png")
    # Nothing of the expense stays on the page of another company.
    for page in (one, two, own):
        page.locator("#organization-select").select_option(SECOND)
        page.locator("#organization-open").click()
        expect(page.locator("#expenses-panel")).to_be_hidden()
        assert "40,00" not in page.locator("#expenses-panel").evaluate("p => p.textContent + [...p.querySelectorAll('input')].map(i => i.value)")
        assert WHY not in page.content() and AGAIN not in page.content()
    assert not errors, errors
    for context in (one_context, two_context, own_context):
        context.close()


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
    print("PASS: an expense approved in part by two people, and the answer that its author reads")


if __name__ == "__main__":
    main()
