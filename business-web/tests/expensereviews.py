#!/usr/bin/env python3
"""Two isolated synthetic sessions exercise a direct expense return and resubmission."""
import argparse
import threading
from functools import partial
from http.server import ThreadingHTTPServer
from pathlib import Path

from playwright.sync_api import expect, sync_playwright

from checkpanel import DIST, STORED, VEHICLE, Dist, session, uid
from tripreviews import BASE, DATA, SECOND, Reviews, event, viewport_checks

EXPENSE = uid(120)
AUTHOR = uid(121)
MEMBERSHIP = uid(122)
DESCRIPTION = "Confira o pedágio e a parte da empresa"
ORIGINAL = dict(category="PARKING", payer="EMPLOYEE", paid_centavos="6010", company_centavos="6010")
CORRECTED = dict(category="TOLL", payer="COMPANY", paid_centavos="4200", company_centavos="2150")


class ExpenseSession(Reviews):
    def __init__(self, mine, history):
        super().__init__()
        self.mine = mine
        self.permissions = ["exp.expense.read", "exp.expense.record"] if mine else [
            "exp.expense.review", "doc.document.view_content", "doc.document.confer", "fleet.asset.read"]
        if mine:
            self.companies[0]["membership_id"] = MEMBERSHIP
        self.history = history
        self.balance = None
        self.balance_operation = None

    def answer(self, path, body, csrf):
        if path == BASE + f"documents/{STORED}/balance/read":
            assert not self.mine and not body
            return 200, dict(balance=self.balance)
        if path == BASE + f"documents/{STORED}/amount/record":
            assert not self.mine and self.balance is None
            assert body["operation_id"] not in self.operations and body["total_centavos"] == "6010"
            assert self.balance_operation is None
            self.balance_operation = body["operation_id"]
            self.balance = dict(revision=1, total_centavos="6010", remaining_centavos="6010",
                                allocated_centavos="0", state="UNALLOCATED", replayed=False)
            return 201, self.balance
        if not path.startswith(BASE + "expenses/"):
            status, response = super().answer(path, body, csrf)
            if self.mine and status == 200:
                if "account" in response:
                    response["account"]["account_id"] = AUTHOR
                if "account_id" in response:
                    response["account_id"] = AUTHOR
            return status, response
        self.calls.append(path)
        tail = path[len(BASE + "expenses/"):]
        scope = "mine" if self.mine else "review"
        current = self.history[-1]
        data = {k: v for k, v in current.items() if k not in ("kind", "reason", "recorded_at")}
        item = dict(**data, expense_id=EXPENSE, asset_id=VEHICLE, reporting_day="2026-11-16")
        if tail == f"{scope}/list":
            visible = current["state"] == "RETURNED" if self.mine else current["state"] in ("SUBMITTED", "IN_REVIEW")
            return 200, dict(**DATA, items=[item] if visible or body.get("history") else [], next_cursor="")
        if tail == f"{EXPENSE}/{scope}/read":
            return 200, dict(**item, history=self.history, attachments=[dict(document_id=STORED, storage_state="STORED")])
        assert tail == (f"{EXPENSE}/mine/resubmit" if self.mine else f"{EXPENSE}/review/decide")
        assert body["operation_id"] not in self.operations and body["revision"] == len(self.history)
        self.operations.add(body["operation_id"])
        version = current["revision"]
        if self.mine:
            assert current["state"] == "RETURNED" and body == dict(**CORRECTED, schema_version=1, revision=3, operation_id=body["operation_id"])
            version += 1
            kind = "RESUBMIT"
        else:
            kind = body["decision"]
            if kind == "RETURN":
                assert body["reason"] == DESCRIPTION
        state = {"OPEN": "IN_REVIEW", "RETURN": "RETURNED", "RESUBMIT": "SUBMITTED", "APPROVE": "APPROVED"}[kind]
        self.history.append(event(len(self.history) + 1, kind, state, body.get("reason", ""), revision=version,
                                  **(ORIGINAL if version == 1 else CORRECTED)))
        return 200, dict(state=state, revision=version, sequence=len(self.history), replayed=False)


def exercise(browser, origin, screenshots):
    errors = []
    history = [event(1, "SUBMIT", "SUBMITTED", revision=1, **ORIGINAL)]
    manager, employee = ExpenseSession(False, history), ExpenseSession(True, history)
    review_context, review = session(browser, origin, manager, errors, section="expenses")
    expect(review.locator("#expenses-mine")).to_be_hidden()
    assert not any("/expenses/" in path for path in manager.calls)
    review.locator("#expenses-load").press("Enter")
    review.locator("#expenses-list button").press("Enter")
    expect(review.locator("#expenses-heading")).to_be_focused()
    expect(review.locator("#expenses-fields")).to_contain_text("60,10")
    review.get_by_role("button", name="Consultar conciliação do comprovante 1").click()
    amount = review.get_by_label("Total do comprovante (R$)")
    original_size = review.viewport_size
    for width in (390, 1440):
        review.set_viewport_size({"width": width, "height": 1150})
        expect(amount).to_be_visible()
        confirm = review.get_by_role("button", name="Conferir valor")
        assert confirm.bounding_box()["height"] >= 44
        assert review.evaluate("document.documentElement.scrollWidth <= innerWidth")
        if screenshots:
            review.locator("#expenses-attachments").screenshot(path=screenshots / f"balance-{width}.png")
    review.set_viewport_size(original_size)
    amount.fill("60,105")
    review.get_by_role("button", name="Conferir valor").click()
    expect(amount).to_have_attribute("aria-invalid", "true")
    amount.fill("60,10")
    review.get_by_role("button", name="Conferir valor").click()
    assert manager.balance is None
    review.get_by_role("button", name="Registrar R$ 60,10").click()
    expect(review.locator("#expenses-attachments")).to_contain_text("Saldo R$ 60,10")
    expect(review.get_by_label("Valor para este lançamento (R$)")).to_have_count(0)
    with review.expect_download() as download:
        review.get_by_role("button", name="Baixar comprovante 1").click()
    assert download.value.suggested_filename == "comprovante-1.jpg"
    review.locator("#expenses-begin").click()
    review.locator("#expenses-action").select_option("RETURN")
    review.locator("#expenses-decision button").click()
    expect(review.locator("#expenses-reason")).to_be_focused()
    review.locator("#expenses-reason").fill(DESCRIPTION)
    review.locator("#expenses-decision button").click()
    expect(review.locator("#expenses-history")).to_contain_text(DESCRIPTION)
    expect(review.locator("#expenses-correction")).to_be_hidden()

    own_context, own = session(browser, origin, employee, errors, section="expenses")
    expect(own.locator("#expenses-load")).to_be_hidden()
    own.locator("#expenses-mine").click()
    own.locator("#expenses-list button").click()
    expect(own.locator("#expenses-request")).to_contain_text(DESCRIPTION)
    expect(own.locator("#expenses-attachments button")).to_have_count(0)
    expect(own.locator("#expenses-begin")).to_be_hidden()
    expect(own.locator("#expenses-paid")).to_have_value("60,10")
    own.locator("#expenses-category").select_option("TOLL")
    own.locator("#expenses-payer").select_option("COMPANY")
    own.locator("#expenses-paid").fill("42,001")
    own.locator("#expenses-correction button").click()
    expect(own.locator("#expenses-paid")).to_be_focused()
    own.locator("#expenses-paid").fill("42,00")
    own.locator("#expenses-correction button").click()
    expect(own.locator("#expenses-share")).to_be_focused()
    assert not employee.operations
    own.locator("#expenses-share").fill("21,50")
    expect(own.locator("#expenses-status")).to_be_empty()
    viewport_checks(own, "expenses", screenshots)
    own.locator("#expenses-correction button").click()
    expect(own.locator("#expenses-fields")).to_contain_text("Aguardando análise")
    expect(own.locator("#expenses-history")).to_contain_text("Reenviado")
    expect(own.locator("#expenses-correction")).to_be_hidden()
    assert not any("/review/" in path or "/content/" in path for path in employee.calls)
    assert not any("/mine/" in path for path in manager.calls)
    review.locator("#expenses-reload").click()
    expect(review.locator("#expenses-heading")).to_contain_text("versão 2")
    expect(review.locator("#expenses-fields")).to_contain_text("21,50")
    review.locator("#expenses-begin").click()
    review.locator("#expenses-action").select_option("APPROVE")
    review.locator("#expenses-decision button").click()
    expect(review.locator("#expenses-fields")).to_contain_text("Aprovada")
    own.locator("#expenses-submitted").click()
    own.locator("#expenses-list button").click()
    expect(own.locator("#expenses-fields")).to_contain_text("Aprovada")
    expect(own.locator("#expenses-history")).to_contain_text("60,10")
    expect(own.locator("#expenses-history")).to_contain_text("21,50")
    assert len(manager.operations) == 4 and len(employee.operations) == 1
    assert manager.balance_operation and manager.balance_operation not in manager.operations
    assert employee.balance_operation is None
    for page in [own, review]:
        page.locator("#organization-select").select_option(SECOND)
        page.locator("#organization-open").click()
        expect(page.locator("#expenses-panel")).to_be_hidden()
        assert DESCRIPTION not in page.content()
        assert page.evaluate("localStorage.length + sessionStorage.length") == 0
    assert not errors
    own_context.close()
    review_context.close()


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--dist", type=Path, default=DIST)
    parser.add_argument("--screenshots", type=Path)
    args = parser.parse_args()
    server = ThreadingHTTPServer(("127.0.0.1", 0), partial(Dist, directory=str(args.dist)))
    threading.Thread(target=server.serve_forever, daemon=True).start()
    try:
        with sync_playwright() as p:
            browser = p.chromium.launch(headless=True)
            exercise(browser, f"http://127.0.0.1:{server.server_address[1]}", args.screenshots)
            browser.close()
    finally:
        server.shutdown()
    print("Expense return and resubmission browser check: PASS")


if __name__ == "__main__":
    main()
