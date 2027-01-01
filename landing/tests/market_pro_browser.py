"""Real-data public Mercado demonstration, without account access."""

import argparse
import gzip
import json
import os
import re
import shutil
import threading
from contextlib import contextmanager
from functools import partial
from http.server import SimpleHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
from urllib.parse import urlsplit

from playwright.sync_api import expect, sync_playwright

ROOT = Path(__file__).resolve().parents[2]


class StaticLanding(SimpleHTTPRequestHandler):
    def log_message(self, *_):
        pass


@contextmanager
def preview(port):
    """Reuse an explicit preview or serve only the CI landing on a free port."""
    if port is not None:
        yield port
        return
    handler = partial(StaticLanding, directory=ROOT / "landing/dist")
    with ThreadingHTTPServer(("127.0.0.1", 0), handler) as server:
        thread = threading.Thread(target=server.serve_forever, daemon=True)
        thread.start()
        try:
            yield server.server_port
        finally:
            server.shutdown()
            thread.join()


def fleet_by_region():
    data = ROOT / "backend/internal/modules/market/snapshot/data"
    manifest = json.loads((data / "manifest.json").read_bytes())
    with gzip.open(data / (manifest["sha256"] + ".json.gz")) as source:
        places = json.load(source)["places"]
    regions = {code: {} for code in places if len(code) == 2}
    for code, place in places.items():
        if code == "BR":
            continue
        region = "BR" if len(code) == 2 else place["uf"]
        regions[region][code] = (place["name"], place["total"])
    names = {code: places[code]["name"] for code in regions}
    return regions, names


def check_region(page, code, regions, names):
    """Check both values and paths, including regions with similar row counts."""
    rows = regions[code]
    expect(page.locator('#mapa select[name="uf"]')).to_have_value(code)
    expect(page.locator('#mapa select[name="type"]')).to_have_value("")
    expect(page.locator("[data-title]")).to_contain_text(names[code])
    expect(page.locator("[data-scope]")).to_contain_text(
        "Mapa gratuito · " + names[code]
    )
    expect(page.locator(".mp-grid")).to_be_visible()
    assert names[code] in page.locator("#regions").get_attribute("aria-label"), code
    expect(page.locator("#regions path")).to_have_count(len(rows))
    expect(page.locator(".mp-list button")).to_have_count(len(rows))
    geometry = ROOT / f"landing/content/market-geometry/{code}.json"
    mesh = json.loads(geometry.read_bytes())
    assert set(mesh["paths"]) == set(rows)
    expected_paths = {name: mesh["paths"][key] for key, (name, _) in rows.items()}
    display = page.locator("#mapa").evaluate(
        """map => ({
            box: map.querySelector('#regions').getAttribute('viewBox').split(' ').map(Number),
            paths: Object.fromEntries([...map.querySelectorAll('#regions path')].map(el =>
                [el.querySelector('title').textContent, el.getAttribute('d')])),
            list: [...map.querySelectorAll('.mp-list button')].map(el =>
                [el.querySelector('span').textContent, el.querySelector('b').textContent]),
            picked: map.querySelector('#regions .picked title')?.textContent,
            selected: map.querySelector('.mp-list [aria-pressed=true] span')?.textContent,
            detail: map.querySelector('.mp-detail strong')?.textContent,
        })"""
    )
    assert display["box"] == mesh["box"], code
    assert display["paths"] == expected_paths, code
    quantities = {name: f"{n:,}".replace(",", ".") for name, n in rows.values()}
    assert dict(display["list"]) == quantities, code
    top = max(rows.values(), key=lambda row: row[1])[0]
    assert (
        display["list"][0][0]
        == display["picked"]
        == display["selected"]
        == display["detail"]
        == top
    ), code
    assert not page.locator("#conta :focus").count(), code
    assert page.evaluate("document.documentElement.scrollWidth <= innerWidth"), code


def check_navigation(page, width, regions, names, capture):
    # No submit, trial, or account interactions. Starting with a filtered,
    # magnified MT view also exercises the reset for a different mesh.
    choose = page.locator('#mapa select[name="uf"]')
    expect(page.locator("#metric")).to_have_value("count")
    page.locator(".mp-side input").fill("sorriso")
    page.locator(".mp-zoom button").first.click()
    choose.select_option("AM")
    check_region(page, "AM", regions, names)
    expect(page.locator(".mp-side input")).to_have_value("")
    expect(page.locator(".mp-detail strong")).to_have_text("Manaus")
    capture("#mapa", "map-amazonas")
    if width == 1440:
        options = choose.locator("option").evaluate_all(
            "opts => opts.map(o => o.value)"
        )
        assert set(options) == set(regions) and len(options) == 28

        # Deliberately deliver the first geometry after the next selection.
        delayed = []
        pattern = "**/market-geo-AC.*json"
        page.route(pattern, lambda route: delayed.append(route))
        try:
            with page.expect_request(pattern):
                choose.select_option("AC")
            expect(page.locator(".mp-grid")).to_be_hidden()
            expect(page.locator("#regions path")).to_have_count(0)
            choose.select_option("BR")
            check_region(page, "BR", regions, names)
            with page.expect_event(
                "requestfinished",
                predicate=lambda req: req.url == delayed[0].request.url,
            ):
                delayed[0].continue_()
            page.evaluate(
                "new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)))"
            )
            check_region(page, "BR", regions, names)
        finally:
            page.unroute(pattern)
        # A failed fetch must clear the old region and allow retry in place.
        page.route(
            "**/market-geo-RJ.*json", lambda route: route.fulfill(status=503), times=1
        )
        choose.select_option("RJ")
        expect(page.locator("[data-title]")).to_contain_text(
            "Não foi possível abrir o mapa no Rio de Janeiro"
        )
        expect(page.locator("[data-scope]")).to_contain_text(
            "Mapa indisponível · Rio de Janeiro"
        )
        expect(page.locator(".mp-grid")).to_be_hidden()
        expect(page.locator("#regions path, .mp-list button")).to_have_count(0)
        page.locator("#mapa").get_by_role("button", name="Tentar novamente").click()
        check_region(page, "RJ", regions, names)

        for code in sorted(set(regions) - {"AM", "BR", "MT"}):
            choose.select_option(code)
            check_region(page, code, regions, names)
    choose.select_option("MT")
    check_region(page, "MT", regions, names)


def run(page, directory):
    regions, names = fleet_by_region()
    errors, metered = [], []

    def observe(request):
        path = urlsplit(request.url).path
        if path in {"/v1/market/pro/opportunities", "/v1/market/pro/compare"}:
            metered.append(path)

    page.on("request", observe)
    page.on("pageerror", lambda error: errors.append(str(error)))
    page.set_default_timeout(25000)
    for width in (1440, 360, 768):
        page.set_viewport_size({"width": width, "height": 960})

        def capture(selector, name, width=width):
            page.evaluate("document.fonts.ready")
            assert page.evaluate(
                "document.documentElement.scrollWidth <= innerWidth"
            ), name
            if directory:
                directory.mkdir(exist_ok=True, parents=True)
                page.locator(selector).screenshot(
                    path=directory / f"{name}-{width}.png"
                )

        assert page.goto("/").ok
        capture(".market-feature", "home")
        page.locator('.market-feature a[href="/mercado/pro/"]').click()
        expect(page.locator("#regions path")).to_have_count(142)
        expect(page.locator("article.mpro .mp-start .mp-action")).to_be_visible()
        examples = page.locator(".mp-example a[data-example]")
        expect(examples).to_have_count(3)
        capture(".mp-hero", "hero")
        capture("#mapa", "map")
        assert page.locator(".mp-list").evaluate(
            "el => el.scrollHeight > el.clientHeight && el.clientHeight <= 700"
        )
        capture("#conta", "trial")
        check_navigation(page, width, regions, names, capture)
        assert not metered, metered
        for tag in examples.all():
            key = tag.get_attribute("data-example")
            tag.click()
            expect(page.locator("#metric")).to_have_value("growth")
            expect(page.locator("#regions .picked")).to_have_attribute("data-id", key)
            expect(page.locator(".mp-list [aria-pressed=true]")).to_have_attribute(
                "data-id", key
            )
            expect(page.locator(".detail-title a")).to_have_attribute(
                "href", re.compile(r"^/mercado/mt/[a-z-]+/$")
            )
        assert not metered
        page.locator("#metric").select_option("growth")
        page.locator(".mp-side input").fill("sorriso")
        page.locator(".mp-list button").click()
        expect(page.locator(".mp-detail")).to_contain_text("Sorriso")
        box = page.locator("#regions").get_attribute("viewBox")
        page.locator(".mp-zoom button").first.click()
        assert page.locator("#regions").get_attribute("viewBox") != box
        page.locator(".mp-zoom button").last.click()
        page.locator(".mp-tabs button").last.click()
        expect(page.locator(".mp-chips button")).to_have_count(3)
        expect(page.locator(".mp-comparison")).to_contain_text("Sinop")
        page.locator(".mp-comparison select").select_option(index=2)
        expect(page.locator(".mp-comparison .mp-scroll").last.locator("th img")).to_have_count(21)
        assert page.locator(".mp-comparison .mp-scroll").last.locator("th img").evaluate_all(
            "items => items.every(i => i.width === 24 && i.height === 24)"
        )
        capture("#comparacao", "compare")
        page.locator("#comparacao input").fill("Cuiaba")
        page.locator(".mp-matches button").first.click()
        expect(page.locator(".mp-chips button")).to_have_count(4)
        page.locator('#comparacao button[type="submit"]').click()
        expect(page.locator("#conta")).to_be_in_viewport()
        assert page.goto("/mercado/").ok
        capture(".market-series", "chart")
        period = page.locator(".fleet-controls select")
        period.select_option("4")
        chart = page.locator(".market-series")
        expect(chart.locator("circle")).to_have_count(4)
        chart.press("Home")
        expect(chart).to_have_attribute("aria-valuenow", "1")
        expect(chart.locator("circle.selected")).to_have_attribute("cx", "0")
        chart.press("End")
        expect(chart).to_have_attribute("aria-valuenow", "4")
        expect(chart.locator("circle.selected")).to_have_attribute("cx", "1000")
    assert not errors, errors


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--port", type=int, help="Use an existing loopback preview")
    parser.add_argument("--capture", type=Path)
    args = parser.parse_args()
    with preview(args.port) as port, sync_playwright() as playwright:
        # The panel workflow installs a pinned Playwright headless shell.
        chrome = os.getenv("CHROME_BIN")
        if not chrome and not os.getenv("PANEL_PYTHON"):
            chrome = shutil.which("google-chrome")
        browser = playwright.chromium.launch(executable_path=chrome)
        try:
            page = browser.new_page(
                base_url=f"http://127.0.0.1:{port}", reduced_motion="reduce"
            )
            run(page, args.capture)
        finally:
            browser.close()
        print(
            "Public maps for all 27 states and Brazil, trial, comparison and chart passed."
        )
