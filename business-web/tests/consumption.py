#!/usr/bin/env python3
"""Local-only Chromium check of the consumption of each vehicle with synthetic data."""
import argparse
import threading
from functools import partial
from http.server import ThreadingHTTPServer
from pathlib import Path

from playwright.sync_api import expect, sync_playwright

from checkpanel import DIST, VEHICLE, Dist, session, uid
from tripreviews import BASE, DATA, Reviews, viewport_checks

NEW, TRACTOR = uid(240), uid(241)
NONE = dict(usage=0, quantity_milli=0, cost_centavos=0)


def total(usage, litres, cents, spans, insufficient=0, basis="DISTANCE", product="DIESEL_S10"):
    return dict(product=product, basis=basis, usage=usage, quantity_milli=litres * 1000, cost_centavos=cents, spans=spans, insufficient=insufficient)


def span(opened, closed, first, last, litres, cents, **more):
    return dict(dict(basis="DISTANCE", product="DIESEL_S10", opened_at=opened, closed_at=closed, closed_by_fueling_id=uid(242), opening_reading=first, closing_reading=last,
                     usage=last - first, quantity_milli=litres * 1000, cost_centavos=cents, fuelings=2), **more)


class Consumed(Reviews):
    def __init__(self):
        super().__init__()
        self.permissions = ["kpi.dashboard.read"]
        self.asked = []
        self.vehicles = [
            dict(asset_id=VEHICLE, name="Caminhão 12", identifier="ABC1D23", totals=[total(1_950_000, 600, 370_800, 3, 1)],
                 waiting=dict(since="2026-12-18T11:30:00Z", fuelings=2, reason="PENDING_REVIEW")),
            dict(asset_id=TRACTOR, name="Trator 3", identifier="T-03", totals=[total(72_000, 210, 129_780, 1, basis="HOURS")], waiting=dict(since="2026-12-17T09:00:00Z", fuelings=0)),
            dict(asset_id=NEW, name="Van 7", identifier="VAN-07", totals=[], waiting=dict(fuelings=1, reason="NO_FULL_TANK"))]

    def answer(self, path, body, csrf):
        if path != BASE + "intelligence/consumption/read":
            return super().answer(path, body, csrf)
        self.asked.append(body)
        chosen = [v for v in self.vehicles if body.get("asset_id", v["asset_id"]) == v["asset_id"]]
        spans = [span("2026-12-10T10:00:00Z", "2026-12-18T11:30:00Z", 184_190_000, 184_840_000, 200, 123_600),
                 span("2026-12-02T10:00:00Z", "2026-12-10T10:00:00Z", 183_540_000, 184_190_000, 0, 0, **NONE, reason="READING_MISSING")] if "asset_id" in body else []
        return 200, dict(**DATA, consumption=dict(method_version="fuel-consumption-v1", vehicles=chosen, spans=spans, next_cursor=None))


def exercise(browser, origin, screenshots):
    api, errors = Consumed(), []
    context, page = session(browser, origin, api, errors)
    page.locator("#consumption-load").press("Enter")
    rows = page.locator("#consumption-list > li")
    expect(rows).to_have_count(3)
    for row, texts in enumerate([["Caminhão 12 · ABC1D23", "3,25 km/L", "1,90/km", "1.950 km com 600 L em 3 intervalos", "mais 1 intervalo sem dados", "2 abastecimentos desde", "aguardando revisão"],
                                 ["10,50 L/h", "64,89/h", "20 h com 210 L em 1 intervalo", "Último tanque cheio"], ["Ainda sem início de medição: nenhum abastecimento completou o tanque."]]):
        for text in texts:
            expect(rows.nth(row)).to_contain_text(text)
    expect(rows.nth(2).get_by_role("button")).to_have_count(0)
    page.locator("#consumption-start").fill("2026-12-01")
    page.locator("#consumption-end").fill("2026-12-31")
    page.locator("#consumption-search").click()
    expect(page.locator("#consumption-status")).to_have_text("Consumo consultado.")
    rows.first.get_by_role("button").press("Enter")
    expect(page.locator("#consumption-heading")).to_be_focused()
    spans = page.locator("#consumption-spans > li")
    expect(spans).to_have_count(2)
    for text in ["3,25 km/L", "1,90/km", "650 km com 200 L", "1.236,00 em 2 abastecimentos", "184.190 km a 184.840 km"]:
        expect(spans.first).to_contain_text(text)
    expect(spans.last).to_contain_text("Sem consumo: há abastecimento sem leitura do medidor.")
    expect(spans.last).not_to_contain_text("km/L")
    viewport_checks(page, "consumption", screenshots)
    period = dict(period_start="2026-12-01", period_end="2026-12-31")
    assert api.asked == [{}, period, dict(period, asset_id=VEHICLE)], api.asked
    assert not errors, errors
    context.close()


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
    print("PASS: consumption by vehicle, spans, missing evidence and period")


if __name__ == "__main__":
    main()
