#!/usr/bin/env python3
"""Local-only browser checks of approved integrations and private card imports."""
import argparse
import threading
from functools import partial
from http.server import ThreadingHTTPServer
from pathlib import Path

from playwright.sync_api import expect, sync_playwright

from checkpanel import AT, DIST, Dist, session, uid
from tripreviews import BASE, SECOND, Reviews, viewport_checks

ROOT = BASE + "integrations/connections/"
CONNECTION = uid(912)
SOURCE = uid(913)
TOKEN = "bound_preview-1"
HEADER = "transaction_id,fueling_id,occurred_at,currency,paid_centavos\n"
CSV = HEADER + f"{uid(914)},,{AT},BRL,36500\n{uid(915)},{uid(916)},{AT},BRL,2300\n"
ROWS = [dict(row=1, paid_centavos=36500, status="REVIEW_REQUIRED"), dict(row=2, paid_centavos=2300, status="LINKED")]


class Cards(Reviews):
    def __init__(self, manager=True):
        super().__init__()
        self.permissions = ["import.batch.run", "fuel.fueling.review"]
        if manager:
            self.permissions.append("integ.connection.manage")
        self.operation = None
        self.attempts = 0

    def answer(self, path, body, csrf):
        if not path.startswith(ROOT):
            return super().answer(path, body, csrf)
        assert csrf
        self.calls.append(path)
        route = path[len(ROOT):]
        if route == "list":
            return 200, dict(next_cursor="", connections=[
                dict(id=CONNECTION, provider="synthetic-card", kind="FUEL_CARD_STATEMENT", label="Abastecimento da frota",
                     state="ACTIVE", approval_current=True, revision=2, changed_at=AT),
                dict(id=uid(917), provider="synthetic-telemetry", kind="TELEMATICS", label="Telemetria",
                     state="DEGRADED", approval_current=False, revision=4, changed_at=AT)])
        assert body["csv"] == CSV and body["schema_version"] == 1 and body["source_account_id"] == SOURCE
        if route == CONNECTION + "/fuel-card/preview":
            assert "preview_token" not in body
            self.operation = body["operation_id"]
            return 200, dict(rows=ROWS, replayed=False, preview_token=TOKEN)
        assert route == CONNECTION + "/fuel-card/confirm"
        self.attempts += 1
        assert body["operation_id"] == self.operation and body["preview_token"] == TOKEN
        if self.attempts == 1:
            return 503, dict(error=dict(code="UNAVAILABLE"))
        return 200, dict(rows=ROWS, replayed=True)


def upload(page, content):
    page.locator("#connections-source").fill(SOURCE)
    page.locator("#connections-file").set_input_files({"name": "synthetic.csv", "mimeType": "text/csv", "buffer": content.encode()})
    page.locator("#connections-preview").click()


def exercise(browser, origin, screenshots):
    api, errors = Cards(), []
    context, page = session(browser, origin, api, errors, section="connections")
    panel = page.locator("#connections-panel")
    expect(panel).to_be_visible()
    assert not any(p.startswith(ROOT) for p in api.calls)
    page.locator("#connections-load").focus()
    page.keyboard.press("Enter")
    expect(panel).to_contain_text("A aprovação perdeu a validade")
    expect(panel.get_by_role("button", name="Ativar Telemetria", exact=True)).to_have_count(0)
    page.locator("#connections-choice").select_option(CONNECTION)
    upload(page, CSV.replace("BRL", "USD"))
    expect(page.locator("#connections-status")).to_contain_text("Confira o CSV")
    assert not api.operation
    page.locator("#connections-choice").select_option(CONNECTION)
    upload(page, CSV)
    expect(page.locator("#connections-result-title")).to_have_text("Prévia da conciliação")
    expect(panel).to_contain_text("388,00")
    expect(panel).to_contain_text("Vinculada a um abastecimento aprovado")
    assert not page.locator("#connections-file").input_value()
    assert not page.locator("#connections-source").input_value()
    assert not any(value in page.content() for value in (TOKEN, SOURCE, uid(914), uid(915), uid(916)))
    assert not api.attempts
    viewport_checks(page, "connections", screenshots)
    page.locator("#connections-confirm").click()
    retry = page.locator("#connections-retry")
    expect(retry).to_be_visible()
    expect(retry).to_be_enabled()
    retry.click()
    expect(page.locator("#connections-result-title")).to_have_text("Extrato confirmado")
    assert api.attempts == 2
    page.locator("#connections-discard").click()
    page.locator("#connections-choice").select_option(CONNECTION)
    upload(page, CSV)
    expect(page.locator("#connections-result")).to_be_visible()
    page.locator("#organization-select").select_option(SECOND)
    page.locator("#organization-open").click()
    expect(page.locator("#selected-company")).to_have_text("Entregas Modelo")
    expect(panel).to_be_hidden()
    assert not any(value in page.content() for value in (SOURCE, CONNECTION, "Abastecimento da frota", "388,00"))
    assert not errors and page.evaluate("localStorage.length + sessionStorage.length") == 0
    context.close()
    api = Cards(manager=False)
    context, page = session(browser, origin, api, errors, section="connections")
    expect(page.locator("#connections-load")).to_be_hidden()
    expect(page.locator("#connections-new")).to_be_hidden()
    page.locator("#connections-id").fill(CONNECTION)
    upload(page, CSV)
    expect(page.locator("#connections-result")).to_be_visible()
    assert [p for p in api.calls if p.startswith(ROOT)] == [ROOT + CONNECTION + "/fuel-card/preview"]
    assert not errors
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
    print("Connections and card statements browser check: PASS")


if __name__ == "__main__":
    main()
