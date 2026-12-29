"""Verify the self-contained Fiscal demo under the public site's CSP."""

import os
from pathlib import Path
from urllib.parse import urlparse

from playwright.sync_api import expect, sync_playwright

DIST = Path(__file__).resolve().parents[1] / "dist"
ORIGIN = "https://abastevo.com.br"
POLICY = (
    "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; "
    "connect-src 'self'; font-src 'self'; object-src 'none'; base-uri 'self'"
)


def serve(route):
    url = urlparse(route.request.url)
    assert url.scheme + "://" + url.netloc == ORIGIN
    if url.path == "/v1/usage/web":
        assert route.request.method == "POST"
        assert route.request.post_data_json == {"event": "visit", "page": "other"}
        route.fulfill(status=204)
        return
    assert route.request.method == "GET" and not url.path.startswith("/v1/")
    path = DIST / url.path.lstrip("/")
    if path.is_dir():
        path = path / "index.html"
    assert DIST in path.resolve().parents and path.is_file()
    route.fulfill(path=path, headers={"Content-Security-Policy": POLICY})


def verify(browser, width, script):
    page = browser.new_page(
        viewport={"width": width, "height": 860}, java_script_enabled=script
    )
    errors = []
    page.on("pageerror", lambda error: errors.append(str(error)))
    page.route("**/*", serve)
    page.goto(ORIGIN + "/fiscal/")
    slider = page.locator("#fiscal-quantity")
    expect(page.locator("#fi-total")).to_have_text("R$ 231,00")
    if script:
        expect(slider).to_be_enabled()
        slider.press("End")
        expect(page.locator("#fi-total")).to_have_text("R$ 924,00")
        expect(page.locator("#fi-stock")).to_have_text("0 un.")
        expect(page.locator("#fi-level")).to_have_attribute("value", "0")
        slider.press("Home")
        expect(page.locator("#fi-stock")).to_have_text("23 un.")
        expect(page.locator("#fi-total")).to_have_text("R$ 38,50")
    else:
        expect(slider).to_be_disabled()
    page.get_by_text("O caixa faz pagamentos?").click()
    expect(page.get_by_text("O caixa não movimenta dinheiro", exact=False)).to_be_visible()
    page.get_by_text("O rascunho vale como nota fiscal?").click()
    expect(page.get_by_text("Continue usando", exact=False)).to_be_visible()
    expect(page.get_by_role("link", name="Abrir o Empresas")).to_have_attribute(
        "href", "/empresas/"
    )
    assert page.evaluate(
        "document.documentElement.scrollWidth <= document.documentElement.clientWidth"
    )
    assert not errors, errors
    page.close()


if __name__ == "__main__":
    with sync_playwright() as playwright:
        chrome = playwright.chromium.launch(
            executable_path=os.environ.get("CHROME_BIN")
        )
        for viewport in (320, 390, 820, 1280):
            verify(chrome, viewport, True)
        verify(chrome, 390, False)
        chrome.close()
        print("Fiscal demo passed at four widths and with JavaScript disabled.")
