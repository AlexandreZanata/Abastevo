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
BATCH = uid(243)
NONE = dict(usage=0, quantity_milli=0, cost_centavos=0)


def total(usage, litres, cents, spans, insufficient=0, basis="DISTANCE", product="DIESEL_S10", **more):
    return dict(product=product, basis=basis, usage=usage, quantity_milli=litres * 1000, cost_centavos=cents, spans=spans, insufficient=insufficient, **more)


def month(name, approved, fuelings, imported, lines):
    return dict(month=name, approved_centavos=approved, approved_fuelings=fuelings, imported_centavos=imported, imported_fuelings=lines)


def past(value, line, opened_day=None):
    """A span of the history: closed by a line of a batch, on a day without an hour."""
    del value["closed_by_fueling_id"]
    return dict(value, imported=True, closed_by_import_id=BATCH, closed_by_line=line, closed_day=value["closed_at"][:10], **(dict(opened_day=opened_day) if opened_day else {}))


def span(opened, closed, first, last, litres, cents, **more):
    return dict(dict(basis="DISTANCE", product="DIESEL_S10", opened_at=opened, closed_at=closed, closed_by_fueling_id=uid(242), opening_reading=first, closing_reading=last,
                     usage=last - first, quantity_milli=litres * 1000, cost_centavos=cents, fuelings=2), **more)


class Consumed(Reviews):
    def __init__(self):
        super().__init__()
        self.permissions = ["kpi.dashboard.read"]
        self.asked = []
        self.vehicles = [
            dict(asset_id=VEHICLE, name="Caminhão 12", identifier="ABC1D23", totals=[total(1_950_000, 600, 370_800, 3, 1), total(900_000, 300, 180_000, 1, 1, imported=True)],
                 waiting=dict(since="2026-12-18T11:30:00Z", fuelings=2, reason="PENDING_REVIEW")),
            dict(asset_id=TRACTOR, name="Trator 3", identifier="T-03", totals=[total(72_000, 210, 129_780, 1, basis="HOURS")], waiting=dict(since="2026-12-17T09:00:00Z", fuelings=0)),
            dict(asset_id=NEW, name="Van 7", identifier="VAN-07", totals=[], waiting=dict(fuelings=1, reason="NO_FULL_TANK"))]

    def answer(self, path, body, csrf):
        if path != BASE + "intelligence/consumption/read":
            return super().answer(path, body, csrf)
        self.asked.append(body)
        chosen = [v for v in self.vehicles if body.get("asset_id", v["asset_id"]) == v["asset_id"]]
        spans = [span("2026-12-10T10:00:00Z", "2026-12-18T11:30:00Z", 184_190_000, 184_840_000, 200, 123_600),
                 span("2026-12-02T10:00:00Z", "2026-12-10T10:00:00Z", 183_540_000, 184_190_000, 0, 0, **NONE, reason="READING_MISSING"),
                 past(span("2026-10-20T03:00:00Z", "2026-11-05T03:00:00Z", 182_000_000, 182_900_000, 300, 180_000), 4, "2026-10-20"),
                 past(span("2026-10-01T14:30:00Z", "2026-10-20T03:00:00Z", 181_100_000, 182_000_000, 0, 0, **NONE, reason="IMPORTED_ORDER"), 3)] if "asset_id" in body else []
        return 200, dict(**DATA, consumption=dict(method_version="fuel-consumption-v1", vehicles=chosen, spans=spans, next_cursor=None,
                                                  months=[month("2026-12", 247_200, 4, 0, 0), month("2026-11", 41_000, 1, 90_000, 1), month("2026-10", 0, 0, 90_000, 2)], older_months="period_start" not in body))


def exercise(browser, origin, screenshots):
    api, errors = Consumed(), []
    context, page = session(browser, origin, api, errors, section="consumption")
    page.locator("#consumption-load").press("Enter")
    rows = page.locator("#consumption-list > li")
    expect(rows).to_have_count(3)
    for row, texts in enumerate([["Caminhão 12 · ABC1D23", "3,25 km/L", "1,90/km", "1.950 km com 600 L em 3 intervalos", "mais 1 intervalo sem dados", "2 abastecimentos desde", "aguardando revisão"],
                                 ["10,50 L/h", "64,89/h", "20 h com 210 L em 1 intervalo", "Último tanque cheio"], ["Ainda sem início de medição: nenhum abastecimento completou o tanque."]]):
        for text in texts:
            expect(rows.nth(row)).to_contain_text(text)
    expect(rows.nth(2).get_by_role("button")).to_have_count(0)
    # B-BR-EMP-839: the history has its own line and its own amount in each month.
    expect(rows.first.locator("p").nth(1)).to_contain_text("Histórico importado, Diesel S10: 3,00 km/L")
    months = page.locator("#consumption-months-list > li")
    expect(months).to_have_count(3)
    for row, text in enumerate(["12/2026AprovadoR$ 2.472,00 em 4 abastecimentos", "11/2026AprovadoR$ 410,00 em 1 abastecimentoImportadoR$ 900,00 em 1 abastecimento", "10/2026ImportadoR$ 900,00 em 2 abastecimentos"]):
        expect(months.nth(row)).to_have_text(text)
    expect(page.locator("#consumption-months")).to_contain_text("Há meses anteriores.")
    page.locator("#consumption-start").fill("2026-12-01")
    page.locator("#consumption-end").fill("2026-12-31")
    page.locator("#consumption-search").click()
    expect(page.locator("#consumption-status")).to_have_text("Consumo consultado.")
    rows.first.get_by_role("button").press("Enter")
    expect(page.locator("#consumption-heading")).to_be_focused()
    spans = page.locator("#consumption-spans > li")
    expect(spans).to_have_count(4)
    for text in ["3,25 km/L", "1,90/km", "650 km com 200 L", "1.236,00 em 2 abastecimentos", "184.190 km a 184.840 km"]:
        expect(spans.first).to_contain_text(text)
    expect(spans.nth(1)).to_contain_text("Sem consumo: há abastecimento sem leitura do medidor.")
    expect(spans.nth(1)).not_to_contain_text("km/L")
    expect(spans.nth(2)).to_contain_text("20/10/2026 a 05/11/2026 · Diesel S10 · histórico importado")
    expect(spans.nth(2)).to_contain_text("3,00 km/L")
    expect(spans.last).to_contain_text("a planilha não diz a ordem")
    expect(page.locator("#consumption-months-heading")).to_have_text("Custo de combustível por mês de Caminhão 12")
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
