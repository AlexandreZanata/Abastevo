"""Playwright smoke test of the two local, real-data builds and Go API."""

import argparse
import os
import shutil
from pathlib import Path

from market_feature_browser import check_homepage
from playwright.sync_api import expect, sync_playwright

ROUTES = {
    "brasil": "/mercado/",
    "mt": "/mercado/mt/",
    "sorriso": "/mercado/mt/sorriso/",
}
PRICE = "/precos/mt/sorriso/"


def check_layout(page, capture):
    for width in [360, 390, 768, 1024, 1440]:
        page.set_viewport_size({"width": width, "height": 900})
        for key, route in ROUTES.items():
            assert page.goto(route).ok
            page.evaluate("document.fonts.ready")
            expect(page.locator("h1")).to_have_count(1)
            expect(page.locator("h1")).to_have_css("color", "rgb(0, 0, 0)")
            assert page.locator("h1").evaluate(
                "e => getComputedStyle(e).fontFamily.startsWith('Manrope')"
            )
            assert page.locator(".road-head p").evaluate(
                "e => getComputedStyle(e).fontFamily.includes('Source Sans 3')"
            )
            assert page.locator(".topbar").evaluate(
                "e => getComputedStyle(e).backgroundColor === 'rgb(0, 0, 0)'"
            )
            assert page.evaluate(
                "document.documentElement.scrollWidth <= innerWidth"
            ), (route, width)
            assert page.locator(
                ".road-jump a, .market-list a, .road-button, #localidade,"
                " .nav-button:visible, .topbar .pill-light:visible, .topnav a:visible"
            ).evaluate_all(
                "els => els.every(e => e.getBoundingClientRect().height >= 44)"
            )
            expect(page.locator(".market-history summary")).to_be_visible()
            if capture and width in (390, 1440):
                capture.mkdir(parents=True, exist_ok=True)
                page.screenshot(path=capture / f"{key}-{width}.png", full_page=True)
                page.screenshot(path=capture / f"{key}-{width}-top.png")
                if key == "sorriso":
                    page.locator('section[aria-labelledby="rankings"]').screenshot(
                        path=capture / f"rankings-{width}.png"
                    )
        if capture and width in (390, 1440):
            page.goto("/")
            page.evaluate("document.fonts.ready")
            page.locator(".market-feature").screenshot(
                path=capture / f"home-{width}.png"
            )
    page.goto("/mercado/mt/vila-bela-da-santissima-trindade/")
    page.set_viewport_size({"width": 720, "height": 800})
    page.evaluate("document.documentElement.style.zoom = '200%'")
    page.evaluate("document.fonts.ready")
    page.evaluate(
        "new Promise(r => requestAnimationFrame(() => requestAnimationFrame(() => r())))"
    )
    assert page.evaluate("document.documentElement.scrollWidth <= innerWidth")
    expect(page.locator(".nav-button")).to_be_in_viewport(ratio=1)
    if capture:
        page.screenshot(path=capture / "zoom-200.png")
    page.goto("/mercado/mg/")
    expect(page.locator(".market-list tbody a")).to_have_count(853)
    for key, area in (("brasil", "BR"), ("mt", "MT"), ("sorriso", "5107925")):
        page.goto(ROUTES[key])
        place = page.request.get("/v1/market/fleet/" + area).json()
        rankings = page.locator(".market-rankings tbody")
        for i, name in enumerate(("brands", "models")):
            rows = rankings.nth(i).locator("tr")
            expect(rows).to_have_count(len(place[name]["top"]))
            for j, entry in enumerate(place[name]["top"]):
                row = rows.nth(j)
                expect(row.locator("th")).to_contain_text(entry["name"])
                expect(row.locator("td").first).to_have_text(
                    f"{entry['count']:,}".replace(",", ".")
                )


def journey(page):
    page.set_viewport_size({"width": 1440, "height": 900})
    page.goto("/")
    expect(page.locator('.market-feature a[href="/mercado/pro/"]')).to_contain_text(
        "Testar grátis"
    )
    page.locator('.market-feature a[href="/mercado/"]').click()
    expect(page).to_have_url(origin + ROUTES["brasil"])
    page.locator('.market-list a[href="/mercado/mt/"]').click()
    page.locator('.market-list a[href="/mercado/mt/sorriso/"]').click()
    expect(page).to_have_url(origin + ROUTES["sorriso"])
    api = page.request.get("/v1/market/fleet/5107925")
    local = api.json()
    assert (
        page.request.get(
            "/v1/market/fleet/5107925", headers={"If-None-Match": api.headers["etag"]}
        ).status
        == 304
    )
    assert page.request.get("/v1/market/fleet/unknown").status == 404
    expect(page.locator(".market-stats dd").first).to_contain_text(
        f"{local['total']:,}".replace(",", ".")
    )
    page.locator(".market-history summary").click()
    expect(page.locator(".market-history tbody tr")).to_have_count(
        len(local["history"])
    )
    prices = page.locator(".market .road-button")
    prices.scroll_into_view_if_needed()
    expect(prices).to_have_attribute("href", PRICE)
    prices.click()
    expect(page).to_have_url(origin + PRICE)
    page.locator('a[href="/mercado/mt/sorriso/"]').first.click()
    expect(page).to_have_url(origin + ROUTES["sorriso"])
    page.go_back()
    expect(page).to_have_url(origin + PRICE)
    page.go_forward()
    expect(page).to_have_url(origin + ROUTES["sorriso"])
    assert page.goto("/mercado/uf-inexistente/").status == 404


def find(page):
    page.goto(ROUTES["brasil"])
    search = page.get_by_label("Buscar cidade ou estado")
    for query, route in (
        ("MT", "/mercado/mt/"),
        ("sao paulo", "/mercado/sp/sao-paulo/"),
        ("  SORRISO   -  mt ", ROUTES["sorriso"]),
        ("Sorriso", ROUTES["sorriso"]),
    ):
        search.fill(query)
        expect(page.locator(f'#destinos a[href="{route}"]')).to_have_count(1)
    search.fill("Bom Jesus")
    expect(page.locator('#destinos a[href="/mercado/pi/bom-jesus/"]')).to_have_count(1)
    expect(page.locator('#destinos a[href="/mercado/rs/bom-jesus/"]')).to_have_count(1)
    search.fill("zzzzzz")
    expect(page.locator(".road-search-status")).to_contain_text("Nenhuma localidade")
    search.fill("Sorriso")
    expect(page.locator("#destinos a")).to_have_count(1)
    search.press("ArrowDown")
    expect(page.locator("#destinos a")).to_be_focused()
    page.keyboard.press("Enter")
    expect(page).to_have_url(origin + ROUTES["sorriso"])
    page.route("**/market-places.*.json", lambda route: route.abort())
    page.goto(ROUTES["mt"])
    search.fill("Sinop")
    expect(page.locator(".road-search-status")).to_contain_text(
        "Não foi possível carregar"
    )
    expect(page.locator(".market-list a").first).to_be_visible()


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--port", type=int, default=4178)
    parser.add_argument(
        "--runtime-prices",
        action="store_true",
        help="Test an independent landing with a served price index",
    )
    parser.add_argument("--capture", type=Path)
    args = parser.parse_args()
    origin = f"http://127.0.0.1:{args.port}"
    with sync_playwright() as client:
        chrome = os.getenv("CHROME_BIN")
        if not chrome and not os.getenv("PANEL_PYTHON"):
            chrome = shutil.which("google-chrome")
        browser = client.chromium.launch(executable_path=chrome)
        page = browser.new_page(base_url=origin, reduced_motion="reduce")
        failures = []
        page.on("pageerror", lambda error: failures.append(str(error)))
        page.on(
            "request",
            lambda r: (
                failures.append(r.url) if not r.url.startswith(origin + "/") else None
            ),
        )
        check_layout(page, args.capture)
        print("Layouts, touch targets, zoom and large states passed", flush=True)
        journey(page)
        check_homepage(browser, origin)
        print("Home, price portal, API, 404 and history passed", flush=True)
        find(page)
        if args.runtime_prices:
            page.goto("/mercado/mg/serra-da-saudade/")
            prices = page.locator(".market .road-button")
            prices.scroll_into_view_if_needed()
            expect(prices).to_have_attribute("href", "/precos/mg/")
        assert not failures, failures
        plain = browser.new_page(
            base_url=origin,
            java_script_enabled=False,
            viewport={"width": 390, "height": 844},
        )
        plain.goto(ROUTES["brasil"])
        plain.locator(".nav-toggle summary").click()
        expect(plain.locator('.site-nav a[href="/mercado/"]')).to_be_visible()
        plain.locator(".nav-toggle summary").click()
        plain.locator('.market-list a[href="/mercado/mt/"]').click()
        plain.locator('.market-list a[href="/mercado/mt/sorriso/"]').click()
        expect(plain.locator(".market-stats")).to_be_visible()
        plain.locator(".market-history summary").click()
        expect(plain.locator(".market-history table")).to_be_visible()
        plain.goto("/mercado/mg/serra-da-saudade/")
        expect(plain.locator(".market .road-button")).to_have_attribute(
            "href", "/consultar/" if args.runtime_prices else "/precos/mg/"
        )
        print(
            "Search, keyboard, no-script navigation, unsampled municipality and failed index passed"
        )
        browser.close()
