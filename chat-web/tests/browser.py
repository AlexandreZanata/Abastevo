"""Loopback-only synthetic OAuth client and the real Chromium management flow."""
import base64
import concurrent.futures
import hashlib
import http.client
import json
import os
from pathlib import Path
import re
import secrets
import ssl
import subprocess
import select
import sys
import urllib.parse as url

from playwright.sync_api import sync_playwright

ORIGIN = sys.argv[1]
assert re.fullmatch(r'https://127\.0\.0\.1:\d+', ORIGIN)
KEY, OTHER = input(), input()
# Only the local Python client receives these ephemeral test credentials.
PRIVATE = {'client_secret_basic': input(), 'client_secret_post': input()}
DESTINATION = 'https://client.invalid/callback'
RESOURCE = ORIGIN + '/mcp'
OUT = os.getenv('CHAT_SCREENSHOTS')


def call(path, data=None, token=None, form=False, expected=200, headers=None):
    # httptest's fresh, self-signed loopback listener is the only destination.
    client = http.client.HTTPSConnection(ORIGIN[8:], context=ssl._create_unverified_context(), timeout=30)
    h = {'Accept': 'application/json, text/event-stream'}
    body = None
    if data is not None:
        body = url.urlencode(data) if form else json.dumps(data, separators=(',', ':'))
        h['Content-Type'] = 'application/x-www-form-urlencoded' if form else 'application/json'
    if token:
        h['Authorization'] = 'Bearer ' + token
        h['MCP-Protocol-Version'] = '2025-11-25'
    client.request('GET' if data is None else 'POST', path, body=body, headers={**h, **(headers or {})})
    response = client.getresponse()
    raw = response.read()
    client.close()
    assert response.status == expected, (path.split('?')[0], response.status, expected)
    assert response.getheader('Cache-Control') == 'no-store'
    if response.status == 401 and path == '/mcp':
        assert 'resource_metadata=' in response.getheader('WWW-Authenticate')
    return json.loads(raw) if raw else {}


def shot(page, name):
    page.evaluate('document.fonts.ready')
    assert page.evaluate('document.documentElement.scrollWidth <= innerWidth')
    assert page.locator('h1:visible').count() == 1
    if OUT:
        page.screenshot(path=Path(OUT) / (name + '.png'), full_page=True)


def sign_in(page, key=KEY):
    page.locator('#key').fill(key)
    page.locator('#signin button').click()
    page.locator('#login').wait_for(state='hidden')


def identify(client, form):
    if client == 'client_secret_post':
        return {**form, 'client_secret': PRIVATE[client]}, {}
    credentials = (client + ':' + PRIVATE[client]).encode()
    return ({k: v for k, v in form.items() if k != 'client_id'},
            {'Authorization': 'Basic ' + base64.b64encode(credentials).decode()})


def authorize(page, prepare=True, deny=False, client='demo'):
    callback = DESTINATION if client == 'demo' else 'https://client.invalid/' + client
    verifier = secrets.token_urlsafe(48)
    challenge = base64.urlsafe_b64encode(hashlib.sha256(verifier.encode()).digest()).decode().rstrip('=')
    params = dict(client_id=client, redirect_uri=callback, state=secrets.token_urlsafe(24), response_type='code',
                  code_challenge_method='S256', code_challenge=challenge, scope='prices.read budget.prepare', resource=RESOURCE)
    if client == 'demo':
        params['ui_locales'] = 'en-US'
    invalid = {**params, 'redirect_uri': callback + '/wrong'}
    call('/authorize?' + url.urlencode(invalid), expected=400)
    page.goto(ORIGIN + '/authorize?' + url.urlencode(params))
    sign_in(page)
    page.locator('#consent').wait_for()
    assert page.url == ORIGIN + '/conectar/'
    assert page.locator('#destination').inner_text() == callback
    assert not page.is_checked('#permit')
    assert page.locator('#portal-query').is_hidden()
    assert page.locator('#chat-menu').is_hidden()
    if prepare:
        page.check('#permit')
        shot(page, 'consent')
    page.click('#deny' if deny else '#allow')
    page.wait_for_url(callback + '?*')
    reply = url.parse_qs(url.urlparse(page.url).query)
    assert reply['state'] == [params['state']] and reply['iss'] == [ORIGIN]
    assert 'ui_locales' not in reply
    if deny:
        assert reply['error'] == ['access_denied'] and 'code' not in reply
        return None
    exchange = dict(client_id=client, redirect_uri=callback, resource=RESOURCE,
                    code=reply['code'][0], code_verifier=verifier, grant_type='authorization_code')
    if client in PRIVATE:
        # A confidential client cannot fall back to a public exchange.
        call('/token', exchange, form=True, expected=400)
        exchange, headers = identify(client, exchange)
        call('/token', {**exchange, 'code_verifier': 'a' * 48}, form=True, headers=headers, expected=400)
    else:
        headers = {}
        for key, bad in [('client_id', 'other'), ('redirect_uri', callback + '/else'), ('resource', ORIGIN), ('code_verifier', 'a' * 48)]:
            call('/token', {**exchange, key: bad}, form=True, expected=400)
    result = call('/token', exchange, form=True, headers=headers)
    assert 0 < result['expires_in'] <= 600 and 'refresh_token' not in result
    assert result['scope'] == ('prices.read budget.prepare' if prepare else 'prices.read')
    return result['access_token']


def rpc(token, method, params, seq=1):
    return call('/mcp', dict(jsonrpc='2.0', id=seq, method=method, params=params), token)


def test(browser):
    assert call('/readyz', expected=204) == {}
    call('/mcp', {}, expected=401)
    call('/mcp', {}, headers={'Origin': 'https://evil.invalid'}, expected=403)
    call('/manage', {}, expected=403)
    call('/manage', {}, headers={'Origin': ORIGIN}, expected=401)
    assert call('/.well-known/oauth-protected-resource/mcp')['authorization_servers'] == [ORIGIN]
    metadata = call('/.well-known/oauth-authorization-server')
    assert metadata['code_challenge_methods_supported'] == ['S256']
    assert metadata['token_endpoint_auth_methods_supported'] == ['none', *PRIVATE]
    assert metadata['revocation_endpoint_auth_methods_supported'] == ['none', *PRIVATE]
    assert metadata['authorization_response_iss_parameter_supported'] is True
    assert 'registration_endpoint' not in metadata
    context = browser.new_context(ignore_https_errors=True, viewport={'width': 1320, 'height': 850})
    # Simulate the registered return target locally. No provider traffic.
    captured = []
    fail_list = False

    def restrict(route):
        address = route.request.url
        if address.startswith(ORIGIN + '/'):
            if address == ORIGIN + '/manage' and route.request.post_data_json['action'] == 'list':
                if fail_list:
                    route.fulfill(status=503, body='')
                    return
                captured.append((route.request.post_data_json, {k: v for k, v in route.request.headers.items() if k.startswith('signature')}))
            route.continue_()
        elif address.startswith(DESTINATION + '?') or any(
                address.startswith('https://client.invalid/' + name + '?') for name in PRIVATE):
            route.fulfill(status=200, body='OK', content_type='text/plain')
        else:
            route.abort()
    context.route('**/*', restrict)
    page = context.new_page()
    # Keep clipboard tests private to this browser, including permission denial.
    page.add_init_script('''Object.defineProperty(navigator, 'clipboard', {value: {
      writeText: async text => { if (window.denyCopy) throw Error(); window.publicCopy = text; }
    }})''')
    page.set_default_timeout(30000)
    requests = []
    page.on('request', lambda request: requests.append(request.resource_type))
    errors = []
    page.on('pageerror', lambda error: errors.append(error.name))
    page.goto(ORIGIN)
    assert page.locator('#home header').bounding_box()['height'] < 150
    shot(page, 'signin')
    authorize(page, prepare=False, deny=True)
    limited = authorize(page, prepare=False)
    assert len(rpc(limited, 'tools/list', {})['result']['tools']) == 1
    args = dict(state='SP', fuel='GASOLINE_REGULAR')
    budget = dict(name='prepare_fuel_budget', arguments={**args, 'litres': 80})
    fleet = dict(name='prepare_fleet_budget', arguments={**args, 'trip_km': 120,
                 'trips_per_month': 900, 'km_per_litre_tenths': 30})
    denied = rpc(limited, 'tools/call', fleet)['result']
    assert denied['isError'] and 'budget.prepare' in denied['_meta']['mcp/www_authenticate'][0]
    assert 'structuredContent' not in denied
    refused = rpc(limited, 'tools/call', budget)['result']
    assert refused['isError'] and 'budget.prepare' in refused['_meta']['mcp/www_authenticate'][0]
    assert 'structuredContent' not in refused
    call('/revoke', dict(client_id='demo', token=limited), form=True)
    call('/mcp', {}, limited, expected=401)
    token = authorize(page)
    init = rpc(token, 'initialize', dict(protocolVersion='2025-11-25', capabilities={}, clientInfo=dict(name='local', version='1')))
    assert init['result']['protocolVersion'] == '2025-11-25'
    info = init['result']['serverInfo']
    assert info['title'] == 'Abastevo' and info['websiteUrl'] == 'https://abastevo.com.br/'
    assert info['icons'] == [
        dict(src=f'https://abastevo.com.br/assets/brand/icon-{size}.png', mimeType='image/png', sizes=[f'{size}x{size}'])
        for size in (512, 192)
    ]
    call('/mcp', dict(method='notifications/initialized', jsonrpc='2.0'), token, expected=202)
    listing = rpc(token, 'tools/list', {})['result']['tools']
    assert [t['name'] for t in listing] == ['anp_weekly_price', 'prepare_fuel_budget', 'fuel_budget_status',
                                              'prepare_fleet_budget']
    for key in ['driver', 'org_id', 'litres', 'confirm', 'route']:
        assert 'error' in rpc(token, 'tools/call', {**fleet, 'arguments': {**fleet['arguments'], key: 'other'}})

    for key in ['owner', 'org_id', 'account_id', 'confirm', 'url']:
        assert 'error' in rpc(token, 'tools/call', dict(name='anp_weekly_price', arguments={**args, key: 'other'}))
    price = rpc(token, 'tools/call', dict(name='anp_weekly_price', arguments=args))['result']['structuredContent']
    assert price['quote']['mean_milli_brl_numerator'] == 6290 and price['source'] == 'ANP_WEEKLY'
    with concurrent.futures.ThreadPoolExecutor(max_workers=2) as pool:
        results = list(pool.map(lambda _: rpc(token, 'tools/call', budget, 3)['result'], range(2)))
    assert sum(bool(x.get('isError')) for x in results) == 1
    success = next(x for x in results if not x.get('isError'))
    assert success['structuredContent']['monthly_brl_cents'] == 50320
    assert success['structuredContent']['review_url'] == ORIGIN + '/conectar/#budgets'
    assert 'csv' not in json.dumps(success)
    receipt = success['structuredContent']['receipt']
    def status(value):
        return rpc(token, 'tools/call', dict(name='fuel_budget_status', arguments={'receipt': value}), 6)['result']
    assert status(receipt)['structuredContent'] == {'status': 'pending_confirmation'}
    assert status('x' * 26)['isError']
    page.goto(ORIGIN + '/conectar/')
    sign_in(page, OTHER)
    page.get_by_text('Nenhum chat conectado.', exact=False).wait_for()
    assert not page.locator('#grants article').count()
    page.click('#exit')
    page.locator('#login').wait_for()
    sign_in(page)
    page.locator('#grants article').wait_for()
    assert '1 conexão ativa' in page.locator('#summary').inner_text()
    assert '1 orçamento' in page.locator('#summary').inner_text()
    assert page.locator('#session-until').is_visible()
    shot(page, 'connections')
    page.click('a[href="#setup"]:visible >> nth=0')
    page.locator('#clients article').filter(has_text=DESTINATION).wait_for()
    assert page.locator('#clients article').count() == 2
    assert 'client_secret_basic' in page.locator('#clients').inner_text()
    assert 'client_secret_post' not in page.locator('#clients').inner_text()
    assert DESTINATION in page.locator('#clients').inner_text()
    shot(page, 'setup')
    for selector, expected in [('#copy-server', RESOURCE), ('#clients article:first-child button', 'demo'),
                               ('#copy-example', page.locator('#example').inner_text())]:
        page.click(selector)
        assert page.evaluate('window.publicCopy') == expected
    page.click('[data-copy-fleet]')
    assert '900 viagens' in page.evaluate('window.publicCopy')
    page.evaluate('window.denyCopy = true')
    page.click('#copy-server')
    page.get_by_text('O navegador bloqueou a cópia.', exact=False).wait_for()
    page.set_viewport_size({'width': 360, 'height': 800})
    shot(page, 'setup-phone')
    page.set_viewport_size({'width': 1320, 'height': 850})
    page.goto(ORIGIN + '/conectar/#connections')
    fail_list = True
    page.click('#connections [data-refresh]')
    page.locator('#retry').wait_for()
    assert not page.locator('#queue article').count()
    fail_list = False
    page.click('#retry')
    page.locator('#grants article').wait_for()
    assert page.locator('#retry').is_hidden()
    before = len(requests)
    page.fill('#portal-query', 'frota')
    assert 'Orçamentos' in page.locator('#portal-results').inner_text()
    page.fill('#portal-query', 'orçamento')
    assert 'Orçamentos' in page.locator('#portal-results').inner_text()
    assert 'Gasolina' not in page.locator('#portal-results').inner_text()
    page.keyboard.press('Escape')
    assert len(requests) == before
    for width in (360, 768, 1440):
        page.set_viewport_size({'width': width, 'height': 900})
        for section in ['setup', 'budgets', 'connections']:
            page.goto(ORIGIN + '/conectar/#' + section)
            page.locator('#' + section + ' h1').wait_for()
            assert page.evaluate('document.documentElement.scrollWidth <= innerWidth'), (section, width)
    page.set_viewport_size({'width': 1320, 'height': 850})
    payload, proof = captured[-1]
    assert 'signature' in proof
    call('/manage', payload, headers={'Origin': ORIGIN, **proof}, expected=401)
    call('/manage', {**payload, 'action': 'logout'}, headers={'Origin': ORIGIN, **proof}, expected=401)
    page.click('#grants a')
    page.locator('#queue article').wait_for()
    shot(page, 'budget')
    page.set_viewport_size({'width': 390, 'height': 844})
    shot(page, 'budget-phone')
    with page.expect_download() as file:
        page.get_by_text('Confirmar e baixar CSV').click()
    assert 'ANP_WEEKLY;2026-12-13;2026-12-19;SP;GASOLINE_REGULAR;1;6290;1;80;50320' in file.value.path().read_text()
    assert status(receipt)['structuredContent'] == {'status': 'confirmed'}
    assert rpc(token, 'tools/call', budget, 4)['result']['isError']
    page.locator('#queue article').wait_for(state='detached')
    estimate = rpc(token, 'tools/call', fleet, 21)['result']['structuredContent']
    assert estimate['fleet']['monthly_km'] == 108000 and estimate['fleet']['monthly_litres'] == '36000.000'
    assert estimate['monthly_brl_cents'] == 22644000 and 'csv' not in estimate and 'id' not in estimate
    assert status(estimate['receipt'])['structuredContent'] == {'status': 'pending_confirmation'}
    page.locator('#budgets [data-refresh]').click()
    review = page.locator('#queue article')
    review.wait_for()
    for part in ['frota', '900 viagens', '120 km', '108.000 km', '3,0 km/L', '36.000', '226.440,00', 'pedágios']:
        assert part in review.inner_text(), part
    shot(page, 'fleet-phone')
    with page.expect_download() as fleet_file:
        review.get_by_text('Confirmar e baixar CSV').click()
    assert fleet_file.value.path().read_text().endswith(';36000.000;22644000;120;900;30;108000;36000;1\n')
    assert status(estimate['receipt'])['structuredContent'] == {'status': 'confirmed'}
    assert rpc(token, 'tools/call', fleet, 22)['result']['isError']
    review.wait_for(state='detached')
    budget['arguments']['litres'] = 100
    assert 'error' not in rpc(token, 'tools/call', budget, 5)
    page.locator('#budgets [data-refresh]').click()
    page.get_by_text('Recusar', exact=True).filter(visible=True).click()
    page.get_by_text('Pedido descartado.').wait_for()
    page.click('.portal-menu')
    page.click('a[href="#connections"]')
    page.locator('#grants button').click()
    page.get_by_text('Acesso revogado.').wait_for()
    call('/mcp', {}, token, expected=401)
    assert not page.evaluate('localStorage.length + sessionStorage.length')
    for client in PRIVATE:
        restricted = authorize(page, prepare=False, client=client)
        assert len(rpc(restricted, 'tools/list', {})['result']['tools']) == 1
        unlink = dict(client_id=client, token=restricted)
        call('/revoke', unlink, form=True, expected=400)
        response = rpc(restricted, 'tools/call', dict(name='anp_weekly_price', arguments=args))
        assert response['result']['structuredContent']['mean_brl_per_litre'] == '6.290'
        form, headers = identify(client, unlink)
        call('/revoke', form, form=True, headers=headers)
        call('/mcp', {}, restricted, expected=401)
    page.goto(ORIGIN + '/conectar/')
    print('Confidential OAuth Basic and POST with S256, ANP and revocation: OK')
    assert not page.evaluate('localStorage.length + sessionStorage.length')
    assert not errors, errors
    context.close()


def sdk_test(browser):
    # The protocol suite already used six logins for the first account.
    # Use the other synthetic owner here and close each review session.
    context = browser.new_context(ignore_https_errors=True)
    def local_only(route):
        if route.request.url.startswith(ORIGIN + '/'):
            route.continue_()
        elif route.request.url.startswith(DESTINATION + '?'):
            route.fulfill(status=200, body='OK', content_type='text/plain')
        else:
            route.abort()
    context.route('**/*', local_only)
    page = context.new_page()
    env = {'PATH': os.environ['PATH'], 'NODE_EXTRA_CA_CERTS': os.environ['CHAT_LOOPBACK_CA']}
    script = Path(__file__).parent / 'sdk' / 'clients.mjs'
    with subprocess.Popen(['node', script, ORIGIN], stdin=subprocess.PIPE, stdout=subprocess.PIPE,
                          text=True, env=env) as proc:
        try:
            while True:
                assert select.select([proc.stdout], [], [], 40)[0], 'SDK timed out'
                line = proc.stdout.readline()
                assert line, 'SDK stopped before completing'
                message = json.loads(line)
                if 'authorize' in message:
                    assert message['authorize'].startswith(ORIGIN + '/authorize?')
                    page.goto(message['authorize'])
                    sign_in(page, OTHER)
                    assert not page.is_checked('#permit')
                    page.check('#permit')
                    page.click('#allow')
                    page.wait_for_url(DESTINATION + '?*')
                    result = page.url
                    page.goto(ORIGIN + '/conectar/#budgets')
                    sign_in(page, OTHER)
                elif 'litres' in message:
                    litres = message['litres']
                    page.click('#budgets [data-refresh]')
                    page.locator('#queue article').filter(has_text=f'{litres} litros').wait_for()
                    if litres == 80:
                        page.locator('#queue button.secondary').click()
                        result = 'rejected'
                    else:
                        with page.expect_download() as file:
                            page.locator('#queue button').first.click()
                        assert file.value.path().read_text().endswith(f';{litres};{litres * 629}\n')
                        result = 'confirmed'
                    page.locator('#queue article').wait_for(state='detached')
                elif 'trips' in message:
                    trips = message['trips']
                    page.click('#budgets [data-refresh]')
                    review = page.locator('#queue article')
                    review.filter(has_text=f'{trips} viagens').wait_for()
                    assert 'frota' in review.inner_text() and '120 km' in review.inner_text()
                    if trips == 80:
                        review.locator('button.secondary').click()
                        result = 'rejected'
                    else:
                        with page.expect_download() as file:
                            review.get_by_text('Confirmar e baixar CSV').click()
                        assert file.value.path().read_text().endswith(
                            f';{trips * 40}.000;{trips * 40 * 629};120;{trips};30;{trips * 120};{trips * 40};1\n')
                        result = 'confirmed'
                    review.wait_for(state='detached')
                elif message.get('revoke'):
                    page.click('a[href="#connections"]')
                    page.locator('#grants button').click()
                    page.get_by_text('Acesso revogado.').wait_for()
                    page.click('#exit')
                    page.locator('#login').wait_for()
                    result = 'revoked'
                else:
                    assert message == {'done': True} and proc.wait(timeout=10) == 0
                    print('MCP 2025 + 2026, OpenAI Agents, Anthropic and Google Gen AI: OK')
                    break
                proc.stdin.write(result + '\n')
                proc.stdin.flush()
        finally:
            if proc.poll() is None:
                proc.kill()
            context.close()


with sync_playwright() as p:
    chrome = p.chromium.launch(executable_path=os.getenv('CHAT_CHROMIUM'), args=['--disable-background-networking'])
    test(chrome)
    if os.getenv('CHAT_SDK') == '1':
        sdk_test(chrome)
    chrome.close()
