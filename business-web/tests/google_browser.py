"""Drive both real panel documents on loopback with a synthetic identity provider."""
import contextlib
import functools
import hashlib
import http.server
import json
import os
import subprocess
import tempfile
import threading
from pathlib import Path
from playwright.sync_api import sync_playwright

ROOT = Path(__file__).resolve().parents[1]


class Server(http.server.ThreadingHTTPServer):
    request_queue_size = 128


class Handler(http.server.SimpleHTTPRequestHandler):
    def log_message(self, *args):
        pass


def check():
    with tempfile.TemporaryDirectory() as tmp, sync_playwright() as pw:
        out = Path(tmp) / "empresas"
        subprocess.run(["node", "--input-type=module", "-e",
                        "import {build} from './scripts/build.mjs'; build({outDir: process.argv[1], "
                        "googleClient:'browser.apps.googleusercontent.com'});", str(out)], cwd=ROOT, check=True)
        server = Server(("127.0.0.1", 0), functools.partial(Handler, directory=tmp))
        base = "http://127.0.0.1:" + str(server.server_address[1])
        threading.Thread(target=server.serve_forever, daemon=True).start()
        with contextlib.ExitStack() as stack:
            stack.callback(server.server_close)
            stack.callback(server.shutdown)
            browser = pw.chromium.launch(headless=True, executable_path=os.getenv("CHROMIUM_BIN"))
            stack.callback(browser.close)
            ctx = browser.new_context(service_workers="block")
            calls, blocked = [], []

            def handle(route):
                request = route.request
                if not request.url.startswith(base + "/"):
                    blocked.append(request.resource_type)
                    return route.abort()
                if request.url.startswith(base + "/v1/"):
                    calls.append((request.url.removeprefix(base), request.post_data_json))
                    return route.fulfill(status=401, content_type="application/json", body=json.dumps(
                        {"error": {"code": "UNAUTHENTICATED"}}))
                route.continue_()

            ctx.route("**/*", handle)
            # Replace the identity library before insertion. The network guard above is independent.
            ctx.add_init_script("""
              if (location.pathname === '/empresas/google/') {
                const append = Element.prototype.append;
                Element.prototype.append = function(node) {
                  if (node.src !== 'https://accounts.google.com/gsi/client') return append.call(this, node);
                  let options;
                  window.google = {accounts: {id: {
                    initialize(value) { options = value; },
                    renderButton(element) {
                      const button = document.createElement('button');
                      button.textContent = 'Synthetic';
                      button.dataset.digest = options.nonce;
                      button.onclick = () => options.callback({credential:'synthetic.id.token'});
                      element.appendChild(button);
                    }
                  }}};
                  node.onload();
                };
              }
            """)
            page = ctx.new_page()
            errors = []
            page.on("pageerror", lambda error: errors.append(error))
            page.set_default_timeout(20000)
            page.goto(base + "/empresas/entrar/")
            page.fill("#account-key", "synthetic-never-forward")
            with ctx.expect_page() as launch:
                page.click("#google-login")
            child = launch.value
            digest = child.get_by_text("Synthetic").get_attribute("data-digest", timeout=10000)
            assert child.evaluate("!window.opener && !location.hash")
            assert child.locator("#account-key").count() == 0
            with page.expect_response(lambda r: r.url.endswith("/providers/login")):
                child.get_by_text("Synthetic").click()
            assert page.input_value("#account-key") == ""
            assert not errors and not blocked and len(calls) == 2
            path, body = calls[-1]
            assert path == "/v1/accounts/providers/login" and body["purpose"] == "company_web"
            assert hashlib.sha256(body["nonce"].encode()).hexdigest() == digest
            assert set(body) == {"purpose", "provider", "id_token", "nonce"}
            assert "synthetic-never-forward" not in str(calls)
            assert not page.evaluate("localStorage.length || sessionStorage.length")
            print("PASS: two browser documents, one web proof, nonce bound, no external requests or persisted keys")


if __name__ == "__main__":
    check()
