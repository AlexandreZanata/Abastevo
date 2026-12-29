"""Run after npm run build. Every request is answered from dist or the public OpenAPI examples."""
import json
import mimetypes
import os
import pathlib
from urllib.parse import urlparse

from playwright.sync_api import expect, sync_playwright

DIST = pathlib.Path(__file__).resolve().parents[1] / 'dist'
SPEC = json.loads((DIST / 'developers/openapi.json').read_text())
ORIGIN = 'https://developers.test'
POLICY = ("default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; "
          "connect-src 'self'; font-src 'self'; base-uri 'self'; form-action 'self'; "
          "frame-ancestors 'none'; object-src 'none'")


def run(browser):
    calls, errors = [], []

    def intercept(route):
        request = route.request
        url = urlparse(request.url)
        if request.method != 'GET' or url.scheme + '://' + url.netloc != ORIGIN:
            errors.append('unexpected destination or method')
            return route.abort()
        if url.path.startswith('/v1/'):
            assert not url.query and not {'cookie', 'authorization', 'referer'} & request.all_headers().keys()
            calls.append(url.path)
            assert url.path.startswith('/v1/data/sandbox/')
            for path, item in SPEC['paths'].items():
                op = item['get']
                if op.get('security') == [] and path.replace('{uf}', 'SP') == url.path:
                    return route.fulfill(json=op['responses']['200']['content']['application/json']['example'])
            errors.append('unknown sandbox path')
            return route.abort()
        file = (DIST / (url.path.lstrip('/') + ('index.html' if url.path.endswith('/') else ''))).resolve()
        if DIST not in file.parents or not file.is_file():
            return route.fulfill(status=404)
        return route.fulfill(body=file.read_bytes(), headers={
            'Content-Security-Policy': POLICY, 'Content-Type': mimetypes.guess_type(file.name)[0]})

    context = browser.new_context(service_workers='block', reduced_motion='reduce')
    context.route('**/*', intercept)
    # Never touch the machine clipboard.
    context.add_init_script("""Object.defineProperty(navigator, 'clipboard', {
        value: { writeText: async value => { window.copied = value; } }
    });""")
    page = context.new_page()
    page.on('pageerror', lambda e: errors.append(str(e)))
    page.on('console', lambda m: errors.append(m.text) if 'Content Security Policy' in m.text else None)
    for width in (320, 360, 768, 1440):
        page.set_viewport_size({'width': width, 'height': 810})
        for path in ('', 'docs/', 'playground/', 'reference/'):
            page.goto(ORIGIN + '/developers/' + path)
            if path == 'docs/':
                # The index must not push the tutorial below the first viewport.
                expect(page.locator('#quickstart h2')).to_be_in_viewport(timeout=2000)
                index = page.locator('#docs-index')
                assert index.evaluate('el => el.open') == (width >= 1024)
                if width < 1024:
                    index.locator('summary').click()
                    index.locator('a[href="#quickstart"]').click()
                    expect(page.locator('#quickstart h2')).to_be_in_viewport()
                page.locator('#quickstart details:not([open]) summary').click()
            assert page.evaluate('document.documentElement.scrollWidth <= innerWidth'), (width, path)
            assert not page.evaluate("[...document.querySelectorAll('main :is(input,select)')].some(e => !e.labels.length && !e.ariaLabel)")
    assert calls == []
    page.goto(ORIGIN + '/developers/')
    page.get_by_role('link', name='Testar sem chave').click()
    page.locator('[data-copy="pg-request"]').click()
    assert page.evaluate('window.copied') == page.locator('#pg-request').text_content()
    assert calls == []
    page.locator('#pg-run').click()
    expect(page.locator('#pg-output')).to_contain_text('station_id')
    page.locator('#pg-endpoint').select_option('benchmark')
    expect(page.locator('#pg-result')).to_be_hidden()
    page.locator('#pg-param').fill('123')
    page.locator('#pg-param').press('Enter')
    expect(page.locator('#pg-error')).to_contain_text('UF')
    page.locator('#pg-param').fill('sp')
    page.locator('#pg-param').press('Enter')
    expect(page.locator('#pg-output')).to_contain_text('mean_milli_brl')
    assert calls == ['/v1/data/sandbox/stations', '/v1/data/sandbox/benchmarks/states/SP']
    page.get_by_role('link', name='Integrar no servidor').click()
    page.wait_for_url('**/developers/docs/#quickstart')
    page.locator('#quickstart details:not([open]) summary').click()
    for target in ('first-curl', 'first-node'):
        page.locator(f'[data-copy="{target}"]').click()
        assert page.evaluate('window.copied') == page.locator('#' + target).text_content()
    assert not errors, errors
    assert context.cookies() == [] and page.evaluate('localStorage.length + sessionStorage.length') == 0
    context.close()


if __name__ == '__main__':
    with sync_playwright() as engine:
        chrome = engine.chromium.launch(executable_path=os.environ.get('CHROME_BIN'))
        run(chrome)
        chrome.close()
    print('First call passed on 4 widths. Two explicit anonymous requests. Network and clipboard intercepted.')
