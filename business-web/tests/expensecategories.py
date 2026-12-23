#!/usr/bin/env python3
"""Local-only Chromium check of the expense categories of a company and of the one chosen for an expense, with synthetic data."""
import argparse
import threading
from functools import partial
from http.server import ThreadingHTTPServer
from pathlib import Path

from playwright.sync_api import expect, sync_playwright

from checkpanel import AT, DIST, Dist, error, session
from expensereviews import EXPENSE, ORIGINAL, ExpenseSession
from expensesplits import opened
from tripreviews import BASE, SECOND, event, viewport_checks
from panels import open_section

LONG = "Contrato com um nome bastante comprido de uma categoria nova"


class Categories(ExpenseSession):
    """A parking expense that the reviewer puts under a category of the company."""

    def __init__(self):
        super().__init__(False, [event(1, "SUBMIT", "SUBMITTED", revision=1, **ORIGINAL), event(2, "OPEN", "IN_REVIEW", revision=1, **ORIGINAL)])
        self.permissions = ["exp.expense.review", "org.settings.manage"]
        self.fixed = ORIGINAL["category"]
        self.items, self.choices, self.sent = {}, [], []

    def answer(self, path, body, csrf):
        tail = path[len(BASE):] if path.startswith(BASE) else ""
        if tail == "expense-categories/list":
            items = sorted(self.items.values(), key=lambda c: (c["state"], c["name"]))
            return 200, dict(items=items, limit=100)
        if tail == "expense-categories/save":
            self.sent.append(body)
            same = [c for c in self.items.values() if c["state"] == "ACTIVE" and c["name"].lower() == body.get("name", "").lower() and c["category_id"] != body.get("category_id")]
            if same:
                status, reply = error(422, "VALIDATION_FAILED")
                reply["error"]["details"] = [dict(field="name", code="DUPLICATE")]
                return status, reply
            if body["action"] == "CREATE":
                key = body["operation_id"]
                self.items[key] = dict(category_id=key, category_version=1, category=body["category"], name=body["name"], state="ACTIVE", changed_at=AT)
            else:
                key = body["category_id"]
                item = self.items[key]
                assert body["category_version"] == item["category_version"] and item["state"] == "ACTIVE", body
                item["category_version"] += 1
                item.update(dict(name=body["name"]) if body["action"] == "RENAME" else dict(state="RETIRED"))
            return 200, dict(category_id=key, category_version=self.items[key]["category_version"], replayed=False)
        if tail == f"expenses/{EXPENSE}/category/read":
            options = [{k: c[k] for k in ("category_id", "category_version", "name")} for c in self.items.values() if c["state"] == "ACTIVE" and c["category"] == self.fixed]
            return 200, dict(expense_id=EXPENSE, sequence=len(self.history), category=self.fixed, choice_revision=len(self.choices), choices=self.choices, options=options)
        if tail == f"expenses/{EXPENSE}/category/set":
            assert body["revision"] == len(self.history) and body["choice_revision"] == len(self.choices), body
            self.sent.append(body)
            for old in self.choices:
                old["in_effect"] = False
            choice = dict(choice_revision=len(self.choices) + 1, category=self.fixed, recorded_at=AT, in_effect=body["category_id"] != "NONE")
            if choice["in_effect"]:
                item = self.items[body["category_id"]]
                assert body["category_version"] == item["category_version"], body
                choice.update({k: item[k] for k in ("category_id", "category_version", "name")})
            self.choices.append(choice)
            return 200, dict(choice_revision=len(self.choices), replayed=False)
        return super().answer(path, body, csrf)


def exercise(browser, origin, screenshots):
    api, errors, asked = Categories(), [], []
    context, page = session(browser, origin, api, errors, section="categories")
    page.on("dialog", lambda dialog: asked.append(dialog.message))
    part = {name: page.locator("#categories-" + name) for name in ("panel", "load", "edit", "fixed", "name", "note", "save", "cancel", "active", "past", "retired", "status")}
    expect(part["edit"]).to_be_hidden()
    part["load"].click()
    expect(part["status"]).to_have_text("A empresa usa só as categorias fixas.")
    part["name"].fill("Zona azul")
    part["save"].click()
    expect(part["status"]).to_have_text("Selecione a categoria fixa.")
    expect(part["name"]).to_have_value("Zona azul")
    assert not api.sent, "an incomplete category was sent"
    part["fixed"].select_option("PARKING")
    part["name"].press("Enter")
    expect(part["status"]).to_contain_text("Categoria criada")
    expect(part["active"].locator("li")).to_have_count(1)
    expect(part["name"]).to_have_value("")
    part["fixed"].select_option("PARKING")
    part["name"].fill("ZONA AZUL")
    part["save"].click()
    expect(part["status"]).to_have_text("Já existe uma categoria ativa com este nome.")
    expect(part["name"]).to_have_value("ZONA AZUL")
    part["name"].fill(LONG)
    part["save"].click()
    expect(part["active"].locator("li")).to_have_count(2)
    part["fixed"].select_option("OTHER")
    part["name"].fill("Lavagem")
    part["save"].click()
    expect(part["active"].locator("li")).to_have_count(3)
    page.get_by_role("button", name="Mudar o nome de Zona azul").click()
    expect(part["name"]).to_be_focused()
    expect(part["name"]).to_have_value("Zona azul")
    expect(part["fixed"]).to_be_hidden()
    expect(part["note"]).to_contain_text("As despesas anteriores continuam com Zona azul.")
    viewport_checks(page, "categories", screenshots)
    part["cancel"].click()
    expect(part["name"]).to_have_value("")
    expect(part["fixed"]).to_be_visible()

    # The reviewer sees only the ones under the fixed category of the expense.
    open_section(page, "expenses")
    opened(page)
    choice = {name: page.locator("#category-" + name) for name in ("panel", "load", "now", "edit", "pick", "save", "status", "past", "history")}
    expect(choice["edit"]).to_be_hidden()
    choice["load"].click()
    expect(choice["now"]).to_have_text("Sem categoria da empresa. A despesa está em Estacionamento.")
    assert [o.inner_text() for o in choice["pick"].locator("option").all()] == ["Selecione uma opção", "Zona azul", LONG]
    choice["save"].click()
    expect(choice["status"]).to_have_text("Selecione a nova categoria.")
    expect(choice["pick"]).to_be_focused()
    choice["pick"].select_option(label="Zona azul")
    choice["save"].click()
    expect(choice["now"]).to_have_text("Zona azul, dentro de Estacionamento.")
    expect(choice["status"]).to_contain_text("continuam pela categoria fixa")

    # Renamed and retired in the settings: the expense keeps the name.
    open_section(page, "categories")
    page.get_by_role("button", name="Mudar o nome de Zona azul").click()
    part["name"].fill("Zona azul digital")
    part["save"].click()
    expect(part["status"]).to_contain_text("continuam com o nome antigo")
    page.get_by_role("button", name="Encerrar Zona azul digital").click()
    expect(part["active"].locator("li")).to_have_count(2)
    assert "Encerrar a categoria Zona azul digital de Transportes Exemplo?" in asked[-1], asked
    part["past"].locator("summary").click()
    expect(part["retired"]).to_contain_text("Zona azul digital · Estacionamento · Encerrada em")
    open_section(page, "expenses")
    choice["load"].click()
    expect(choice["status"]).to_have_text("Categoria consultada.")
    expect(choice["now"]).to_have_text("Zona azul, dentro de Estacionamento.")
    assert [o.inner_text() for o in choice["pick"].locator("option").all()] == ["Selecione uma opção", "Nenhuma, só a categoria fixa", LONG]
    choice["pick"].select_option(label=LONG)
    choice["pick"].press("Tab")
    choice["save"].press("Enter")
    expect(choice["now"]).to_contain_text(LONG)
    choice["pick"].select_option(label="Nenhuma, só a categoria fixa")
    choice["save"].click()
    expect(choice["now"]).to_contain_text("Sem categoria da empresa")
    assert api.sent[-1]["category_id"] == "NONE" and "category_version" not in api.sent[-1], api.sent[-1]
    choice["past"].locator("summary").click()
    expect(choice["history"].locator("li")).to_have_count(3)
    expect(choice["history"]).to_contain_text("Categoria retirada")
    viewport_checks(page, "expenses", screenshots)
    page.locator("#organization-select").select_option(SECOND)
    page.locator("#organization-open").click()
    expect(page.locator("#expenses-panel")).to_be_hidden()
    assert LONG not in page.content() and "Zona azul" not in page.content()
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
    print("PASS: expense categories of the company, created, renamed and retired, and the one of an expense")


if __name__ == "__main__":
    main()
