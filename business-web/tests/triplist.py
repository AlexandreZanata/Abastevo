#!/usr/bin/env python3
"""Local-only Chromium check of the approvals inbox, the company trips and the expense states with synthetic data."""
import argparse
import threading
from functools import partial
from http.server import ThreadingHTTPServer
from pathlib import Path

from playwright.sync_api import expect, sync_playwright

from checkpanel import DIST, VEHICLE, Dist, error, session, uid
from tripreviews import BASE, DATA, SECOND, TRIP, Reviews, event, viewport_checks
from panels import offered, open_section

OPEN, DRIVER, EXPENSE, WAITING, HELD = (uid(i) for i in range(300, 305))
LABEL = "Caminhão 12 · FROTA-12 · ABC1D23"


def fact(kind, at, reason=None, received="2026-11-16T12:15:00Z"):
    return dict(fact_type=kind, at=at, received_at=received, reason=reason)


class Company(Reviews):
    def __init__(self):
        super().__init__()
        self.permissions = ["trip.trip.read", "trip.trip.review", "fuel.fueling.review", "exp.expense.review", "maint.workorder.review"]
        self.offline = set()
        self.bodies = []
        reading = lambda value: dict(kind="ODOMETER", value=value, missing_reason=None, corrected=False)
        self.done = dict(trip_id=TRIP, asset_id=VEHICLE, asset_label=LABEL, responsible_membership_id=DRIVER, responsible_name="João Sintético",
                         started_at="2026-11-16T08:00:00Z", ended_at="2026-11-16T12:10:00Z", ended_by="FINISH", reporting_day="2026-11-16",
                         operational_state="COMPLETED", review_state="SUBMITTED", held_records=1)
        self.running = dict(self.done, trip_id=OPEN, asset_label="Van 3 · FROTA-03", started_at="2026-11-17T08:00:00Z", ended_at=None, ended_by=None, reporting_day="2026-11-17",
                            operational_state="IN_PROGRESS", review_state="DRAFT", held_records=0)
        self.view = dict(self.done, revision=1, effective_revision=0, operational_revision=2, received_at="2026-11-16T08:01:00Z", start_reading=reading("184320000"),
                         final_reading=reading("184504000"), usage=dict(revision=1, status="MEASURED", kind="ODOMETER", distance="184000", reason=None),
                         history=self.trip_history, closure=None, timeline_truncated=False,
                         handovers=[dict(handed_over_at="2026-11-16T10:00:00Z", from_name="Bruno Sintético", to_name="João Sintético", reason="Troca de turno")],
                         timeline=[fact("START", "2026-11-16T08:00:00Z"), fact("HANDOVER", "2026-11-16T10:00:00Z", "Troca de turno", "2026-11-16T10:00:00Z"),
                                   fact("STOP", "2026-11-16T10:20:00Z"), fact("DEPARTURE", "2026-11-16T10:45:00Z"), fact("FINISH", "2026-11-16T12:10:00Z")])
        money = dict(category="TOLL", payer="EMPLOYEE", paid_centavos="3250", company_centavos="3250", revision=1)
        self.steps = [event(1, "SUBMIT", "SUBMITTED", **money), event(2, "OPEN", "IN_REVIEW", **money), event(3, "APPROVE", "APPROVED", **money)]
        self.approved = dict(money, expense_id=EXPENSE, asset_id=VEHICLE, reporting_day="2026-11-16", sequence=3, state="APPROVED")
        self.waiting = dict(money, expense_id=WAITING, asset_id=VEHICLE, reporting_day="2026-11-17", sequence=1, state="SUBMITTED", category="PARKING", company_centavos="1000")

    def answer(self, path, body, csrf):
        tail = path[len(BASE):] if path.startswith(BASE) else ""
        page = lambda items: (200, dict(**DATA, items=items, next_cursor=""))
        self.bodies.append((tail, body))
        if tail in self.offline:
            return error(503, "UNAVAILABLE")
        if tail == "trips/list":
            rows = [self.running, self.done]
            return page([r for r in rows if body.get("operational_state") in (None, r["operational_state"]) and body.get("from_day", "") <= r["reporting_day"]])
        if tail == f"trips/{TRIP}/read":
            return 200, dict(**DATA, **self.view)
        if tail == "expenses/review/list":
            rows = [self.waiting, self.approved]
            if body.get("trip_id"):
                return page([self.approved])
            if body.get("state"):
                return page([r for r in rows if r["state"] == body["state"]])
            return page(rows if body.get("history") else [self.waiting])
        if tail == f"expenses/{EXPENSE}/review/read":
            return 200, dict(**self.approved, history=self.steps, attachments=[])
        if tail.startswith("sync/reviews/"):
            held = tail == "sync/reviews/trips/list" and body.get("state") == "EXPIRED_UNRESOLVED"
            return page([self.held()] if held else [])
        if tail == "maintenance/work-orders/review/list":
            return 200, dict(**DATA, work_orders=[])
        return super().answer(path, body, csrf)

    @staticmethod
    def held():
        return dict(review_item_id=HELD, operation_id=uid(310), operation_type="trip.event.record", payload_digest="sha256:" + "a" * 64, code="TRIP_ALREADY_CLOSED", state="EXPIRED_UNRESOLVED", revision=1,
                    author_account_id=uid(311), author_membership_id=DRIVER, author_employee_id=uid(312), enrollment_id=uid(313), received_at="2026-11-16T12:00:00Z",
                    expires_at="2026-12-16T12:00:00Z", resolution=None, conflicting_trips=[],
                    fact=dict(trip_id=TRIP, occurred_at="2026-11-16T12:30:00Z", entry_zone="America/Sao_Paulo", device_offset_seconds=0, asset_id=None, driver_employee_id=None, run_clock=None,
                              reading=None, missing_reading_reason=None, event=dict(type="NOTE", text="Portaria fechada"), submitted_revision=None, transition=None))


def exercise(browser, origin, screenshots):
    api, errors = Company(), []
    context, page = session(browser, origin, api, errors, section="triplist")
    at = lambda name: page.locator("#" + name)
    destinations = page.locator("#workspace-nav details", has=page.locator("summary", has_text="Operação")).locator("a:not([hidden])").all_text_contents()
    assert destinations[0] == "Aprovações pendentes" and "Viagens da empresa" in destinations, destinations
    assert not any(tail.startswith(("trips/", "expenses/", "fuelings/", "sync/")) for tail, _ in api.bodies)

    # One failed queue is named and never shown as empty.
    api.offline.add("fuelings/review/list")
    open_section(page, "approvals")
    at("approvals-load").focus()
    page.keyboard.press("Enter")
    expect(at("approvals-list").locator("> li")).to_have_count(7)
    expect(at("approvals-status")).to_contain_text("Pelo menos 3 registros aguardam decisão. Não foi possível consultar uma das filas.")
    row = lambda text: at("approvals-list").locator("> li").filter(has=page.locator("strong", has_text=text))
    expect(row("Orçamentos de manutenção")).to_contain_text("Nada aguardando.")
    expect(row("Orçamentos de manutenção").locator("button")).to_have_count(0)
    expect(page.locator("#approvals-list > li").nth(1)).to_contain_text("Isso não quer dizer que a fila está vazia")
    calls = len(api.bodies)
    at("approvals-pending").check()
    expect(row("Orçamentos de manutenção")).to_be_hidden()
    expect(page.locator("#approvals-list > li").nth(1)).to_be_visible()
    expect(row("Viagens retidas")).to_be_visible()
    assert len(api.bodies) == calls
    api.offline.clear()
    at("approvals-load").click()
    expect(at("approvals-status")).to_have_text("4 registros aguardam decisão.")
    viewport_checks(page, "approvals", screenshots)
    # The section opens on the situation where the record waits.
    row("Viagens retidas").locator("button").press("Enter")
    expect(at("heldtrips-title")).to_be_focused()
    expect(at("heldtrips-filter")).to_have_value("EXPIRED_UNRESOLVED")
    expect(at("heldtrips-list").locator("> li")).to_have_count(1)
    open_section(page, "approvals")
    page.get_by_role("button", name="Abrir seção · Despesas avulsas").click()
    expect(at("expenses-list").locator("> li")).to_have_count(1)
    expect(at("expenses-list")).to_contain_text("Parte da empresa em análise R$")

    # Every trip, with three separate texts.
    open_section(page, "triplist")
    at("triplist-load").focus()
    page.keyboard.press("Enter")
    rows = at("triplist-list").locator("> li")
    expect(rows).to_have_count(2)
    for text in ["Situação: Em andamento", "Sincronização: Recebida pelo servidor", "Análise: Ainda não enviada para análise", "ainda aberta"]:
        expect(rows.first).to_contain_text(text)
    for text in ["Situação: Concluída", "1 registro desta viagem aguarda conferência", "Análise: Aguardando análise"]:
        expect(rows.nth(1)).to_contain_text(text)
    at("triplist-operation").select_option("COMPLETED")
    at("triplist-from").fill("2026-11-20")
    at("triplist-to").fill("2026-11-10")
    sent = len(api.bodies)
    at("triplist-load").click()
    expect(at("triplist-status")).to_contain_text("Confira o período")
    assert len(api.bodies) == sent
    at("triplist-from").fill("2026-11-01")
    at("triplist-to").fill("2026-11-30")
    at("triplist-search").fill("abc-1d23")
    at("triplist-search").press("Enter")
    expect(rows).to_have_count(1)
    assert api.bodies[-1][1] == dict(limit=20, operational_state="COMPLETED", from_day="2026-11-01", to_day="2026-11-30", search="abc-1d23")
    expect(at("triplist-search")).to_have_value("abc-1d23")
    rows.first.locator("button").press("Enter")
    expect(at("triplist-heading")).to_be_focused()
    for text in ["João Sintético", "Concluída", "Recebida pelo servidor em", "Aguardando análise", "184.320 km", "184.504 km", "184 km pelo hodômetro · ainda não aprovado", "Encerrada pelo motorista em"]:
        expect(at("triplist-fields")).to_contain_text(text)
    expect(at("triplist-timeline").locator("> li")).to_have_count(5)
    expect(at("triplist-timeline").locator("> li").nth(1)).to_contain_text("De Bruno Sintético para João Sintético · Troca de turno")
    expect(at("triplist-timeline").locator("> li").nth(2)).to_contain_text("Parada · Recebido em")
    expect(at("triplist-costs").locator("> li")).to_have_count(2)
    expect(at("triplist-costs")).to_contain_text("Parte da empresa R$")
    viewport_checks(page, "triplist", screenshots)
    # Each cost opens in the section that decides it.
    at("triplist-costs").locator("button").nth(1).press("Enter")
    expect(at("expenses-heading")).to_be_focused()
    expect(at("expenses-history")).to_contain_text("Aprovação")
    open_section(page, "triplist")
    at("triplist-costs").locator("button").first.click()
    expect(at("fuels-heading")).to_be_focused()
    open_section(page, "triplist")
    at("triplist-held").click()
    expect(at("heldtrips-title")).to_be_focused()
    open_section(page, "triplist")
    at("triplist-analyse").click()
    expect(at("trips-heading")).to_be_focused()

    # Decided expenses are told apart by their state.
    open_section(page, "expenses")
    at("expenses-state").select_option("APPROVED")
    at("expenses-filter").press("Enter")
    expect(at("expenses-stamp")).to_contain_text("Histórico da empresa — Aprovada")
    expect(at("expenses-list").locator("> li")).to_have_count(1)
    expect(at("expenses-list")).to_contain_text("Parte da empresa R$")
    at("expenses-list").locator("button").click()
    expect(at("expenses-state")).to_have_value("APPROVED")
    viewport_checks(page, "expenses", screenshots)
    at("expenses-all").click()
    expect(at("expenses-state")).to_have_value("")
    expect(at("expenses-list").locator("> li")).to_have_count(2)

    # A member who only reads trips learns nothing about their costs.
    api.permissions = ["trip.trip.read"]
    at("organization-select").select_option(SECOND)
    at("organization-open").click()
    for name in ["approvals", "expenses"]:
        assert not offered(page, name), name
    expect(at("triplist-panel")).to_be_hidden()
    assert "João Sintético" not in page.content() and "Troca de turno" not in page.content()
    expect(at("triplist-search")).to_have_value("")
    at("organization-select").select_option(BASE.split("/")[3])
    at("organization-open").click()
    open_section(page, "triplist")
    assert not offered(page, "approvals")
    at("triplist-load").click()
    expect(rows).to_have_count(2)
    api.bodies.clear()
    rows.nth(1).locator("button").click()
    expect(at("triplist-costs")).to_contain_text("As despesas aparecem para quem analisa despesas.")
    expect(at("triplist-analyse")).to_be_hidden()
    expect(at("triplist-held")).to_be_hidden()
    assert [tail for tail, _ in api.bodies] == [f"trips/{TRIP}/read"], api.bodies
    assert page.evaluate("localStorage.length + sessionStorage.length") == 0
    assert not errors, errors
    context.close()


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
    print("Approvals, company trips and expense states browser check: PASS")


if __name__ == "__main__":
    main()
