#!/usr/bin/env python3
"""Local-only Chromium check of an approved expense divided among cost centres and vehicles, with synthetic data."""
import argparse
import threading
from functools import partial
from http.server import ThreadingHTTPServer
from pathlib import Path

from playwright.sync_api import expect, sync_playwright

from checkpanel import AT, DIST, VEHICLE, Dist, error, session, uid
from expensereviews import EXPENSE, ORIGINAL, ExpenseSession
from tripreviews import BASE, DATA, SECOND, event, viewport_checks

PLACES = {uid(500): ("Obra do anel viário", "OB-1"), uid(501): ("Fazenda", "FZ-2"), uid(502): ("Contrato com um nome bastante comprido de cliente", "CT-3")}
TRUCKS = {uid(510): ("Caminhão norte", "NOR1T01"), uid(511): ("Caminhão sul", "SUL1T02")}
WHY = "Serviço para três contratos"


class Splits(ExpenseSession):
    """An expense approved for R$ 50,00 of R$ 60,10."""

    def __init__(self):
        super().__init__(False, [event(1, "SUBMIT", "SUBMITTED", revision=1, **ORIGINAL), event(2, "OPEN", "IN_REVIEW", revision=1, **ORIGINAL),
                                 event(3, "APPROVE", "APPROVED", "Dez reais foram particulares", revision=1, approved_company_centavos="5000", **ORIGINAL)])
        self.permissions = ["exp.expense.review", "fleet.asset.read", "org.settings.read"]
        self.versions, self.saved, self.full = [], [], False

    def answer(self, path, body, csrf):
        tail = path[len(BASE):] if path.startswith(BASE) else ""
        if tail == "settings/places/list":
            assert body["kind"] == "COST_CENTRE", body
            ids = list(PLACES)
            page = ids[2:] if body.get("cursor") else ids[:2]
            return 200, dict(**DATA, items=[dict(id=i, name=PLACES[i][0], code=PLACES[i][1]) for i in page], next_cursor="" if body.get("cursor") else "more")
        if tail == "fleet/assets/list":
            return 200, dict(**DATA, items=[dict(id=i, name=name, kind="VEHICLE", state="ACTIVE", fleet_number="", plate=plate, serial_number="", usage_basis="DISTANCE",
                                                 category=dict(id=uid(520), label="Frota"), tanks=[], expected_consumption=[], unit_id=uid(80), revision=1, **DATA) for i, (name, plate) in TRUCKS.items()], next_cursor="")
        if tail == f"expenses/{EXPENSE}/split/read":
            return 200, dict(expense_id=EXPENSE, state="APPROVED", sequence=3, split_version=len(self.versions), amount_centavos="5000",
                             asset=dict(id=VEHICLE, name="Caminhão de teste", code="FR-001"), cost_centre=dict(id=uid(501), name="Fazenda", code="FZ-2"), versions=self.versions)
        if tail == f"expenses/{EXPENSE}/split/save":
            assert body["revision"] == 3 and body["split_version"] == len(self.versions), body
            self.saved.append(body)
            if self.full:
                return error(409, "BUDGET_EXCEEDED")
            assert body["dimension"] == "NONE" and not body["parts"] or sum(int(p["amount_centavos"]) for p in body["parts"]) == 5000, body
            for old in self.versions:
                old["in_effect"] = False
            names = {**PLACES, **TRUCKS}
            self.versions.append(dict(split_version=len(self.versions) + 1, dimension=body["dimension"], amount_centavos="5000", reason=body["reason"], recorded_at=AT,
                                      in_effect=body["dimension"] != "NONE", parts=[dict(p, name=names[p["target_id"]][0], code=names[p["target_id"]][1]) for p in body["parts"]]))
            return 200, dict(split_version=len(self.versions), replayed=False)
        return super().answer(path, body, csrf)


def opened(page):
    page.locator("#expenses-all").click()
    page.locator("#expenses-list button").click()
    expect(page.locator("#expenses-heading")).to_be_focused()


def exercise(browser, origin, screenshots):
    api, errors, asked = Splits(), [], []
    context, page = session(browser, origin, api, errors, section="expenses")
    page.on("dialog", lambda dialog: asked.append(dialog.message.replace("\xa0", " ")))
    opened(page)
    part = {name: page.locator("#splits-" + name) for name in ("panel", "load", "now", "current", "edit", "dimension", "place", "add", "more", "level", "parts", "rest", "reason", "save", "end", "status", "past", "history")}
    expect(part["panel"]).to_be_visible()
    expect(part["edit"]).to_be_hidden()
    part["load"].click()
    expect(part["now"]).to_have_text("Sem divisão. R$ 50,00 em Caminhão de teste · FR-001 e Fazenda · FZ-2.")
    expect(part["add"]).to_be_disabled()
    expect(part["end"]).to_be_hidden()
    expect(part["reason"]).to_be_hidden()
    part["dimension"].select_option("COST_CENTRE")
    for name in (uid(500), uid(501)):
        part["place"].select_option(name)
        part["add"].click()
        expect(page.locator("#splits-part-" + name)).to_be_focused()
    part["more"].click()
    expect(part["more"]).to_be_hidden()
    expect(part["parts"].locator("li")).to_have_count(2)
    part["place"].select_option(uid(502))
    part["add"].press("Enter")
    fields = part["parts"].locator("input")
    fields.nth(0).fill("20,00")
    expect(part["rest"]).to_have_text("Falta distribuir R$ 30,00 de R$ 50,00.")
    fields.nth(1).fill("40")
    expect(part["rest"]).to_have_text("As partes passam R$ 10,00 do valor aprovado.")
    fields.nth(1).fill("1.000,00")
    expect(part["rest"]).to_contain_text("Confira os valores")
    part["save"].click()
    expect(part["status"]).to_contain_text("Informe a parte de cada destino")
    part["level"].click()
    assert [f.input_value() for f in fields.all()] == ["16,67", "16,67", "16,66"], "equal parts"
    expect(part["rest"]).to_have_text("As partes somam R$ 50,00.")
    part["save"].click()
    expect(part["status"]).to_contain_text("motivo")
    assert not api.saved and not asked, "a wrong split was sent"
    part["reason"].fill(WHY)
    viewport_checks(page, "expenses", screenshots)
    rename(screenshots, "split-form")
    # The budget of one place is full: nothing is lost on screen.
    api.full = True
    part["reason"].press("Enter")
    expect(part["status"]).to_contain_text("acima do limite do orçamento")
    assert [f.input_value() for f in fields.all()] == ["16,67", "16,67", "16,66"]
    expect(part["reason"]).to_have_value(WHY)
    api.full = False
    part["save"].click()
    expect(part["status"]).to_contain_text("O total da empresa não mudou")
    assert "Dividir R$ 50,00 na empresa Transportes Exemplo?" in asked[-1] and "Fazenda · FZ-2: R$ 16,67" in asked[-1], asked
    assert [p["amount_centavos"] for p in api.saved[-1]["parts"]] == ["1667", "1667", "1666"], api.saved
    assert api.saved[0]["operation_id"] != api.saved[1]["operation_id"]
    expect(part["now"]).to_contain_text("Dividido entre centros de custo")
    expect(part["current"].locator("li")).to_have_count(3)
    # Between vehicles instead: the places of the other kind leave the screen.
    part["dimension"].select_option("ASSET")
    expect(part["parts"].locator("li")).to_have_count(0)
    for name in TRUCKS:
        part["place"].select_option(name)
        part["add"].click()
    fields.nth(0).fill("49,99")
    fields.nth(1).fill("0,01")
    part["reason"].fill("Era o seguro dos dois")
    part["save"].click()
    expect(part["now"]).to_contain_text("Dividido entre veículos e equipamentos")
    part["reason"].fill("Era só de um")
    part["end"].click()
    expect(part["now"]).to_contain_text("Sem divisão")
    assert api.saved[-1]["dimension"] == "NONE" and "A divisão fica no histórico" in asked[-1]
    part["past"].locator("summary").click()
    expect(part["history"].locator("> li")).to_have_count(3)
    expect(part["history"]).to_contain_text(WHY)
    expect(part["history"]).to_contain_text("Caminhão sul · SUL1T02 R$ 0,01")
    viewport_checks(page, "expenses", screenshots)
    rename(screenshots, "split-history")
    # Nothing stays on the page of another company.
    page.locator("#organization-select").select_option(SECOND)
    page.locator("#organization-open").click()
    expect(page.locator("#expenses-panel")).to_be_hidden()
    assert WHY not in page.content() and "SUL1T02" not in page.content()
    context.close()
    assert not errors, errors


def rename(screenshots, name):
    if screenshots:
        for width in (360, 768, 1440):
            (screenshots / f"expenses-{width}-{'dark' if width == 768 else 'light'}.png").rename(screenshots / f"{name}-{width}.png")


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
    print("PASS: an approved expense divided among cost centres, then vehicles, and given back")


if __name__ == "__main__":
    main()
