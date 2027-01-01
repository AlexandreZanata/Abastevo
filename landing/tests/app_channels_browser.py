"""Check the application cards against a loopback landing + price portal preview."""

import argparse
import os
import shutil

from playwright.sync_api import expect, sync_playwright

# Keep both permission outcomes deterministic without touching the system clipboard.
CLIPBOARD = """Object.defineProperty(navigator, 'clipboard', {value: {
  writeText: async text => {
    if (window.denied) throw new DOMException('Denied', 'NotAllowedError');
    window.copied = text;
  }
}})"""
LAYOUT = """el => {
  const cards = [...el.querySelectorAll('.channel-card')];
  const actions = cards.map(c => c.querySelector('.channel-actions .store-btn'));
  return {
    fits: document.documentElement.scrollWidth <= innerWidth &&
      actions.every(a => a.scrollWidth <= a.clientWidth && a.offsetHeight >= 52),
    rows: cards.map(c => c.offsetTop),
    buttons: actions.map(a => a.offsetTop)
  };
}"""


def check_actions(page, label):
    card = page.locator('[data-channel="github"]')
    link = card.locator("#btn-github")
    copy = card.locator(".btn-copy")
    status = card.get_by_role("status")
    field = card.locator("[data-copy-manual]")
    link.focus()
    page.keyboard.press("Tab")
    expect(copy).to_be_focused()
    expect(copy.locator(".copy-tip")).to_have_css("opacity", "1")
    page.keyboard.press("Enter")
    expect(status).to_have_text(label)
    assert page.evaluate("window.copied") == link.get_attribute("href")
    expect(copy.locator("svg").last).to_be_visible()
    expect(copy.locator("svg").first).to_be_visible(timeout=4000)
    expect(copy.locator("svg").last).to_be_hidden()
    assert copy.evaluate("b => b.offsetWidth === 52 && b.offsetHeight === 52")
    page.evaluate("window.denied = true")
    copy.click()
    expect(field).to_be_focused()
    expect(field).to_have_value(link.get_attribute("href"))
    assert field.evaluate(
        "e => e.selectionStart === 0 && e.selectionEnd === e.value.length"
    )
    expect(status).not_to_have_text(label)
    expect(copy.locator("svg").last).to_be_hidden()
    page.evaluate("window.denied = false")
    copy.click()
    expect(status).to_have_text(label)
    expect(field).to_be_hidden()


def check(browser, origin):
    page = browser.new_page(reduced_motion="reduce")
    plain = browser.new_page(
        java_script_enabled=False, viewport={"width": 320, "height": 740}
    )
    page.add_init_script(CLIPBOARD)
    for route, search, label in [
        ("/", "/consultar/", "Copiado!"),
        ("/en/", "/en/search/", "Copied!"),
        ("/es/", "/es/buscar/", "¡Copiado!"),
    ]:
        assert page.goto(origin + route).ok
        page.evaluate("document.fonts.ready")
        cards = page.locator(".app-channels")
        for width in (320, 390, 768, 1024, 1440, 1920):
            page.set_viewport_size({"width": width, "height": 900})
            layout = cards.evaluate(LAYOUT)
            assert layout["fits"], (route, width, layout)
            expected = 3 if width < 768 else 2 if width < 1024 else 1
            assert len(set(layout["rows"])) == expected, (route, width, layout)
            if width >= 1024:
                assert len(set(layout["buttons"])) == 1, (route, width, layout)
        check_actions(page, label)
        assert plain.goto(origin + route).ok
        expect(plain.locator(".channel-actions .btn-copy")).to_be_hidden()
        for tab in (page, plain):
            with tab.expect_response(origin + search) as response:
                tab.locator(".app-channels .channel-web").click()
            assert response.value.ok, (search, response.value.status)
            expect(tab).to_have_url(origin + search)
            expect(tab.locator("h1")).to_be_visible()


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--port", type=int, required=True)
    args = parser.parse_args()
    with sync_playwright() as play:
        chrome = os.getenv("CHROME_BIN") or shutil.which("google-chrome")
        browser = play.chromium.launch(executable_path=chrome)
        try:
            check(browser, f"http://127.0.0.1:{args.port}")
        finally:
            browser.close()
    print("Application cards, local search and clipboard outcomes passed.")
