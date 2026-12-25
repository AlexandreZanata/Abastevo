"""Run after npm run build. The API is simulated by the contract's rules; every
request is intercepted, under the content policy of the site."""
import hashlib
import os
import pathlib
import random
import re
import secrets
import struct
import tempfile
import uuid
import zlib
from urllib.parse import parse_qs, urlparse

from playwright.sync_api import sync_playwright, expect

DIST = pathlib.Path(__file__).resolve().parents[1] / 'dist'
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
        self.calls, self.puts, self.ended = [], [], []
        self.codes, self.tokens = {}, {}
        self.reports, self.files, self.creations = {}, {}, {}
        self.number = 0
        self.expired = False
        self.fail_part = None
        self.replies = {}
        # The next message: 'drop' never arrives, 'lose' is stored but its answer does not come back.
        self.fail_message = None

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
        self.reports[report] = dict(
            id=report, number=self.number, category=category, subject=subject, status=status, unread=True,
            messages=[dict(id=str(uuid.uuid4()), author=author, body=body, created_at=AT, files=list(files))])
        return report

    @staticmethod
    def summary(item):
        return {key: item[key] for key in ('id', 'number', 'category', 'subject', 'status', 'unread')} | dict(
            created_at=AT, last_message_at=AT)

    def file(self, item):
        return dict(id=item['id'], kind=item['kind'], state=item['state'], bytes=item['bytes'],
                    width=0, height=0, duration_ms=0)

    def report(self, item):
        messages = [dict(m, files=[self.file(self.files[f]) for f in m['files']]) for m in item['messages']]
        return dict(report=self.summary(item), app_version='', os_version='', device_model='',
                    closed_at=None, messages=messages)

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
            assert parse_qs(url.query)['token'] == ['link']
            kind = 'image/jpeg' if item['kind'] == 'PICTURE' else 'video/mp4'
            return route.fulfill(status=200, body=self.content(item), content_type=kind)
        part = re.fullmatch(r'/v1/helpdesk/files/([^/]+)/parts/(\d+)', url.path)
        if part:
            assert request.method == 'PUT' and 'cookie' not in request.all_headers()
            assert request.headers['content-type'] == 'application/octet-stream'
            item, index = self.files[part[1]], int(part[2])
            assert parse_qs(url.query)['token'] == [item['cap']]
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
                session=dict(SESSION, account_id=account, access_expires_at=LATER, refresh_token='unused',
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
            return route.fulfill(status=201, json=dict(helpdesk_token=token, expires_at=LATER, public_name=name))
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
            item = self.reports[match[1]]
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


def fits(page):
    for width in [320, 360, 768, 1440]:
        page.set_viewport_size(dict(width=width, height=900))
        assert page.evaluate('document.documentElement.scrollWidth <= innerWidth'), width
    for box in page.evaluate("""() => [...document.querySelectorAll('.ch button')].filter(b => b.offsetParent)
            .map(b => [b.textContent, b.getBoundingClientRect().height])"""):
        assert box[1] >= 44, box


def snapshot(page, name):
    folder = os.environ.get('CHAMADOS_TEST_SCREENSHOTS')
    if folder:
        page.screenshot(path=str(pathlib.Path(folder) / name), full_page=True)


def run(browser, folder):
    server = Server()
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

    old = server.add('Preço errado no posto', 'RESOLVED', 'PRICES')
    server.add('Cobrança que não reconheço', 'CLOSED', 'PAYMENT', body=MARKUP)
    server.add('Conta sem acesso', 'WAITING_SUPPORT', 'ACCOUNT')
    page.goto(ORIGIN + '/chamados/')
    expect(at('#auth')).to_be_visible()
    expect(at('#member')).to_be_hidden()
    expect(at('#code-form')).to_be_visible()
    fits(page)
    snapshot(page, 'entrada.png')

    # A code that cannot exist is refused here, a wrong one by the server.
    at('#code').fill('ABC')
    at('#code').press('Enter')
    expect(at('#code-error')).to_contain_text('8 caracteres')
    assert not server.calls
    at('#code').fill('ZZZZ-9999')
    at('#code').press('Enter')
    expect(at('#page-status')).to_contain_text('já usado ou vencido')
    assert server.calls[-1][1] == {'code': 'ZZZZ9999'}

    code = server.code('Ana Exemplo')
    at('#code').fill(f' {code[:4].lower()} {code[4:].lower()} ')
    at('#code').press('Enter')
    expect(at('#member')).to_be_visible()
    expect(at('#auth')).to_be_hidden()
    expect(at('#member-name')).to_have_text('Ana Exemplo')
    expect(at('#member')).to_contain_text('saia agora')
    expect(at('#code')).to_have_value('')
    expect(at('#reports li')).to_have_count(2)
    expect(at('#open-count')).to_contain_text('1 de 3')
    at('#more').click()
    expect(at('#reports li')).to_have_count(3)
    expect(at('#more')).to_be_hidden()
    fits(page)
    snapshot(page, 'lista.png')

    # Text from either side is shown as text.
    at('#reports button', has_text='Cobrança').click()
    expect(at('.ch-body')).to_have_text(MARKUP)
    assert page.evaluate("!document.querySelector('#messages img, #messages b')")
    expect(at('#reply-form')).to_be_hidden()
    expect(at('#close')).to_be_hidden()
    expect(at('#report-note')).to_contain_text('encerrado')
    at('#report-view [data-back]').click()
    expect(at('#list-view')).to_be_visible()

    # A new report with a picture and a recording.
    at('#new').click()
    at('#create-form button[type=submit]').click()
    expect(at('#category-error')).not_to_be_empty()
    expect(at('#subject-error')).not_to_be_empty()
    expect(at('#body-error')).not_to_be_empty()
    at('#category').select_option('APP_ERROR')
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
    snapshot(page, 'novo.png')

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

    # Attachments open through the link route, from this origin.
    at('button', has_text='Ver foto').click()
    expect(at('.ch-media img')).to_have_attribute('src', re.compile(r'^/v1/helpdesk/content/' + picture['id']))
    expect(at('.ch-media img')).to_have_js_property('naturalWidth', width)
    fits(page)
    snapshot(page, 'chamado.png')
    at('button', has_text='Ocultar').click()
    expect(at('.ch-media img')).to_have_count(0)
    at('button', has_text='Ver gravação').click()
    expect(at('.ch-attached')).to_contain_text('5 minutos')
    at('button', has_text='Ver gravação').click()
    expect(at('.ch-media video')).to_have_count(1)
    at('#report-view [data-back]').click()
    expect(at('.ch video[src]')).to_have_count(0)
    at('#reports button', has_text='O app fecha sozinho').click()
    expect(at('.ch-attached li')).to_have_count(2)

    # A refused recording is explained; without it the answer is sent.
    at('#reply').fill('Segue outra gravação.')
    at('#reply-files').set_input_files(files=[dict(name='ruim.mp4', mimeType='video/mp4', buffer=mp4(5000, b'refuse-me'))])
    expect(at('#reply-file-list li')).to_have_count(1)
    at('#reply-form button[type=submit]').click()
    expect(at('#reply-status')).to_contain_text('recusado')
    expect(at('#reply-file-list')).to_contain_text('Recusado')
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

    # Three waiting reports: no fourth.
    server.add('Mais um', 'WAITING_USER')
    server.add('E outro', 'WAITING_USER')
    at('#report-view [data-back]').click()
    expect(at('#open-count')).to_contain_text('3 de 3')
    expect(at('#new')).to_be_hidden()
    server.reports[old]['status'] = 'CLOSED'
    for item in server.reports.values():
        item['status'] = 'CLOSED'
    at('#refresh').click()
    expect(at('#new')).to_be_visible()

    # The same for a new report.
    at('#new').click()
    at('#category').select_option('MAP')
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
    at('#report-view [data-back]').click()

    def sign_in_with_key():
        at('#key').fill(' '.join(KEY[i:i + 4] for i in range(0, 32, 4)))
        at('#key').press('Enter')
        expect(at('#member-name')).to_have_text('Ana Exemplo')

    def sign_in_with_code(name):
        at('#code').fill(server.code(name))
        at('#code').press('Enter')
        expect(at('#member-name')).to_have_text(name)

    def write_and_expire():
        at('#new').click()
        at('#category').select_option('MAP')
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
    at('#create-view [data-back]').click()

    # Signing out in the middle of a send: nothing more leaves the page.
    at('#new').click()
    at('#category').select_option('OTHER')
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
    at('#create-view [data-back]').click()
    at('#logout').click()

    # The key says who came back: the same account finds its text, a code does not.
    sign_in_with_key()
    with page.expect_response('**/pauta/logout'):
        write_and_expire()
    # The refused sign-out changes nothing about what the person was told.
    page.wait_for_timeout(500)
    expect(at('#page-status')).to_contain_text('fica nesta página')
    sign_in_with_key()
    at('#new').click()
    expect(at('#subject')).to_have_value('Rascunho guardado')
    at('#create-view [data-back]').click()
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
    at('#key').fill(' '.join(KEY[i:i + 4] for i in range(0, 32, 4)))
    at('#key').press('Enter')
    expect(at('#member-name')).to_have_text('Ana Exemplo')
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


if __name__ == '__main__':
    with sync_playwright() as engine, tempfile.TemporaryDirectory() as temporary:
        browser = engine.chromium.launch(executable_path=os.environ.get('CHROME_BIN'), headless=True)
        run(browser, pathlib.Path(temporary))
        browser.close()
    print('Problem report browser checks passed (simulated API, all requests intercepted).')
