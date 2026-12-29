"""The developer console in Chromium: sign-in, workspace, a key shown once, payment and revocation.

Run after npm run build. Playwright intercepts every request, including Stripe;
backend/internal/e2e checks the same answers against the real API.
"""
import mimetypes
import os
import pathlib
import secrets
from urllib.parse import urlparse

from playwright.sync_api import sync_playwright, expect

DIST = pathlib.Path(__file__).resolve().parents[1] / 'dist'
ORIGIN = 'https://abastevo.com.br'
CONSOLE = ORIGIN + '/developers/console/'
# The policy of /developers/* in infra/caddy/staging-web.Caddyfile.
POLICY = ("default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; "
          "connect-src 'self'; font-src 'self'; base-uri 'self'; form-action 'self'; "
          "frame-ancestors 'none'; object-src 'none'")
ACCOUNT_KEY = ''.join(secrets.choice('abcdefghjkmnpqrstuvwxyz23456789') for _ in range(32))
BEARER = 'synthetic-key-' + secrets.token_hex(16)
PROOF = dict(family_id='test-family', access_token=secrets.token_hex(16))
TERMS = dict(version='test-terms-v1', sha256='0' * 64, text='Termos sintéticos')
WORKSPACE = dict(workspace_id='w-test', name='Frota Sintética', plan_code='developer', state='ACTIVE')
USAGE = dict(calls_used=40, calls_limit=1000, rate_limit_per_min=60, burst=10, max_active_keys=2,
             daily=[dict(day='2026-12-20', calls=40)])


class API:
    """The state behind the page; it answers as the real routes do."""

    def __init__(self):
        self.workspace, self.keys, self.calls, self.errors = None, [], [], []
        self.checkout = 'https://buy.stripe.com/test'
        self.billing = dict(plan='developer', state='none', cancelling=False, can_manage=False)

    def __call__(self, route):
        request, url = route.request, urlparse(route.request.url)
        origin = url.scheme + '://' + url.netloc
        if origin in ('https://buy.stripe.com', 'https://billing.stripe.com'):
            return route.fulfill(body='Stripe', content_type='text/plain')
        assert origin == ORIGIN, request.url
        if not url.path.startswith('/v1/'):
            file = DIST / (url.path.lstrip('/') + ('index.html' if url.path.endswith('/') else ''))
            if DIST not in file.resolve().parents or not file.is_file():
                return route.fulfill(status=404)
            return route.fulfill(body=file.read_bytes(), headers={
                'Content-Security-Policy': POLICY, 'Content-Type': mimetypes.guess_type(file.name)[0]})
        assert not url.query and 'cookie' not in request.all_headers() and request.headers.get('referer') is None
        status, answer = self.answer(request.method, url.path, request.post_data_json if request.method == 'POST' else None)
        return route.fulfill(status=status, json=answer) if answer is not None else route.fulfill(status=status)

    def answer(self, method, path, body):
        self.calls.append(path)
        refused = lambda status, code: (status, dict(error=dict(code=code, message='refused')))
        if path == '/v1/usage/web':
            return 204, None
        if method == 'GET':
            return 200, {'/v1/developer/terms': TERMS,
                         '/v1/developer/billing/catalog': dict(sales=True, free_signup=True, plans=[])}[path]
        if path == '/v1/accounts/keys':
            assert body == dict(username='frotateste')
            return 201, dict(username='frotateste', account_key=ACCOUNT_KEY)
        if path == '/v1/accounts/keys/login':
            if body != dict(account_key=ACCOUNT_KEY, purpose='company_web'):
                return refused(401, 'account.key-invalid')
            return 200, dict(session=PROOF, account=dict(account_id='a-test'))
        assert {name: body.pop(name) for name in PROOF} == PROOF
        if path == '/v1/developer/logout':
            return 204, None
        if path == '/v1/developer/workspace/create':
            assert body == dict(name='Frota Sintética', cnpj='', use_case='erp',
                                terms_version=TERMS['version'], terms_sha256=TERMS['sha256'])
            self.workspace = WORKSPACE
            return 201, WORKSPACE
        if self.workspace is None:
            return refused(404, 'commercial.not-found')
        if path == '/v1/developer/keys/issue':
            assert body == dict(label='erp-prod', scopes=['stations.read', 'prices.read'], ip_allowlist=[], expires_days=365)
            self.keys.append(dict(id='k-test', label='erp-prod', state='ACTIVE', scopes=body['scopes'], expires_at='2027-12-20T00:00:00Z'))
            return 201, dict(key=self.keys[0], bearer=BEARER)
        if path == '/v1/developer/keys/revoke':
            assert body == dict(key_id='k-test')
            self.keys[0]['state'] = 'REVOKED'
            return 200, self.keys[0]
        if path == '/v1/developer/billing/checkout':
            assert body == dict(plan_code='starter')
            return 200, dict(url=self.checkout)
        assert body == {}
        return 200, {'/v1/developer/workspace/read': self.workspace, '/v1/developer/keys/list': dict(keys=self.keys),
                     '/v1/developer/usage/read': USAGE, '/v1/developer/billing/status': self.billing,
                     '/v1/developer/billing/portal': dict(url='https://billing.stripe.com/p/test')}[path]


def go(page, name):
    """One page at a time, opened from the black menu (B-BR-PORTAL-04)."""
    page.locator('#console-nav').get_by_role('link', name=name, exact=True).click()
    expect(page.get_by_role('heading', name=name, exact=True)).to_be_focused()


def sign_in(page, key):
    page.locator('#login-key').fill(key)
    page.locator('#form-login button').click()


def navigation(page, api):
    """The search over all functions, the address and the widths of the frame."""
    calls = len(api.calls)
    search, results = page.locator('#portal-query'), page.locator('#portal-results li')
    page.keyboard.press('Control+k')
    expect(search).to_be_focused()
    search.fill('pedagio')
    expect(results.first).to_contain_text('Frete e pedágio')
    search.press('Enter')
    expect(page.get_by_role('heading', name='Frete e pedágio', exact=True)).to_be_focused()
    assert page.url == CONSOLE + '#frete', page.url
    # A field inside a page opens that page.
    search.fill('allowlist')
    search.press('Enter')
    expect(page.locator('#key-allowlist')).to_be_focused()
    expect(page.locator('#frete')).to_be_hidden()
    page.go_back()
    expect(page.locator('#frete')).to_be_visible()
    assert len(api.calls) == calls, 'the menu or the search called the server'
    for width in (360, 768, 1440):
        page.set_viewport_size({'width': width, 'height': 900})
        for link in page.locator('#console-nav a[data-page]').all():
            link.evaluate('link => link.click()')
            assert page.evaluate('document.documentElement.scrollWidth <= innerWidth'), (width, page.url)
            assert not page.evaluate("[...document.querySelectorAll('main :is(input, select)')].some(e => e.checkVisibility() && !e.labels.length)")
    page.set_viewport_size({'width': 360, 'height': 800})
    menu = page.get_by_role('button', name='Menu', exact=True)
    expect(page.locator('#console-nav')).to_be_hidden()
    menu.click()
    go(page, 'Consumo')
    expect(page.locator('#console-nav')).to_be_hidden()
    page.set_viewport_size({'width': 1440, 'height': 900})


def run(browser):
    api = API()
    context = browser.new_context(service_workers='block')
    context.route('**/*', api)
    page = context.new_page()
    page.on('pageerror', lambda error: api.errors.append(str(error)))
    page.on('console', lambda message: api.errors.append(message.text) if 'Content Security Policy' in message.text else None)
    page.goto(CONSOLE)
    expect(page.locator('#panel-workspace')).to_be_hidden()
    expect(page.locator('.portal-bar')).to_be_hidden()

    # A name the server would refuse is explained below its field and never sent.
    page.locator('#signup-username').fill('Frota-Teste')
    page.locator('#form-create-account button').click()
    expect(page.locator('#signup-username-error')).to_contain_text('Sugestão: frotateste')
    assert '/v1/accounts/keys' not in api.calls
    page.locator('#signup-username').fill('Frotateste')
    page.locator('#form-create-account button').click()
    expect(page.locator('#created-account-key')).to_have_value(ACCOUNT_KEY)

    sign_in(page, 'x' * 32)
    expect(page.locator('#login-key-error')).to_contain_text('Nenhuma conta usa essa chave')
    expect(page.locator('#panel-workspace')).to_be_hidden()

    sign_in(page, ACCOUNT_KEY)
    expect(page.locator('#panel-onboarding')).to_be_visible()
    # The frame replaces the header of the site; the pages wait for a workspace.
    expect(page.locator('.topbar')).to_be_hidden()
    expect(page.locator('#console-nav a[data-page]:visible')).to_have_count(0)
    expect(page.locator('#terms-version-label')).to_have_text(TERMS['version'])
    # One click checks the whole form: the message that shows up under a field
    # on the way does not move the button away from the pointer.
    page.locator('#ws-input-cnpj').fill('123')
    page.locator('#btn-create-ws').click()
    for field in ('ws-input-name', 'ws-input-cnpj', 'ws-terms-check'):
        expect(page.locator(f'#{field}-error')).to_be_visible()
    expect(page.locator('#ws-input-name')).to_be_focused()
    page.locator('#ws-input-cnpj').fill('')
    page.locator('#ws-input-name').fill('Frota Sintética')
    page.locator('#ws-input-usecase').select_option('erp')
    # The terms are a decision of the customer: without it nothing is sent.
    page.locator('#btn-create-ws').click()
    assert '/v1/developer/workspace/create' not in api.calls
    page.locator('#ws-terms-check').check()
    page.locator('#btn-create-ws').click()
    expect(page.locator('#ws-name')).to_have_text('Frota Sintética')
    expect(page.locator('#ws-plan')).to_have_text('DEVELOPER')
    expect(page.locator('#usage-summary')).to_have_text('40 / 1.000 consultas neste ciclo')
    expect(page.locator('#usage-chart rect')).to_have_count(1)
    expect(page.locator('#btn-portal')).to_be_hidden()
    expect(page.locator('#console-banner')).to_contain_text('Workspace criado')
    navigation(page, api)

    go(page, 'Chaves de API')
    # UC-API-01. Choosing the tutorial scope does not issue a key, submit
    # the form or prevent adding a second permission later.
    page.locator('#key-quickstart').click(timeout=3000)
    expect(page.locator('#key-scopes input:checked')).to_have_count(1)
    expect(page.locator('input[value="stations.read"]')).to_be_checked()
    assert '/v1/developer/keys/issue' not in api.calls
    page.locator('input[value="prices.read"]').check()
    page.locator('#key-label').fill('erp-prod')
    for scope in ('history.read', 'regional.read', 'roads.read', 'usage.read'):
        page.locator(f'input[name="scope"][value="{scope}"]').uncheck()
    page.locator('#form-issue-key button').click()
    expect(page.locator('#issued-key-secret')).to_have_value(BEARER)
    expect(page.locator('#keys-tbody tr')).to_contain_text('stations.read, prices.read')

    # The next person on this tab sees no key of the one who left, not even
    # one whose answer arrives after the sign-out.
    page.locator('#btn-logout').click()
    expect(page.locator('#panel-auth')).to_be_visible()
    expect(page.locator('.portal-bar')).to_be_hidden()
    expect(page.locator('.topbar')).to_be_visible()
    expect(page.locator('#created-account-box')).to_be_hidden()
    assert page.locator('#created-account-key').input_value() == '' and page.locator('#issued-key-secret').input_value() == ''
    sign_in(page, ACCOUNT_KEY)
    expect(page.locator('#ws-name')).to_be_visible()
    expect(page.locator('#issued-key-box')).to_be_hidden()
    page.evaluate("""() => {
        const send = window.fetch;
        window.fetch = async (...args) => {
            const answer = await send(...args);
            if (String(args[0]).endsWith('/keys/issue')) {
                await new Promise((done) => {
                    window.answerIssue = done;
                    document.documentElement.dataset.issueHeld = 'yes';
                });
            }
            return answer;
        };
    }""")
    go(page, 'Chaves de API')
    page.locator('#key-label').fill('erp-prod')
    page.locator('#form-issue-key button').click()
    # A locator, because the page's policy refuses the eval of wait_for_function.
    expect(page.locator('html[data-issue-held]')).to_have_count(1)
    page.locator('#btn-logout').click()
    expect(page.locator('#panel-auth')).to_be_visible()
    page.evaluate('window.answerIssue()')
    sign_in(page, ACCOUNT_KEY)
    expect(page.locator('#ws-name')).to_be_visible()
    # The request that was dropped does not keep the button of the next person.
    expect(page.locator('#form-issue-key button')).to_be_enabled()
    expect(page.locator('#issued-key-box')).to_be_hidden()
    assert page.locator('#issued-key-secret').input_value() == ''
    api.keys.pop()

    # A new visit has neither the session nor the key: both lived in memory.
    page.reload()
    expect(page.locator('#panel-auth')).to_be_visible()
    assert context.cookies() == [] and page.evaluate('localStorage.length + sessionStorage.length') == 0
    sign_in(page, ACCOUNT_KEY)
    expect(page.locator('#keys-tbody tr')).to_contain_text('erp-prod')
    expect(page.locator('#issued-key-box')).to_be_hidden()
    assert BEARER not in page.content() and page.locator('#issued-key-secret').input_value() == ''

    # The page follows a payment address of Stripe and no other one.
    api.checkout = 'https://buy.stripe.com.evil.example.invalid/test'
    go(page, 'Plano e cobrança')
    with page.expect_response('**/v1/developer/billing/checkout'):
        page.locator('[data-upgrade-plan="starter"]').click()
    expect(page.locator('#ws-name')).to_be_visible()
    api.checkout = 'https://buy.stripe.com/test'
    page.locator('[data-upgrade-plan="starter"]').click()
    page.wait_for_url(api.checkout)

    api.workspace = dict(WORKSPACE, plan_code='starter')
    api.billing = dict(plan='starter', state='ACTIVE', cancelling=False, can_manage=True)
    page.goto(CONSOLE)
    sign_in(page, ACCOUNT_KEY)
    expect(page.locator('#ws-plan')).to_have_text('STARTER')
    go(page, 'Chaves de API')
    page.locator('#keys-tbody button').click()
    expect(page.locator('#keys-tbody tr')).to_contain_text('REVOKED')
    expect(page.locator('#keys-tbody button')).to_have_count(0)
    page.locator('#btn-logout').click()
    expect(page.locator('#panel-auth')).to_be_visible()
    expect(page.locator('#panel-workspace')).to_be_hidden()
    sign_in(page, ACCOUNT_KEY)
    expect(page.locator('#ws-name')).to_be_visible()
    go(page, 'Plano e cobrança')
    page.locator('#btn-portal').click()
    page.wait_for_url('https://billing.stripe.com/p/test')
    assert not api.errors, api.errors
    context.close()


if __name__ == '__main__':
    with sync_playwright() as engine:
        chromium = engine.chromium.launch(executable_path=os.environ.get('CHROME_BIN'), headless=True)
        run(chromium)
        chromium.close()
    print('Developer console browser checks passed (simulated APIs, all requests intercepted).')
