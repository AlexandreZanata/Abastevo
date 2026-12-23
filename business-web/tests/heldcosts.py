#!/usr/bin/env python3
"""Local-only Chromium check of held fuelings and expenses with synthetic data."""
import argparse
import threading
from functools import partial
from http.server import ThreadingHTTPServer
from pathlib import Path

from playwright.sync_api import expect, sync_playwright

from checkpanel import AT, DIST, VEHICLE, Dist, session, uid
from tripreviews import BASE, DATA, DRIVER, SECOND, Reviews, viewport_checks

FUEL, TOLL, UNDO = (uid(i) for i in range(220, 223))
DIGEST = "sha256:" + "a" * 64
BRUNO = dict(employee_id=DRIVER, display_name="Bruno Sintético")


def held(item, kind, code, blocked=None, **cost):
    values = dict(entity_id=uid(230), product=None, unit=None, quantity_milli=None, paid_centavos=None, company_centavos=None, fill=None, payment_method=None, payer=None,
                  category=None, place_name=None, missing_reading_reason=None, expected_revision=None, reason=None, reading=None)
    return dict(review_item_id=item, operation_id=uid(231), operation_type=kind, payload_digest=DIGEST, code=code, state="OPEN", revision=1, occurred_at="2026-11-15T08:00:00Z",
                entry_zone="America/Sao_Paulo", received_at="2026-11-15T12:00:00Z", expires_at="2099-12-15T12:00:00Z", asset_id=VEHICLE, asset_label="Caminhão 12 · FROTA-12 · ABC1D23",
                author=BRUNO, responsible=BRUNO if kind == "fueling.submit" else None, own_item=False, blocked_reason=blocked, cost=dict(values, **cost), trip=None, resolution=None)


class Costs(Reviews):
    def __init__(self):
        super().__init__()
        self.permissions = ["fuel.fueling.review", "exp.expense.review"]
        fuel = held(FUEL, "fueling.submit", "ACCESS_ENDED_BEFORE_RECEIPT", product="DIESEL_S10", unit="L", quantity_milli="48000", paid_centavos="29520", fill="FULL",
                    payment_method="CASH", payer="EMPLOYEE", place_name="Posto Sintético da Rodovia", reading=dict(kind="ODOMETER", value="184330000"))
        fuel["trip"] = dict(trip_id=uid(232), linkable=True)
        self.queues = {"fuelings": [fuel, held(UNDO, "fueling.cancel", "PERIOD_LOCKED", "HELD_CHANGE", expected_revision=1, reason="Outro veículo")],
                       "expenses": [held(TOLL, "expense.submit", "PERMISSION_CHANGED", category="TOLL", payer="EMPLOYEE", paid_centavos="1250", company_centavos="1250")]}
        self.sent = []

    def answer(self, path, body, csrf):
        tail = path[len(BASE):] if path.startswith(BASE) else ""
        if not tail.startswith("sync/reviews/"):
            return super().answer(path, body, csrf)
        kind, *rest = tail[len("sync/reviews/"):].split("/")
        rows = self.queues[kind]
        if rest == ["list"]:
            return 200, dict(**DATA, items=[r for r in rows if body.get("state", r["state"]) == r["state"]], next_cursor="")
        row = next(r for r in rows if r["review_item_id"] == rest[0])
        if rest[1] == "read":
            return 200, dict(**DATA, **row)
        assert body["revision"] == 1 and body["schema_version"] == 1
        self.sent.append(body)
        outcome = "ACCEPTED" if body["decision"] == "ACCEPT" else "REFUSED"
        answer = dict(schema_version=1, operation_id=row["operation_id"], payload_digest=DIGEST, review_item_id=row["review_item_id"], resolution_id=body["operation_id"],
                      review_revision=2, outcome=outcome, reason=body["reason"], resolved_at=AT, entity_revision=1 if outcome == "ACCEPTED" else None)
        row.update(state="RESOLVED_" + outcome, revision=2, resolution=answer)
        return 200, dict(**DATA, resolution=answer, replayed=False)


def exercise(browser, origin, screenshots):
    api, errors = Costs(), []
    context, page = session(browser, origin, api, errors, section="heldcosts")
    expect(page.locator("#heldcosts-panel")).to_be_visible()
    page.locator("#heldcosts-load").press("Enter")
    rows = page.locator("#heldcosts-list > li")
    expect(rows).to_have_count(2)
    for text in ["Diesel S10 · 48 L", "295,20", "Caminhão 12", "Bruno Sintético", "terminou antes do envio"]:
        expect(rows.first).to_contain_text(text)
    rows.first.get_by_role("button").press("Enter")
    expect(page.locator("#heldcosts-heading")).to_be_focused()
    for text in ["184.330 km", "Funcionário", "Dinheiro", "Posto Sintético da Rodovia", "Será vinculado"]:
        expect(page.locator("#heldcosts-fields")).to_contain_text(text)
    expect(page.locator("#heldcosts-fields dt", has_text="Responsável")).to_have_count(0)
    viewport_checks(page, "heldcosts", screenshots)
    page.locator("#heldcosts-action").select_option("ACCEPT")
    with page.expect_event("dialog") as prompt:
        page.locator("#heldcosts-apply").click()
    for text in ["Transportes Exemplo", "Diesel S10 · 48 L", "Caminhão 12", "Bruno Sintético"]:
        assert text in prompt.value.message, prompt.value.message
    expect(page.locator("#heldcosts-status")).to_contain_text("ainda precisa da aprovação")
    expect(rows).to_have_count(1)

    # A held cancellation has no acceptance and needs a reason.
    rows.first.get_by_role("button").click()
    expect(page.locator("#heldcosts-help")).to_contain_text("não pode ser aplicado depois")
    expect(page.locator("#heldcosts-action option")).to_have_count(2)
    page.locator("#heldcosts-action").select_option("REFUSE")
    page.locator("#heldcosts-apply").click()
    expect(page.locator("#heldcosts-reason")).to_be_focused()
    page.locator("#heldcosts-reason").fill("Período já conferido")
    page.locator("#heldcosts-apply").click()
    expect(page.locator("#heldcosts-status")).to_contain_text("Nenhum custo foi criado")
    expect(rows).to_have_count(0)

    page.locator("#heldcosts-queue").select_option("EXPENSE")
    expect(rows).to_have_count(1)
    expect(rows.first).to_contain_text("Pedágio")
    page.locator("#heldcosts-filter").select_option("RESOLVED_REFUSED")
    expect(page.locator("#heldcosts-status")).to_contain_text("Nenhum registro nesta situação")
    page.locator("#heldcosts-queue").select_option("FUELING")
    expect(rows).to_have_count(1)
    rows.first.get_by_role("button").click()
    expect(page.locator("#heldcosts-fields")).to_contain_text("Período já conferido")
    expect(page.locator("#heldcosts-decision")).to_be_hidden()
    assert [body["decision"] for body in api.sent] == ["ACCEPT", "REFUSE"]
    assert DIGEST not in page.content() and DRIVER not in page.content()
    page.locator("#organization-select").select_option(SECOND)
    page.locator("#organization-open").click()
    expect(page.locator("#heldcosts-panel")).to_be_hidden()
    assert "Bruno Sintético" not in page.content() and "Período já conferido" not in page.content()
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
    print("Held costs browser check: PASS")


if __name__ == "__main__":
    main()
