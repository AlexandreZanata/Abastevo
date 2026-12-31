"""Capture alert decisions, shift coverage and reception using local test fixtures."""
import threading
from functools import partial
from http.server import ThreadingHTTPServer
from urllib.parse import urlparse

from playwright.sync_api import expect, sync_playwright

import connections
from checkpanel import Dist, session
from dispatchreview import Operations
from panels import open_section
from workfleet import Board
from workspace import DIST, ORIGIN


class Shifts(Operations):
    def route(self, route):
        if urlparse(route.request.url).path.endswith("/fleet/assets/coverage"):
            assert route.request.url.startswith(ORIGIN + "/")
            body = route.request.post_data_json
            first, second = body["asset_ids"]
            gap = dict(start=body["starts_at"], end=body["ends_at"])
            items = [dict(asset_id=first, window=dict(covered_by=1, gaps=[])),
                     dict(asset_id=second, window=dict(covered_by=0, gaps=[gap]))]
            return route.fulfill(headers={"Cache-Control": "no-store"}, json=dict(items=items, partial=True))
        return super().route(route)


def workspace(browser, api, section, errors):
    page = browser.new_page(viewport=dict(width=1360, height=900), locale="pt-BR",
                            timezone_id="America/Sao_Paulo", reduced_motion="reduce")
    page.on("pageerror", lambda error: errors.append(str(error)))
    page.route("**/*", api.route)
    page.clock.set_fixed_time("2026-11-20T13:10:04Z")
    page.goto(ORIGIN + "/empresas/")
    page.locator("#account-key").fill("a" * 32)
    page.locator("#account-key").press("Enter")
    page.locator("#company-choices button").press("Enter")
    open_section(page, section)
    return page


def decisions(browser, capture, errors):
    page = workspace(browser, Board(), "ops", errors)
    q = page.locator
    q("#ops-alert-list").get_by_role("button", name="Atendimento").click()
    for image, label, due, note, expected in [
        ("alert-claim", "Assumir alerta", "2026-11-20T10:40", "Conferir a parada com a equipe.", "Você"),
        ("alert-resolve", "Registrar solução", None, "Descarga concluída e veículo liberado.", "Resolvido"),
        ("alert-reopen", "Reabrir e assumir", "2026-11-20T11:30", "Verificar a mudança de turno.", "Em atendimento"),
    ]:
        if due:
            q("#ops-cases input[type=datetime-local]").fill(due)
        q("#ops-case-note").fill(note)
        action = q("#ops-cases").get_by_role("button", name=label, exact=True)
        capture(page, image, action)
        action.click()
        expect(q("#ops-cases-status")).to_contain_text(expected)
    expect(q("#ops-cases-list")).to_contain_text("Reabriu")
    page.close()


def coverage(browser, capture, errors):
    page = workspace(browser, Shifts(), "fleet", errors)
    q = page.locator
    q("#fleet-load").click()
    q("#fleet-coverage summary").click()
    boxes = q("#fleet-coverage-choices input")
    expect(boxes).to_have_count(2)
    boxes.first.check()
    boxes.last.check()
    q("#fleet-coverage-read").click()
    expect(q("#fleet-coverage-list")).to_contain_text("Sem vínculo")
    expect(q("#fleet-coverage-list")).to_contain_text("Todo o período com vínculo · 1 vínculo")
    expect(q("#fleet-coverage-list")).not_to_contain_text("1 vínculos")
    capture(page, "fleet-coverage-result", "#fleet-coverage-list")
    page.close()


def quality(browser, capture, errors):
    api = connections.TrackerFleet()
    api.added = dict(api.device, id=connections.uid(943), asset_id=connections.uid(921),
                     asset_label="Baú Centro", label="Central 02", provider="apoio-norte",
                     device_code="EZ-02", connection=None, last_received_at=None)
    with ThreadingHTTPServer(("127.0.0.1", 0), partial(Dist, directory=str(DIST))) as server:
        threading.Thread(target=server.serve_forever, daemon=True).start()
        try:
            context, page = session(browser, f"http://127.0.0.1:{server.server_port}", api, errors,
                                    now=connections.AT, section="connections", locale="pt-BR",
                                    timezone_id="America/Sao_Paulo", reduced_motion="reduce")
            page.locator("#trackers-load").click()
            page.locator("#trackers-quality summary").click()
            compare = page.locator("#trackers-quality").get_by_role("button", name="Comparar sinal")
            compare.click()
            result = page.locator("#trackers-quality-list")
            expect(result).to_contain_text("80% de cobertura")
            expect(result).to_contain_text("Amostra insuficiente")
            capture(page, "tracker-quality", compare)
            context.close()
        finally:
            server.shutdown()


def run(capture):
    errors = []
    with sync_playwright() as pw:
        browser = pw.chromium.launch()
        decisions(browser, capture, errors)
        coverage(browser, capture, errors)
        quality(browser, capture, errors)
        browser.close()
    assert not errors, errors
