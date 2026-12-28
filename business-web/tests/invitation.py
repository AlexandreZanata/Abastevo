#!/usr/bin/env python3
"""Local-only Chromium check of a handed-over invitation link with synthetic data."""
import argparse
import json
import threading
from functools import partial
from http.server import ThreadingHTTPServer
from pathlib import Path
from urllib.parse import urlparse

from playwright.sync_api import expect, sync_playwright

from checkpanel import DIST, Dist, Synthetic, session

CODE = "AIN1.7b0e2a54-0000-4000-8000-000000000901." + "A" * 43


def exercise(browser, origin, screenshots):
    errors, calls = [], []
    context = browser.new_context(viewport={"width": 360, "height": 900})
    context.grant_permissions(["clipboard-read", "clipboard-write"], origin=origin)
    page = context.new_page()
    page.on("pageerror", lambda e: errors.append(str(e)))
    page.on("request", lambda r: calls.append(r.url + (r.post_data or "")))
    page.route("**/v1/**", lambda r: r.fulfill(status=401, headers={"Content-Type": "application/json", "Cache-Control": "no-store"}, body='{"code":"UNAUTHENTICATED"}'))
    page.goto(origin + "/empresas/")
    expect(page.locator("#login-view")).to_be_visible()
    expect(page.locator("#invitation-card")).to_be_hidden()

    page.goto(origin + "/empresas/#invitation=" + CODE)
    card = page.locator("#invitation-card")
    expect(card).to_be_visible()
    expect(page.locator("#invitation-code")).to_have_value(CODE)
    expect(page.locator("#invitation-title")).to_be_focused()
    assert "invitation" not in page.url and "AIN1" not in page.url, page.url
    page.locator("#invitation-copy").press("Enter")
    expect(page.locator("#invitation-status")).to_have_text("Código copiado.")
    assert page.evaluate("navigator.clipboard.readText()") == CODE
    expect(page.locator("#account-key")).to_be_enabled()
    for width, scheme in [(360, "light"), (768, "dark"), (1440, "light")]:
        page.set_viewport_size({"width": width, "height": 900})
        page.emulate_media(color_scheme=scheme)
        assert page.evaluate("document.documentElement.scrollWidth <= innerWidth"), width
        if screenshots:
            page.screenshot(path=screenshots / f"invitation-{width}-{scheme}.png")
        page.evaluate("document.documentElement.style.fontSize = '200%'")
        assert page.evaluate("document.documentElement.scrollWidth <= innerWidth"), f"large text {width}"
        page.evaluate("document.documentElement.style.fontSize = ''")

    # Neither the address nor any storage or request keeps the one-time code.
    assert not any("AIN1" in call for call in calls), calls
    assert page.evaluate("localStorage.length + sessionStorage.length") == 0
    page.reload()
    expect(page.locator("#login-view")).to_be_visible()
    expect(card).to_be_hidden()
    broken = page.locator("#invitation-broken")
    expect(broken).to_be_hidden()
    page.goto(origin + "/empresas/#invitation=AIN1.%3Cb%3E")
    expect(card).to_be_hidden()
    expect(broken).to_contain_text("Peça um novo convite")
    assert "invitation" not in page.url, page.url
    if screenshots:
        page.screenshot(path=screenshots / "invitation-broken-1440-light.png")
    context.close()

    # A person already working for one company is invited to another.
    context, page = session(browser, origin, Synthetic([]), errors, section="employees")
    page.evaluate("code => { location.hash = '#invitation=' + code; }", CODE)
    expect(page.locator("#invitation-code")).to_be_visible()
    expect(page.locator("#invitation-title")).to_be_focused()
    expect(page.locator("#workspace")).to_be_visible()
    assert "AIN1" not in page.url
    context.close()

    # A suspended access names its company and offers nothing to open.
    class Suspended(Synthetic):
        def answer(self, path, body, csrf):
            status, value = super().answer(path, body, csrf)
            if path == "/v1/org-access/contexts/list":
                value = {**value, "organizations": [], "suspended_memberships": [{"name": "Empresa sintética de nome bastante comprido para telas pequenas"}]}
            return status, value

    context = browser.new_context(viewport={"width": 360, "height": 900})
    page = context.new_page()
    page.on("pageerror", lambda e: errors.append(str(e)))
    api = Suspended([])

    def route(r):
        status, body = api.answer(urlparse(r.request.url).path, r.request.post_data_json or {}, r.request.headers.get("x-csrf", ""))
        r.fulfill(status=status, headers={"Content-Type": "application/json", "Cache-Control": "no-store"}, body=json.dumps(body))

    page.route("**/v1/**", route)
    page.goto(origin + "/empresas/")
    expect(page.locator("#login-button")).to_be_enabled()
    page.locator("#account-key").fill("a" * 32)
    page.locator("#account-key").press("Enter")
    notice = page.locator("#suspended-access")
    expect(notice).to_contain_text("está suspenso. Fale com o responsável pela empresa.")
    expect(page.locator("#organization-open")).to_be_disabled()
    assert page.evaluate("document.documentElement.scrollWidth <= innerWidth")
    if screenshots:
        page.screenshot(path=screenshots / "suspended-360-light.png", full_page=True)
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
    print("Invitation link browser check: PASS")


if __name__ == "__main__":
    main()
