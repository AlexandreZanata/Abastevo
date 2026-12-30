"""Real-data public Mercado demonstration, without account access."""

import argparse
import os
from pathlib import Path

from playwright.sync_api import expect, sync_playwright


def run(page, directory):
    errors = []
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
        capture(".mp-hero", "hero")
        capture("#mapa", "map")
        assert page.locator(".mp-list").evaluate(
            "el => el.scrollHeight > el.clientHeight && el.clientHeight <= 700"
        )
        capture("#conta", "trial")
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
        capture("#comparacao", "compare")
        page.locator("#comparacao input").fill("Cuiaba")
        page.locator(".mp-matches button").first.click()
        expect(page.locator(".mp-chips button")).to_have_count(4)
        page.locator('#comparacao button[type="submit"]').click()
        expect(page.locator("#conta")).to_be_in_viewport()
        assert page.goto("/mercado/").ok
        capture(".market-series", "chart")
        selector = page.locator(".market-series select")
        selector.select_option(index=0)
        assert page.locator("circle.selected").first.get_attribute("cx") == "0"
    assert not errors, errors


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--port", type=int, default=4179)
    parser.add_argument("--capture", type=Path)
    args = parser.parse_args()
    with sync_playwright() as playwright:
        browser = playwright.chromium.launch(
            executable_path=os.getenv("CHROME_BIN", "/usr/bin/google-chrome")
        )
        page = browser.new_page(
            base_url=f"http://127.0.0.1:{args.port}", reduced_motion="reduce"
        )
        run(page, args.capture)
        browser.close()
        print("Home, map, trial, comparison and chart passed on three viewports.")
