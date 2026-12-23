#!/usr/bin/env python3
"""Local-only Chromium check of supplier payables: recording, paying, a cost that fell, undoing and cancelling, with synthetic data."""
import argparse
import threading
from functools import partial
from http.server import ThreadingHTTPServer
from pathlib import Path

from playwright.sync_api import expect, sync_playwright

from checkpanel import DIST, Dist, session, uid
from tripreviews import BASE, Reviews, viewport_checks

STATION, WORKSHOP, CLOSED, OLD, ASSET = uid(300), uid(301), uid(302), uid(320), uid(330)
FUEL, DIESEL, TOLL, REPAIR = uid(310), uid(311), uid(312), uid(313)
NAMES = {STATION: "Posto da Serra Sintético", WORKSHOP: "Oficina Central Sintética", CLOSED: "Posto Fechado Sintético"}
STAMP, YESTERDAY = "2026-12-12T12:00:00Z", "2026-12-11"


class Bills(Reviews):
    """Keeps only expenses, records and payments, as the server does. Every amount is derived from them."""

    def __init__(self, permissions=("fin.payment.record",)):
        super().__init__()
        self.permissions = list(permissions)
        # category, day, cost now, declared means, linked supplier
        self.costs = {FUEL: ["FUEL", "2026-12-05", 81240, "SUPPLIER_ACCOUNT", STATION], DIESEL: ["FUEL", "2026-12-04", 64000, "SUPPLIER_ACCOUNT", STATION],
                      TOLL: ["TOLL", "2026-12-03", 9735, None, None], REPAIR: ["MAINTENANCE", "2026-11-20", 150000, None, None]}
        self.bills, self.sent = {}, []
        self.append(OLD, WORKSHOP, [REPAIR], "OS 88", "2026-12-01")

    def append(self, bill, supplier, costs, document="", due=""):
        self.bills[bill] = dict(supplier=supplier, costs=costs, document=document, due=due, entries=[dict(entry_id=bill, kind="RECORDED", note="", recorded_at=STAMP)])

    def facts(self, bill):
        held = self.bills[bill]
        paid = sum(int(e["amount_centavos"]) * (1 if e["kind"] == "PAYMENT" else -1) for e in held["entries"] if "amount_centavos" in e)
        cancelled = held["entries"][-1]["kind"] == "CANCELLATION"
        owed = 0 if cancelled else sum(self.costs[c][2] for c in held["costs"])
        state = "CANCELLED" if cancelled else "OVERPAID" if paid > owed else "SETTLED" if paid == owed else "PARTIALLY_SETTLED" if paid else "OPEN"
        return owed, paid, max(0, owed - paid), state

    def item(self, bill):
        held, (owed, paid, left, state) = self.bills[bill], self.facts(bill)
        whole = sum(self.facts(b)[2] for b, other in self.bills.items() if other["supplier"] == held["supplier"])
        return dict(payable_id=bill, supplier_id=held["supplier"], supplier_name=NAMES[held["supplier"]], document_number=held["document"], due_on=held["due"],
                    overdue=bool(left and held["due"] and held["due"] <= YESTERDAY), state=state, revision=len(held["entries"]), expenses=len(held["costs"]),
                    owed_centavos=str(owed), paid_centavos=str(paid), remaining_centavos=str(left), supplier_open_centavos=str(whole))

    def cost(self, expense, **more):
        category, on, amount, means, _ = self.costs[expense]
        return {**dict(expense_id=expense, source="FUELING" if means else "DIRECT", category=category, asset_id=ASSET, reporting_day=on, amount_centavos=str(amount)),
                **(dict(payment_method=means) if means else {}), **more}

    def answer(self, path, body, csrf):
        if path == BASE + "fleet/suppliers/names/list":
            return 200, dict(items=[dict(supplier_id=i, name=n, kinds=["STATION"], archived=i == CLOSED) for i, n in NAMES.items()], next_cursor="", data_mode="SYNTHETIC")
        if not path.startswith(BASE + "payables/"):
            return super().answer(path, body, csrf)
        tail = path[len(BASE + "payables/"):]
        if tail == "list":
            items = [i for i in map(self.item, reversed(self.bills)) if body.get("supplier_id") in (None, i["supplier_id"])]
            left = [i for i in items if i["remaining_centavos"] != "0"]
            late = [i for i in left if i["overdue"]]
            total = lambda rows: str(sum(int(i["remaining_centavos"]) for i in rows))
            shown = items if body.get("history") else [i for i in items if i in left or i["state"] == "OVERPAID"]
            return 200, dict(items=shown, open_records=len(left), open_centavos=total(left), overdue_records=len(late), overdue_centavos=total(late), next_cursor="", data_mode="SYNTHETIC")
        if tail == "expenses/list":
            taken = {c for b, held in self.bills.items() if self.facts(b)[3] != "CANCELLED" for c in held["costs"]}
            items = [self.cost(e, **(dict(supplier_id=c[4], supplier_name=NAMES[c[4]]) if c[4] else {})) for e, c in self.costs.items() if e not in taken and c[2]
                     and (not body.get("on_account") or c[3] == "SUPPLIER_ACCOUNT") and body.get("supplier_id") in (None, c[4])]
            return 200, dict(items=items, next_cursor="", data_mode="SYNTHETIC")
        if tail == "create":
            assert "revision" not in body, body
            assert int(body["amount_centavos"]) == sum(self.costs[c][2] for c in body["expense_ids"]), body
            self.sent.append((tail, body))
            bill = body["operation_id"]
            self.append(bill, body["supplier_id"], body["expense_ids"], body.get("document_number", ""), body.get("due_on", ""))
            return 200, dict(payable_id=bill, entry_id=bill, revision=1, replayed=False)
        bill, command = tail.split("/")
        held = self.bills[bill]
        if command == "read":
            other = lambda c: dict(linked_supplier_name=NAMES[self.costs[c][4]]) if self.costs[c][4] not in (None, held["supplier"]) else {}
            return 200, dict(self.item(bill), lines=[self.cost(c, **other(c)) for c in held["costs"]], entries=held["entries"])
        assert body["revision"] == len(held["entries"]), body
        self.sent.append((command, body))
        entry = dict(entry_id=body["operation_id"], recorded_at=STAMP)
        if command == "pay":
            entry.update(kind="PAYMENT", amount_centavos=body["amount_centavos"], paid_on=body["paid_on"], method=body["method"], note=body.get("note", ""))
        elif command == "reverse":
            undone = next(e for e in held["entries"] if e["entry_id"] == body["entry_id"])
            entry = {**undone, **entry, "kind": "REVERSAL", "reversed_entry_id": body["entry_id"], "note": body["reason"]}
        else:
            entry.update(kind="CANCELLATION", note=body["reason"])
        held["entries"].append(entry)
        return 200, dict(payable_id=bill, entry_id=body["operation_id"], revision=len(held["entries"]), replayed=False)


def exercise(browser, origin, screenshots):
    api, errors, said = Bills(), [], []
    context, page = session(browser, origin, api, errors, section="payables")
    page.on("dialog", lambda dialog: said.append(dialog.message.replace("\u00a0", " ")))
    at = lambda name: page.locator("#payables-" + name)
    shot = lambda name: viewport_checks(page, "payables", screenshots / name if screenshots else None)
    status, facts, entries = at("status"), at("facts"), at("entries").locator("li")
    at("load").click()
    expect(at("total")).to_have_text("A empresa ainda deve R$ 1.500,00 em 1 conta. Vencido: R$ 1.500,00 em 1 conta.")
    expect(at("list").locator("li").first).to_contain_text("Em aberto · falta pagar R$ 1.500,00 · venceu em 01/12/2026 · 1 despesa")
    expect(at("only").locator("option")).to_have_count(3)

    # BUC-EMP-411: the invoice of the month, with the linked station proposed.
    at("start").click()
    expect(at("supplier")).to_be_focused()
    expect(at("sum")).to_have_text("Nenhuma despesa marcada.")
    boxes = at("costs-list").get_by_role("checkbox")
    expect(boxes).to_have_count(3)
    at("shown").select_option("ACCOUNT")
    expect(boxes).to_have_count(2)
    at("shown").select_option("SUPPLIER")
    expect(status).to_contain_text("Escolha o fornecedor antes")
    expect(at("shown")).to_have_value("ACCOUNT")
    at("shown").select_option("ALL")
    expect(boxes).to_have_count(3)
    page.get_by_role("checkbox", name="Combustível de 05/12/2026").check()
    expect(at("supplier")).to_have_value(STATION)
    at("supplier").select_option(WORKSHOP)
    expect(at("other")).to_contain_text("ligado a outro fornecedor: Posto da Serra Sintético")
    at("supplier").select_option(STATION)
    expect(at("other")).to_be_hidden()
    at("mark").click()
    expect(at("sum")).to_have_text("3 despesas marcadas · a empresa deve R$ 1.549,75")
    at("document").fill("NF 4512")
    at("due").fill("2036-01-10")
    shot("create")
    at("save").click()
    expect(status).to_have_text("Conta registrada. Nenhum pagamento foi feito.")
    assert "deve R$ 1.549,75 a Posto da Serra Sintético" in said[-1] and "não paga o fornecedor e não muda o custo" in said[-1], said[-1]
    assert (api.sent[-1][1]["amount_centavos"], len(api.sent[-1][1]["expense_ids"])) == ("154975", 3), api.sent[-1]
    expect(at("heading")).to_be_focused()
    expect(facts).to_contain_text("Valor da contaR$ 1.549,75")
    expect(facts).to_contain_text("Pagamentos anotadosR$ 0,00")
    expect(at("lines").locator("li")).to_have_count(3)

    # A payment is only noted: first a wrong amount, then a part of it.
    at("amount").fill("1.549,76")
    at("method").select_option("BANK_SLIP")
    at("pay-save").click()
    expect(status).to_contain_text("Confira o valor")
    at("amount").fill("1549,76")
    at("pay-save").click()
    expect(status).to_contain_text("não pode superar")
    at("amount").fill("1000,00")
    at("pay-save").click()
    expect(status).to_have_text("Pagamento registrado.")
    assert "não envia dinheiro" in said[-1] and "Boleto" in said[-1], said[-1]
    expect(facts).to_contain_text("SituaçãoPaga em parte")
    expect(facts).to_contain_text("Falta pagarR$ 549,75")
    expect(at("cancel")).to_be_hidden()
    expect(entries.last).to_contain_text("Pagamento registrado · R$ 1.000,00 · Boleto")
    shot("detail")
    at("method").select_option("PIX")
    at("pay-save").click()
    expect(facts).to_contain_text("SituaçãoPaga")
    expect(at("pay")).to_be_hidden()
    expect(at("list").locator("li")).to_have_count(1)

    # BUC-EMP-412: a fueling is voided afterwards.
    api.costs[TOLL][2] = 0
    at("load").click()
    expect(at("list").locator("li").first).to_contain_text("Paga acima do devido · R$ 97,35 a mais")
    at("list").get_by_role("button", name="Ver conta de Posto da Serra Sintético").click()
    expect(facts).to_contain_text("Pago acima do devidoR$ 97,35")
    expect(at("notice")).to_contain_text("diminuiu depois do pagamento")
    expect(at("lines").locator("li").last).to_contain_text("não é mais devida")
    shot("overpaid")
    at("entry").select_option(index=2)
    at("reason").fill("O posto devolveu a diferença")
    at("undo").click()
    expect(status).to_have_text("Estorno registrado.")
    expect(entries).to_have_count(4)
    expect(at("amount")).to_have_value("452,40")
    expect(at("entry").locator("option")).to_have_count(2)

    # BUC-EMP-413: the other one was recorded by mistake.
    at("only").select_option(WORKSHOP)
    expect(at("total")).to_have_text("A empresa ainda deve R$ 1.500,00 a este fornecedor em 1 conta. Vencido: R$ 1.500,00 em 1 conta.")
    at("list").get_by_role("button").first.click()
    expect(facts).to_contain_text("SituaçãoEm aberto, vencida")
    at("why").fill("Era de outra oficina")
    at("cancel-save").click()
    expect(status).to_have_text("Conta cancelada. As despesas voltaram a ficar sem conta.")
    expect(facts).to_contain_text("SituaçãoCancelada")
    for name in ("pay", "reverse", "cancel"):
        expect(at(name)).to_be_hidden()
    at("start").click()
    expect(page.get_by_role("checkbox", name="20/11/2026 · R$ 1.500,00")).to_be_visible()
    at("all").click()
    expect(at("list").locator("li")).to_have_count(2)
    shot("history")
    assert [command for command, _ in api.sent] == ["create", "pay", "pay", "reverse", "cancel"], api.sent
    assert not errors, errors
    context.close()

    # Without the payment permission the section does not exist.
    context, page = session(browser, origin, Bills(["exp.expense.read", "fleet.supplier.manage"]), errors, section="payables")
    expect(page.locator("#payables-panel")).to_be_hidden()
    assert not errors, errors
    context.close()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--screenshots", type=Path)
    args = parser.parse_args()
    if args.screenshots:
        for name in ("create", "detail", "overpaid", "history"):
            (args.screenshots / name).mkdir(parents=True, exist_ok=True)
    server = ThreadingHTTPServer(("127.0.0.1", 0), partial(Dist, directory=str(DIST)))
    threading.Thread(target=server.serve_forever, daemon=True).start()
    try:
        with sync_playwright() as playwright:
            browser = playwright.chromium.launch()
            exercise(browser, f"http://127.0.0.1:{server.server_port}", args.screenshots)
            browser.close()
    finally:
        server.shutdown()
    print("PASS: three expenses owed to one supplier, paid in two parts, one voided and one payment undone, another payable cancelled, no cost changed")


if __name__ == "__main__":
    main()
