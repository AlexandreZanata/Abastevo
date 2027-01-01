#!/usr/bin/env python3
"""Run company planning on synthetic, intercepted, read-only requests."""
import argparse
from pathlib import Path
from urllib.parse import urlparse

from playwright.sync_api import expect, sync_playwright
from missionboard import SPARE, VEHICLE, asset
from workspace import ACCOUNT, ORIGIN, Company, check_layout, open_section, uid

TANK = uid(740)


class Planner(Company):
    stock = 120000
    usage = 300000
    denied = False
    limited = False

    def route(self, route):
        request = route.request
        assert request.url.startswith(ORIGIN + "/")
        path = urlparse(request.url).path

        def reply(data, code=200):
            return route.fulfill(status=code, json=data, headers={"Cache-Control": "no-store"})

        if path.endswith("/contexts/read"):
            permissions = ["kpi.dashboard.read", "stock.tank.manage"]
            if not self.limited:
                permissions.extend(["fleet.asset.read", "stock.movement.record"])
            return reply(dict(account_id=ACCOUNT, organization=self.directory[0], invitation_grants=[],
                              invitation_validity_days=7, permissions=permissions))
        if path.endswith("/fleet/assets/list"):
            return reply(dict(items=[dict(asset(VEHICLE), name="Frota 1"), dict(asset(SPARE), name="Frota 2")],
                              next_cursor="", data_mode="PILOT"))
        if path.endswith("/stock/tanks/list"):
            return reply(dict(tanks=[dict(id=TANK, name="Base Sul", state="ACTIVE", product="DIESEL_S10",
                                          unit="L", quantity_milli=self.stock, value_centavos=72000, allow_negative=False)],
                              data_mode="PILOT"))
        if path.endswith("/stock/movements/list"):
            assert request.post_data_json == {"tank_id": TANK, "replenishment_only": True}
            if self.denied:
                return reply({"error": {"code": "FORBIDDEN"}}, 403)
            return reply(dict(data_mode="PILOT", replenishment=dict(tank_id=TANK, product="DIESEL_S10", unit="L",
                              as_of="2026-12-21T10:00:00Z", days=30, dispenses=231 if self.usage else 0,
                              dispensed_milli=self.usage, balance_milli=self.stock, capacity_milli=500000)))
        if path.endswith("/intelligence/kpis/overview"):
            body = request.post_data_json
            assert not body["include_pending"]
            rate = "150" if body.get("dimension_id") == VEHICLE else "100"
            values = [dict(indicator_id="IND-009", name_pt="Custo operacional por km", unit="centavos/km",
                           approved_count=4, pending_count=0, excluded_count=0, status="COMPUTED", sample_small=False,
                           display_value=rate)]
            return reply(dict(data_mode="PILOT", overview=dict(**body, values=values)))
        assert not path.endswith(("/record", "/save", "/create"))
        return super().route(route)


def verify(shots=None):
    expect.set_options(timeout=20000)
    with sync_playwright() as p:
        browser = p.chromium.launch()
        page = browser.new_page(viewport={"width": 1460, "height": 1080}, locale="pt-BR", timezone_id="America/Sao_Paulo")
        api, errors = Planner(), []
        page.on("pageerror", lambda error: errors.append(str(error)))
        page.route("**/*", api.route)
        page.clock.install(time="2026-11-16T10:00:05Z")
        q = page.locator

        def login():
            page.goto(ORIGIN + "/empresas/")
            q("#account-key").fill("a"*32)
            q("#account-key").press("Enter")
            q("#company-choices button").press("Enter")
            open_section(page, "intel")
            expect(q("#intel-stock-list")).to_contain_text("Base Sul")

        def capture(name, selector):
            if shots:
                shots.mkdir(exist_ok=True, parents=True)
                q(selector).evaluate("e=>{ e.scrollIntoView({block:'start'}); window.scrollBy(0,-84); }")
                page.screenshot(path=shots/(name+".png"))

        login()
        q("#replenish summary").press("Enter")
        q("#supply-tank").select_option(TANK)
        for key, value in [("reserve", "20"), ("lead", "2"), ("delay", "1")]:
            q("#supply-" + key).fill(value)
        q("#supply-calculate").press("Enter")
        expect(q("#replenish-status")).to_contain_text("28/12/2026")
        expect(q("#replenish-result")).to_contain_text("231 abastecimentos")
        check_layout(page, "#intel-panel")
        page.set_viewport_size({"width": 1460, "height": 1250})
        capture("reposicao", "#replenish")
        api.stock = 80000
        q("#supply-calculate").click()
        expect(q("#replenish-status")).to_contain_text("24/12/2026")
        expect(q("#supply-tank option:checked")).to_contain_text("80 L")
        q("#supply-delay").fill("8")
        q("#supply-calculate").click()
        expect(q("#replenish-status")).to_contain_text("Pedir agora")
        expect(q("#replenish-result")).to_contain_text("40 L")
        api.usage = 0
        q("#supply-calculate").click()
        expect(q("#replenish-status")).to_contain_text("Sem consumo recente")
        q("#supply-daily").fill("12")
        q("#supply-calculate").click()
        expect(q("#replenish-result")).to_contain_text("Consumo diário informado")
        q("#ownership-cost summary").press("Enter")
        q("#cost-months").fill("24")
        q("#cost-km").fill("1000")
        q("#cost-assets").press("Enter")
        for tag, item, value, residual in [("a", VEHICLE, "45000", "33000"), ("b", SPARE, "80000", "60000")]:
            box = "#cost-" + tag + "-"
            q(box+"asset").select_option(item)
            q(box+"apply").click()
            q(box+"value").fill(value)
            q(box+"residual").fill(residual)
        q("#cost-compare").press("Enter")
        expect(q("#ownership-cost-status")).to_contain_text("opção B")
        expect(q("#ownership-cost-status")).to_contain_text("4.000,00")
        expect(q("#ownership-cost-result")).to_contain_text("Frota 1")
        expect(q("#ownership-cost-result")).to_contain_text("Frota 2")
        capture("comparacao", "#ownership-cost")
        capture("resultado", "#cost-compare")
        q("#cost-b-kind").select_option("LEASE")
        q("#cost-b-rent").fill("1250")
        q("#cost-compare").click()
        expect(q("#ownership-cost-status")).to_contain_text("opção A")
        expect(q("#ownership-cost-status")).to_contain_text("6.000,00")
        q("#cost-b-included").fill("0,50")
        q("#cost-compare").click()
        expect(q("#ownership-cost-status")).to_contain_text("opção B")
        expect(q("#ownership-cost-result")).to_contain_text("12.000,00")
        check_layout(page, "#intel-panel")
        page.set_viewport_size({"width": 390, "height": 884})
        capture("comparacao-celular", "#ownership-cost-status")
        capture("reposicao-celular", "#replenish-status")
        api.denied = True
        q("#supply-calculate").click()
        expect(q("#replenish")).to_have_count(0)
        expect(q("#ownership-cost")).to_have_count(0)
        api.limited = True
        login()
        expect(q("#replenish")).to_have_count(0)
        expect(q("#ownership-cost")).to_have_count(0)
        assert not errors, errors
        browser.close()
        print("PASS company replenishment, scenario comparison, rights and responsive layout")


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--screenshots", type=Path)
    verify(parser.parse_args().screenshots)
