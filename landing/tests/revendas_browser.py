"""Offline Revendas buyer, dealer and public-link journeys. Run after npm run build."""
import os
import pathlib
import secrets
import shutil
import subprocess
import tempfile
from urllib.parse import urlparse, unquote

import cv2
from playwright.sync_api import sync_playwright, expect

DIST = pathlib.Path(__file__).resolve().parents[1] / 'dist'
ORIGIN = 'https://abastevo.com.br'
BASE = ORIGIN + '/revendas/'
POLICY = ("default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; "
          "connect-src 'self'; font-src 'self'; base-uri 'self'; form-action 'self'; "
          "frame-ancestors 'none'; object-src 'none'")
UUID = '19a63340-08c1-4a7c-8f17-000000000001'
LINK = BASE + '?p=' + UUID
SAMPLE = dict(km=1000, years=3,
              a=dict(name='Hatch 1.0', fuel='gasolina', price=640, efficiency=1250),
              b=dict(name='Hatch elétrico', fuel='eletrico', price=100, efficiency=625))
STORE = 'Loja do Centro'
PROPOSAL = dict(id=UUID, url=LINK, brand=STORE, comparison=SAMPLE,
                created_at='2026-12-20T16:00:00Z', expires_at='2027-03-20T16:00:00Z')
CATALOG = dict(amount_centavos=7990, sales=True)
STATUS = dict(state='none', active=False, cancelling=False, can_manage=False,
              brand='', start='', end='', proposals=[])
PROOF = dict(family_id='test-family', access_token=secrets.token_hex(16))
SECRET = ''.join(secrets.choice('abcdefghjkmnpqrstuvwxyz23456789') for _ in range(32))
CALLS = []
SESSION = False
PUBLIC = False
PROPOSAL_ERROR = 0
PORTAL_ERROR = False
ERRORS = []


def intercept(route):
    global PUBLIC, SESSION
    req = route.request
    url = urlparse(req.url)
    assert ORIGIN == url.scheme + '://' + url.netloc
    path = url.path
    if path == '/dados/anp/medias-nacionais.json':
        # This public worker output is served separately from the landing dist.
        assert req.method == 'GET' and not url.query
        route.fulfill(status=404, content_type='application/json', body='{}')
        return
    if not path.startswith('/v1/'):
        rel = path.lstrip('/') + ('index.html' if path.endswith('/') else '')
        file = DIST / rel
        assert DIST in file.resolve().parents and file.is_file(), file
        route.fulfill(path=file, headers={'Content-Security-Policy': POLICY})
        return
    if path == '/v1/usage/web':
        # The shared navigation counts an anonymous visit on every page.
        assert req.method == 'POST' and 'referer' not in req.headers
        return route.fulfill(status=204)
    assert not url.query and 'referer' not in req.headers and 'cookie' not in req.all_headers()
    CALLS.append(path)
    if path == '/v1/revendas/catalog':
        assert req.method == 'GET'
        return route.fulfill(json=CATALOG)
    if path == '/v1/revendas/proposals/' + UUID:
        assert req.method == 'GET'
        if PUBLIC:
            return route.fulfill(json=PROPOSAL)
        return route.fulfill(status=404)
    assert req.method == 'POST' and req.headers['origin'] == ORIGIN
    body = req.post_data_json
    if path == '/v1/accounts/keys':
        assert body == {'username': 'loja123'}
        return route.fulfill(status=201, json=dict(username='loja123', account_key=SECRET))
    if path == '/v1/accounts/keys/login':
        assert body == {'account_key': SECRET, 'purpose': 'company_web'}
        SESSION = True
        return route.fulfill(json=dict(account=dict(account_id='x', public_alias='loja123'),
                                       session=dict(PROOF, access_expires_at='2026-12-20T16:15:00Z', account_id='x')))
    assert SESSION and body.pop('family_id') == PROOF['family_id'] and body.pop('access_token') == PROOF['access_token']
    if path == '/v1/revendas/status':
        assert not body
        return route.fulfill(json=STATUS)
    if path == '/v1/revendas/checkout':
        assert not body and CATALOG['sales'] and not STATUS['active']
        return route.fulfill(json=dict(url='https://buy.stripe.com/test?client_reference_id=revendas_' + UUID))
    if path == '/v1/revendas/portal':
        assert not body and STATUS['can_manage']
        return route.fulfill(json=dict(url='https://evil.example.org/' if PORTAL_ERROR else 'https://billing.stripe.com/p/login/test'))
    if path == '/v1/revendas/proposals':
        assert STATUS['active'] and body == dict(comparison=SAMPLE, brand=STORE, consent=True)
        if PROPOSAL_ERROR:
            return route.fulfill(status=PROPOSAL_ERROR)
        STATUS.update(brand=STORE, proposals=[PROPOSAL])
        PUBLIC = True
        return route.fulfill(status=201, json=PROPOSAL)
    if path == '/v1/revendas/revoke':
        assert body == {'id': UUID}
        STATUS.update(proposals=[])
        PUBLIC = False
        return route.fulfill(status=204)
    if path == '/v1/revendas/logout':
        assert not body
        SESSION = False
        return route.fulfill(status=204)
    raise AssertionError(path)


def snapshot(page, filename):
    folder = os.environ.get('REVENDAS_TEST_SCREENSHOTS')
    if folder:
        page.screenshot(path=str(pathlib.Path(folder) / filename))


def viewport(page, width):
    page.set_viewport_size(dict(width=width, height=960))
    # Chromium can report the previous viewport's media queries until paint.
    page.evaluate('() => new Promise(done => requestAnimationFrame(() => requestAnimationFrame(() => done(true))))')
    # A page that really overflows never gets there and fails on the timeout.
    page.wait_for_function('width => innerWidth === width && document.documentElement.scrollWidth <= width', arg=width)
    assert page.evaluate('''() => {
        const within = elem => elem.getBoundingClientRect().right <= innerWidth;
        return [...document.querySelectorAll('.topbar-actions,.topnav a')].every(within);
    }'''), width


def exported_files(page):
    with tempfile.TemporaryDirectory() as tmp:
        folder = pathlib.Path(tmp)
        for ext in ['png', 'pdf']:
            with page.expect_download() as pending:
                page.click('#' + ext)
            download = pending.value
            assert download.suggested_filename.endswith('.' + ext)
            download.save_as(folder / ('card.' + ext))
        pdf = folder / 'card.pdf'
        assert LINK.encode() in pdf.read_bytes()
        assert b'A4' in subprocess.check_output(['pdfinfo', str(pdf)])
        subprocess.run(['pdftoppm', '-scale-to', '1650', '-singlefile', '-png', str(pdf), str(folder / 'print')], check=True)
        for source in ['print.png', 'card.png']:
            bitmap = cv2.imread(str(folder / source))
            assert bitmap is not None
            if source == 'card.png':
                assert bitmap.shape[:2] == (1350, 1080)
            assert cv2.QRCodeDetector().detectAndDecode(bitmap)[0] == LINK, source
        if os.environ.get('REVENDAS_TEST_SCREENSHOTS'):
            shutil.copyfile(folder / 'card.png', pathlib.Path(os.environ['REVENDAS_TEST_SCREENSHOTS']) / 'card.png')


def run(browser):
    global PORTAL_ERROR, PROPOSAL_ERROR
    ctx = browser.new_context(accept_downloads=True, service_workers='block', offline=True, reduced_motion='reduce')
    ctx.route('**/*', intercept)
    page = ctx.new_page()
    page.set_default_timeout(6000)
    page.on('pageerror', lambda err: ERRORS.append(str(err)))
    page.on('console', lambda msg: ERRORS.append(msg.text) if msg.type == 'error' and
            'Failed to load resource' not in msg.text else None)
    page.clock.set_fixed_time('2026-12-20T16:00:00Z')
    loc = page.locator
    click = page.click
    page.goto(BASE)
    expect(loc('#gap')).to_have_text('R$ 352,00')
    expect(loc('#a-eff')).to_have_accessible_name('Consumo (km/L)')
    expect(loc('#b-eff')).to_have_accessible_name('Consumo (km/kWh)')
    expect(loc('#totals')).to_contain_text('12.672,00')
    expect(loc('#output')).to_be_hidden()
    for width in [320, 375, 600, 928, 1024, 1152, 1216, 1344, 1360]:
        viewport(page, width)
        if width in [375, 1360]:
            snapshot(page, 'preview-' + str(width) + '.png')
    page.select_option('#b-fuel', 'diesel')
    expect(loc('#b-eff')).to_have_value('')
    expect(loc('#b-price')).to_have_value('')
    expect(loc('#b-price')).to_have_accessible_name('Preço (R$/L)')
    expect(loc('#numbers')).to_be_hidden()
    page.fill('#b-eff', '12.50')
    page.fill('#b-price', '6,40')
    expect(loc('#lower')).to_contain_text('iguais')
    page.fill('#b-price', '12,345')
    expect(loc('#b-price')).to_have_attribute('aria-invalid', 'true')
    page.fill('#b-price', '6,409')
    expect(loc('#b-price')).to_have_attribute('aria-invalid', 'true')
    expect(loc('#copy-free')).to_be_disabled()
    page.fill('#km', '30001')
    expect(loc('#invalid')).to_contain_text('30.000')
    click('#reset')
    page.select_option('#years', '1')
    expect(loc('#totals tr')).to_have_count(2)
    click('#reset')
    assert CALLS == ['/v1/revendas/catalog'] and not ctx.cookies()
    page.goto(BASE + '?pagamento=sucesso')
    assert page.url == BASE + '#account'
    expect(loc('#return')).to_contain_text('não pague outra vez')
    expect(loc('#generate')).to_be_hidden()
    click('#signup summary')
    page.fill('#username', 'Loja123')
    page.check('#agree')
    click('#create button')
    expect(loc('#new-key')).to_be_visible()
    assert loc('#new-key').input_value() == SECRET
    click('#created button[type=submit]')
    assert '/v1/accounts/keys/login' not in CALLS
    page.check('#saved')
    click('#created button[type=submit]')
    expect(loc('#checkout')).to_be_visible()
    expect(loc('#new-key')).to_have_value('')
    click('#checkout')
    assert '/v1/revendas/checkout' not in CALLS
    page.check('#accept')
    click('#checkout')
    expect(loc('#stripe')).to_have_attribute('href', 'https://buy.stripe.com/test?client_reference_id=revendas_' + UUID)
    expect(loc('#generate')).to_be_hidden()
    STATUS.update(state='pending')
    click('#refresh')
    expect(loc('#retry')).to_be_visible()
    page.check('#accept')
    click('#checkout')
    assert CALLS.count('/v1/revendas/checkout') == 1
    STATUS.update(state='processing', can_manage=True)
    click('#refresh')
    expect(loc('#membership')).to_contain_text('Aguardando')
    expect(loc('#checkout')).to_be_hidden()
    expect(loc('#issue')).to_be_hidden()
    STATUS.update(state='active', active=True, start='2026-12-01T00:00:00Z', end='2027-01-01T00:00:00Z')
    click('#refresh')
    expect(loc('#issue')).to_be_visible()
    page.fill('#brand', STORE)
    page.check('#consent')
    click('#issue')
    assert '/v1/revendas/proposals' not in CALLS
    page.check('#lock')
    PROPOSAL_ERROR = 409
    click('#issue')
    expect(loc('#account-message')).to_contain_text('mudou')
    expect(loc('#output')).to_be_hidden()
    PROPOSAL_ERROR = 0
    click('#refresh')
    page.fill('#brand', STORE)
    page.check('#lock')
    page.check('#consent')
    click('#issue')
    expect(loc('#output')).to_be_visible()
    expect(loc('#public-link')).to_have_value(LINK)
    expect(loc('#card')).to_have_attribute('role', 'img')
    assert LINK in unquote(loc('#whatsapp').get_attribute('href'))
    assert loc('#brand').evaluate('node => node.readOnly')
    assert not ctx.cookies() and not page.evaluate('localStorage.length || sessionStorage.length')
    assert SECRET not in page.content() and PROOF['access_token'] not in page.content()
    viewport(page, 320)
    viewport(page, 1360)
    exported_files(page)
    page.fill('#km', '2345')
    expect(loc('#output')).to_be_hidden()
    expect(loc('#consent')).not_to_be_checked()
    click('#records button:first-of-type')
    expect(loc('#km')).to_have_value('1000')
    expect(loc('#output')).to_be_visible()
    PORTAL_ERROR = True
    click('#manage')
    expect(loc('#account-message')).to_contain_text('Não foi possível')
    expect(loc('#handoff')).to_be_hidden()
    PORTAL_ERROR = False
    click('#manage')
    expect(loc('#stripe')).to_have_attribute('href', 'https://billing.stripe.com/p/login/test')
    expect(loc('#portal-help')).to_contain_text('Abastevo Revendas')
    with page.expect_request('**/revendas/logout'):
        click('#logout')
    expect(loc('#brand')).to_have_value('')
    expect(loc('#public-link')).to_have_value('')
    expect(loc('#records')).to_be_empty()
    expect(loc('#output')).to_be_hidden()
    expect(loc('#stripe')).not_to_have_attribute('href', 'https://billing.stripe.com/p/login/test')
    STATUS.update(active=False, state='cancelled')
    CATALOG.update(sales=False)
    page.goto(LINK)
    expect(loc('#received-title')).to_contain_text(STORE)
    expect(loc('#sales')).to_contain_text('indisponíveis')
    expect(loc('#output')).to_be_hidden()
    count = len(CALLS)
    page.fill('#km', '2000')
    expect(loc('#gap')).to_have_text('R$ 704,00')
    expect(loc('#received-title')).to_contain_text('original não mudou')
    click('#restore')
    expect(loc('#gap')).to_have_text('R$ 352,00')
    assert len(CALLS) == count
    page.fill('#key', SECRET)
    click('#login button')
    expect(loc('#records')).to_contain_text(STORE)
    expect(loc('#checkout')).to_be_hidden()
    expect(loc('#generate')).to_be_hidden()
    click('#history details summary')
    page.fill('#old-url', 'https://other.example/revendas/?p=' + UUID)
    click('#remove-old button')
    expect(loc('#old-url-error')).to_contain_text('link completo')
    assert '/v1/revendas/revoke' not in CALLS
    page.fill('#old-url', LINK)
    page.once('dialog', lambda dialog: dialog.accept())
    click('#remove-old button')
    expect(loc('#account-message')).to_contain_text('conta')
    expect(loc('#received')).to_be_hidden()
    expect(loc('#records')).to_be_empty()
    with page.expect_request('**/revendas/logout'):
        page.evaluate("window.dispatchEvent(new PageTransitionEvent('pagehide', {persisted:true}))")
    expect(loc('#member')).to_be_hidden()
    page.goto(LINK)
    expect(loc('#received-title')).to_contain_text('expirado')
    expect(loc('#gap')).to_have_text('R$ 352,00')
    for path in ['/', '/en/', '/es/']:
        page.goto(ORIGIN + path)
        expect(loc('#revendas a.product-cta')).to_have_attribute('href', '/revendas/')
        for width in [320, 1024, 1152, 1360]:
            viewport(page, width)
    assert not ERRORS, ERRORS
    ctx.close()


if __name__ == '__main__':
    with sync_playwright() as engine:
        b = engine.chromium.launch(executable_path=os.environ.get('CHROME_BIN'), headless=True)
        try:
            run(b)
        finally:
            b.close()
    print('PASS free comparison, signup, checkout, portal, access control, PDF/PNG and QR, public edits and revocation')
