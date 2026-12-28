"""Exercise the published guide with only local assets and no client scripts."""
import os
from pathlib import Path
from urllib.parse import urlsplit

from playwright.sync_api import sync_playwright

DIST = Path(__file__).resolve().parents[1] / 'dist'
PAGES = [('pt-BR', '/', '/ia/'), ('en', '/en/', '/en/ai/'), ('es', '/es/', '/es/ia/')]


def serve(route):
    url = urlsplit(route.request.url)
    path = (DIST / url.path.lstrip('/')).resolve()
    if path.is_dir():
        path /= 'index.html'
    if url.hostname != 'guide.invalid' or DIST not in path.parents or not path.is_file():
        route.abort()
        return
    route.fulfill(path=path)


def guide(page, lang, home, href, width):
    page.set_viewport_size({'width': width, 'height': 900})
    page.goto('https://guide.invalid' + home)
    menu = page.locator('.nav-toggle summary')
    if menu.is_visible():
        menu.click()
        page.locator(f'.nav-toggle a[href="{href}"]').click()
    else:
        page.locator(f'.topnav a[href="{href}"]').click()
    page.wait_for_url('https://guide.invalid' + href)
    page.evaluate('document.fonts.ready')
    assert page.locator('html').get_attribute('lang') == lang
    assert page.get_by_role('heading', level=1).count() == 1
    assert page.locator('.ai-index a').count() == 8
    assert page.locator('.ai-index a').evaluate_all(
        'links => links.every(l => document.getElementById(l.hash.slice(1))?.tagName === "H2")')
    assert page.locator('footer a[href="' + href + '"]').count()
    assert page.evaluate('document.documentElement.scrollWidth <= innerWidth'), (lang, width)
    if page.locator('.topnav').is_visible():
        assert page.locator('.topnav a').evaluate_all(
            'links => new Set(links.map(l => l.getBoundingClientRect().top)).size === 1'), (lang, width)
    if lang == 'pt-BR' and width in (390, 1360) and os.getenv('CHAT_SCREENSHOTS'):
        suffix = 'mobile' if width == 390 else 'desktop'
        page.screenshot(path=Path(os.environ['CHAT_SCREENSHOTS']) / f'ia-{suffix}.png')

    # Native radio interaction must remain available without JavaScript.
    page.locator('.ai-intro a').focus()
    page.keyboard.press('Tab')
    for volume, amount in [(80, '503'), (120, '754'), (40, '251')]:
        selected = page.get_by_role('radio', name=f'{volume} L', checked=True)
        assert selected.count() == 1
        assert selected.evaluate('e => e.matches(":focus-visible")')
        assert selected.evaluate('e => getComputedStyle(e.nextElementSibling).outlineStyle !== "none"')
        output = page.locator('output strong:visible')
        assert output.count() == 1 and amount in output.inner_text()
        page.keyboard.press('ArrowRight')
    page.locator('.ai-intro a').click()
    assert page.url.endswith(page.locator('.ai-index a').first.get_attribute('href'))
    page.locator('.ai-index a').last.click()
    assert page.url.endswith(page.locator('.ai-index a').last.get_attribute('href'))
    print(lang, width, 'OK', flush=True)


if __name__ == '__main__':
    with sync_playwright() as playwright:
        browser = playwright.chromium.launch(executable_path=os.getenv('CHAT_CHROMIUM'))
        context = browser.new_context(java_script_enabled=False, reduced_motion='reduce', service_workers='block')
        context.route('**/*', serve)
        tab = context.new_page()
        for item in PAGES:
            for size in (1360, 390, 320, 1024, 1152):
                guide(tab, *item, size)
        browser.close()
