#!/usr/bin/env python3
"""Local-only Chromium check of employee advances: giving, settling, returning, undoing and the own list, with synthetic data."""
import argparse
import threading
from functools import partial
from http.server import ThreadingHTTPServer
from pathlib import Path

from playwright.sync_api import expect, sync_playwright

from checkpanel import DIST, Dist, session, uid
from tripreviews import BASE, Reviews, viewport_checks

DRIVER, OTHER, TOLL, PARKING, OLD = uid(300), uid(301), uid(310), uid(311), uid(320)
NAMES = {DRIVER: "João da Silva Sintético", OTHER: "Maria Aparecida Sintética"}
STAMP = "2026-12-12T12:00:00Z"
KIND = dict(settle="SETTLEMENT", **{"return": "RETURN"})


class Ledger(Reviews):
    """Keeps only entries, as the server does. Every amount is derived from them."""

    def __init__(self, permissions=("fin.payment.record", "exp.expense.read", "idn.employee.read")):
        super().__init__()
        self.permissions = list(permissions)
        self.costs = {TOLL: ["TOLL", "2026-12-11", 3250, 0, 1], PARKING: ["PARKING", "2026-12-11", 18000, 0, 1]}
        self.advances, self.sent, self.proposals = {}, [], []
        self.append(OLD, DRIVER, OLD, "GIVEN", 12000, "2026-12-01", method="CASH", note="Troco para pedágios")

    def append(self, advance, employee, entry, kind, amount, on, **more):
        held = self.advances.setdefault(advance, dict(employee=employee, day=on, entries=[]))
        held["entries"].append({**dict(entry_id=entry, kind=kind, part=kind, amount_centavos=str(amount), happened_on=on, note="", recorded_at=STAMP), **more})

    def facts(self, advance):
        held, sums = self.advances[advance], dict(GIVEN=0, SETTLEMENT=0, RETURN=0)
        for e in held["entries"]:
            sums[e["part"]] += int(e["amount_centavos"]) * (-1 if e["kind"] == "REVERSAL" else 1)
        left = sums["GIVEN"] - sums["SETTLEMENT"] - sums["RETURN"]
        state = "CANCELLED" if not sums["GIVEN"] else "ACCOUNTED" if not left else "PAID" if left == sums["GIVEN"] else "PARTIALLY_ACCOUNTED"
        return dict(advance_id=advance, employee_id=held["employee"], employee_name=NAMES[held["employee"]], given_on=held["day"], state=state, revision=len(held["entries"]),
                    given_centavos=str(sums["GIVEN"]), settled_centavos=str(sums["SETTLEMENT"]), returned_centavos=str(sums["RETURN"]), open_centavos=str(left)), left

    def item(self, advance):
        facts, _ = self.facts(advance)
        mine = sum(self.facts(a)[1] for a, held in self.advances.items() if held["employee"] == facts["employee_id"])
        return dict(facts, employee_open_centavos=str(mine))

    def answer(self, path, body, csrf):
        if path == BASE + "employees/list":
            return 200, dict(items=[dict(id=i, state="ACTIVE", access_state="ACTIVE", profile_revision=1, display_name=n, registration_number=f"SYN-{i[-3:]}", home_unit_id="",
                                         work_email="", work_phone="", job_title="") for i, n in NAMES.items()], next_cursor="")
        if not path.startswith(BASE + "advances/"):
            return super().answer(path, body, csrf)
        tail = path[len(BASE + "advances/"):]
        if tail in ("list", "mine/list"):
            mine = tail == "mine/list"
            items = [dict(self.item(a), **(dict(entries=held["entries"]) if mine else {})) for a, held in reversed(self.advances.items())
                     if not mine or held["employee"] == DRIVER]
            left = [int(i["open_centavos"]) for i in items if i["open_centavos"] != "0"]
            shown = [i for i in items if body.get("history") or i["open_centavos"] != "0"]
            return 200, dict(items=shown, open_records=len(left), open_centavos=str(sum(left)), next_cursor="", data_mode="SYNTHETIC")
        if tail == "give":
            assert "revision" not in body, body
            self.sent.append((tail, body))
            advance = body["operation_id"]
            self.append(advance, body["employee_id"], advance, "GIVEN", int(body["amount_centavos"]), body["given_on"], method=body["method"], note=body["reason"])
            return 200, dict(advance_id=advance, entry_id=advance, revision=1, replayed=False)
        advance, command = tail.split("/")
        held = self.advances[advance]
        if command == "read":
            costs = [dict(expense_id=i, category=c, reporting_day=d, remaining_centavos=str(due - paid), revision=r) for i, (c, d, due, paid, r) in self.costs.items() if due > paid]
            return 200, dict(self.item(advance), entries=held["entries"], proposals=self.proposals, more_costs=False,
                             costs=costs if held["employee"] == DRIVER and self.item(advance)["open_centavos"] != "0" else [])
        assert body["revision"] == len(held["entries"]), body
        self.sent.append((command, body))
        entry = body["operation_id"]
        if "proposal_id" in body:
            proposal = next(x for x in self.proposals if x["proposal_id"] == body["proposal_id"])
            assert proposal["state"] == "PENDING"
            if command == "decline":
                proposal["state"] = "DECLINED"
                return 200, dict(advance_id=advance, proposal_id=body["proposal_id"], replayed=False)
            assert all(body[key] == proposal[key] for key in ["expense_id", "amount_centavos", "expense_revision"])
            proposal["state"] = "ACCEPTED"
        if command == "reverse":
            undone = next(e for e in held["entries"] if e["entry_id"] == body["entry_id"])
            if "expense_id" in undone:
                self.costs[undone["expense_id"]][3] -= int(undone["amount_centavos"])
                self.costs[undone["expense_id"]][4] += 1
            held["entries"].append(dict(undone, entry_id=entry, kind="REVERSAL", reversed_entry_id=body["entry_id"], note=body["reason"]))
        elif command == "settle":
            cost = self.costs[body["expense_id"]]
            assert body["expense_revision"] == cost[4], body
            cost[3] += int(body["amount_centavos"])
            cost[4] += 1
            self.append(advance, DRIVER, entry, "SETTLEMENT", int(body["amount_centavos"]), "2026-12-12", note=body.get("note", ""), expense_id=body["expense_id"], category=cost[0], reporting_day=cost[1])
        else:
            self.append(advance, DRIVER, entry, KIND[command], int(body["amount_centavos"]), body["returned_on"], method=body["method"], note=body.get("note", ""))
        return 200, dict(advance_id=advance, entry_id=entry, revision=len(held["entries"]), replayed=False)


def exercise(browser, origin, screenshots):
    api, errors, said = Ledger(), [], []
    context, page = session(browser, origin, api, errors, section="advances")
    page.on("dialog", lambda dialog: said.append(dialog.message))
    at = lambda name: page.locator("#advances-" + name)
    status, facts, entries = at("status"), at("facts"), at("entries").locator("li")
    at("load").click()
    expect(at("total")).to_have_text("Em aberto com funcionários: R$ 120,00 em 1 adiantamento.")

    # BUC-EMP-398: money for a trip to Santos.
    at("start").click()
    expect(at("employee")).to_be_focused()
    expect(at("employee").locator("option")).to_have_count(3)
    today = at("given-day").input_value()
    viewport_checks(page, "advances", screenshots / "give" if screenshots else None)
    at("employee").select_option(DRIVER)
    at("given").fill("500,005")
    at("given-method").select_option("PIX")
    at("purpose").fill("Viagem a Santos")
    at("give-save").click()
    expect(status).to_contain_text("Confira quem recebeu")
    assert not api.sent, "a wrong amount was sent"
    at("given").fill("500,00")
    at("given").press("Enter")
    expect(status).to_have_text("Adiantamento registrado.")
    expect(at("heading")).to_be_focused()
    assert "R$ 500,00 a João da Silva Sintético" in said[-1].replace("\u00a0", " ") and "não movimenta dinheiro" in said[-1], said[-1]
    assert (api.sent[-1][1]["amount_centavos"], api.sent[-1][1]["given_on"]) == ("50000", today), api.sent[-1]
    expect(facts).to_contain_text("Em abertoR$ 500,00")
    expect(at("list").locator("li").first).to_contain_text("a pessoa tem ao todo R$ 620,00 em aberto")

    # Two approved costs, the second one with a refused amount first.
    at("cost").select_option(TOLL)
    expect(at("settled")).to_have_value("32,50")
    viewport_checks(page, "advances", screenshots / "settle" if screenshots else None)
    at("settle-save").click()
    expect(status).to_have_text("Acerto registrado.")
    expect(at("cost").locator("option")).to_have_count(2)
    at("cost").select_option(PARKING)
    at("settled").fill("180,01")
    at("settle-save").click()
    expect(status).to_contain_text("não pode superar")
    at("settled").fill("180,00")
    at("settle-save").click()
    expect(entries).to_have_count(3)
    expect(entries.nth(1)).to_contain_text("Acerto com despesa · R$ 32,50 · Pedágio de 11/12/2026 · registrado em")
    expect(at("costs-none")).to_be_visible()
    expect(at("settle")).to_be_hidden()
    expect(at("returned")).to_have_value("287,50")
    viewport_checks(page, "advances", screenshots / "detail" if screenshots else None)
    at("returned-method").select_option("CASH")
    at("return-save").click()
    expect(status).to_have_text("Devolução registrada.")
    expect(facts).to_contain_text("SituaçãoAcertado")
    expect(facts).to_contain_text("Em abertoR$ 0,00")
    expect(at("return")).to_be_hidden()
    expect(at("list").locator("li")).to_have_count(1)

    # The giving is not offered while something uses it; a settlement is.
    expect(at("entry").locator("option")).to_have_count(4)
    assert "Entrega" not in at("entry").inner_text()
    at("entry").select_option(index=1)
    at("reason").fill("Pedágio de outra viagem")
    at("undo").click()
    expect(status).to_have_text("Estorno registrado.")
    assert "A despesa volta a ficar a pagar." in said[-1], said[-1]
    expect(entries.last).to_contain_text("Estorno do acerto · R$ 32,50 · Pedágio de 11/12/2026")
    expect(facts).to_contain_text("Em abertoR$ 32,50")
    expect(at("cost").locator("option")).to_have_count(2)
    assert [command for command, _ in api.sent] == ["give", "settle", "settle", "return", "reverse"], api.sent
    at("mine").click()
    expect(at("detail")).to_be_hidden()
    expect(at("total")).to_have_text("Com você, a acertar: R$ 152,50 em 2 adiantamentos.")
    expect(at("list").locator("li li")).to_have_count(6)
    viewport_checks(page, "advances", screenshots / "own" if screenshots else None)
    assert not errors, errors
    context.close()

    # Every proposal references a live cost and remains unpaid until finance acts.
    api = Ledger()
    api.proposals = [
        dict(proposal_id=uid(325), expense_id=TOLL, expense_revision=1, advance_revision=1, amount_centavos="1200", state="PENDING"),
        dict(proposal_id=uid(326), expense_id=PARKING, expense_revision=1, advance_revision=1, amount_centavos="2700", state="PENDING"),
    ]
    context, page = session(browser, origin, api, errors, section="advances")
    page.locator("#advances-load").click()
    page.locator("#advances-list button").first.click()
    choices = page.locator("#advances-proposals")
    expect(choices).to_contain_text("Aguardando decisão")
    viewport_checks(page, "advances", screenshots / "proposals" if screenshots else None)
    choices.get_by_role("button", name="Recusar proposta").last.click()
    expect(choices).to_contain_text("Recusada")
    expect(page.locator("#advances-facts")).to_contain_text("Em abertoR$ 120,00")
    choices.get_by_role("button", name="Aprovar acerto").click()
    expect(choices).to_contain_text("Acerto aprovado")
    expect(page.locator("#advances-facts")).to_contain_text("Em abertoR$ 108,00")
    assert [name for name, _ in api.sent] == ["decline", "settle"]
    context.close()

    # An employee without the payment permission has only the own list.
    context, page = session(browser, origin, Ledger(["exp.expense.read"]), errors, section="advances")
    expect(page.locator("#advances-mine")).to_be_visible()
    for name in ("load", "all", "start", "give", "detail"):
        expect(page.locator("#advances-" + name)).to_be_hidden()
    assert not errors, errors
    context.close()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--screenshots", type=Path)
    args = parser.parse_args()
    if args.screenshots:
        for name in ("give", "settle", "detail", "own"):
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
    print("PASS: an advance given, settled with two costs, returned, one settlement undone, and the own list of the employee")


if __name__ == "__main__":
    main()
