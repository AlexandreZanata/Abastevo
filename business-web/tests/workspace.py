#!/usr/bin/env python3
"""Manager workspace. Synthetic requests intercepted before any network access."""
import argparse
import json
import mimetypes
from pathlib import Path
from urllib.parse import urlparse

from playwright.sync_api import expect, sync_playwright

from missionboard import ACCOUNT, DIST, MEMBER, ORG, Synthetic, uid
from panels import AUDIT, GROW, SHRINK, WIDE

ORIGIN = "http://127.0.0.1:41910"
COMPANY = {"id": ORG, "membership_id": MEMBER, "name": "Transportes do Vale", "state": "ACTIVE", "data_mode": "PILOT"}


class Company(Synthetic):
    def __init__(self):
        super().__init__()
        self.mode = "active"
        self.directory = [COMPANY.copy()]
        self.read_count = 0

    def route(self, route):
        request = route.request
        assert request.url.startswith(ORIGIN + "/")
        path = urlparse(request.url).path
        if path.startswith("/empresas/"):
            name = path.removeprefix("/empresas/") if "/assets/" in path else "index.html"
            file = (DIST / name).resolve()
            assert file.is_relative_to(DIST)
            return route.fulfill(path=file, content_type=mimetypes.guess_type(name)[0])
        assert path.startswith("/v1/") and request.method == "POST"
        status, data = 200, {}
        if path.endswith("/contexts/list"):
            data = {"account_id": ACCOUNT, "organizations": self.directory, "next_after_org_id": ""}
        elif path.endswith("/setups/list"):
            data = {"account_id": ACCOUNT, "setups": [], "next_after_org_id": ""}
        elif path.endswith("/contexts/read"):
            self.read_count += 1
            data = {"account_id": ACCOUNT, "organization": self.directory[0],
                    "permissions": ["idn.invitation.manage", "idn.employee.read", "fleet.asset.read", "trip.mission.manage",
                                    "gps.location.read_live", "gps.track.read", "route.plan.manage", "doc.document.view_content"],
                    "invitation_validity_days": 7, "invitation_grants": []}
        elif path.endswith("/invitations/list"):
            if self.mode == "failed":
                status, data = 503, {"error": {"code": "UNAVAILABLE"}}
            else:
                data = {"items": [], "next_cursor": ""}
        elif path.endswith("/missions/list") and self.mode == "long":
            names = ["Reposição de mercadorias na unidade norte", "Coleta de embalagens no centro de distribuição",
                     "Retorno à base após a última entrega", "Rota-" + "B" * 140]
            data = {"items": [{**self.mission, "mission_id": uid(101 + i), "title": names[i] if i < len(names) else "Transferência interna " + str(i),
                               "data_mode": "PILOT"} for i in range(20)], "next_cursor": "next", "data_mode": "PILOT"}
        elif path.endswith("/missions/list") and self.mode == "empty":
            data = {"items": [], "next_cursor": ""}
        elif path.endswith("/session/logout"):
            status = 204
        else:
            status, data = self.answer(path, request.post_data_json or {}, request.headers.get("x-csrf", ""))
        if path.endswith("/fleet/assets/list") and status == 200:
            for number, item in enumerate(data["items"], 1):
                item.update(name="Frota " + str(number), data_mode="PILOT")
        route.fulfill(status=status, headers={"Cache-Control": "no-store", "Content-Type": "application/json"},
                      body="" if status == 204 else json.dumps(data))


def check_layout(page, selector):
    box = page.locator(selector)
    for width, scheme in [(320, "light"), (360, "light"), (360, "dark"), (390, "dark"), (768, "light"), (1280, "light"), (1440, "dark")]:
        page.set_viewport_size({"width": width, "height": 860})
        page.emulate_media(color_scheme=scheme, reduced_motion="reduce")
        assert not box.evaluate(WIDE), (selector, width)
        issues = box.evaluate(AUDIT)
        assert not issues, (selector, width, issues)
        box.evaluate(GROW)
        assert not box.evaluate(WIDE), (selector, width, "large text")
        box.evaluate(SHRINK)
    page.emulate_media(color_scheme="light")


def exercise(browser, screenshots=None):
    errors = []
    api = Company()
    page = browser.new_page()
    page.set_default_timeout(4000)
    page.on("pageerror", lambda error: errors.append(str(error)))
    page.route("**/*", api.route)
    page.goto(ORIGIN + "/empresas/")
    if screenshots:
        screenshots.mkdir(exist_ok=True, parents=True)
        page.evaluate("document.fonts.ready")
        page.screenshot(path=screenshots / "login.png")
    page.goto(ORIGIN + "/empresas/#invitation=AIN1." + "r" * 32)
    expect(page.locator("#invitation-card")).to_be_visible()
    expect(page.locator("#request-pilot")).to_have_attribute("href", "/empresas/criar/")
    check_layout(page, "#login-view")
    page.locator("#account-key").fill("synthetic-account-key")
    page.locator("#account-key").press("Enter")
    expect(page.locator("#page-title")).to_have_text("Escolha sua empresa")
    expect(page.locator("#invitation-code")).to_have_value("")
    assert api.read_count == 0
    page.locator("#company-choices button").press("Enter")
    expect(page.locator("#selected-company")).to_have_text(COMPANY["name"])
    assert api.read_count == 1
    expect(page.locator("#scope-note")).to_contain_text("Piloto")
    expect(page.locator("#ops-panel")).to_be_hidden()
    expect(page.locator("#employee-email")).to_be_hidden()
    expect(page.locator("#employee-phone")).to_be_hidden()
    assert not any("/tracking/" in p or "/location/" in p for p in api.calls)
    expect(page.locator("#overview-summary")).to_be_empty()
    page.locator("#overview-load").click()
    agenda = page.locator("#overview-agenda")
    expect(agenda).to_contain_text(api.mission["title"])
    check_layout(page, "#workspace-state-card")
    agenda.locator("button").press("Enter")
    expect(page.locator("#mission-detail-title")).to_have_text(api.mission["title"])
    expect(page.locator("#mission-detail-title")).to_be_focused()
    search = page.locator("#section-search")
    search.fill("missoes")
    expect(page.locator("#section-results button[aria-controls='missions-title']")).to_be_visible()
    search.press("Enter")
    expect(page.locator("#missions-title")).to_be_focused()
    search.fill("inexistente")
    expect(page.locator("#section-results button")).to_have_count(0)
    expect(page.locator("#section-feedback")).to_contain_text("Nenhuma seção")
    search.press("Escape")
    expect(search).to_have_value("")
    api.mode = "long"
    page.set_viewport_size({"width": 360, "height": 800})
    page.locator("#overview-load").click()
    expect(agenda.locator("li")).to_have_count(3)
    expect(page.locator("#overview-status")).to_contain_text("Apenas a primeira página")
    expect(page.locator("#overview-next")).to_be_hidden()
    page.locator("#missions-load").click()
    expect(page.locator("#mission-list li")).to_have_count(20)
    expect(page.locator("#mission-list li button").first).to_have_text("Abrir missão")
    expect(page.locator("#overview-summary > div")).to_have_count(4)
    assert page.locator("#overview-summary > div").evaluate_all("rows => rows[0].offsetTop === rows[1].offsetTop")
    expect(page.locator("#mission-board")).to_have_attribute("aria-busy", "false")
    for mode in ("light", "dark"):
        page.emulate_media(color_scheme=mode)
        for selector in ("#workspace-state-card", "#mission-board"):
            box = page.locator(selector)
            assert not box.evaluate(AUDIT), (mode, selector)
            assert not box.evaluate(WIDE), (mode, selector)
            box.evaluate(GROW)
            assert not box.evaluate(WIDE), (mode, selector, "large text")
            box.evaluate(SHRINK)
        if screenshots:
            page.locator(".company-context").evaluate("e => window.scrollBy(0, e.parentElement.getBoundingClientRect().top)")
            page.screenshot(path=screenshots / ("summary-360-" + mode + ".png"))
            page.locator("#missions-title").evaluate("e => e.scrollIntoView({block: 'start'})")
            page.screenshot(path=screenshots / ("missions-360-" + mode + ".png"))
    page.set_viewport_size({"width": 1366, "height": 900})
    page.emulate_media(color_scheme="light")
    if screenshots:
        page.evaluate("window.scrollTo(0, 0)")
        page.screenshot(path=screenshots / "workspace.png")
    api.mode = "failed"
    page.locator("#overview-load").click()
    expect(page.locator("#overview-status")).to_contain_text("Não foi possível")
    expect(agenda).to_be_empty()
    expect(page.locator("#overview-summary")).to_be_empty()
    api.mode = "empty"
    page.locator("#overview-load").click()
    expect(page.locator("#overview-next")).to_contain_text("equipe")
    page.locator("#overview-next").click()
    expect(page.locator("#employees-title")).to_be_focused()
    search.fill("frota")
    api.directory[0]["state"] = "PENDING_SETUP"
    page.locator("#organization-open").click()
    expect(page.locator("#finish-setup")).to_be_visible()
    expect(page.locator("#mission-board")).to_be_hidden()
    expect(page.locator("#overview-progress")).to_be_hidden()
    expect(page.locator("#overview-agenda")).to_be_empty()
    expect(page.locator("#section-results")).to_be_empty()
    api.directory = []
    page.locator("#overview-link").click()
    expect(page.locator("#page-title")).to_have_text("Nenhuma empresa por aqui ainda")
    expect(search).to_have_value("")
    expect(page.locator("#company-choices button")).to_have_count(0)
    expect(page.locator("#start-setup")).to_be_visible()
    assert COMPANY["name"] not in page.locator("#workspace").text_content()
    page.locator("#start-setup").click()
    expect(page.locator("#pilot-consent")).to_contain_text("não gera cobrança")
    expect(page.locator("#setup-terms")).not_to_be_checked()
    assert page.evaluate("localStorage.length + sessionStorage.length") == 0
    assert not errors, errors


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--screenshots", type=Path)
    args = parser.parse_args()
    with sync_playwright() as playwright:
        instance = playwright.chromium.launch(headless=True)
        exercise(instance, args.screenshots)
        instance.close()
    print("PASS: scoped workspace, keyboard, reflow, mission handoff, retry and company exit")
