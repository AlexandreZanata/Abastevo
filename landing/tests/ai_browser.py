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
    assert page.locator('.ai-index a').count() == 9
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

    # The picture reserves its own column even at 320px. Only one pair is exposed.
    sample = page.locator('.ai-sample')
    pump = sample.locator('output img')
    pump.evaluate('el => el.decode()')
    assert pump.evaluate("el => el.naturalWidth === 384 && el.naturalHeight === 384 && el.alt === ''")
    assert sample.locator('label').evaluate_all('labels => labels.every(l => l.offsetHeight >= 44)')
    decimal = '.' if lang == 'en' else ','
    page.locator('.ai-intro a').focus()
    page.keyboard.press('Tab')
    for volume, amount in [(80, '503.20'), (120, '754.80'), (40, '251.60')]:
        selected = page.get_by_role('radio', name=f'{volume} L', checked=True)
        assert selected.count() == 1
        assert selected.evaluate('e => e.matches(":focus-visible")')
        assert selected.evaluate('e => getComputedStyle(e.nextElementSibling).outlineStyle !== "none"')
        pair = sample.locator('output [data-litres]:visible')
        assert pair.count() == 1 and pair.get_attribute('data-litres') == str(volume)
        assert ' '.join(pair.inner_text().split()) == f'R$ {amount} {volume} L × R$ 6.29/L'.replace('.', decimal)
        assert pair.locator('strong').evaluate('''el => {
            const range = document.createRange();
            range.selectNodeContents(el);
            const price = range.getBoundingClientRect();
            const pump = el.closest('output').querySelector('img').getBoundingClientRect();
            return range.getClientRects().length === 1 && price.right <= pump.left;
        }'''), (lang, width, volume)
        assert page.url == 'https://guide.invalid' + href
        page.keyboard.press('ArrowRight')
    page.locator('.ai-intro a').click()
    assert page.url.endswith(page.locator('.ai-index a').first.get_attribute('href'))
    if lang == 'pt-BR' and width in (390, 1360) and os.getenv('CHAT_SCREENSHOTS'):
        page.screenshot(path=Path(os.environ['CHAT_SCREENSHOTS']) / f'ia-index-{suffix}.png')
    for client in ('gemini', 'claude', 'chatgpt'):
        page.locator(f'.ai-clients a[href="#ai-{client}-steps"]').click()
        group = page.locator(f'#ai-{client}')
        assert group.evaluate('el => el.open'), (lang, width, client)
        actions = {
            'chatgpt': [('Connect',), ('Entrar',), ('Autorizar', 'Recusar'), ('Try in chat',), ('Revogar acesso',)],
            'gemini': [('/mcp',), ('Configurações avançadas',), ('OAuth',)],
            'claude': [('Plugins',), ('Add custom connector',)],
        }[client]
        steps = group.locator('.ai-steps > li')
        assert steps.count() == len(actions)
        for index, labels in enumerate(actions):
            assert all(label in steps.nth(index).locator('p').inner_text() for label in labels)
        for capture in group.locator('.tutorial-frame').all():
            capture.scroll_into_view_if_needed()
            capture.locator('img').evaluate('async el => el.decode()')
            assert capture.evaluate("""el => {
              const img = el.querySelector('img');
              if (img.naturalWidth !== Number(img.getAttribute('width')) ||
                  img.naturalHeight !== Number(img.getAttribute('height'))) return false;
              const image = img.getBoundingClientRect();
              const overlay = el.querySelector('svg').getBoundingClientRect();
              return image.width > 0 && ['width','height','x','y'].every(k => Math.abs(image[k] - overlay[k]) < 1)
                && [...el.querySelectorAll('rect')].every(rect => getComputedStyle(rect).stroke === 'rgb(216, 32, 43)');
            }""")
        assert page.evaluate('document.documentElement.scrollWidth <= innerWidth'), (lang, width, client)
        if lang == 'pt-BR' and width in (390, 1360) and os.getenv('CHAT_SCREENSHOTS'):
            # A viewport-height sticky bar can overlap a multi-screen element screenshot.
            # Capture the document area while the bar is above the selected steps.
            area = group.evaluate("""el => {
              const r = el.getBoundingClientRect();
              return { x: r.x, y: r.y + scrollY, width: r.width, height: r.height };
            }""")
            page.evaluate('window.scrollTo(0, 0)')
            page.screenshot(path=Path(os.environ['CHAT_SCREENSHOTS']) / f'ia-{client}-{suffix}.png',
                            full_page=True, clip=area)
    page.locator('.ai-index a').last.click()
    assert page.url.endswith(page.locator('.ai-index a').last.get_attribute('href'))
    print(lang, width, 'OK', flush=True)


if __name__ == '__main__':
    with sync_playwright() as playwright:
        browser = playwright.chromium.launch(executable_path=os.getenv('CHAT_CHROMIUM'))
        context = browser.new_context(java_script_enabled=False, reduced_motion='reduce', service_workers='block')
        context.route('**/*', serve)
        unexpected = []
        context.on('request', lambda req: unexpected.append(True)
                   if urlsplit(req.url).hostname != 'guide.invalid' or req.method != 'GET' else None)
        tab = context.new_page()
        for item in PAGES:
            for size in (1440, 1360, 390, 320, 1024, 1152):
                guide(tab, *item, size)
        assert not unexpected, 'Guide attempted a request outside its own static assets'
        browser.close()
