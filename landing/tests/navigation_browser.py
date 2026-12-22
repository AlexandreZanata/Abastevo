"""Loopback-only smoke of the built Pauta page in Chrome, Firefox or WebKitGTK."""
import argparse
import json
import mimetypes
import os
import pathlib
import signal
import subprocess
import tempfile
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import urlparse

DIST = pathlib.Path(__file__).resolve().parents[1] / 'dist'
CSP = ("default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; "
       "connect-src 'self'; font-src 'self'; base-uri 'self'; form-action 'self'; "
       "frame-ancestors 'none'; object-src 'none'")
# A test-only external script observes the actual modules. No instrumentation ships.
OBSERVER = b"""
const query = key => document.querySelector(key);
const tell = name => fetch('/test/'+name, { method: 'POST' });
async function run() {
  const loading = query('#catalog-skeleton');
  const notice = query('.ab-page-loading');
  if (!notice || !loading.offsetHeight || notice.offsetHeight || !query('h1').offsetHeight) throw Error();
  if (matchMedia('(prefers-reduced-motion: no-preference)').matches &&
      getComputedStyle(query('main')).animationName !== 'ab-arrive') throw Error();
  await tell('loading');
  for(let n=0; n<100 && !loading.hidden; n++) await new Promise(done=>setTimeout(done,50));
  if (!loading.hidden || !query('#catalog-status').textContent.includes('Sem pesquisa')) throw Error();
  notice.textContent = 'wait';
  if (!notice.offsetHeight || getComputedStyle(notice).pointerEvents !== 'none') throw Error();
  dispatchEvent(new PageTransitionEvent('pageshow', { persisted: true }));
  if (notice.offsetHeight) throw Error();
  await tell('pass');
}
run().catch(()=>tell('failure'));
"""


class Handler(BaseHTTPRequestHandler):
    def log_message(self, *_):
        pass

    def send(self, data=b'', mime='text/plain', status=200):
        self.send_response(status)
        self.send_header('Content-Type', mime)
        self.send_header('Content-Length', str(len(data)))
        self.send_header('Content-Security-Policy', CSP)
        self.end_headers()
        self.wfile.write(data)

    def do_GET(self):
        path = urlparse(self.path).path
        if path == '/test.js':
            return self.send(OBSERVER, 'application/javascript')
        if path == '/v1/pauta/catalog':
            released.wait(12)
            return self.send(b'{"cities":[],"sales":false,"affiliates":false,"amount_centavos":4990}',
                             'application/json')
        if path == '/pauta/':
            page = (DIST / 'pauta/index.html').read_bytes()
            page = page.replace(b'</body>', b'<script type="module" src="/test.js"></script></body>')
            return self.send(page, 'text/html; charset=utf-8')
        file = (DIST / path.lstrip('/')).resolve()
        if not path.startswith('/assets/') or DIST not in file.parents or not file.is_file():
            return self.send(status=404)
        self.send(file.read_bytes(), mimetypes.guess_type(file)[0] or 'application/octet-stream')

    def do_POST(self):
        size = int(self.headers.get('Content-Length', 0))
        if self.path == '/v1/usage/web':
            events.append((json.loads(self.rfile.read(size)), self.headers.get('Origin'),
                           self.headers.get('Referer'), self.headers.get('Cookie')))
            measured.set()
        elif self.path == '/test/loading':
            released.set()
        elif self.path in ('/test/pass', '/test/failure'):
            result.append(self.path)
            done.set()
        self.send(status=204)


def engine(name, profile):
    if name == 'chrome':
        return [os.environ.get('CHROME_BIN', 'google-chrome'), '--headless', '--disable-background-networking',
                '--no-first-run', '--user-data-dir=' + profile, '--proxy-server=127.0.0.1:1']
    if name == 'webkit':
        return ['xvfb-run', '-a', '/usr/lib/x86_64-linux-gnu/webkit2gtk-4.1/MiniBrowser']
    prefs = {'network.proxy.type': 1, 'network.proxy.http': '127.0.0.1', 'network.proxy.http_port': 1,
             'network.proxy.ssl': '127.0.0.1', 'network.proxy.ssl_port': 1,
             'network.proxy.no_proxies_on': '127.0.0.1', 'network.captive-portal-service.enabled': False,
             'network.connectivity-service.enabled': False, 'browser.shell.checkDefaultBrowser': False,
             'datareporting.policy.dataSubmissionEnabled': False}
    (pathlib.Path(profile) / 'user.js').write_text(''.join(
        f'user_pref("{key}", {json.dumps(value)});\n' for key, value in prefs.items()))
    return ['firefox', '-headless', '-no-remote', '-profile', profile]


if __name__ == '__main__':
    parser = argparse.ArgumentParser()
    parser.add_argument('engine', choices=['chrome', 'firefox', 'webkit'])
    choice = parser.parse_args().engine
    released, done, measured = threading.Event(), threading.Event(), threading.Event()
    result, events = [], []
    with ThreadingHTTPServer(('127.0.0.1', 0), Handler) as server, tempfile.TemporaryDirectory() as profile:
        origin = 'http://127.0.0.1:' + str(server.server_port)
        threading.Thread(target=server.serve_forever, daemon=True).start()
        command = engine(choice, profile) + [origin + '/pauta/?probe=private']
        env = dict(os.environ, HOME=profile, XDG_CONFIG_HOME=profile, XDG_CACHE_HOME=profile,
                   XDG_DATA_HOME=profile, http_proxy='http://127.0.0.1:1',
                   https_proxy='http://127.0.0.1:1', no_proxy='127.0.0.1')
        proc = subprocess.Popen(command, start_new_session=True, env=env, stdout=subprocess.DEVNULL)
        try:
            assert done.wait(30) and result == ['/test/pass'], (choice, proc.poll(), result)
            assert measured.wait(5), 'missing visit'
            assert events == [({'event': 'visit', 'page': 'pauta'}, origin, None, None)], events
        finally:
            released.set()
            if proc.poll() is None:
                os.killpg(proc.pid, signal.SIGTERM)
                proc.wait(timeout=10)
            server.shutdown()
    print('Navigation and privacy checks passed in ' + choice)
