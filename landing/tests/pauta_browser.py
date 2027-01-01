"""Run after npm run build. Playwright intercepts every request, including Stripe."""
import os
import pathlib
import secrets
import tempfile
from urllib.parse import urlparse

from playwright.sync_api import sync_playwright, expect

DIST = pathlib.Path(__file__).resolve().parents[1] / 'dist'
ORIGIN = 'https://abastevo.com.br'
LINK = ORIGIN + '/precos/gasolina-comum/mt/cuiaba/'
POLICY = ("default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; "
          "connect-src 'self'; font-src 'self'; base-uri 'self'; form-action 'self'; "
          "frame-ancestors 'none'; object-src 'none'")
CITY = dict(id='5103403', name='Cuiabá', uf='MT', start='2026-12-13', end='2026-12-19',
            count=19, min_milli=6590, max_milli=6990, revision='test', url=LINK)
SECOND = dict(CITY, id='5108402', name='Várzea Grande', url=LINK.replace('cuiaba', 'varzea-grande'))
CATALOG = dict(cities=[CITY, SECOND], amount_centavos=4990, sales=True, affiliates=False)
STATUS = dict(state='none', active=False, cancelling=False, can_manage=False, cities=[],
              brand='', start='', end='')
PROOF = dict(family_id='test-family', access_token=secrets.token_hex(16))
SECRET = ''.join(secrets.choice('abcdefghjkmnpqrstuvwxyz23456789') for _ in range(32))
CALLS = []
VISITS = []
errors = []
stale = False
logged_out = False
portal_error = False


def intercept(route):
    global logged_out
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
    assert not url.query and req.headers.get('referer') is None
    if path == '/v1/usage/web':
        assert req.method == 'POST' and req.headers.get('origin') == ORIGIN
        assert 'cookie' not in req.all_headers()
        VISITS.append(req.post_data_json)
        return route.fulfill(status=204)
    CALLS.append(path)
    if path == '/v1/pauta/catalog':
        assert req.method == 'GET'
        return route.fulfill(json=CATALOG)
    assert req.method == 'POST' and req.headers['origin'] == ORIGIN
    body = req.post_data_json
    if path == '/v1/accounts/keys':
        assert body == {'username': 'jornal123'}
        return route.fulfill(status=201, json=dict(username='jornal123', account_key=SECRET))
    if path == '/v1/accounts/keys/login':
        assert body == {'account_key': SECRET, 'purpose': 'company_web'}
        logged_out = False
        return route.fulfill(json=dict(account=dict(account_id='x', public_alias='jornal123'),
                                       session=dict(PROOF, access_expires_at='2026-12-19T16:15:00Z', account_id='x')))
    if path == '/v1/pauta/referral':
        assert CATALOG['affiliates'] and body in [{'consent': True, 'code': 'PORTAL'}, {'consent': False}]
        return route.fulfill(status=204)
    assert body.pop('family_id') == PROOF['family_id'] and body.pop('access_token') == PROOF['access_token']
    assert not logged_out
    if path == '/v1/pauta/status':
        assert body == {}
        return route.fulfill(json=STATUS)
    if path == '/v1/pauta/checkout':
        assert body == {'code': 'PORTAL' if CATALOG['affiliates'] else ''}
        return route.fulfill(json=dict(url='https://buy.stripe.com/test'))
    if path == '/v1/pauta/portal':
        assert not body
        return route.fulfill(json=dict(url='https://evil.example.org/' if portal_error else 'https://billing.stripe.com/p/test'))
    if path == '/v1/pauta/edition':
        if stale:
            return route.fulfill(status=409)
        assert STATUS['active'] and body == dict(revision='test', city=CITY['id'], brand='Rádio Nova', liters=50)
        STATUS.update(brand='Rádio Nova', cities=[CITY['id']])
        return route.fulfill(json=dict(city=CITY, liters=50, brand='Rádio Nova', article='Nota <b>texto</b>',
                                       radio='Roteiro da rádio', caption='Legenda'))
    if path == '/v1/pauta/logout':
        assert not body
        logged_out = True
        return route.fulfill(status=204)
    raise AssertionError(path)


def snapshot(page, filename):
    folder = os.environ.get('PAUTA_TEST_SCREENSHOTS')
    if folder:
        page.screenshot(path=str(pathlib.Path(folder) / filename))


def viewport(page, width):
    page.set_viewport_size(dict(width=width, height=960))
    assert page.evaluate('document.documentElement.scrollWidth <= innerWidth'), width


def run(browser):
    global stale, portal_error
    ctx = browser.new_context(accept_downloads=True, service_workers='block', offline=True)
    ctx.route('**/*', intercept)
    page = ctx.new_page()
    page.set_default_timeout(4500)
    page.on('pageerror', lambda err: errors.append(str(err)))
    page.on('console', lambda msg: errors.append(msg.text) if msg.type == 'error' and
            'Failed to load resource' not in msg.text else None)
    page.clock.set_fixed_time('2026-12-19T16:00:00Z')
    loc = page.locator
    click = page.click
    pending = []
    page.route('**/pauta/catalog', lambda route: pending.append(route), times=1)
    page.goto(ORIGIN + '/pauta/?pagamento=sucesso&ref=PORTAL')
    expect(loc('#catalog-skeleton')).to_be_visible()
    expect(loc('#catalog-skeleton')).to_have_attribute('aria-hidden', 'true')
    expect(loc('#catalog-status')).to_contain_text('Carregando')
    intercept(pending.pop())
    expect(loc('#poster')).to_be_visible()
    expect(loc('#catalog-skeleton')).to_be_hidden()
    assert VISITS == [dict(event='visit', page='pauta')]
    expect(loc('#return-note')).to_contain_text('Aguarde')
    expect(loc('#billing-help')).to_contain_text('recibo')
    expect(loc('#billing-help a')).to_have_attribute('href', '/termos/#pauta')
    expect(loc('#cancel-help')).to_contain_text('Abastevo Pauta')
    expect(loc('#cancel-help')).to_contain_text('duplicidade')
    expect(loc('#cancel-help a')).to_have_attribute('href', '/termos/#pauta')
    assert CALLS == ['/v1/pauta/catalog'] and page.url == ORIGIN + '/pauta/'
    assert not ctx.cookies()
    expect(loc('#generate')).to_be_hidden()
    expect(loc('#referral')).to_be_hidden()
    expect(loc('#poster')).to_have_accessible_name('Prévia gratuita. Gasolina comum em Cuiabá (MT), ' +
        '13/12/2026 a 19/12/2026. 19 postos, de R$ 6,59 a R$ 6,99 por litro. Diferença de R$ 20,00 em 50 litros. Fonte ANP. Cálculo do Abastevo.')
    for width in [320, 375, 600, 865, 1024, 1152, 1360]:
        viewport(page, width)
        if width in [375, 1360]:
            snapshot(page, 'preview-' + str(width) + '.png')
    page.select_option('#volume', '15')
    expect(loc('#price-range')).to_contain_text('R$ 98,85 a R$ 104,85')
    page.select_option('#volume', '50')
    click('#signup summary')
    # One click checks the whole form: a message that shows up under a field
    # on the way does not move the button away from the pointer.
    page.fill('#username', 'Jornal 123!')
    click('#create button')
    expect(loc('#username-error')).not_to_be_empty()
    expect(loc('#agree-error')).not_to_be_empty()
    expect(loc('#username')).to_be_focused()
    assert '/v1/accounts/keys' not in CALLS
    page.fill('#username', 'Jornal123')
    page.check('#agree')
    click('#create button')
    expect(loc('#new-key')).to_have_value(SECRET)
    click('#created button[type=submit]')
    assert '/v1/accounts/keys/login' not in CALLS
    page.check('#saved')
    click('#created button[type=submit]')
    expect(loc('#checkout')).to_be_visible()
    expect(loc('#new-key')).to_have_value('')
    click('#checkout')
    assert '/v1/pauta/checkout' not in CALLS
    page.check('#accept')
    click('#checkout')
    expect(loc('#stripe')).to_have_attribute('href', 'https://buy.stripe.com/test')
    expect(loc('#portal-help')).to_be_hidden()
    expect(loc('#checkout-help')).to_be_visible()
    assert '/v1/pauta/referral' not in CALLS
    STATUS.update(state='pending')
    click('#refresh')
    expect(loc('#membership')).to_contain_text('não pague de novo')
    expect(loc('#stripe')).to_be_hidden()
    page.check('#accept')
    click('#checkout')
    assert CALLS.count('/v1/pauta/checkout') == 1
    page.check('#unpaid')
    click('#checkout')
    expect(loc('#stripe')).to_have_attribute('href', 'https://buy.stripe.com/test')
    assert CALLS.count('/v1/pauta/checkout') == 2
    STATUS.update(state='cancelled', can_manage=True)
    click('#refresh')
    expect(loc('#checkout')).to_be_hidden()
    expect(loc('#manage')).to_be_visible()
    STATUS.update(state='processing')
    click('#refresh')
    expect(loc('#membership')).to_contain_text('Aguardando confirmação')
    expect(loc('#generate')).to_be_hidden()
    expect(loc('#checkout')).to_be_hidden()
    click('#manage')
    expect(loc('#stripe')).to_have_attribute('href', 'https://billing.stripe.com/p/test')
    expect(loc('#stripe')).to_have_attribute('aria-describedby', 'portal-help')
    expect(loc('#portal-help')).to_be_visible()
    expect(loc('#portal-help')).to_contain_text('e-mail')
    expect(loc('#portal-help')).to_contain_text('Abastevo Pauta')
    expect(loc('#portal-help')).to_contain_text('duplicidade')
    expect(loc('#portal-help a')).to_have_attribute('href', '/termos/#pauta')
    expect(loc('#checkout-help')).to_be_hidden()
    viewport(page, 320)
    STATUS.update(state='active', start='2026-12-01T00:00:00Z', end='2027-01-01T00:00:00Z',
                  active=True, can_manage=True)
    click('#refresh')
    expect(loc('#generate')).to_be_visible()
    expect(loc('#membership')).to_contain_text('31/12/2026')
    expect(loc('#membership')).to_contain_text('21:00')
    page.fill('#brand', 'Rádio Nova')
    click('#generate')
    assert '/v1/pauta/edition' not in CALLS
    page.check('#lock')
    click('#generate')
    expect(loc('#text')).to_have_text('Nota <b>texto</b>')
    assert not page.query_selector('#text b')
    click('[data-copy-mode=radio]')
    expect(loc('#text')).to_have_text('Roteiro da rádio')
    click('[data-copy-mode=caption]')
    expect(loc('#text')).to_have_text('Legenda')
    page.evaluate('Object.defineProperty(navigator,"clipboard",{value:undefined})')
    click('#copy')
    expect(loc('#clipboard')).to_have_value('Legenda')
    with page.expect_download() as result:
        click('#download')
    with tempfile.TemporaryDirectory() as tmp:
        png = pathlib.Path(tmp) / 'card.png'
        result.value.save_as(png)
        assert png.read_bytes()[:8] == b'\x89PNG\r\n\x1a\n'
        if os.environ.get('PAUTA_TEST_QR'):
            import cv2
            image = cv2.imread(str(png))
            assert image.shape == (1350, 1080, 3)
            assert cv2.QRCodeDetector().detectAndDecode(image)[0] == LINK
    assert page.evaluate('localStorage.length + sessionStorage.length') == 0
    page.select_option('#city', SECOND['id'])
    expect(loc('#download')).to_be_hidden()
    expect(loc('#text')).to_be_empty()
    page.check('#lock')
    stale = True
    click('#generate')
    expect(loc('#membership')).to_contain_text('mudou')
    expect(loc('#download')).to_be_hidden()
    stale = False
    click('#reload')
    click('#refresh')
    expect(loc('#brand')).to_have_value('Rádio Nova')
    expect(loc('#city')).to_have_value(CITY['id'])
    portal_error = True
    click('#manage')
    expect(loc('#account-status')).to_contain_text('Não foi possível')
    expect(loc('#stripe')).not_to_have_attribute('href', 'https://evil.example.org/')
    portal_error = False
    click('#manage')
    expect(loc('#stripe')).to_have_attribute('href', 'https://billing.stripe.com/p/test')
    with page.expect_request('**/pauta/logout'):
        click('#logout')
    expect(loc('#brand')).to_have_value('')
    expect(loc('#member-name')).to_be_empty()
    expect(loc('#handoff')).to_be_hidden()
    assert '/v1/accounts/sessions/revoke' not in CALLS
    CATALOG.update(sales=False)
    STATUS.update(state='none', active=False, can_manage=False, brand='', cities=[])
    page.goto(ORIGIN + '/pauta/')
    grouped_key = ' '.join(SECRET[n:n + 4] for n in range(0, len(SECRET), 4))
    page.fill('#key', grouped_key)
    assert loc('#key').input_value() == grouped_key
    click('#login button')
    expect(loc('#membership')).to_contain_text('Sem assinatura')
    expect(loc('#checkout')).to_be_hidden()
    with page.expect_request('**/pauta/logout'):
        click('#logout')
    CATALOG.update(affiliates=True, sales=True)
    page.goto(ORIGIN + '/pauta/?ref=portal')
    expect(loc('#suggestion')).to_contain_text('PORTAL')
    expect(loc('#code')).to_have_value('')
    page.fill('#code','portal')
    click('#remember')
    assert '/v1/pauta/referral' not in CALLS
    page.check('#consent')
    click('#remember')
    expect(loc('#referral-status')).to_contain_text('salva')
    click('#forget')
    expect(loc('#referral-status')).to_contain_text('apagada')
    page.fill('#key',SECRET)
    click('#login button')
    page.fill('#code','portal')
    page.check('#accept')
    click('#checkout')
    expect(loc('#stripe')).to_have_attribute('href','https://buy.stripe.com/test')
    assert CALLS.count('/v1/pauta/referral') == 2
    with page.expect_request('**/pauta/logout'):
        page.evaluate("window.dispatchEvent(new PageTransitionEvent('pagehide', {persisted:true}))")
    expect(loc("#member-name")).to_be_empty()
    expect(loc("#stripe")).not_to_have_attribute("href", "https://buy.stripe.com/test")
    page.goto(ORIGIN + "/")
    expect(loc('.ab-page-loading')).to_be_hidden()
    assert VISITS == [dict(event='visit', page='pauta')] * 3 + [dict(event='visit', page='home')]
    # Each count is waited for by its own name: the visit may end after the page.
    def counted(event):
        return page.expect_response(lambda answer: answer.url.endswith('/usage/web')
                                    and answer.request.post_data_json['event'] == event)
    with counted('visit'):
        page.goto(ORIGIN + '/contribuidores/?demo=private')
    # Suppress the external navigation after the real click fires.
    page.evaluate("window.addEventListener('click', e => e.preventDefault(), {once:true})")
    with counted('play_click'):
        page.locator('a[href^="https://play.google.com/"]').first.click()
    assert VISITS[-2:] == [dict(event=event, page='other') for event in ('visit', 'play_click')]
    for width in [320, 1024, 1216]:
        viewport(page, width)
    assert not errors, errors
    ctx.close()


def navigation(browser):
    previous = list(VISITS)
    ctx = browser.new_context(java_script_enabled=False, service_workers='block', offline=True)
    ctx.route('**/*', intercept)
    page = ctx.new_page()
    page.goto(ORIGIN + '/pauta/')
    expect(page.locator('h1')).to_be_visible()
    expect(page.locator('#plan-title')).to_be_visible()
    expect(page.locator('#catalog-skeleton')).to_be_hidden()
    ctx.close()

    ctx = browser.new_context(reduced_motion='reduce', service_workers='block', offline=True)
    ctx.route('**/*', intercept)
    ctx.add_init_script('Object.defineProperty(navigator,"globalPrivacyControl",{value:true})')
    page = ctx.new_page()
    page.set_default_timeout(5500)
    page.goto(ORIGIN + '/')
    expect(page.locator('main')).to_have_css('animation-name', 'none')
    pending = []
    page.route('**/pauta/', lambda route: pending.append(route), times=1)
    # Ordinary locators wait for navigation to finish. Observe the previous
    # document while the destination is deliberately held by the test.
    page.evaluate("""() => {
      const notice = document.querySelector('.ab-page-loading');
      const observer = new MutationObserver(() => {
        if (notice.textContent !== 'Carregando página…' || !notice.offsetHeight ||
            getComputedStyle(notice).pointerEvents !== 'none') return;
        observer.disconnect();
        window.dispatchEvent(new PageTransitionEvent('pageshow', {persisted:true}));
        if (!notice.offsetHeight) console.info('navigation check passed');
      });
      observer.observe(notice, {childList: true});
    }""")
    with page.expect_event('console', predicate=lambda msg: msg.text == 'navigation check passed'):
        page.locator('section#pauta a').first.click(no_wait_after=True)
    assert len(pending) == 1
    intercept(pending.pop())
    page.wait_for_url(ORIGIN + '/pauta/')
    expect(page.locator('#poster')).to_be_visible()
    assert VISITS == previous
    ctx.close()


if __name__ == '__main__':
    with sync_playwright() as engine:
        browser = engine.chromium.launch(executable_path=os.environ.get('CHROME_BIN'), headless=True)
        run(browser)
        navigation(browser)
        browser.close()
    print('Pauta browser checks passed (simulated APIs, all requests intercepted).')
