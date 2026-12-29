#!/usr/bin/env python3
"""Compare permission-scoped agendas and preventive service dates on synthetic vehicles."""
import argparse
from pathlib import Path
from urllib.parse import urlparse

from playwright.sync_api import expect, sync_playwright
from missionboard import AT, SPARE, VEHICLE
from workspace import ACCOUNT, ORIGIN, Company, check_layout, open_section, uid


class Schedule(Company):
    def route(self, route):
        path = urlparse(route.request.url).path

        def reply(data):
            return route.fulfill(json=data, headers={"Cache-Control": "no-store"})

        if path.endswith("/contexts/read"):
            return reply(dict(account_id=ACCOUNT, organization=self.directory[0], invitation_grants=[],
                              invitation_validity_days=7, permissions=["fleet.asset.read", "trip.mission.manage", "maint.plan.manage"]))
        if f"/fleet/assets/{SPARE}/" in path:
            if path.endswith("/availability/read"):
                return reply(dict(asset_id=SPARE, availability="AVAILABLE", causes=[], missing_sources=[], evaluated_at=AT))
            return reply(dict(items=[], next_cursor=""))
        if path.endswith("/maintenance/plans/list"):
            plans = [dict(id=uid(300+i), asset_id=VEHICLE if i%2 else SPARE, name=name, state="ACTIVE", revision=1,
                          blocking=i==1, occurrence_id=uid(400+i), occurrence_state=["DUE","OVERDUE","UPCOMING","UPCOMING"][i])
                     for i, name in enumerate(["Troca de óleo","Inspeção dos freios","Filtros e correias","Rodízio de pneus"])]
            plans[0].update(due_day="2026-11-18", projected_due_day="2026-11-17")
            plans[1].update(due_day="2026-11-15")
            plans[2].update(projected_due_day="2026-12-03")
            plans[3].update(due_odometer_m=50000000)
            return reply(dict(plans=plans, data_mode="PILOT"))
        return super().route(route)


def verify(shots=None):
    expect.set_options(timeout=15000)
    with sync_playwright() as p:
        browser = p.chromium.launch()
        page = browser.new_page(viewport={"width": 1460, "height": 1010}, locale="pt-BR", timezone_id="America/Sao_Paulo")
        api, errors = Schedule(), []
        page.on("pageerror", lambda error: errors.append(str(error)))
        page.route("**/*", api.route)
        page.clock.install(time="2026-11-16T10:00:05Z")
        page.goto(ORIGIN+"/empresas/")
        q = page.locator

        def capture(name, selector):
            if shots:
                shots.mkdir(exist_ok=True, parents=True)
                q(selector).evaluate("e=>e.scrollIntoView({block:'start'})")
                page.screenshot(path=shots/(name+".png"))

        q("#account-key").fill("a"*32)
        q("#account-key").press("Enter")
        q("#company-choices button").press("Enter")
        open_section(page, "missions")
        q("#missions-load").click()
        expect(q("#mission-capacity")).to_be_visible()
        q("#mission-capacity summary").first.press("Enter")
        q("#capacity-from").fill("2026-11-17T08:30")
        q("#capacity-to").fill("2026-11-17T10:00")
        q("#capacity-assets input").first.press("Space")
        q("#capacity-search").fill("Frota 2")
        q("#capacity-assets input").last.check()
        q("#capacity-form button[type=submit]").press("Enter")
        expect(q("#capacity-result > li")).to_have_count(2)
        expect(q("#capacity-result")).to_contain_text("1 reserva confirmada")
        expect(q("#capacity-result")).to_contain_text("Sem confirmação de manutenções")
        expect(q("#capacity-result")).to_contain_text("Sem conflito")
        q("#capacity-result summary").first.click()
        expect(q("#capacity-result details").first).to_contain_text("Segurança")
        assert "PRIVATE-" not in q("#mission-capacity").inner_text()
        capture("agendas", "#mission-capacity")
        check_layout(page, "#mission-board")
        q("#capacity-to").fill("2026-11-17T08:00")
        q("#capacity-form button[type=submit]").press("Enter")
        expect(q("#mission-board")).to_contain_text("Informe o início e o fim")
        expect(q("#capacity-result > li")).to_have_count(0, timeout=2500)
        q("#capacity-reset").click()
        expect(q("#capacity-result > li")).to_have_count(0)
        open_section(page, "maintenance")
        q("#maintenance-load").click()
        expect(q("#maintenance-asset option")).to_have_count(4)
        q("#maintenance-plans").click()
        expect(q("#maintenance-calendar")).to_be_visible()
        q("#maintenance-calendar summary").first.click()
        expect(q("#maintenance-tally")).to_contain_text("4 planos")
        expect(q(".workshop-days h4")).to_have_count(5)
        expect(q(".workshop-days")).to_contain_text("Previsão")
        capture("oficina", "#maintenance-calendar")
        check_layout(page, "#maintenance-panel")
        q("#maintenance-priority").select_option("blocking")
        expect(q("#maintenance-tally")).to_contain_text("1 plano ·")
        q(".workshop-days button").first.press("Enter")
        expect(q("#maintenance-detail")).to_contain_text("Inspeção dos freios")
        q("#maintenance-period").select_option("undated")
        expect(q("#maintenance-tally")).to_contain_text("Nenhum plano")
        q("#maintenance-priority").select_option("")
        expect(q(".workshop-days")).to_contain_text("Rodízio")
        assert not errors, errors
        browser.close()
        print("PASS: dispatch comparison, incomplete sources, confirmed reservations, agenda drill-down, workshop calendar and active plan selection")


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--screenshots", type=Path)
    verify(parser.parse_args().screenshots)
