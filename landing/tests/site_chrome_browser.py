"""The header and the breadcrumb look the same on every kind of page (B-BR-SEO-76, 77).

Run after npm run build. The rules are compared as the browser draws them, with
the dealer page as the reference.
"""
from pathlib import Path
from urllib.parse import urlparse

from playwright.sync_api import sync_playwright

DIST = Path(__file__).resolve().parents[1] / 'dist'
SITE = 'https://guide.invalid'
REFERENCE = '/revendas/'
CRUMBS = ['/pauta/', '/chamados/', '/ia/', '/guias/', '/guias/pesquisa-anp/', '/guias/gnv-compensa/', '/ferramentas/',
          '/ferramentas/custo-de-viagem/', '/como-usar/', '/como-usar/buscar/', '/privacidade/', '/contribuidores/', '/pedagios/', '/consumo-de-carros/',
          '/sobre/', '/en/guides/', '/es/ia/']
LONG = ['/guias/como-calcular-consumo-medio/', '/guias/como-economizar-combustivel/']  # they wrap at 320 px
ACTIVE = {'/como-usar/': 'Como usar', '/como-usar/buscar/': 'Como usar', '/guias/': 'Guias', '/guias/pesquisa-anp/': 'Guias',
          '/ferramentas/custo-de-viagem/': 'Ferramentas', '/revendas/': 'Revendas', '/ia/': 'IA', '/en/ai/': 'AI', '/es/guias/': 'Guías'}
LOOK = '''() => {
  const nav = document.querySelector('.site-crumb'), link = nav.querySelector('a'), here = nav.querySelector('strong');
  const pick = (node, names) => { const style = getComputedStyle(node); return names.map(name => style[name]); };
  const text = ['fontFamily', 'fontSize', 'fontWeight', 'lineHeight', 'color', 'textDecorationLine', 'textUnderlineOffset'];
  const bar = document.querySelector('.topbar').getBoundingClientRect();
  return { nav: pick(nav, ['display', 'columnGap', ...text]), link: pick(link, text), here: pick(here, text),
           top: Math.round(nav.getBoundingClientRect().top - bar.bottom), visible: here.offsetHeight > 0 };
}'''
MARKED = '''() => [...document.querySelectorAll('.topnav a')].filter(link => {
  const line = getComputedStyle(link, '::after');
  return line.content === '""' && line.height === '2px' && line.backgroundColor === 'rgb(255, 255, 255)';
}).map(link => link.textContent)'''

# Points of each breadcrumb link that open something else, and how far the title is from the target of the links.
TOUCH = '''() => {
  const links = [...document.querySelectorAll('.site-crumb a')], stolen = [];
  for (const link of links) {
    const box = link.getBoundingClientRect();
    for (const x of [box.left + 3, box.right - 3]) for (const y of [box.top + 2, box.top + box.height / 2, box.bottom - 2])
      if (!link.contains(document.elementFromPoint(x, y))) stolen.push(`${link.textContent} ${Math.round(y - box.top)}`);
  }
  const title = document.querySelector('h1').getBoundingClientRect();
  return { stolen, room: title.top >= Math.max(...links.map(link => link.getBoundingClientRect().bottom)) };
}'''
# The lines of the dealer page: the breadcrumb with its side link, then the pairs of the comparison.
LINES = '''() => [...document.querySelectorAll('.rv-line')].filter(line => line.offsetHeight).map(line => {
  const [first, last] = [line.firstElementChild, line.lastElementChild], a = first.getBoundingClientRect(), b = last.getBoundingClientRect();
  return { middle: Math.abs(a.top + a.height / 2 - b.top - b.height / 2), size: [getComputedStyle(first).fontSize, getComputedStyle(last).fontSize] };
})'''

ONE_ROW = '''() => {
  const boxes = [...document.querySelectorAll('.topnav a')].map(link => link.getBoundingClientRect());
  const actions = document.querySelector('.topbar-actions').getBoundingClientRect();
  const middle = box => Math.round(box.top + box.height / 2);
  return { count: boxes.length, rows: new Set(boxes.map(middle)).size, end: boxes.at(-1).right <= actions.left,
           inside: actions.right <= innerWidth, bar: document.querySelector('.topbar').offsetHeight };
}'''


def serve(route):
    url = urlparse(route.request.url)
    path = (DIST / url.path.lstrip('/')).resolve()
    if path.is_dir():
        path /= 'index.html'
    if url.hostname != 'guide.invalid' or DIST not in path.parents or not path.is_file():
        return route.abort()
    route.fulfill(path=path)


def main():
    with sync_playwright() as play:
        browser = play.chromium.launch()
        page = browser.new_page(reduced_motion='reduce')  # without the entrance movement of the pages
        page.route('**/*', serve)
        for width in (390, 1280):
            page.set_viewport_size({'width': width, 'height': 900})
            page.goto(SITE + REFERENCE)
            page.evaluate('document.fonts.ready')
            expected = page.evaluate(LOOK)
            assert expected['visible']
            for path in CRUMBS:
                page.goto(SITE + path)
                page.evaluate('document.fonts.ready')
                assert page.evaluate(LOOK) == expected, (width, path, page.evaluate(LOOK), expected)
                assert page.evaluate('document.documentElement.scrollWidth <= innerWidth'), (width, path)

        for width in (320, 390, 1280):
            page.set_viewport_size({'width': width, 'height': 900})
            for path in [REFERENCE, *CRUMBS, *LONG]:
                page.goto(SITE + path)
                page.evaluate('document.fonts.ready')
                touch = page.evaluate(TOUCH)
                assert touch == {'stolen': [], 'room': True}, (width, path, touch)
            page.goto(SITE + REFERENCE)
            page.evaluate('document.fonts.ready')
            top, *pairs = page.evaluate(LINES)
            assert top['size'][0] == top['size'][1], (width, top)
            assert pairs and all(pair['middle'] < 1 for pair in pairs), (width, pairs)

        for path, label in ACTIVE.items():
            page.goto(SITE + path)
            assert page.evaluate(MARKED) == [label], (path, page.evaluate(MARKED))

        # The app is a section of the home: it lights up on the click and goes out at the top.
        for home, label in (('/', 'Aplicativo'), ('/en/', 'App'), ('/es/', 'Aplicación')):
            page.goto(SITE + home)
            assert page.evaluate(MARKED) == [], home
            page.locator('.topnav a[href$="#aplicativo"]').click()
            page.wait_for_function(f'({MARKED})().join() === {label!r}')
            page.evaluate('scrollTo({ top: 0, behavior: "instant" })')
            page.wait_for_function(f'({MARKED})().length === 0')

        # The whole header stays on one row in each language, with no overflow: with the font of the site, and on a
        # first view where it did not arrive in time (font-display: optional keeps the reserve font).
        late = browser.new_page(reduced_motion='reduce')
        late.route('**/*', lambda route: route.abort() if route.request.resource_type == 'font' else serve(route))
        for view, font in ((page, 'any font'), (late, 'reserve font')):
            for home in ('/', '/en/', '/es/'):
                for width in (1024, 1152, 1215, 1216, 1280, 1343, 1344, 1920):
                    view.set_viewport_size({'width': width, 'height': 900})
                    view.goto(SITE + home)
                    view.evaluate('document.fonts.ready')
                    fits = view.evaluate(ONE_ROW)
                    assert fits == {'count': 8, 'rows': 1, 'end': True, 'inside': True, 'bar': 64}, (font, home, width, fits)
        late.close()

        # On a phone the same entries are in the menu and the current one is marked.
        page.set_viewport_size({'width': 390, 'height': 844})
        page.goto(SITE + '/ia/')
        page.locator('.nav-toggle summary').click()
        current = page.locator('.site-nav a[aria-current]')
        assert current.all_inner_texts() == ['IA']
        assert current.evaluate('link => getComputedStyle(link).borderBottomColor') == 'rgb(255, 255, 255)'
        browser.close()
    print('site chrome ok')


if __name__ == '__main__':
    main()
