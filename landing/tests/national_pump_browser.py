"""Exercise the search and national summary with local files and synthetic weeks."""

import os
from urllib.parse import urlsplit

from ai_browser import serve
from playwright.sync_api import expect, sync_playwright

ORIGIN = "https://guide.invalid"
PATH = "/dados/anp/medias-nacionais.json"
SOURCE = "https://www.gov.br/anp/pt-br/assuntos/precos-e-defesa-da-concorrencia/precos/arquivos-lpc/"


def edition(start, end, prices):
    return {
        "start": start,
        "end": end,
        "sha256": "sha256:" + "a" * 64,
        "source": SOURCE + start[:4] + "/weekly.xlsx",
        "milliBRLPerLitre": dict(zip(("GASOLINE_REGULAR", "ETHANOL", "DIESEL_S10"), prices, strict=False)),
    }


def test_home(browser):
    errors = []
    requests = []
    reply = None

    def intercept(route):
        address = urlsplit(route.request.url)
        if address.path == PATH:
            requests.append(address.path)
            if reply:
                route.fulfill(json=reply)
            else:
                route.fulfill(status=503)
        elif address.path == "/v1/usage/web":
            route.fulfill(status=204)
        elif address.path == "/consultar/":
            route.fulfill(body="<h1>OK</h1>", content_type="text/html")
        else:
            serve(route)

    page = browser.new_page(reduced_motion="reduce")
    page.on("pageerror", lambda err: errors.append(str(err)))
    page.route("**/*", intercept)
    with page.expect_response(ORIGIN + PATH):
        page.goto(ORIGIN)
    caption = page.locator(".lp-hero-art figcaption")
    expect(caption).to_have_text("Médias da ANP temporariamente indisponíveis", use_inner_text=True)
    expect(page.locator("dd[data-national]")).to_have_text(["—"] * 3)
    page.evaluate("window.originalPump = document.querySelector('.national-pump')")
    page.locator(".lp-search button[type=submit]").click()
    expect(page.locator(".uf-list")).to_be_visible()
    page.keyboard.press("Escape")

    def update(week):
        nonlocal reply
        reply = week
        with page.expect_response(ORIGIN + PATH) as response:
            page.evaluate("document.dispatchEvent(new Event('abastevo:page'))")
        assert response.value.status == (200 if week else 503)
        if week:
            assert response.value.json() == week
        page.evaluate("new Promise(r => requestAnimationFrame(() => requestAnimationFrame(r)))")
        assert page.evaluate("window.originalPump === document.querySelector('.national-pump')")

    def check(period, values):
        expect(caption).to_contain_text(period)
        expect(page.locator("dd[data-national]")).to_have_text([v + " R$/L" for v in values])
        digits = page.locator("[data-display]").evaluate_all("""groups => groups.map(g =>
          [...g.querySelectorAll('use[visibility="visible"]')].map(d => d.getAttribute('href').slice(-1)).join(''))""")
        assert digits == [v.replace(",", "") for v in values]

    update(edition("2023-12-31", "2024-01-06", [5555, 3021, 10120]))
    check("31/12/2023 a 06/01/2024", ["5,56", "3,02", "10,12"])
    expect(caption).to_contain_text("Dados antigos")
    update(edition("2024-01-28", "2024-02-03", [5230, 3220, 6090]))
    check("28/01 a 03/02/2024", ["5,23", "3,22", "6,09"])
    update(edition("2024-01-28", "2024-02-03", [5200, 3400, 6100]))
    for partial in (edition("2024-02-04", "2024-02-10", [7210, 9011]),
                    edition("2024-02-04", "2024-02-10", [7200, 0, 6100]), None):
        update(partial)
        check("28/01 a 03/02/2024", ["5,20", "3,40", "6,10"])
    assert len(requests) == 7
    expect(page.locator(".uf-button")).to_have_count(1)
    page.locator(".uf-button").press("Enter")
    page.keyboard.press("Home")
    page.keyboard.press("Enter")
    page.locator('[name="q"]').fill("posto")
    expect(page.locator("select[name=uf]")).to_have_value("AC")
    check("28/01 a 03/02/2024", ["5,20", "3,40", "6,10"])
    assert len(requests) == 7
    page.locator('[name="q"]').press("Enter")
    expect(page).to_have_url(ORIGIN + "/consultar/?uf=AC&q=posto")
    page.close()

    page = browser.new_page(java_script_enabled=False)
    page.route("**/*", intercept)
    page.goto(ORIGIN)
    assert not page.locator(".lp-search").evaluate("form => form.checkValidity()")
    page.select_option("select[name=uf]", "MT")
    page.fill('[name="q"]', "teste")
    page.locator(".lp-search button").click()
    expect(page).to_have_url(ORIGIN + "/consultar/?uf=MT&q=teste")
    page.close()
    assert not errors, errors


def test_search_hint(browser):
    page = browser.new_page(reduced_motion="reduce")
    page.route("**/*", serve)
    for locale in ("", "en/", "es/"):
        page.goto(ORIGIN + "/" + locale)
        query = page.locator(".lp-search input[name=q]")
        for width in (320, 463, 497, 498, 580, 639, 640, 641, 675, 676, 912, 913, 1024, 1152, 1215, 1216, 1280, 1366, 1586, 1920, 2560):
            page.set_viewport_size({"width": width, "height": 900})
            page.evaluate("document.fonts.ready.then(() => new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve))))")
            if width >= 912:
                measured = page.evaluate("""() => {
                  const box = sel => document.querySelector(sel).getBoundingClientRect()
                  const header = box('.topbar-inner')
                  const style = getComputedStyle(document.querySelector('.topbar-inner'))
                  const left = header.left + parseFloat(style.paddingLeft)
                  const right = header.right - parseFloat(style.paddingRight)
                  const field = box('.hero .field')
                  const controls = ['.hero h1','.lp-lead','.field-stack','.lp-download','.national-pump','.lp-hero-art figcaption']
                  return [Math.abs(field.left - left), Math.abs(box('.lp-hero-art').right - right),
                    field.height, parseFloat(getComputedStyle(document.querySelector('.hero h1')).fontSize),
                    controls.every(s => box(s).left >= left - 1 && box(s).right <= right + 1)]
                }""")
                x, y, height, title, contained = measured
                assert max(x, y) <= 1 and contained, (locale, width, measured)
                assert 44 <= height <= 56 and title < 68, (locale, width, measured)
            needed, available, font, outer = query.evaluate("""field => {
              const style = getComputedStyle(field, '::placeholder')
              const hint = document.createElement('span')
              Object.assign(hint.style, {
                position: 'absolute', whiteSpace: 'nowrap', fontFamily: style.fontFamily,
                fontSize: style.fontSize, fontWeight: style.fontWeight, letterSpacing: style.letterSpacing
              })
              hint.textContent = field.placeholder
              document.body.appendChild(hint)
              const needed = hint.getBoundingClientRect().width
              hint.remove()
              const inset = getComputedStyle(field)
              const room = field.clientWidth - parseFloat(inset.paddingLeft) - parseFloat(inset.paddingRight)
              return [needed, room, style.font, field.parentElement.clientWidth]
            }""")
            assert needed <= available + 1, (locale, width, needed, available, font, outer)
    page.close()


if __name__ == "__main__":
    with sync_playwright() as p:
        chrome = p.chromium.launch(executable_path=os.getenv("CHROME_BIN"))
        test_home(chrome)
        test_search_hint(chrome)
        chrome.close()
