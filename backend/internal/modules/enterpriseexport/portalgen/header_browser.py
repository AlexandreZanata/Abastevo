"""B-BR-SEO-66. Measure the generated price portal with its own stylesheet."""
import hashlib
import json
import os
from pathlib import Path
import sys
from urllib.parse import urlsplit

from playwright.sync_api import sync_playwright


ROOT = Path(__file__).resolve().parents[5]
STATIC = ROOT / 'landing/static'
SHARED_CSS = {}
for stem in ('navigation', 'language-picker'):
    file = STATIC / 'assets' / f'{stem}.css'
    fingerprint = hashlib.sha256(file.read_bytes()).hexdigest()[:8]
    SHARED_CSS[f'/assets/{stem}.{fingerprint}.css'] = file
CONTRACT = json.loads((ROOT / 'contracts/i18n/site-header.json').read_text(encoding='utf-8'))['locales']
DESKTOP = (1024, 1152, 1215, 1216, 1280, 1343, 1344, 1920)
MOBILE = (320, 390, 1023)

# A link can be tall enough for a second line even when the header has a
# fixed height. Measure the label itself, apart from the translation note.
ONE_ROW = """() => {
  const box = node => node.getBoundingClientRect();
  const bar = box(document.querySelector('.topbar'));
  const actions = box(document.querySelector('.topbar-actions'));
  const onRow = b => b.width > 0 && b.height > 0 &&
    Math.abs(b.top + b.height / 2 - bar.top - bar.height / 2) < 1;
  const links = [...document.querySelectorAll('.topnav a')];
  const broken = [];
  let right = box(document.querySelector('.brand')).right;
  for (const link of links) {
    const b = box(link), text = document.createRange();
    text.selectNodeContents(link.firstChild);
    const label = text.getBoundingClientRect(), note = link.querySelector('small');
    // A DOM Range includes the font's ascenders and descenders outside the CSS line box.
    // The note must begin below the first line and remain inside the link.
    const labelBottom = (label.top + label.bottom + parseFloat(getComputedStyle(link).lineHeight)) / 2;
    if (!onRow(b) || b.left < right || text.getClientRects().length !== 1 ||
        label.left < b.left - 1 || label.right > b.right + 1 ||
        (note && (box(note).top < labelBottom - 1 || box(note).bottom > b.bottom ||
          box(note).width <= 0 || box(note).height <= 0 || box(note).left < b.left || box(note).right > b.right)))
      broken.push({name:link.textContent, right, text:[label.left,label.right,label.top,label.bottom],
        note:note && [box(note).top, box(note).bottom], rect:[b.left,b.right,b.top,b.bottom]});
    right = b.right;
  }
  const line = getComputedStyle(document.querySelector('.topnav a[aria-current="page"]'), '::after');
  return {broken, count: links.length, height: bar.height, fits: right <= actions.left &&
    actions.right <= innerWidth && onRow(actions), underline: line.height === '2px' &&
    line.backgroundColor === 'rgb(255, 255, 255)'};
}"""


def serve(route, site, portal, fonts):
    url = urlsplit(route.request.url)
    if url.scheme + '://' + url.netloc != site or (not fonts and route.request.resource_type == 'font'):
        return route.abort()
    # Resolve the two shared stylesheets exactly as the public build does.
    # Never serve the public site's page CSS in place of the portal's own.
    if url.path in SHARED_CSS:
        return route.fulfill(path=SHARED_CSS[url.path])
    root = STATIC if url.path.startswith(('/assets/fonts/', '/assets/brand/')) else portal
    path = (root / url.path.lstrip('/')).resolve()
    if path.is_dir():
        path /= 'index.html'
    if root not in path.parents or not path.is_file():
        return route.abort()
    route.fulfill(path=path)


def check(page, locale, entries, fonts):
    links = [item['href'] for item in entries]
    assert page.evaluate("[...document.querySelectorAll('link[rel=stylesheet]')].every(link => link.sheet)")
    assert page.locator('html').get_attribute('lang') == locale
    assert page.locator('.topnav a').evaluate_all("nodes => nodes.map(a => a.getAttribute('href'))") == links
    assert page.locator('.topnav a[aria-current]').all_text_contents() == [entries[0]['label']]
    assert page.locator('.topnav a').first.evaluate("a => getComputedStyle(a).fontFamily.startsWith('Manrope')")
    assert page.evaluate("document.fonts.check('600 14px Manrope', 'Prices')") == fonts, (locale, fonts)
    toggle = page.locator('.nav-toggle summary')
    for width in DESKTOP:
        page.set_viewport_size({'width': width, 'height': 900})
        result = page.evaluate(ONE_ROW)
        assert result == {'broken': [], 'count': len(entries), 'height': 64,
                          'fits': True, 'underline': True}, (locale, fonts, width, result)
        assert not toggle.is_visible() and page.locator('.language-picker summary').is_visible()
        assert page.locator('.topbar-actions .pill-light').is_visible()
    for width in MOBILE:
        page.set_viewport_size({'width': width, 'height': 800})
        assert toggle.is_visible() and not page.locator('.topnav').is_visible(), (locale, width)
        toggle.press('Enter')
        menu = page.locator('.site-nav')
        assert menu.is_visible()
        clipped = menu.evaluate("""nav => [...nav.querySelectorAll('a')].filter(link =>
            link.scrollWidth > link.clientWidth || link.getBoundingClientRect().right > innerWidth
        ).map(link => link.textContent)""")
        assert not clipped and menu.evaluate("nav => nav.scrollWidth <= nav.clientWidth"), (locale, width, clipped)
        assert all(menu.locator(f'a[href="{href}"]').is_visible() for href in links), (locale, width)
        current = menu.locator('a[aria-current="page"]')
        assert current.all_text_contents() == [entries[0]['label']]
        assert current.evaluate("link => getComputedStyle(link).borderBottomColor") == 'rgb(255, 255, 255)'
        toggle.press('Enter')
        assert not menu.is_visible()


def main(portal, site):
    with sync_playwright() as play:
        browser = play.chromium.launch(executable_path=os.getenv('CHROME_BIN'))
        for fonts in (True, False):
            page = browser.new_page(java_script_enabled=False, service_workers='block')
            page.route('**/*', lambda route: serve(route, site, portal, fonts))
            for locale, entries in CONTRACT.items():
                page.goto(site + entries[0]['href'])
                page.evaluate('document.fonts.ready')
                check(page, locale, entries, fonts)
            # Exercise the measurement itself: a displaced link and overflowing
            # actions are both defects even when the bar stays exactly 64px high.
            page.set_viewport_size({'width': DESKTOP[0], 'height': 900})
            page.evaluate("""() => {
                document.querySelector('.topnav a:last-child').style.transform = 'translateY(10px)';
                document.querySelector('.topbar-actions').style.transform = 'translateX(100vw)';
            }""")
            displaced = page.evaluate(ONE_ROW)
            assert len(displaced['broken']) == 1 and not displaced['fits'], displaced
            page.close()
        print('Chromium', browser.version, 'portal header:', len(CONTRACT), 'languages,',
              len(DESKTOP), 'desktop and', len(MOBILE), 'mobile widths, with and without web fonts')
        browser.close()


if __name__ == '__main__':
    main(Path(sys.argv[1]).resolve(), sys.argv[2])
