#!/usr/bin/env python3
"""Manager workspace. Synthetic requests intercepted before any network access."""
import argparse
import json
import mimetypes
from pathlib import Path
from urllib.parse import urlparse

from playwright.sync_api import expect, sync_playwright

from missionboard import ACCOUNT, DIST, MEMBER, ORG, Synthetic, uid
from panels import AUDIT, GROW, SHRINK, WIDE, offered, open_section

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


def check_active_icon(page):
    """The selected entry keeps a visible black icon on the portal's white highlight."""
    link = page.locator("#workspace-nav a[aria-current=page]")
    icon = link.locator(":scope > svg.portal-icon")
    for scheme in ("light", "dark"):
        page.emulate_media(color_scheme=scheme)
        expect(link).to_have_css("background-color", "rgb(255, 255, 255)")
        expect(icon).to_be_visible()
        expect(icon).to_have_attribute("aria-hidden", "true")
        expect(icon.locator("path")).to_have_css("stroke", "rgb(0, 0, 0)")
    page.emulate_media(color_scheme="light")


def navigation(page):
    """One section per screen, the search over all functions and the address (B-BR-PORTAL-03 to 05)."""
    search, results = page.locator("#portal-query"), page.locator("#portal-results li")
    here, calls = page.locator("#workspace-nav a[aria-current=page]"), []
    listen = lambda request: calls.append(request.url) if "/v1/" in request.url else None
    page.on("request", listen)
    assert not offered(page, "budgets"), "a section without permission is in the menu"
    page.keyboard.press("Control+k")
    expect(search).to_be_focused()
    expect(page.locator("#portal-total")).to_have_text("Acesso rápido")
    search.fill("missoes")
    expect(results.first).to_contain_text("Planejamento e atribuição de missões")
    search.press("Enter")
    expect(page.locator("#missions-title")).to_be_focused()
    check_active_icon(page)
    expect(search).to_have_value("")
    # A function inside a section opens the section and the closed part.
    search.fill("adicionar funcionario")
    expect(results).to_have_count(0)
    expect(page.locator("#portal-total")).to_contain_text("Nenhuma função")
    search.fill("consultar frota")
    expect(results.first).to_contain_text("Veículos e condutores")
    search.press("Enter")
    expect(page.locator("#fleet-load")).to_be_focused()
    expect(page.locator("#mission-board")).to_be_hidden()
    expect(here).to_have_text("Veículos e condutores")
    check_active_icon(page)
    assert page.url.endswith("/#fleet"), page.url
    # One group of the menu is open at a time: the one of this section.
    assert page.locator("#workspace-nav details[open]").count() == 1
    for text in ("orcamento", "<b>x</b>", "inexistente"):
        search.fill(text)
        expect(results).to_have_count(0)
    search.press("Escape")
    expect(search).to_have_value("")
    assert not calls, ("the menu or the search called the server", calls)
    page.go_back()
    expect(page.locator("#missions-title")).to_be_focused()
    # The page stays as it was: going back never asks the server again.
    expect(page.locator("#mission-detail-title")).to_be_visible()
    page.go_forward()
    expect(page.locator("#fleet-title")).to_be_focused()
    assert not calls, calls
    page.remove_listener("request", listen)
    # Small screens keep the menu behind a button.
    page.set_viewport_size({"width": 360, "height": 800})
    menu, nav = page.get_by_role("button", name="Menu", exact=True), page.locator("#workspace-nav")
    expect(nav).to_be_hidden()
    menu.click()
    expect(menu).to_have_attribute("aria-expanded", "true")
    check_active_icon(page)
    issues = nav.evaluate(AUDIT.replace("if (!heading?.textContent.trim()) found.push('panel without a heading');", ""))
    assert not issues, issues
    page.keyboard.press("Escape")
    expect(nav).to_be_hidden()
    expect(menu).to_be_focused()
    menu.click()
    page.locator("#home-section-link").click()
    expect(nav).to_be_hidden()
    expect(page.locator("#page-title")).to_be_focused()
    expect(page.locator("#overview-quick")).to_be_visible()
    page.set_viewport_size({"width": 1440, "height": 900})
    check_active_icon(page)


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
    page.locator("#account-key").fill("a" * 32)
    page.locator("#account-key").press("Enter")
    expect(page.locator("#page-title")).to_have_text("Escolha sua empresa")
    expect(page.locator("#invitation-code")).to_have_value("")
    assert api.read_count == 0
    page.locator("#company-choices button").press("Enter")
    expect(page.locator("#selected-company")).to_have_text(COMPANY["name"])
    assert api.read_count == 1
    expect(page.locator("#scope-note")).to_contain_text("Piloto")
    assert not offered(page, "ops"), "the pilot offers no location"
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
    navigation(page)
    search = page.locator("#portal-query")
    home = page.locator("#home-section-link")
    api.mode = "long"
    page.set_viewport_size({"width": 360, "height": 800})
    home.evaluate("link => link.click()")
    page.locator("#overview-load").click()
    expect(agenda.locator("li")).to_have_count(3)
    expect(page.locator("#overview-status")).to_contain_text("Apenas a primeira página")
    expect(page.locator("#overview-next")).to_be_hidden()
    expect(page.locator("#overview-summary > div")).to_have_count(4)
    assert page.locator("#overview-summary > div").evaluate_all("rows => rows[0].offsetTop === rows[1].offsetTop")
    open_section(page, "missions")
    page.locator("#missions-load").click()
    expect(page.locator("#mission-list li")).to_have_count(20)
    expect(page.locator("#mission-list li button").first).to_have_text("Abrir missão")
    expect(page.locator("#mission-board")).to_have_attribute("aria-busy", "false")
    for mode in ("light", "dark"):
        page.emulate_media(color_scheme=mode)
        for link, selector in (("home-section-link", "#workspace-state-card"), ("missions", "#mission-board")):
            page.locator(f"#{link}, #workspace-nav a[href='#{link}']").evaluate("link => link.click()")
            box = page.locator(selector)
            expect(box).to_be_visible()
            assert not box.evaluate(AUDIT), (mode, selector)
            assert not box.evaluate(WIDE), (mode, selector)
            box.evaluate(GROW)
            assert not box.evaluate(WIDE), (mode, selector, "large text")
            box.evaluate(SHRINK)
            if screenshots:
                page.screenshot(path=screenshots / f"{link}-360-{mode}.png")
    page.set_viewport_size({"width": 1366, "height": 900})
    page.emulate_media(color_scheme="light")
    home.click()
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
    expect(page.locator("#portal-results li").first).to_be_visible()
    api.directory[0]["state"] = "PENDING_SETUP"
    page.locator("#organization-form").evaluate("form => form.requestSubmit()")
    expect(page.locator("#finish-setup")).to_be_visible()
    expect(page.locator("#mission-board")).to_be_hidden()
    expect(page.locator("#overview-progress")).to_be_hidden()
    expect(page.locator("#overview-agenda")).to_be_empty()
    expect(page.locator("#portal-results")).to_be_empty()
    assert not page.locator("#workspace-nav a[href^='#']:not([hidden])").count(), "a section stayed in the menu"
    expect(search).to_have_value("")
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
