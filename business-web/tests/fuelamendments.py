#!/usr/bin/env python3
"""Local-only Chromium check of a proposed correction of an approved fueling, with synthetic data."""
import argparse
import threading
from functools import partial
from http.server import ThreadingHTTPServer
from pathlib import Path

from playwright.sync_api import expect, sync_playwright

from checkpanel import AT, DIST, Dist, error, session, uid
from tripreviews import BASE, FUEL, Reviews, event, viewport_checks

REASON = "O comprovante mostra 108 litros"
REFUSED = "O comprovante mostra 148 litros"
NOTE = "Duas bombas para o mesmo caminhão"
OTHER = uid(96)


class Amendments(Reviews):
    """This browser proposes as one person and decides as another one."""

    def __init__(self):
        super().__init__()
        self.permissions = self.permissions + ["fuel.fueling.amend"]
        self.corrected()
        values = {key: self.fuel[key] for key in ("quantity", "paid_centavos", "revision", "fill", "receipt_document_id")}
        for sequence, kind, state in ((5, "OPEN", "IN_REVIEW"), (6, "APPROVE", "APPROVED")):
            self.fuel_history.append(event(sequence, kind, state, warning_notes={}, fuel_entered_tank=None, **values))
        self.fuel.update(state="APPROVED", sequence=6)
        self.proposals, self.commands, self.mine, self.locked_amount, self.levels = [], [], True, False, False

    @property
    def open(self):
        return next((p for p in self.proposals if p["state"] == "PENDING"), None)

    def answer(self, path, body, csrf):
        root = BASE + f"fuelings/{FUEL}/"
        if path == BASE + "fuelings/review/list" and self.open:
            return 200, dict(data_mode="SYNTHETIC", items=[dict(self.fuel, amendment_pending=True)], next_cursor="")
        if path.startswith(root + "amendments/"):
            command = path[len(root + "amendments/"):]
            assert body["revision"] == self.fuel["sequence"], body
            self.commands.append((command, body))
            state = {"propose": "PENDING", "withdraw": "WITHDRAWN"}.get(command) or {"APPROVE": "APPROVED", "REFUSE": "REFUSED"}[body["decision"]]
            if command == "propose":
                assert not self.open, "two open proposals"
                self.proposals.insert(0, dict(amendment_id=body["operation_id"], state=state, sequence=self.fuel["sequence"], quantity=body["quantity"], paid_centavos=body["paid_centavos"],
                                              fill=body["fill"], reason=body["reason"], recorded_at=AT, decision_reason="", warnings=["SIMILAR_FUELING"],
                                              similar=[dict(fueling_id=OTHER, revision=1, state="APPROVED", occurred_at=AT, quantity="108000", paid_centavos="70092", decided=False, reason="")]))
            else:
                change = self.open
                if not change or change["amendment_id"] != body["amendment_id"]:
                    return error(409, "CONFLICT")
                if command == "decide" and self.mine:
                    return error(409, "SELF_APPROVAL")
                step = change.get("approvals")
                if state == "APPROVED" and step and not step["given"]:
                    step.update(given=[dict(recorded_at=AT, reason=body["reason"], warning_notes=body["warning_notes"])], open_to_you=False)
                    return 200, dict(amendment_id=change["amendment_id"], amendment_state="PENDING", approval_step=1, sequence=self.fuel["sequence"], state="APPROVED", replayed=False)
                if step:
                    change["approvals"] = dict(given=step["given"], open_to_you=False)
                change.update(state=state, decided_at=AT, decision_reason=body.get("reason", ""), warnings=[], similar=[])
                if state == "APPROVED":
                    self.fuel.update({key: change[key] for key in ("quantity", "paid_centavos", "fill")}, revision=self.fuel["revision"] + 1, sequence=self.fuel["sequence"] + 1)
                    values = {key: self.fuel[key] for key in ("quantity", "paid_centavos", "revision", "fill", "receipt_document_id")}
                    self.fuel_history.append(event(self.fuel["sequence"], "AMEND", "APPROVED", body.get("reason", ""), warning_notes=body["warning_notes"], fuel_entered_tank=None, **values))
            if state == "PENDING" and self.levels:
                self.proposals[0]["approvals"] = dict(required=2, given=[], open_to_you=True)
            return 200, dict(amendment_id=self.proposals[0]["amendment_id"], amendment_state=state, sequence=self.fuel["sequence"], state="APPROVED", replayed=False)
        status, reply = super().answer(path, body, csrf)
        if path == root + "review/read" and status == 200:
            reply.update(warnings=[], amount_locked=self.locked_amount, voidable=not self.open and self.fuel["state"] == "APPROVED", amendments=[dict(p, mine=self.mine) for p in self.proposals])
            if self.open:
                reply["amendment_pending"] = True
        return status, reply


def exercise(browser, origin, screenshots):
    api, errors = Amendments(), []
    context, page = session(browser, origin, api, errors, section="fuels")
    part = lambda name: page.locator("#fuels-" + name)
    fields, status, propose, decision, void = part("fields"), part("status"), part("amend-propose"), part("amend-decision"), part("void")
    part("all").click()
    part("list").get_by_role("button").click()
    expect(propose).to_be_visible()
    expect(void).to_be_visible()
    expect(decision).to_be_hidden()
    expect(part("amend-withdraw")).to_be_hidden()
    expect(part("amend-quantity")).to_have_value("148")
    expect(part("amend-paid")).to_have_value("960,52")
    expect(part("amend-fill")).to_have_value("PARTIAL")
    part("amend-why").fill(REASON)
    part("amend-why").press("Enter")
    expect(status).to_contain_text("Mude a quantidade, o valor ou o tanque")
    part("amend-quantity").fill("1.080")
    part("amend-paid").fill("70092,123")
    propose.get_by_role("button").click()
    expect(status).to_contain_text("até três casas decimais")
    assert not api.commands, "a wrong value was sent"
    viewport_checks(page, "fuels", None)
    part("amend-quantity").fill("108")
    part("amend-paid").fill("700,92")
    part("amend-fill").select_option("FULL")
    if screenshots:
        viewport_checks(page, "fuels", screenshots / "propose")
    part("amend-why").press("Enter")
    expect(status).to_contain_text("continuam valendo até outra pessoa decidir")
    assert {k: api.commands[0][1][k] for k in ("quantity", "paid_centavos", "fill", "reason")} == dict(quantity="108000", paid_centavos="70092", fill="FULL", reason=REASON)

    # The proposer sees both versions, cannot decide or void, and may withdraw.
    facts = part("amend-fields")
    expect(facts).to_contain_text("Proposta por você")
    expect(facts).to_contain_text("De 148 L para 108 L")
    expect(facts).to_contain_text("De R$ 960,52 para R$ 700,92")
    expect(facts).to_contain_text("De Parcial para Completo")
    expect(fields).to_contain_text("R$ 960,52")
    for hidden in (propose, void, decision):
        expect(hidden).to_be_hidden()
    viewport_checks(page, "fuels", screenshots and screenshots / "mine")
    part("amend-withdraw").click()
    expect(status).to_contain_text("Proposta retirada")
    expect(part("amend-past")).to_contain_text("Retirada em")
    expect(propose).to_be_visible()
    expect(part("amend-why")).to_have_value("")

    # Another person refuses the next one, and approves the last one.
    def again():
        api.mine = True
        part("amend-quantity").fill("108")
        part("amend-paid").fill("700,92")
        part("amend-fill").select_option("FULL")
        part("amend-why").fill(REASON)
        propose.get_by_role("button").click()
        expect(status).to_contain_text("Correção proposta")
        api.mine = False
        part("load").click()
        expect(part("list")).to_contain_text("Aprovado · Correção aguardando decisão")
        part("list").get_by_role("button").click()
        expect(decision).to_be_visible()

    again()
    expect(part("amend-withdraw")).to_be_hidden()
    action, why = part("amend-action"), part("amend-reason")
    action.select_option("REFUSE")
    expect(part("amend-notes")).to_be_hidden()
    assert why.evaluate("(e) => e.required")
    why.fill(REFUSED)
    why.press("Enter")
    expect(status).to_contain_text("Correção recusada")
    expect(part("amend-past")).to_contain_text(REFUSED)
    api.levels = True
    again()
    expect(part("amend-approvals")).to_contain_text("aprovação de 2 pessoas; ninguém aprovou ainda. Depois da sua, ainda faltará outra pessoa.")
    action.select_option("APPROVE")
    expect(part("amend-similar")).to_contain_text("R$ 700,92")
    note = part("amend-note-SIMILAR_FUELING")
    expect(note).to_be_visible()
    note.fill(NOTE)
    viewport_checks(page, "fuels", screenshots and screenshots / "decide")
    decision.get_by_role("button", name="Registrar decisão").click()
    # The first of two people leaves the approved version in effect.
    expect(status).to_contain_text("depois da aprovação de outra pessoa")
    expect(facts).to_contain_text("1 de 2. 1ª aprovação em")
    expect(facts).to_contain_text(NOTE)
    expect(fields).to_contain_text("R$ 960,52")
    assert action.locator("option[value=APPROVE]").evaluate("(e) => e.disabled"), "the same person may approve again"
    viewport_checks(page, "fuels", screenshots and screenshots / "step")
    api.open["approvals"]["open_to_you"] = True
    part("reload").click()
    expect(part("amend-approvals")).to_contain_text("A sua aprovação é a última.")
    action.select_option("APPROVE")
    note.fill(NOTE)
    decision.get_by_role("button", name="Registrar decisão").click()
    expect(status).to_contain_text("Correção aprovada")
    expect(part("amend-past").locator("> li").first).to_contain_text("1ª aprovação em")
    expect(part("heading")).to_have_text("Diesel S10 · R$ 700,92 · versão 3")
    history = part("history").locator("> li")
    expect(history.last).to_contain_text("Correção aprovada")
    expect(history.last).to_contain_text(NOTE)
    expect(history.nth(-2)).to_contain_text("Aprovação")
    expect(part("list")).to_contain_text("Nenhum abastecimento pendente")
    viewport_checks(page, "fuels", screenshots and screenshots / "approved")

    # A card statement line holds the amount.
    api.locked_amount = True
    part("reload").click()
    expect(part("amend-paid-help")).to_contain_text("fatura do cartão")
    assert part("amend-paid").evaluate("(e) => e.readOnly")
    assert [name for name, _ in api.commands] == ["propose", "withdraw", "propose", "decide", "propose", "decide", "decide"], api.commands
    assert not errors, errors
    context.close()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--screenshots", type=Path)
    args = parser.parse_args()
    for step in ("propose", "mine", "decide", "step", "approved") if args.screenshots else ():
        (args.screenshots / step).mkdir(parents=True, exist_ok=True)
    server = ThreadingHTTPServer(("127.0.0.1", 0), partial(Dist, directory=str(DIST)))
    threading.Thread(target=server.serve_forever, daemon=True).start()
    try:
        with sync_playwright() as playwright:
            browser = playwright.chromium.launch()
            exercise(browser, f"http://127.0.0.1:{server.server_port}", args.screenshots)
            browser.close()
    finally:
        server.shutdown()
    print("PASS: a correction is proposed, withdrawn, refused and approved by two people, and the card holds the amount")


if __name__ == "__main__":
    main()
