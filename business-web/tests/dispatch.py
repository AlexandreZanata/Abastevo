#!/usr/bin/env python3
"""Loopback only. Large lists, scoped dispatch, private filters and the vehicle agenda."""
import argparse
from pathlib import Path
from urllib.parse import urlparse

from playwright.sync_api import expect, sync_playwright

from missionboard import ACCOUNT, AT, DRIVER, MISSION, VEHICLE, asset, uid
from panels import offered, open_section
from workspace import COMPANY, ORIGIN, Company, check_layout


class Dispatch(Company):
    def __init__(self):
        super().__init__()
        self.permissions = ["trip.mission.manage", "fleet.asset.read"]
        self.scoped = []
        self.requests = []
        self.rows = []
        for i in range(22):
            state = ["ASSIGNED", "IN_PROGRESS", "DRAFT", "COMPLETED"][i % 4]
            name = ["Abastecimento da base norte", "Coleta no centro de distribuição", "Entrega na unidade sul", "Retorno ao pátio"][i % 4]
            self.rows.append(dict(self.mission, mission_id=uid(300+i), state=state, title=f"{name} · {i+1:02}",
                                  assignee_employee_id=DRIVER, data_mode="PILOT"))
        self.rows[20] = dict(self.mission, title="Reposição de peças", data_mode="PILOT")
        self.fleet = [dict(asset(VEHICLE if i == 0 else uid(600+i)), name=f"Distribuição {i+1:02}", data_mode="PILOT",
                           category={"id": uid(88), "label": "Caminhão"}, fleet_number=f"FR-{i+1:03}") for i in range(21)]

    def route(self, route):
        req = route.request
        assert req.url.startswith(ORIGIN + "/")
        path = urlparse(req.url).path
        if not path.startswith("/v1/"):
            return super().route(route)
        body = req.post_data_json or {}
        self.requests.append((path, body))
        def reply(**values):
            return route.fulfill(json=values, headers={"Cache-Control": "no-store"})
        if path.endswith("/contexts/read"):
            return reply(account_id=ACCOUNT, organization=self.directory[0], permissions=self.permissions,
                         scoped_permissions=self.scoped, invitation_validity_days=7, invitation_grants=[])
        if path.endswith("/fleet/assets/list"):
            if self.mode == "large" and body.get("limit") == 100:
                start = int(body.get("cursor", "1000"))
                return reply(items=[asset(uid(i)) for i in range(start, start+100)], next_cursor=str(start+100))
            if self.mode == "error":
                return route.fulfill(status=503, json={"error": {"code": "UNAVAILABLE"}})
            rows = [v for v in self.fleet if body.get("kind", v["kind"]) == v["kind"]
                    and body.get("state", v["state"]) == v["state"] and body.get("search", "") in v["fleet_number"]]
            offset = 20 if body.get("cursor") else 0
            return reply(items=rows[offset:offset+20], next_cursor="cars" if len(rows) > offset+20 else "")
        if path.endswith("/missions/list"):
            return reply(items=self.rows[20:] if body.get("cursor") else self.rows[:20],
                         next_cursor="" if body.get("cursor") else "next", data_mode="PILOT")
        if path.endswith(f"/missions/{MISSION}/read"):
            return reply(**self.rows[20])
        if path.endswith(f"/fleet/assets/{VEHICLE}/read"):
            return reply(**self.fleet[0])
        if path.endswith("/assignments/list"):
            return reply(items=[dict(assignment_id=uid(710), asset_id=VEHICLE, employee_id=DRIVER, kind="PRIMARY",
                                     state="ACTIVE", valid_from=AT)], next_cursor="")
        if path.endswith(("/meters/list", "/lifecycle/list", "/attachments/list", "/settings/places/list")):
            return reply(items=[], next_cursor="")
        return super().route(route)


def exercise(browser, shots):
    api, errors = Dispatch(), []
    page = browser.new_page(viewport={"width": 1440, "height": 960}, timezone_id="America/Sao_Paulo", locale="pt-BR")
    page.on("pageerror", lambda exc: errors.append(str(exc)))
    page.route("**/*", api.route)
    page.goto(ORIGIN + "/empresas/")
    at = lambda name: page.locator("#" + name)

    def capture(name):
        if shots:
            shots.mkdir(exist_ok=True, parents=True)
            for width in [1440, 390]:
                page.set_viewport_size({"width": width, "height": 1000})
                page.evaluate("window.scrollTo(0,0)")
                page.screenshot(path=shots / f"{name}-{width}.png")
            page.set_viewport_size({"width": 1440, "height": 960})

    at("account-key").fill("a"*32)
    at("account-key").press("Enter")
    at("company-choices").locator("button").click()
    expect(at("overview-load")).to_be_visible()
    at("overview-load").click()
    expect(at("overview-summary").locator("> div")).to_have_count(3)
    expect(at("overview-summary")).not_to_contain_text("Convites")
    assert not any("/invitations/" in path for path, _ in api.requests)
    capture("inicio")
    page.locator("#overview-shortcuts [data-section=missions] button").press("Enter")
    at("missions-load").click()
    expect(at("mission-list").locator("li")).to_have_count(20)
    expect(at("mission-board")).to_have_attribute("aria-busy", "false")
    check_layout(page, "#mission-board")
    capture("missoes")
    calls = len(api.requests)
    at("mission-search").fill("reposicao fr-001")
    expect(at("mission-count")).to_contain_text("0 de 20")
    expect(at("mission-count")).to_contain_text("Mais missões")
    assert calls == len(api.requests)
    page.set_viewport_size({"width": 360, "height": 800})
    at("missions-next").press("Enter")
    expect(at("mission-count")).to_contain_text("1 de 22")
    at("mission-filter-state").select_option("COMPLETED")
    expect(at("mission-count")).to_contain_text("0 de 22")
    at("mission-filter-state").select_option("OPEN")
    at("mission-day").fill("2026-11-17")
    # A blur from typing must not replace the button under the pointer.
    at("mission-search").fill("reposição")
    at("mission-list").locator("button").click()
    expect(at("mission-detail-title")).to_be_focused()
    at("mission-back").press("Enter")
    expect(at("mission-list").locator("button")).to_be_focused()
    at("mission-clear").click()
    expect(at("mission-list").locator("li")).to_have_count(22)
    expect(at("mission-search")).to_be_focused()
    open_section(page, "fleet")
    at("fleet-type-filter").select_option("VEHICLE")
    at("fleet-state").select_option("ACTIVE")
    at("fleet-search").fill("FR-0")
    at("fleet-search").press("Enter")
    expect(at("fleet-count")).to_contain_text("20")
    check_layout(page, "#fleet-panel")
    capture("frota")
    at("fleet-more").click()
    expect(at("fleet-list").locator("li")).to_have_count(21)
    assert api.requests[-1][1] == dict(limit=20, search="FR-0", state="ACTIVE", kind="VEHICLE", cursor="cars")
    at("fleet-list").locator("button").first.press("Enter")
    expect(at("fleet-heading")).to_be_focused()
    expect(at("fleet-edit")).to_be_hidden()
    at("fleet-back").press("Enter")
    expect(at("fleet-list").locator("button").first).to_be_focused()
    at("fleet-agenda").click()
    expect(at("vehicles-heading")).to_have_text(api.fleet[0]["name"])
    page.get_by_role("button", name="Reservas", exact=True).click()
    expect(at("vehicles-agenda").locator("h4")).to_be_focused()
    expect(at("vehicles-bookings")).to_contain_text("Confirmada")
    expect(at("vehicles-book")).to_be_hidden()
    page.go_back()
    expect(at("fleet-search")).to_have_value("FR-0")
    api.mode = "large"
    at("fleet-mission").click()
    expect(at("mission-vehicle")).to_have_value(VEHICLE)
    expect(at("mission-vehicle").locator("option")).to_have_count(1002)
    expect(at("mission-title")).to_be_focused()
    expect(at("mission-status")).to_contain_text("parcial")
    at("mission-title").fill("Rascunho da filial")
    at("mission-search").fill("segunda página")
    at("mission-day").fill("2026-11-17")
    page.go_back()
    api.mode = "error"
    at("fleet-search").fill("FR-001")
    at("fleet-search").press("Enter")
    expect(at("fleet-retry")).to_be_visible()
    expect(at("fleet-list")).to_be_empty()
    expect(at("fleet-search")).to_have_value("FR-001")
    api.mode = "active"
    at("fleet-retry").click()
    expect(at("fleet-list").locator("li")).to_have_count(1)
    at("fleet-clear").click()
    expect(at("fleet-count")).to_contain_text("20")
    expect(at("fleet-search")).to_have_value("")
    api.permissions, api.scoped = [], ["fleet.asset.read"]
    api.requests.clear()
    at("organization-form").evaluate("form => form.requestSubmit()")
    expect(at("scope-note")).to_contain_text("uma parte")
    expect(at("mission-day")).to_have_value("")
    expect(at("mission-search")).to_have_value("")
    expect(at("mission-title")).to_have_value("")
    expect(at("vehicles-heading")).to_be_empty()
    expect(at("fleet-list")).to_be_empty()
    expect(at("mission-list")).to_be_empty()
    assert not offered(page, "missions")
    at("overview-load").click()
    expect(at("overview-summary").locator("> div")).to_have_count(1)
    assert not any("/missions/" in path or "/invitations/" in path for path, _ in api.requests)
    expect(at("overview-agenda")).to_be_empty()
    assert "FR-0" not in page.url and not page.evaluate("localStorage.length + sessionStorage.length")
    assert not errors, errors
    page.close()


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--screenshots", type=Path)
    args = parser.parse_args()
    with sync_playwright() as p:
        instance = p.chromium.launch(headless=True)
        exercise(instance, args.screenshots)
        instance.close()
    print("PASS: dense dispatch, local filters, fleet search, agenda, retry and limited reach")
