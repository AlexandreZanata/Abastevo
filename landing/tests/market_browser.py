"""Playwright smoke test of the two local, real-data builds and Go API."""

import argparse
import os
import re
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
            assert page.locator(".road-head p:not([role])").evaluate(
                "e => getComputedStyle(e).fontFamily.includes('Source Sans 3')"
            )
            assert page.locator(".topbar").evaluate(
                "e => getComputedStyle(e).backgroundColor === 'rgb(0, 0, 0)'"
            )
            assert page.evaluate(
                "document.documentElement.scrollWidth <= innerWidth"
            ), (route, width)
            assert page.locator(
                ".road-jump a:visible, .market-list a, .road-button, #localidade,"
                " .nav-button:visible, .topbar .pill-light:visible, .topnav a:visible"
            ).evaluate_all(
                "els => els.every(e => e.getBoundingClientRect().height >= 44)"
            )
            expect(
                page.get_by_role("button", name="Tabela", exact=True)
            ).to_be_visible()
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
    source = page.request.get("/mercado/mg/").text()
    static = source.split('class="market-list"')[1].split("</table>")[0]
    assert len(set(re.findall(r'href="(/mercado/mg/[^/"]+/)"', static))) == 853
    expect(page.locator(".pager span")).to_have_text("1–6 de 853 municípios")
    expect(page.locator(".mesh path")).to_have_count(853)
    page.locator(".pager button").last.click()
    expect(page.locator(".pager span")).to_have_text("7–12 de 853 municípios")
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
    expect(page.locator("#state-list tbody tr")).to_have_count(6)
    page.locator(".more-states").click()
    expect(page.locator("#state-list tbody tr")).to_have_count(27)
    page.locator('.market-list a[href="/mercado/mt/"]').click()
    page.locator("#town-find").fill("sorriso")
    expect(page.locator("#map-town")).to_have_text("Sorriso")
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
    page.get_by_role("button", name="Tabela", exact=True).click()
    expect(page.locator(".market-history table")).to_be_visible()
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


def explore_history(page, browser, origin):
    page.goto(ROUTES["brasil"])
    place = page.request.get("/v1/market/fleet/BR").json()
    history = sorted(place["history"].items())

    def total(index):
        return f"{history[index][1]:,}".replace(",", ".")

    series = page.locator(".market-series")
    tip = page.locator(".market-tip strong")
    period = page.locator(".fleet-controls select")
    expect(period).to_have_value("13")
    series.focus()
    for key, i in [("Home", -13), ("ArrowRight", -12), ("End", -1), ("ArrowLeft", -2)]:
        series.press(key)
        expect(tip).to_have_text(total(i))
        expect(series).to_have_attribute("aria-valuenow", str(14 + i))
    series.press("Escape")
    expect(tip).to_be_hidden()
    for value, size in [("4", 4), ("7", 7), ("all", len(history)), ("13", 13)]:
        period.select_option(value)
        points = page.locator(".market-plot circle")
        assert points.evaluate_all("ls => ls.map(p => p.dataset.month)") == [
            month for month, count in history[-size:] if count is not None
        ]
        page.locator(".fleet-controls button").last.click()
        rows = page.locator(".market-history tbody tr:visible")
        expect(rows).to_have_count(size)
        assert rows.locator("td:first-of-type").all_text_contents() == [
            total(i) for i in range(-size, 0)
        ]
        page.locator(".fleet-controls button").first.click()
        expect(period).to_have_value(value)
    for key in ("source", "modelSource"):
        expect(page.locator(f'.fleet-source a[href="{place[key]}"]')).to_have_count(1)
    expect(page.locator(".market-invite a")).to_have_attribute("href", "/mercado/pro/")
    types = page.locator("#lista-tipos tbody tr:visible")
    expect(types).to_have_count(5)
    page.locator(".fleet-types button").click()
    expect(types).to_have_count(page.locator("#lista-tipos tbody tr").count())
    page.locator(".fleet-types button").click()
    expect(types).to_have_count(5)
    page.goto("/mercado/#rankings")
    jump = page.locator('.road-jump a[href="#rankings"]')
    expect(jump).to_have_attribute("aria-current", "location")
    assert (
        page.locator("#rankings").bounding_box()["y"] >= jump.bounding_box()["y"] + 44
    )
    badges = page.locator(".fleet-badge img")
    expect(badges).to_have_count(10)
    badges.evaluate_all(
        "ls=>Promise.all(ls.map(e=>{e.loading='eager';return e.decode()}))"
    )
    page.locator(".fleet-locate").click()
    expect(page.locator("#localidade")).to_be_focused()
    page.locator("#localidade").fill("Sorriso")
    expect(page.locator("#destinos a")).to_have_count(1)
    page.keyboard.press("Escape")
    expect(page.locator("#destinos a")).to_have_count(0)

    phone = browser.new_page(
        base_url=origin,
        is_mobile=True,
        has_touch=True,
        reduced_motion="reduce",
        viewport={"width": 390, "height": 844},
    )
    phone.goto(ROUTES["brasil"])
    svg = phone.locator(".market-plot svg")
    svg.evaluate("e => e.scrollIntoView({block:'center'})")
    box = svg.bounding_box()
    left, right = box["x"] + 2, box["x"] + box["width"] - 2
    y = box["y"] + box["height"] / 2
    reading = phone.locator(".market-tip strong")
    for x, index in [(left, -13), (right, -1)]:
        phone.touchscreen.tap(x, y)
        expect(reading).to_have_text(total(index))
    session = phone.context.new_cdp_session(phone)
    for event, x in [("touchStart", left), ("touchMove", right), ("touchEnd", None)]:
        session.send(
            "Input.dispatchTouchEvent",
            {
                "type": event,
                "touchPoints": [] if x is None else [{"x": x, "y": y}],
            },
        )
        if x is not None:
            expect(reading).to_have_text(total(-13 if x == left else -1))
    expect(phone.locator(".market-series")).to_have_attribute("aria-valuenow", "13")
    phone.touchscreen.tap(6, y)
    expect(reading).to_be_hidden()
    phone.set_viewport_size({"width": 844, "height": 390})
    assert phone.evaluate("document.documentElement.scrollWidth <= innerWidth")
    phone.locator("#localidade").fill("Sorriso")
    phone.locator("#destinos a").tap()
    expect(phone).to_have_url(origin + ROUTES["sorriso"])
    phone.close()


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
        explore_history(page, browser, origin)
        print(
            "Chart windows, table, sources, logos, deep link, keyboard and touch passed"
        )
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
