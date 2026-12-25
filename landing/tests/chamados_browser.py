"""Run after npm run build. The API is simulated by the contract's rules; every
request is intercepted, under the content policy of the site."""
import base64
import hashlib
import os
import pathlib
import random
import re
import secrets
import struct
import tempfile
import time
import uuid
import zlib
from urllib.parse import parse_qs, urlparse

from playwright.sync_api import sync_playwright, expect

DIST = pathlib.Path(__file__).resolve().parents[1] / 'dist'
CLIPS = pathlib.Path(__file__).resolve().parent / 'fixtures' / 'chamados'
ORIGIN = 'https://abastevo.com.br'
POLICY = ("default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; "
          "connect-src 'self'; font-src 'self'; base-uri 'self'; form-action 'self'; "
          "frame-ancestors 'none'; object-src 'none'")
MIB = 1 << 20
AT = '2026-12-24T12:00:00Z'
LATER = '2099-01-01T00:00:00Z'
KEY = ''.join(secrets.choice('abcdefghjkmnpqrstuvwxyz23456789') for _ in range(32))
SESSION = dict(family_id=str(uuid.uuid4()), access_token=secrets.token_hex(16))
ALPHABET = 'ABCDEFGHJKLMNPQRSTUVWXYZ23456789'
MARKUP = '<img src=x onerror="document.title=1">Não abre <b>nada</b>'


class Server:
    """The helpdesk of one account, as the contract describes it."""

    def __init__(self):
        self.off = False
        self.calls, self.puts, self.ended = [], [], []
        self.codes, self.tokens = {}, {}
        self.reports, self.files, self.creations = {}, {}, {}
        self.number = 0
        self.expired = False
        self.fail_part = None
        self.replies = {}
        # The next message: 'drop' never arrives, 'lose' is stored but its answer does not come back.
        self.fail_message = None
        self.expires = LATER
        # Small pictures: every request, the ones kept waiting and the ones that fail.
        self.small = b''
        self.thumbs, self.held, self.broken = [], [], set()
        self.hold = False
        # Parts kept waiting, as on a connection that stopped.
        self.hold_parts, self.stuck = False, []
        self.fail_reads = False
        # Files whose address no longer answers.
        self.refused = set()

    def code(self, name):
        code = ''.join(secrets.choice(ALPHABET) for _ in range(8))
        self.codes[code] = name
        return code

    def proof(self, body):
        """Exactly one proof form, never both."""
        if 'helpdesk_token' in body:
            assert not {'family_id', 'access_token'} & set(body), body
            token = body.pop('helpdesk_token')
            return not self.expired and token in self.tokens
        given = {key: body.pop(key) for key in SESSION}
        assert given == SESSION, given
        return not self.expired

    def add(self, subject, status='WAITING_USER', category='MAP', files=(), body='Primeira mensagem', author='SUPPORT'):
        self.number += 1
        report = str(uuid.uuid4())
        self.reports[report] = dict(id=report, number=self.number, category=category, subject=subject, status=status,
                                    unread=True, messages=[])
        self.say(report, body, author, files)
        return report

    def say(self, report, body, author='SUPPORT', files=()):
        self.reports[report]['messages'].append(
            dict(id=str(uuid.uuid4()), author=author, body=body, created_at=AT, files=list(files)))

    def stored(self, kind='PICTURE', duration=0):
        """A file the server already processed."""
        key = str(uuid.uuid4())
        self.files[key] = dict(id=key, token=str(uuid.uuid4()), kind=kind, bytes=300 * 1024, parts={0: self.small},
                               state='READY', polls=0, cap=None, duration=duration)
        return key

    def summary(self, item):
        data = {key: item[key] for key in ('id', 'number', 'category', 'subject', 'status', 'unread')} | dict(
            created_at=AT, last_message_at=AT)
        # A server from before these fields says nothing about the last message.
        if not item.get('bare'):
            last = item['messages'][-1]
            data |= dict(last_message_author=last['author'], last_message_preview=' '.join(last['body'].split())[:120])
        return data

    def file(self, item):
        data = dict(id=item['id'], kind=item['kind'], state=item['state'], bytes=item['bytes'],
                    width=0, height=0, duration_ms=item.get('duration', 0))
        if item['kind'] == 'PICTURE' and item['state'] == 'READY' and not item.get('no_thumbnail'):
            # The address changes on every read.
            data['thumbnail_url'] = (f'/v1/helpdesk/content/{item["id"]}?expires=4102444800'
                                     f'&variant=thumbnail&token={secrets.token_hex(6)}')
        return data

    def report(self, item):
        messages = [dict(m, files=[self.file(self.files[f]) for f in m['files']]) for m in item['messages']]
        return dict(report=self.summary(item), app_version='', os_version='', device_model='',
                    closed_at=AT if item['status'] == 'CLOSED' else None, messages=messages)

    def reads(self):
        return sum(path.endswith('/read') for path, _ in self.calls)

    def upload(self, item):
        count = -(-item['bytes'] // MIB)
        open_ = item['state'] == 'RESERVED'
        return dict(file_id=item['id'], state=item['state'], part_bytes=MIB, expires_at=LATER, parts=[
            dict(index=i, length=min(MIB, item['bytes'] - i * MIB), received=i in item['parts'],
                 url=f'/v1/helpdesk/files/{item["id"]}/parts/{i}?expires=4102444800&token={item["cap"]}'
                 if open_ and i not in item['parts'] else None) for i in range(count)])

    def used(self):
        return {f for report in self.reports.values() for message in report['messages'] for f in message['files']}

    def expire_unused(self):
        """What the server does to a file nothing used after a day."""
        used = self.used()
        self.files = {key: item for key, item in self.files.items() if key in used}

    def content(self, item):
        return b''.join(item['parts'][i] for i in sorted(item['parts']))

    def handle(self, route):
        request = route.request
        url = urlparse(request.url)
        assert url.scheme + '://' + url.netloc == ORIGIN, request.url
        if not url.path.startswith('/v1/'):
            name = url.path.lstrip('/') + ('index.html' if url.path.endswith('/') else '')
            path = DIST / name
            assert DIST in path.resolve().parents and path.is_file(), path
            return route.fulfill(path=path, headers={'Content-Security-Policy': POLICY})
        if url.path == '/v1/usage/web':
            return route.fulfill(status=204)
        assert request.headers.get('referer') is None, url.path
        if url.path.startswith('/v1/helpdesk/content/'):
            item = self.files[url.path.rsplit('/', 1)[1]]
            if parse_qs(url.query).get('variant') == ['thumbnail']:
                self.thumbs.append(item['id'])
                if self.hold:
                    return self.held.append(route)
                if item['id'] in self.broken:
                    return route.fulfill(status=404, json=dict(error=dict(code='helpdesk.not-found')))
                return route.fulfill(status=200, body=self.small, content_type='image/jpeg')
            assert parse_qs(url.query)['token'] == ['link']
            if item['id'] in self.refused:
                return route.fulfill(status=403, json=dict(error=dict(code='helpdesk.auth-required')))
            kind = 'image/jpeg' if item['kind'] == 'PICTURE' else 'video/mp4'
            return route.fulfill(status=200, body=self.content(item), content_type=kind)
        part = re.fullmatch(r'/v1/helpdesk/files/([^/]+)/parts/(\d+)', url.path)
        if part:
            assert request.method == 'PUT' and 'cookie' not in request.all_headers()
            assert request.headers['content-type'] == 'application/octet-stream'
            item, index = self.files[part[1]], int(part[2])
            assert parse_qs(url.query)['token'] == [item['cap']]
            if self.hold_parts:
                return self.stuck.append(route)
            self.puts.append((item['id'], index))
            if self.fail_part and self.fail_part[:2] == (item['kind'], index):
                status = self.fail_part[2]
                self.fail_part = None
                return route.fulfill(status=status, headers={'Retry-After': '1'},
                                     json=dict(error=dict(code='helpdesk.unavailable' if status == 503 else 'helpdesk.invalid')))
            sent = request.post_data_buffer
            assert len(sent) == min(MIB, item['bytes'] - index * MIB), (index, len(sent))
            item['parts'][index] = sent
            return route.fulfill(status=204)
        assert request.method == 'POST' and not url.query, url.path
        body = request.post_data_json
        self.calls.append((url.path, dict(body)))

        def refuse(status, code):
            route.fulfill(status=status, json=dict(error=dict(code=code, message='refused', trace_id='t', details=[])))

        if url.path == '/v1/accounts/keys/login':
            assert body == {'account_key': KEY, 'purpose': 'company_web'}
            account = str(uuid.uuid5(uuid.NAMESPACE_URL, 'ana'))
            return route.fulfill(json=dict(
                account=dict(account_id=account, public_alias='alias', status='active', public_name='Ana Exemplo'),
                session=dict(SESSION, account_id=account, access_expires_at=self.expires, refresh_token='unused',
                             absolute_expires_at=LATER)))
        if url.path == '/v1/pauta/logout':
            assert body == SESSION and request.headers['origin'] == ORIGIN
            # A session the server refuses cannot end itself either.
            if self.expired:
                return refuse(401, 'pauta.auth-required')
            self.ended.append('key')
            return route.fulfill(status=204)
        assert 'cookie' not in request.all_headers(), url.path
        if url.path == '/v1/helpdesk/web-sessions':
            assert set(body) == {'code'}
            if body['code'] not in self.codes:
                return refuse(401, 'helpdesk.auth-required')
            name = self.codes.pop(body['code'])
            token = secrets.token_hex(16)
            self.tokens[token] = name
            return route.fulfill(status=201, json=dict(helpdesk_token=token, expires_at=self.expires, public_name=name))
        if url.path == '/v1/helpdesk/web-sessions/end':
            assert set(body) == {'helpdesk_token'}
            self.ended.append('code')
            self.tokens.pop(body['helpdesk_token'], None)
            return route.fulfill(status=204)
        body = dict(body)
        if not self.proof(body):
            return refuse(401, 'helpdesk.auth-required')
        if url.path == '/v1/helpdesk/reports/list':
            assert set(body) <= {'cursor', 'limit'} and 1 <= body['limit'] <= 50
            if self.off:
                return refuse(503, 'helpdesk.unavailable')
            rows = list(reversed(list(self.reports.values())))
            start = int(body.get('cursor', 0))
            page = rows[start:start + 2]
            waiting = sum(r['status'] in ('WAITING_SUPPORT', 'WAITING_USER') for r in rows)
            return route.fulfill(json=dict(items=[self.summary(r) for r in page], open_count=waiting, open_limit=3,
                                           next_cursor=str(start + 2) if len(rows) > start + 2 else None))
        if url.path == '/v1/helpdesk/reports':
            assert set(body) == {'client_token', 'category', 'subject', 'body', 'app_version', 'os_version',
                                 'device_model', 'file_ids'}, set(body)
            uuid.UUID(body['client_token'])
            assert (body['app_version'], body['os_version'], body['device_model']) == ('', '', '')
            fail, self.fail_message = self.fail_message, None
            if fail == 'drop':
                return route.abort()
            if body['client_token'] not in self.creations:
                if sum(r['status'] in ('WAITING_SUPPORT', 'WAITING_USER') for r in self.reports.values()) >= 3:
                    return refuse(409, 'helpdesk.open-limit')
                if any(f not in self.files for f in body['file_ids']):
                    return refuse(404, 'helpdesk.not-found')
                if self.used() & set(body['file_ids']):
                    return refuse(409, 'helpdesk.conflict')
                assert all(self.files[f]['state'] == 'READY' for f in body['file_ids'])
                report = self.add(body['subject'], 'WAITING_SUPPORT', body['category'], body['file_ids'],
                                  body['body'], 'OWNER')
                self.creations[body['client_token']] = report
            if fail == 'lose':
                return route.abort()
            return route.fulfill(status=201, json=self.report(self.reports[self.creations[body['client_token']]]))
        match = re.fullmatch(r'/v1/helpdesk/reports/([^/]+)/(read|messages|close)', url.path)
        if match:
            item = self.reports.get(match[1])
            if item is None:
                return refuse(404, 'helpdesk.not-found')
            if match[2] == 'messages':
                assert set(body) == {'client_token', 'body', 'file_ids'} and item['status'] != 'CLOSED'
                fail, self.fail_message = self.fail_message, None
                if fail == 'drop':
                    return route.abort()
                if body['client_token'] not in self.replies:
                    if any(f not in self.files for f in body['file_ids']):
                        return refuse(404, 'helpdesk.not-found')
                    if self.used() & set(body['file_ids']):
                        return refuse(409, 'helpdesk.conflict')
                    assert all(self.files[f]['state'] == 'READY' for f in body['file_ids'])
                    item['messages'].append(dict(id=str(uuid.uuid4()), author='OWNER', body=body['body'],
                                                 created_at=AT, files=body['file_ids']))
                    item['status'] = 'WAITING_SUPPORT'
                    self.replies[body['client_token']] = item['id']
                if fail == 'lose':
                    return route.abort()
                return route.fulfill(status=201, json=self.report(item))
            assert not body
            if match[2] == 'read' and self.fail_reads:
                return route.abort()
            if match[2] == 'close':
                item['status'] = 'CLOSED'
            item['unread'] = False
            return route.fulfill(json=self.report(item))
        if url.path == '/v1/helpdesk/files':
            assert set(body) == {'client_token', 'kind', 'bytes', 'sha256'}, set(body)
            assert re.fullmatch('[0-9a-f]{64}', body['sha256'])
            assert 0 < body['bytes'] <= (3 if body['kind'] == 'PICTURE' else 20) * MIB
            item = next((f for f in self.files.values() if f['token'] == body['client_token']), None)
            if item is None:
                item = dict(id=str(uuid.uuid4()), token=body['client_token'], kind=body['kind'],
                            bytes=body['bytes'], sha256=body['sha256'], parts={}, state='RESERVED', polls=0, cap=None)
                self.files[item['id']] = item
            assert (item['bytes'], item['sha256'], item['kind']) == (body['bytes'], body['sha256'], body['kind'])
            item['cap'] = secrets.token_hex(8)
            return route.fulfill(status=201, json=self.upload(item))
        match = re.fullmatch(r'/v1/helpdesk/files/([^/]+)/(complete|status|link)', url.path)
        assert match and not body, (url.path, body)
        item = self.files[match[1]]
        if match[2] == 'complete':
            if len(item['parts']) != -(-item['bytes'] // MIB):
                return refuse(409, 'helpdesk.conflict')
            item['state'] = 'UPLOADED'
            return route.fulfill(status=202, json=self.file(item))
        if match[2] == 'status':
            item['polls'] += 1
            data = self.content(item)
            assert hashlib.sha256(data).hexdigest() == item['sha256']
            if item['polls'] > 1:
                item['state'] = 'REFUSED' if b'refuse-me' in data else 'READY'
            return route.fulfill(json=self.file(item))
        if item['state'] != 'READY':
            return refuse(404, 'helpdesk.not-found')
        return route.fulfill(json=dict(url=f'/v1/helpdesk/content/{item["id"]}?expires=4102444800&token=link',
                                       expires_at=LATER))


def png(width, height, noise=False):
    """A small PNG writer: a plain colour, or noise that JPEG cannot shrink."""
    def chunk(kind, data):
        return struct.pack('>I', len(data)) + kind + data + struct.pack('>I', zlib.crc32(kind + data))
    rows = random.Random(1)
    raw = b''.join(b'\0' + (rows.randbytes(width * 3) if noise else b'\x20\x60\xa0' * width) for _ in range(height))
    return (b'\x89PNG\r\n\x1a\n' + chunk(b'IHDR', struct.pack('>IIBBBBB', width, height, 8, 2, 0, 0, 0))
            + chunk(b'IDAT', zlib.compress(raw, 1)) + chunk(b'IEND', b''))


def mp4(size, marker=b''):
    head = b'\0\0\0\x18ftypisom' + marker
    return head + random.Random(2).randbytes(size - len(head))


def jpeg_size(data):
    position = 2
    while position < len(data):
        marker, length = data[position + 1], struct.unpack('>H', data[position + 2:position + 4])[0]
        if 0xC0 <= marker <= 0xC3:
            height, width = struct.unpack('>HH', data[position + 5:position + 9])
            return width, height
        position += 2 + length
    raise AssertionError('no frame')


def fits(page, widths=(320, 360, 390, 768, 1440)):
    """No sideways scroll, controls of 44 px or more and no gray fill."""
    before = page.viewport_size
    for width in widths:
        page.set_viewport_size(dict(width=width, height=900))
        assert page.evaluate('document.documentElement.scrollWidth <= innerWidth'), width
        wide = page.evaluate("""() => [...document.querySelectorAll('.ch *')]
            .filter(e => e.offsetParent && ['auto', 'scroll', 'hidden'].includes(getComputedStyle(e).overflowX)
                && !e.matches('input, textarea, .ch-sr, .ch-subject strong, .ch-preview, .ch-name, .ch-flag span')
                && e.scrollWidth > e.clientWidth + 1).map(e => e.id || e.className)""")
        assert not wide, (width, wide)
        small = page.evaluate("""() => [...document.querySelectorAll('.ch :is(button, input, textarea, a)')]
            .filter(e => e.offsetParent).map(e => [e.id || e.textContent, e.getBoundingClientRect()])
            .filter(([, box]) => box.height < 44 || box.width < 44).map(([name, box]) => [name, box.width, box.height])""")
        assert not small, (width, small)
    gray = page.evaluate("""() => [...document.querySelectorAll('.ch, .ch *')]
        .map(e => [e.tagName + '.' + e.className, getComputedStyle(e).backgroundColor])
        .filter(([, color]) => !['rgba(0, 0, 0, 0)', 'rgb(255, 255, 255)', 'rgb(0, 0, 0)'].includes(color))""")
    assert not gray, gray
    page.set_viewport_size(before)


def look(page, name):
    """'conversa' or 'protocolo', from the switch."""
    page.locator(f'[data-visual={name}]').click()
    expect(page.locator('main.ch')).to_have_class(re.compile(rf'\bv-{name}\b'))
    expect(page.locator(f'[data-visual={name}]')).to_have_attribute('aria-pressed', 'true')
    assert ('visual=protocolo' in page.url) == (name == 'protocolo'), page.url


def snapshot(page, name):
    folder = os.environ.get('CHAMADOS_TEST_SCREENSHOTS')
    if folder:
        page.screenshot(path=str(pathlib.Path(folder) / name), full_page=True)


def small_jpeg(browser):
    page = browser.new_page()
    data = page.evaluate("""() => { const c = document.createElement('canvas'); c.width = 240; c.height = 320;
        const x = c.getContext('2d'); x.fillStyle = '#fff'; x.fillRect(0, 0, 240, 320); x.fillStyle = '#000';
        x.fillRect(0, 0, 240, 48); x.fillRect(24, 120, 192, 12); x.fillRect(24, 160, 128, 12); return c.toDataURL('image/jpeg'); }""")
    page.close()
    return base64.b64decode(data.split(',', 1)[1])


def run(browser, folder):
    server = Server()
    server.small = small_jpeg(browser)
    errors = []
    context = browser.new_context(service_workers='block', offline=True, viewport=dict(width=1100, height=900))
    context.route('**/*', server.handle)
    page = context.new_page()
    page.set_default_timeout(20000)
    page.on('pageerror', lambda error: errors.append(str(error)))
    page.on('console', lambda message: errors.append(message.text) if message.type == 'error'
            and 'Failed to load resource' not in message.text else None)
    at = page.locator
    expect.set_options(timeout=20000)

    def choose(category):
        at(f'#category [data-category={category}]').click()
        expect(at(f'#category [data-category={category}]')).to_have_attribute('aria-pressed', 'true')

    def back(view):
        """The back button shows where one thing at a time is on screen."""
        page.set_viewport_size(dict(width=390, height=900))
        at(f'#{view}-view [data-back]').click()
        expect(at('#list-view')).to_be_visible()
        expect(at(f'#{view}-view')).to_be_hidden()
        page.set_viewport_size(dict(width=1100, height=900))

    old = server.add('Preço errado no posto', 'RESOLVED', 'PRICES')
    server.add('Cobrança que não reconheço', 'CLOSED', 'PAYMENT', body=MARKUP)
    server.add('Conta sem acesso', 'WAITING_SUPPORT', 'ACCOUNT')
    page.goto(ORIGIN + '/chamados/')
    expect(at('#auth')).to_be_visible()
    expect(at('#member')).to_be_hidden()
    expect(at('#code-form')).to_be_visible()
    # Conversa unless the address says otherwise; the switch comes after signing in.
    expect(at('main.ch')).to_have_class(re.compile(r'\bv-conversa\b'))
    expect(at('#visual')).to_be_hidden()
    expect(at('#key-form')).to_be_hidden()
    fits(page)
    snapshot(page, 'entrada-conversa.png')
    at('#key-toggle').click()
    expect(at('#key-toggle')).to_have_attribute('aria-expanded', 'true')
    expect(at('#key')).to_be_focused()
    fits(page)
    page.goto(ORIGIN + '/chamados/?visual=protocolo')
    expect(at('main.ch')).to_have_class(re.compile(r'\bv-protocolo\b'))
    expect(at('#key-form')).to_be_visible()
    expect(at('#key-toggle')).to_be_hidden()
    at('#code').fill('k7qm-4')
    assert at('#code-cells span').all_inner_texts()[:6] == ['K', '7', 'Q', 'M', '4', '']
    fits(page)
    snapshot(page, 'entrada-protocolo.png')
    # More than the boxes hold shows in the field itself.
    at('#code').fill('ABCD23456')
    expect(at('#code-cells')).to_be_hidden()
    page.goto(ORIGIN + '/chamados/')

    # A code that cannot exist is refused here, a wrong one by the server.
    at('#code').fill('ABC')
    at('#code').press('Enter')
    expect(at('#code-error')).to_contain_text('8 caracteres')
    assert not server.calls
    at('#code').fill('ZZZZ-9999')
    at('#code').press('Enter')
    expect(at('#page-status')).to_contain_text('já usado ou vencido')
    assert server.calls[-1][1] == {'code': 'ZZZZ9999'}
    # The reason stays inside the card, off its borders.
    page.set_viewport_size(dict(width=390, height=900))
    card, note = at('.ch-signin').bounding_box(), at('#page-status').bounding_box()
    assert note['x'] - card['x'] >= 12 and card['x'] + card['width'] - note['x'] - note['width'] >= 12, (card, note)
    page.set_viewport_size(dict(width=1100, height=900))

    code = server.code('Ana Exemplo')
    at('#code').fill(f' {code[:4].lower()} {code[4:].lower()} ')
    at('#code').press('Enter')
    expect(at('#member')).to_be_visible()
    expect(at('#auth')).to_be_hidden()
    expect(at('#member-name')).to_have_text('Ana Exemplo')
    expect(at('#member')).to_contain_text('saia agora')
    expect(at('#code')).to_have_value('')
    expect(at('#visual')).to_be_visible()
    expect(at('#reports li')).to_have_count(2)
    expect(at('#open-count')).to_contain_text('1 de 3')
    at('#more').click()
    expect(at('#reports li')).to_have_count(3)
    expect(at('#more')).to_be_hidden()
    # Who wrote last and how it starts, when the server says it.
    expect(at('#reports li').first.locator('.ch-preview')).to_have_text('Suporte: Primeira mensagem')
    server.reports[old]['bare'] = True
    at('#refresh').click()
    at('#more').click()
    expect(at('#reports li', has_text='Preço errado').locator('.ch-preview')).to_have_text('Preços')
    del server.reports[old]['bare']
    at('#refresh').click()
    expect(at('#reports li')).to_have_count(2)
    at('#more').click()
    expect(at('#reports li')).to_have_count(3)
    expect(at('.ch-empty')).to_be_visible()
    fits(page)
    snapshot(page, 'lista-conversa.png')
    look(page, 'protocolo')
    expect(at('#list-title')).to_contain_text('Seus protocolos')
    expect(at('#reports li', has_text='Preço errado').locator('.ch-num')).to_have_text('#1')
    expect(at('#reports li', has_text='Preço errado').locator('.ch-open')).to_be_visible()
    expect(at('.ch-empty')).to_be_hidden()
    fits(page)
    snapshot(page, 'lista-protocolo.png')
    look(page, 'conversa')

    # Text from either side is shown as text.
    at('#reports button', has_text='Cobrança').click()
    expect(at('.ch-body')).to_have_text(MARKUP)
    assert page.evaluate("!document.querySelector('#messages img, #messages b')")
    expect(at('#reply-form')).to_be_hidden()
    expect(at('#close')).to_be_hidden()
    expect(at('#report-note')).to_contain_text('encerrado')
    expect(at('#reports button[aria-current=true]')).to_contain_text('Cobrança')
    back('report')

    # A new report with a picture and a recording.
    at('#new').click()
    at('#create-form button[type=submit]').click()
    expect(at('#category-error')).not_to_be_empty()
    expect(at('#subject-error')).not_to_be_empty()
    expect(at('#body-error')).not_to_be_empty()
    expect(at('#category')).to_be_focused()
    choose('APP_ERROR')
    expect(at('#category-error')).to_be_empty()
    at('#subject').fill('  O app   fecha sozinho ')
    at('#body').fill('Fecha quando abro o mapa.\nDesde ontem.')

    at('#create-files').set_input_files(files=[
        dict(name='nota.pdf', mimeType='application/pdf', buffer=b'%PDF-1.7'),
        dict(name='video.webm', mimeType='video/webm', buffer=b'webm')])
    expect(at('#create-files-error')).to_contain_text('nota.pdf')
    expect(at('#create-files-error')).to_contain_text('MP4')
    expect(at('#create-file-list li')).to_have_count(0)
    at('#create-files').set_input_files(files=[dict(name='x.png', mimeType='image/png', buffer=b'not an image')])
    expect(at('#create-files-error')).to_contain_text('não abre essa imagem')

    large = folder / 'foto.png'
    large.write_bytes(png(3600, 3600, noise=True))
    recording = mp4(2 * MIB + 4096)
    video = folder / 'tela.mp4'
    video.write_bytes(recording)
    at('#create-files').set_input_files([large, video])
    expect(at('#create-file-list li')).to_have_count(2)
    expect(at('#create-file-list canvas')).to_have_count(1)
    assert not server.files, 'nothing leaves the computer before sending'
    fits(page)
    snapshot(page, 'novo-conversa.png')
    # Changing the view keeps what was typed and chosen: the same elements.
    page.evaluate("window.kept = [document.querySelector('#body'), document.querySelector('#create-file-list canvas')]")
    look(page, 'protocolo')
    expect(at('#subject')).to_have_value('  O app   fecha sozinho ')
    expect(at('#body')).to_have_value('Fecha quando abro o mapa.\nDesde ontem.')
    expect(at('#category [data-category=APP_ERROR]')).to_have_attribute('aria-pressed', 'true')
    expect(at('#create-file-list li')).to_have_count(2)
    expect(at('#body-count')).to_have_text('38 de 4000 caracteres.')
    fits(page)
    snapshot(page, 'novo-protocolo.png')
    look(page, 'conversa')
    assert page.evaluate("window.kept[0] === document.querySelector('#body') && window.kept[1].isConnected")
    expect(at('#create-file-list li')).to_have_count(2)

    # One part is refused for a moment, another one for good: sending again
    # resumes instead of starting over.
    server.fail_part = ('RECORDING', 1, 400)
    at('#create-form button[type=submit]').click()
    expect(at('#create-status')).to_have_attribute('data-error', '')
    assert not server.creations
    reserved = [body for path, body in server.calls if path == '/v1/helpdesk/files']
    recording_file = next(f for f in server.files.values() if f['kind'] == 'RECORDING')
    assert list(recording_file['parts']) == [0]
    sent_before = len(server.puts)
    server.fail_part = ('RECORDING', 2, 503)
    at('#create-form button[type=submit]').click()
    expect(at('#report-view')).to_be_visible()
    assert [index for file, index in server.puts[sent_before:] if file == recording_file['id']] == [1, 2, 2]
    again = [body for path, body in server.calls if path == '/v1/helpdesk/files']
    assert len(server.files) == 2 and {b['client_token'] for b in again} == {b['client_token'] for b in reserved}
    assert server.content(recording_file) == recording

    picture = next(f for f in server.files.values() if f['kind'] == 'PICTURE')
    data = server.content(picture)
    assert data[:3] == b'\xff\xd8\xff' and len(data) <= 3 * MIB
    width, height = jpeg_size(data)
    assert width * height <= 12_000_000 and abs(width - height) <= 1
    created = next(body for path, body in server.calls if path == '/v1/helpdesk/reports')
    assert created['subject'] == 'O app fecha sozinho' and created['category'] == 'APP_ERROR'
    assert created['file_ids'] == [picture['id'], recording_file['id']]
    expect(at('#report-title')).to_contain_text('O app fecha sozinho')
    expect(at('#report-title')).to_be_focused()
    expect(at('#reply-status')).to_contain_text('Chamado aberto')
    expect(at('.ch-attached li')).to_have_count(2)

    # The list beside the conversation shows what was just opened.
    expect(at('#reports li').first).to_contain_text('O app fecha sozinho')
    expect(at('#reports button[aria-current=true]')).to_contain_text('O app fecha sozinho')
    # The picture has a small copy; a recording has a black tile.
    expect(at('.ch-attached .ch-shot img')).to_have_count(1)
    expect(at('.ch-attached .ch-rec')).to_have_count(1)
    assert server.thumbs == [picture['id']], server.thumbs

    # Attachments open through the link route, from this origin.
    at('button[aria-label^="Ver foto"]').click()
    expect(at('#viewer')).to_be_visible()
    expect(at('.ch-media img')).to_have_attribute('src', re.compile(r'^/v1/helpdesk/content/' + picture['id']))
    expect(at('.ch-media img')).to_have_js_property('naturalWidth', width)
    fits(page)
    snapshot(page, 'anexo.png')
    at('#viewer-close').click()
    expect(at('#viewer')).to_be_hidden()
    expect(at('.ch-media img')).to_have_count(0)
    at('button[aria-label^="Ver gravação"]').click()
    expect(at('#viewer-status')).to_contain_text('não reproduz este vídeo')
    page.keyboard.press('Escape')
    expect(at('#viewer')).to_be_hidden()
    expect(at('.ch video[src]')).to_have_count(0)
    fits(page)
    snapshot(page, 'chamado-conversa.png')
    # Another conversation and back: nothing already drawn is asked for again.
    at('#reports button', has_text='Conta sem acesso').click()
    expect(at('.ch-attached li')).to_have_count(0)
    at('#reports button', has_text='O app fecha sozinho').click()
    expect(at('.ch-attached .ch-shot img')).to_have_count(1)
    assert server.thumbs == [picture['id']], server.thumbs

    # The protocol: its number, the three steps and the same words.
    at('#reply').fill('Rascunho que atravessa a troca')
    at('#reply-files').set_input_files(files=[dict(name='troca.mp4', mimeType='video/mp4', buffer=mp4(3000))])
    expect(at('#reply-file-list li')).to_have_count(1)
    look(page, 'protocolo')
    expect(at('#report-protocol')).to_have_text(re.compile(r'^#\d+$'))
    expect(at('#report-meta')).to_contain_text('Aguardando o suporte')
    expect(at('#steps li')).to_have_count(3)
    expect(at('#steps [aria-current=step] strong')).to_have_text('Em análise')
    expect(at('.ch-time')).to_be_visible()
    expect(at('.ch-stamp')).to_be_hidden()
    expect(at('#reply')).to_have_value('Rascunho que atravessa a troca')
    expect(at('#reply-file-list li')).to_have_count(1)
    assert page.evaluate("document.querySelector('#closer').previousElementSibling.className === 'ch-foot'")
    fits(page)
    snapshot(page, 'chamado-protocolo.png')
    look(page, 'conversa')
    expect(at('#reply')).to_have_value('Rascunho que atravessa a troca')
    expect(at('#reply-file-list li')).to_have_count(1)
    at('#reply-file-list button').click()
    at('#reply').fill('')

    # A refused recording is explained; without it the answer is sent.
    at('#reply').fill('Segue outra gravação.')
    at('#reply-files').set_input_files(files=[dict(name='ruim.mp4', mimeType='video/mp4', buffer=mp4(5000, b'refuse-me'))])
    expect(at('#reply-file-list li')).to_have_count(1)
    at('#reply-form button[type=submit]').click()
    expect(at('#reply-status')).to_contain_text('recusado')
    expect(at('#reply-file-list')).to_contain_text('Recusado')
    shown(page, at('#reply-file-list .ch-note'))
    expect(at('#reply')).to_have_value('Segue outra gravação.')
    assert not any(path.endswith('/messages') for path, _ in server.calls)
    at('#reply-file-list button').click()
    at('#reply-form button[type=submit]').click()
    expect(at('#reply-status')).to_have_text('Mensagem enviada.')
    expect(at('.ch-message')).to_have_count(2)
    expect(at('#reply')).to_have_value('')

    def reply_with_file(text, name, size):
        at('#reply').fill(text)
        at('#reply-files').set_input_files(files=[dict(name=name, mimeType='video/mp4', buffer=mp4(size))])
        expect(at('#reply-file-list li')).to_have_count(1)

    def send_reply():
        at('#reply-form button[type=submit]').click()

    # A reply is stored but its answer never arrives. The corrected text cannot
    # reuse the files: the page shows what arrived, and sends them again.
    reply_with_file('Com anexo.', 'b.mp4', 6000)
    server.fail_message = 'lose'
    send_reply()
    expect(at('#reply-status')).to_have_attribute('data-error', '')
    at('#reply').fill('Com anexo, corrigido.')
    send_reply()
    expect(at('#reply-status')).to_contain_text('os anexos vão outra vez')
    expect(at('.ch-message')).to_have_count(3)
    expect(at('#reply')).to_have_value('Com anexo, corrigido.')
    expect(at('#reply-file-list li')).to_have_count(1)
    send_reply()
    expect(at('#reply-status')).to_have_text('Mensagem enviada.')
    expect(at('.ch-message')).to_have_count(4)

    # A day later the server no longer has an unsent file.
    reply_with_file('No dia seguinte.', 'c.mp4', 7000)
    server.fail_message = 'drop'
    send_reply()
    expect(at('#reply-status')).to_have_attribute('data-error', '')
    server.expire_unused()
    send_reply()
    expect(at('#reply-status')).to_contain_text('os anexos vão outra vez')
    send_reply()
    expect(at('#reply-status')).to_have_text('Mensagem enviada.')
    expect(at('.ch-message')).to_have_count(5)
    # Two of the report, and one for each of the three replies with a file.
    expect(at('.ch-attached li')).to_have_count(5)

    # Closing asks first.
    at('#close').click()
    at('#close-no').click()
    assert not any(path.endswith('/close') for path, _ in server.calls)
    at('#close').click()
    at('#close-yes').click()
    expect(at('#reply-status')).to_have_text('Chamado encerrado.')
    expect(at('#reply-form')).to_be_hidden()
    expect(at('#close')).to_be_hidden()

    # The reports are off: no new report is offered, the reason is said and the list can be asked again.
    server.off = True
    at('#refresh').click()
    expect(at('#list-status')).to_contain_text('fora do ar')
    expect(at('#new')).to_be_hidden()
    expect(at('#new-here')).to_be_hidden()
    expect(at('#retry')).to_be_visible()
    server.off = False
    at('#retry').click()
    expect(at('#new')).to_be_visible()
    expect(at('#retry')).to_be_hidden()

    # Three waiting reports: no fourth.
    server.add('Mais um', 'WAITING_USER')
    server.add('E outro', 'WAITING_USER')
    at('#refresh').click()
    expect(at('#open-count')).to_contain_text('3 de 3')
    expect(at('#new')).to_be_hidden()
    expect(at('#new-here')).to_be_hidden()
    server.reports[old]['status'] = 'CLOSED'
    for item in server.reports.values():
        item['status'] = 'CLOSED'
    at('#refresh').click()
    expect(at('#new')).to_be_visible()

    # The same for a new report.
    at('#new').click()
    choose('MAP')
    at('#subject').fill('Anexo vencido')
    at('#body').fill('Texto')
    at('#create-files').set_input_files(files=[dict(name='d.mp4', mimeType='video/mp4', buffer=mp4(8000))])
    expect(at('#create-file-list li')).to_have_count(1)
    server.fail_message = 'drop'
    at('#create-form button[type=submit]').click()
    expect(at('#create-status')).to_have_attribute('data-error', '')
    server.expire_unused()
    at('#create-form button[type=submit]').click()
    expect(at('#create-status')).to_contain_text('os anexos vão outra vez')
    expect(at('#subject')).to_have_value('Anexo vencido')
    at('#create-form button[type=submit]').click()
    expect(at('#report-title')).to_contain_text('Anexo vencido')
    expect(at('.ch-attached li')).to_have_count(1)
    back('report')

    def sign_in_with_code(name):
        at('#code').fill(server.code(name))
        at('#code').press('Enter')
        expect(at('#member-name')).to_have_text(name)

    def write_and_expire():
        at('#new').click()
        choose('MAP')
        at('#subject').fill('Rascunho guardado')
        at('#body').fill('Texto em andamento')
        server.expired = True
        at('#create-form button[type=submit]').click()
        expect(at('#auth')).to_be_visible()
        expect(at('#member')).to_be_hidden()
        expect(at('#page-status')).to_contain_text('Sua sessão terminou')
        expect(at('#reports li')).to_have_count(0)
        expect(at('#messages li')).to_have_count(0)
        expect(at('#create-status')).to_be_empty()
        server.expired = False

    # A code session that ends keeps nothing, even for the same public name:
    # names repeat, so the next code may be another person's.
    write_and_expire()
    expect(at('#page-status')).to_contain_text('foi apagado')
    sign_in_with_code('Ana Exemplo')
    at('#new').click()
    expect(at('#subject')).to_have_value('')
    expect(at('#create-status')).to_be_empty()
    back('create')

    # Signing out in the middle of a send: nothing more leaves the page.
    at('#new').click()
    choose('OTHER')
    at('#subject').fill('Saindo no meio')
    at('#body').fill('Texto')
    at('#create-files').set_input_files(files=[dict(name='a.mp4', mimeType='video/mp4', buffer=mp4(4000))])
    expect(at('#create-file-list li')).to_have_count(1)
    at('#create-form button[type=submit]').click()
    expect(at('#create-status')).to_contain_text('processamento')
    with page.expect_request('**/helpdesk/web-sessions/end'):
        at('#logout').click()
    expect(at('#auth')).to_be_visible()
    calls = len(server.calls)
    sign_in_with_code('Outra Pessoa')
    page.wait_for_timeout(3000)
    later = [path for path, _ in server.calls[calls:]]
    assert set(later) <= {'/v1/helpdesk/web-sessions', '/v1/helpdesk/reports/list'}, later
    at('#new').click()
    expect(at('#create-file-list li')).to_have_count(0)
    expect(at('#subject')).to_have_value('')
    back('create')
    at('#logout').click()

    # The key says who came back: the same account finds its text, a code does not.
    sign_in_with_key(page)
    with page.expect_response('**/pauta/logout'):
        write_and_expire()
    # The refused sign-out changes nothing about what the person was told.
    page.wait_for_timeout(500)
    expect(at('#page-status')).to_contain_text('fica nesta página')
    sign_in_with_key(page)
    at('#new').click()
    expect(at('#subject')).to_have_value('Rascunho guardado')
    expect(at('#category [data-category=MAP]')).to_have_attribute('aria-pressed', 'true')
    back('create')
    write_and_expire()
    sign_in_with_code('Outra Pessoa')
    at('#new').click()
    expect(at('#subject')).to_have_value('')
    expect(at('#body')).to_have_value('')

    # Signing out ends the computer session and empties the page.
    ended = server.ended.count('code')
    at('#subject').fill('Não deve ficar')
    with page.expect_request('**/helpdesk/web-sessions/end'):
        at('#logout').click()
    expect(at('#auth')).to_be_visible()
    expect(at('#subject')).to_have_value('')
    expect(at('#member-name')).to_be_empty()
    assert server.ended.count('code') == ended + 1

    # The account key, and leaving the page.
    sign_in_with_key(page)
    expect(at('#key')).to_have_value('')
    expect(at('#reports li')).to_have_count(2)
    with page.expect_request('**/pauta/logout'):
        page.evaluate("window.dispatchEvent(new PageTransitionEvent('pagehide', {persisted:true}))")
    expect(at('#auth')).to_be_visible()
    expect(at('#reports li')).to_have_count(0)
    assert not any(path == '/v1/accounts/sessions/revoke' for path, _ in server.calls)
    assert page.evaluate('localStorage.length + sessionStorage.length') == 0
    assert not context.cookies()
    assert page.title().startswith('Ajuda e chamados')
    assert not errors, errors
    context.close()

    # Without scripts the page explains itself and offers no field to fill in.
    context = browser.new_context(java_script_enabled=False, service_workers='block', offline=True)
    context.route('**/*', server.handle)
    page = context.new_page()
    page.goto(ORIGIN + '/chamados/')
    expect(page.locator('h1')).to_be_visible()
    expect(page.locator('#auth')).to_be_hidden()
    context.close()


def sign_in_with_key(page):
    if page.locator('#key-form').is_hidden():
        page.locator('#key-toggle').click()
    page.locator('#key').fill(' '.join(KEY[i:i + 4] for i in range(0, 32, 4)))
    page.locator('#key').press('Enter')
    expect(page.locator('#member-name')).to_have_text('Ana Exemplo')


def signed_in(browser, server, query='', clock=False):
    context = browser.new_context(service_workers='block', offline=True, viewport=dict(width=1100, height=900))
    context.route('**/*', server.handle)
    page = context.new_page()
    page.set_default_timeout(20000)
    errors = []
    page.on('pageerror', lambda error: errors.append(str(error)))
    page.on('console', lambda message: errors.append(message.text) if message.type == 'error'
            and 'Failed to load resource' not in message.text else None)
    if clock:
        page.clock.install()
    page.goto(ORIGIN + '/chamados/' + query)
    page.locator('#code').fill(server.code('Ana Exemplo'))
    page.locator('#code').press('Enter')
    expect(page.locator('#member-name')).to_have_text('Ana Exemplo')
    return context, page, errors


def until(page, condition):
    for _ in range(100):
        if condition():
            return
        page.wait_for_timeout(50)
    raise AssertionError('not reached')


def shown(page, target):
    """In the window and under nothing, with no scrolling by the person."""
    until(page, lambda: target.evaluate("""e => { const b = e.getBoundingClientRect(), x = b.left + Math.min(b.width / 2, 24);
        return b.height > 0 && [b.top + 2, b.bottom - 2].every(y => e.contains(document.elementFromPoint(x, y))); }"""))


def new_report(page):
    page.locator('#new').click()
    page.locator('#category [data-category=MAP]').click()
    page.locator('#subject').fill('Mais um problema')
    page.locator('#body').fill('Texto')


def attaching(browser):
    """What was chosen, and why something was not taken, shows with no scrolling."""
    clips = [dict(name=f'{i}.mp4', mimeType='video/mp4', buffer=mp4(3000)) for i in range(6)]
    for width, height in ((1280, 900), (1366, 768), (1920, 1080), (390, 800)):
        for query in ('', '?visual=protocolo'):
            for form in ('create', 'reply'):
                where = (width, height, query, form)
                server = Server()
                server.add('Uma conversa', 'WAITING_SUPPORT')
                context, page, errors = signed_in(browser, server, query)
                page.set_viewport_size(dict(width=width, height=height))
                at = page.locator
                at('#new' if form == 'create' else '#reports button').click()
                row = at(f'#{form}-file-list li')

                def choose(files):
                    # The person has the button on screen when they use it.
                    at(f'#{form}-files').scroll_into_view_if_needed()
                    at(f'#{form}-files').set_input_files(files=files)

                try:
                    choose(clips[:1])
                    for part in ('.ch-shot', '.ch-name', 'button'):
                        shown(page, row.locator(part))
                    choose(clips[1:])
                    expect(row).to_have_count(5)
                    shown(page, at(f'#{form}-files-error'))
                    # One line of five, or five short lines: all of them.
                    if width < 700 or not query:
                        for index in range(5):
                            shown(page, row.nth(index).locator('button'))
                    else:
                        shown(page, row.last.locator('button'))
                    expect(at(f'#{form}-files')).to_be_disabled()
                    row.first.locator('button').click()
                    expect(at(f'#{form}-files')).to_be_enabled()
                except AssertionError as error:
                    raise AssertionError(f'{where}: {error}') from error
                assert not errors, (where, errors)
                context.close()

    # A file the server refuses is pointed out where it is, with the reason.
    server = Server()
    context, page, errors = signed_in(browser, server)
    page.set_viewport_size(dict(width=1366, height=768))
    at = page.locator
    new_report(page)
    at('#create-files').set_input_files(files=[dict(name='ruim.mp4', mimeType='video/mp4', buffer=mp4(5000, b'refuse-me'))])
    expect(at('#create-file-list li')).to_have_count(1)
    at('#create-form button[type=submit]').click()
    expect(at('#create-status')).to_contain_text('recusado')
    shown(page, at('#create-file-list .ch-note'))
    shown(page, at('#create-status'))
    assert not errors, errors
    context.close()


def crowded(browser):
    """A tall reply area never scrolls the card around the report: on a phone the page scrolls, side by side the pane does."""
    clips = [dict(name=f'{i}.mp4', mimeType='video/mp4', buffer=mp4(3000)) for i in range(5)]
    for width, height in ((360, 640), (360, 740), (961, 600), (1024, 768)):
        server = Server()
        server.add('O mapa fica em branco quando abro o aplicativo e procuro um posto perto de casa pela manhã',
                   'WAITING_SUPPORT')
        context, page, errors = signed_in(browser, server)
        page.set_viewport_size(dict(width=width, height=height))
        at = page.locator
        at('#reports button').click()
        at('#reply').fill('Com anexos.')
        at('#reply-files').set_input_files(files=clips)
        expect(at('#reply-file-list li')).to_have_count(5)
        # The answer is lost, the text is corrected: the refusal is the longest message there is.
        server.fail_message = 'lose'
        at('#reply-form button[type=submit]').click()
        expect(at('#reply-status')).to_have_attribute('data-error', '')
        at('#reply').fill('Com anexos, corrigido.')
        at('#reply-form button[type=submit]').click()
        expect(at('#reply-status')).to_contain_text('os anexos vão outra vez')
        shown(page, at('#reply-status'))
        assert page.evaluate("document.querySelector('.ch-app').scrollTop") == 0, (width, height)
        assert at('#thread').bounding_box()['height'] >= 150, (width, height)
        # Scrolling the page, as a person can, brings the way out back. Side by side there is no way back.
        ways = (at('#report-view [data-back]'), at('#logout')) if width < 960 else (at('#logout'),)
        for target in ways:
            target.evaluate("e => scrollBy({ top: e.getBoundingClientRect().top - innerHeight / 2, behavior: 'instant' })")
            shown(page, target)
        assert not errors, errors
        context.close()


def resumed(browser):
    """A send cut by the end of the session does not read as still going when the same account is back."""
    def ahead(seconds):
        return time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime(time.time() + seconds))

    for form in ('create', 'reply'):
        server = Server()
        server.expires = ahead(3600)
        server.add('Uma conversa', 'WAITING_SUPPORT')
        context, page, errors = signed_in(browser, server, clock=True)
        at = page.locator
        at('#logout').click()
        # The session ends before the 45 seconds that a part may take.
        server.expires = ahead(40)
        sign_in_with_key(page)
        opener = '#new' if form == 'create' else '#reports button'
        at(opener).click()
        if form == 'create':
            at('#category [data-category=MAP]').click()
            at('#subject').fill('Envio interrompido')
            at('#body').fill('Texto')
        else:
            at('#reply').fill('Texto')
        at(f'#{form}-files').set_input_files(files=[dict(name='a.mp4', mimeType='video/mp4', buffer=mp4(3000))])
        expect(at(f'#{form}-file-list li')).to_have_count(1)
        server.hold_parts = True
        at(f'#{form}-form button[type=submit]').click()
        until(page, lambda: server.stuck)
        expect(at(f'#{form}-status')).to_contain_text('Enviando')
        page.clock.run_for(41_000)
        expect(at('#auth')).to_be_visible()
        for route in server.stuck:
            route.abort()
        server.hold_parts, server.expires = False, ahead(3600)
        sign_in_with_key(page)
        at(opener).click()
        expect(at(f'#{form}-file-list li')).to_have_count(1)
        expect(at(f'#{form}-status')).to_be_empty()
        expect(at(f'#{form}-file-list .ch-note')).to_be_empty()
        at(f'#{form}-form button[type=submit]').click()
        expect(at('#reply-status')).to_have_text('Chamado aberto.' if form == 'create' else 'Mensagem enviada.')
        assert not errors, errors
        context.close()


def playing(browser):
    """A recording this browser cannot decode is not an address that expired."""
    server = Server()
    keys = {}
    for name in ('hevc', 'hevc-aac', 'h264'):
        keys[name] = server.stored('RECORDING', 500)
        server.files[keys[name]]['parts'] = {0: (CLIPS / f'{name}.mp4').read_bytes()}
    server.add('Gravações', files=list(keys.values()))
    context, page, errors = signed_in(browser, server)
    at = page.locator
    at('#reports button').click()

    def watch(name):
        at(f'li[data-file="{keys[name]}"] button').click()

    # Without a picture: nothing plays, or only the sound does.
    for name in ('hevc', 'hevc-aac'):
        watch(name)
        expect(at('#viewer-status')).to_have_text(
            'Este navegador não reproduz este vídeo. Abra o chamado no aplicativo ou em outro navegador.')
        expect(at('#viewer video')).to_have_count(0)
        expect(at('#viewer a')).to_have_count(0)
        at('#viewer-close').click()
    watch('h264')
    expect(at('#viewer video')).to_have_js_property('videoWidth', 64)
    expect(at('#viewer-status')).to_be_empty()
    at('#viewer-close').click()
    server.refused.update(keys.values())
    for name in ('hevc', 'h264'):
        watch(name)
        expect(at('#viewer-status')).to_contain_text('O endereço vale 5 minutos')
        expect(at('#viewer video')).to_have_count(0)
        at('#viewer-close').click()
    assert not errors, errors
    context.close()


def limit(browser):
    """A form opened at 2 of 3 and refused: the list is read again."""
    server = Server()
    server.add('Um', 'WAITING_USER')
    server.add('Dois', 'WAITING_USER')
    context, page, errors = signed_in(browser, server)
    at = page.locator
    expect(at('#open-count')).to_contain_text('2 de 3')
    new_report(page)
    server.add('Aberto no celular', 'WAITING_SUPPORT')
    at('#create-form button[type=submit]').click()
    expect(at('#create-status')).to_contain_text('máximo de chamados')
    expect(at('#open-count')).to_contain_text('3 de 3')
    expect(at('#new')).to_be_hidden()
    expect(at('#reports li').first).to_contain_text('Aberto no celular')
    expect(at('#subject')).to_have_value('Mais um problema')
    assert not errors, errors
    context.close()


def answered(browser):
    """What was said about the last send does not stay under an answer."""
    server = Server()
    server.expires = time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime(time.time() + 3600))
    context, page, errors = signed_in(browser, server, clock=True)
    at = page.locator
    new_report(page)
    at('#create-form button[type=submit]').click()
    expect(at('#reply-status')).to_have_text('Chamado aberto.')
    report = next(iter(server.reports))

    def read():
        reads = server.reads()
        page.clock.run_for(31_000)
        until(page, lambda: server.reads() > reads)
        page.wait_for_timeout(250)

    read()
    expect(at('#reply-status')).to_have_text('Chamado aberto.')
    server.say(report, 'Pode mandar uma foto?')
    read()
    expect(at('.ch-message')).to_have_count(2)
    expect(at('#reply-status')).to_be_empty()
    assert not errors, errors
    context.close()


def pictures(browser):
    """Small pictures: on screen or about to be, two at a time, silent when they fail."""
    server = Server()
    server.small = small_jpeg(browser)
    five = [server.stored() for _ in range(5)]
    server.add('Cinco fotos', files=five)
    context, page, errors = signed_in(browser, server)
    at = page.locator
    server.hold = True
    at('#reports button').click()
    until(page, lambda: len(server.held) == 2)
    page.wait_for_timeout(400)
    assert len(server.held) == 2, 'two at a time'
    server.hold = False
    for route in server.held:
        route.fulfill(status=200, body=server.small, content_type='image/jpeg')
    expect(at('.ch-attached img')).to_have_count(5)
    assert sorted(server.thumbs) == sorted(five)
    context.close()

    server = Server()
    server.small = small_jpeg(browser)
    many = [server.stored() for _ in range(30)]
    report = server.add('Muitas fotos', files=[many[0]])
    for index, key in enumerate(many[1:], 1):
        server.say(report, f'Mensagem {index}', files=[key])
    server.broken.add(many[-1])
    absent = server.stored()
    server.files[absent]['no_thumbnail'] = True
    server.say(report, 'Sem miniatura', files=[absent, server.stored('RECORDING', 24_000)])
    context, page, errors = signed_in(browser, server)
    at = page.locator
    at('#reports button').click()
    # The conversation opens at its end, so the first pictures are far away.
    until(page, lambda: many[-1] in server.thumbs and many[-2] in server.thumbs)
    page.wait_for_timeout(600)
    assert many[0] not in server.thumbs and len(server.thumbs) < 20, len(server.thumbs)
    # Failed or absent: a tile with kind and size, and no error line anywhere.
    for key in (many[-1], absent):
        tile = at(f'li[data-file="{key}"]')
        expect(tile.locator('.ch-shot')).to_contain_text('Foto')
        expect(tile.locator('.ch-shot')).to_contain_text('300 KB')
        expect(tile.locator('img')).to_have_count(0)
    expect(at('.ch [role=status][data-error]')).to_have_count(0)
    assert absent not in server.thumbs
    expect(at('.ch-rec .ch-dur')).to_have_text('0:24')
    at('#thread').evaluate('box => box.scrollTop = 0')
    until(page, lambda: many[0] in server.thumbs)
    expect(at(f'li[data-file="{many[0]}"] img')).to_have_count(1)
    assert len(server.thumbs) == len(set(server.thumbs)), 'none twice'
    assert not errors, errors
    context.close()


def refreshing(browser):
    """An open report is read again, without disturbing whoever is writing."""
    server = Server()
    server.small = small_jpeg(browser)
    server.expires = time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime(time.time() + 3600))
    picture = server.stored()
    server.add('Outro assunto qualquer', 'WAITING_SUPPORT')
    report = server.add('Mapa em branco', 'WAITING_SUPPORT', files=[picture], author='OWNER')
    for index in range(14):
        server.say(report, f'Detalhe {index}: ' + 'o mapa continua em branco. ' * 4, 'OWNER')
    context, page, errors = signed_in(browser, server, clock=True)
    at = page.locator

    def tick(seconds):
        page.clock.run_for(seconds * 1000)
        page.wait_for_timeout(250)

    def box():
        return page.evaluate("(t => [t.scrollTop, t.scrollHeight - t.scrollTop - t.clientHeight])(document.querySelector('#thread'))")

    at('#reports button', has_text='Mapa em branco').click()
    expect(at('.ch-message')).to_have_count(15)
    assert box()[1] < 2, 'a conversation opens at its end'
    at('#thread').evaluate('t => t.scrollTop = 0')
    expect(at(f'li[data-file="{picture}"] img')).to_have_count(1)
    page.evaluate("window.kept = [document.querySelector('.ch-message'), document.querySelector('.ch-attached img')]")
    at('#reply').fill('Ainda escrevendo')
    at('#reply-files').set_input_files(files=[dict(name='x.mp4', mimeType='video/mp4', buffer=mp4(3000))])
    expect(at('#reply-file-list li')).to_have_count(1)
    at('#reply').focus()

    # Not before 30 seconds; then what arrived appears where nothing else moves.
    assert server.reads() == 1
    tick(25)
    assert server.reads() == 1
    server.say(report, 'Atualize o aplicativo, por favor.')
    server.reports[report]['status'] = 'WAITING_USER'
    tick(6)
    expect(at('.ch-message')).to_have_count(16)
    assert server.reads() == 2
    expect(at('#reply')).to_have_value('Ainda escrevendo')
    expect(at('#reply')).to_be_focused()
    expect(at('#reply-file-list li')).to_have_count(1)
    expect(at('#report-meta')).to_contain_text('Aguardando você')
    expect(at('#reports button[aria-current=true] .ch-preview')).to_have_text('Suporte: Atualize o aplicativo, por favor.')
    assert page.evaluate("window.kept[0] === document.querySelector('.ch-message') && window.kept[1].isConnected")
    assert box()[0] == 0, 'the reader was not at the end'
    assert server.thumbs == [picture], 'no picture twice'
    # At the end it stays at the end.
    at('#thread').evaluate('t => t.scrollTop = t.scrollHeight')
    server.say(report, 'Outra resposta.')
    tick(30)
    expect(at('.ch-message')).to_have_count(17)
    assert box()[1] < 2, box()

    # Nothing is read while the tab is hidden.
    def visibility(state):
        page.evaluate("""state => { Object.defineProperty(document, 'visibilityState', { configurable: true, get: () => state });
            document.dispatchEvent(new Event('visibilitychange')); }""", state)
    reads = server.reads()
    visibility('hidden')
    tick(200)
    assert server.reads() == reads
    visibility('visible')
    tick(1)
    assert server.reads() == reads + 1

    # After a failure 60 seconds, then 120, and 30 again once it answers.
    server.fail_reads = True
    reads = server.reads()
    tick(31)
    assert server.reads() == reads + 1
    tick(55)
    assert server.reads() == reads + 1
    tick(6)
    assert server.reads() == reads + 2
    tick(115)
    assert server.reads() == reads + 2
    server.fail_reads = False
    tick(6)
    assert server.reads() == reads + 3
    tick(31)
    assert server.reads() == reads + 4
    expect(at('.ch [role=status][data-error]')).to_have_count(0)
    expect(at('#reply')).to_have_value('Ainda escrevendo')

    # Leaving the report stops it; the protocol follows the page instead.
    at('#new').click()
    reads = server.reads()
    tick(200)
    assert server.reads() == reads
    look(page, 'protocolo')
    page.locator('#create-view [data-back]').click()
    at('#reports button', has_text='Mapa em branco').click()
    expect(at('#report-view')).to_be_visible()
    expect(at('.ch-message')).to_have_count(17)
    page.evaluate("scrollTo({ top: 300, behavior: 'instant' })")
    server.say(report, 'No protocolo também.')
    tick(31)
    expect(at('.ch-message')).to_have_count(18)
    assert page.evaluate('scrollY') == 300
    page.evaluate("scrollTo({ top: document.documentElement.scrollHeight, behavior: 'instant' })")
    server.say(report, 'E no fim.')
    tick(30)
    expect(at('.ch-message')).to_have_count(19)
    assert page.evaluate('document.documentElement.scrollHeight - scrollY - innerHeight < 2')

    # Closed by support while writing: the text stays to be copied, and reading stops.
    server.reports[report]['status'] = 'CLOSED'
    tick(30)
    expect(at('#reply-status')).to_contain_text('Copie o seu texto')
    expect(at('#reply')).to_have_value('Ainda escrevendo')
    expect(at('#reply-form button[type=submit]')).to_be_hidden()
    expect(at('#close')).to_be_hidden()
    expect(at('#steps [aria-current=step] strong')).to_have_text('Encerrado')
    reads = server.reads()
    tick(200)
    assert server.reads() == reads
    at('#report-refresh').click()
    until(page, lambda: server.reads() == reads + 1)
    expect(at('#reply-status')).to_contain_text('Copie o seu texto')
    expect(at('#reply')).to_have_value('Ainda escrevendo')
    expect(at('#reply-file-list li')).to_have_count(1)
    page.locator('#report-view [data-back]').click()
    at('#reports button', has_text='Outro assunto').click()
    expect(at('.ch-message')).to_have_count(1)
    expect(at('#reply')).to_have_value('')
    page.locator('#report-view [data-back]').click()
    at('#reports button', has_text='Mapa em branco').click()
    expect(at('#reply')).to_have_value('Ainda escrevendo')
    expect(at('#reply-status')).to_contain_text('Copie o seu texto')

    # A session the server refuses ends as anywhere else.
    page.locator('#report-view [data-back]').click()
    at('#reports button', has_text='Outro assunto').click()
    expect(at('.ch-message')).to_have_count(1)
    server.expired = True
    tick(31)
    expect(at('#auth')).to_be_visible()
    expect(at('#page-status')).to_contain_text('Sua sessão terminou')
    expect(at('#messages li')).to_have_count(0)
    assert not errors, errors
    context.close()


def drafting(browser):
    """Each report keeps its own unsent answer while the page is open."""
    server = Server()
    first = server.add('Primeiro assunto', 'WAITING_USER')
    server.add('Segundo assunto', 'WAITING_USER')
    context, page, errors = signed_in(browser, server)
    at = page.locator

    def go(subject):
        at('#reports button', has_text=subject).click()
        expect(at('#report-title')).to_have_text(subject)

    def send():
        at('#reply-form button[type=submit]').click()

    go('Primeiro assunto')
    at('#reply').fill('Resposta do primeiro')
    at('#reply-files').set_input_files(files=[dict(name='um.mp4', mimeType='video/mp4', buffer=mp4(3000))])
    expect(at('#reply-file-list li')).to_have_count(1)
    go('Segundo assunto')
    expect(at('#reply')).to_have_value('')
    expect(at('#reply-file-list li')).to_have_count(0)
    at('#reply').fill('Resposta do segundo')
    go('Primeiro assunto')
    expect(at('#reply')).to_have_value('Resposta do primeiro')
    expect(at('#reply-file-list li')).to_have_count(1)

    # An answer lost on one report, another sent meanwhile: the retry is still the same send.
    server.fail_message = 'lose'
    send()
    expect(at('#reply-status')).to_have_attribute('data-error', '')
    go('Segundo assunto')
    expect(at('#reply')).to_have_value('Resposta do segundo')
    send()
    expect(at('#reply-status')).to_have_text('Mensagem enviada.')
    go('Primeiro assunto')
    expect(at('#reply')).to_have_value('Resposta do primeiro')
    expect(at('#reply-file-list li')).to_have_count(1)
    send()
    expect(at('#reply-status')).to_have_text('Mensagem enviada.')
    tokens = [body['client_token'] for path, body in server.calls if path.endswith(first + '/messages')]
    assert len(tokens) == 2 and tokens[0] == tokens[1], tokens
    assert [m['body'] for m in server.reports[first]['messages']].count('Resposta do primeiro') == 1
    go('Segundo assunto')
    go('Primeiro assunto')
    expect(at('#reply')).to_have_value('')

    # Signing out gives the drafts up.
    at('#reply').fill('Não deve ficar')
    go('Segundo assunto')
    at('#logout').click()
    at('#code').fill(server.code('Ana Exemplo'))
    at('#code').press('Enter')
    go('Primeiro assunto')
    expect(at('#reply')).to_have_value('')
    assert not errors, errors
    context.close()


def vanished(browser):
    """A report the server no longer has is said so once and not asked for again."""
    server = Server()
    server.expires = time.strftime('%Y-%m-%dT%H:%M:%SZ', time.gmtime(time.time() + 3600))
    report = server.add('Vai sumir', 'WAITING_SUPPORT')
    context, page, errors = signed_in(browser, server, clock=True)
    at = page.locator
    at('#reports button').click()
    at('#reply').fill('Texto guardado')
    del server.reports[report]
    reads = server.reads()
    page.clock.run_for(31_000)
    until(page, lambda: server.reads() > reads)
    expect(at('#reply-status')).to_contain_text('Não encontramos')
    expect(at('#reply')).to_have_value('Texto guardado')
    reads = server.reads()
    for _ in range(4):
        page.clock.run_for(130_000)
        page.wait_for_timeout(250)
    assert server.reads() == reads, server.reads() - reads
    assert not errors, errors
    context.close()


def narrow(browser):
    """One thing at a time: the confirmation has its own room, and a short conversation starts under its header."""
    server = Server()
    server.add('Já encerrado', 'CLOSED')
    report = server.add('Conversa longa', 'WAITING_USER')
    for index in range(12):
        server.say(report, f'Detalhe {index}: ' + 'o mapa continua em branco. ' * 4)
    context, page, errors = signed_in(browser, server)
    at = page.locator
    for width, height in ((390, 844), (360, 740), (900, 800)):
        page.set_viewport_size(dict(width=width, height=height))
        at('#reports button', has_text='Conversa longa').click()
        at('#close').click()
        for button in ('#close-yes', '#close-no'):
            at(button).evaluate("e => e.scrollIntoView({ block: 'center', behavior: 'instant' })")
            shown(page, at(button))
        at('#close-no').click()
        expect(at('#close-confirm')).to_be_hidden()
        at('#report-view [data-back]').click()
        at('#reports button', has_text='Já encerrado').click()
        expect(at('#report-title')).to_have_text('Já encerrado')
        gap = page.evaluate("""() => { const box = s => document.querySelector(s).getBoundingClientRect();
            return box('#thread').top - Math.max(box('#report-view .ch-title').bottom, box('#report-refresh').bottom); }""")
        assert gap < 16, (width, gap)
        at('#report-view [data-back]').click()
    assert not errors, errors
    context.close()


def offering(browser):
    """The empty pane and the list offer only what the server allows."""
    server = Server()
    server.off = True
    context, page, errors = signed_in(browser, server)
    at = page.locator
    expect(at('#retry')).to_be_visible()
    expect(at('.ch-empty')).to_be_visible()
    expect(at('#new-hint')).to_be_hidden()
    # The button stands off the lines around it.
    retry, reason, pane = (at(s).bounding_box() for s in ('#retry', '#list-status', '#list-view'))
    assert retry['y'] - reason['y'] - reason['height'] >= 8, (retry, reason)
    assert retry['x'] - pane['x'] >= 12 and pane['y'] + pane['height'] - retry['y'] - retry['height'] >= 8, (retry, pane)
    server.off = False
    at('#retry').click()
    expect(at('#new-hint')).to_be_visible()
    for subject in ('Um', 'Dois', 'Três'):
        server.add(subject, 'WAITING_USER')
    at('#refresh').click()
    expect(at('#open-count')).to_contain_text('3 de 3')
    expect(at('.ch-empty')).to_be_visible()
    expect(at('#new-hint')).to_be_hidden()
    assert not errors, errors
    context.close()


if __name__ == '__main__':
    with sync_playwright() as engine, tempfile.TemporaryDirectory() as temporary:
        browser = engine.chromium.launch(executable_path=os.environ.get('CHROME_BIN'), headless=True)
        run(browser, pathlib.Path(temporary))
        pictures(browser)
        refreshing(browser)
        for check in (attaching, crowded, resumed, playing, limit, answered, drafting, vanished, narrow, offering):
            check(browser)
        browser.close()
    print('Problem report browser checks passed (simulated API, all requests intercepted).')
