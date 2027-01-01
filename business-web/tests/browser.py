#!/usr/bin/env python3
"""Local-only browser acceptance against the actual API and disposable PostGIS.

Requires the built dist, Python Playwright/Chromium, Go and openssl. Never
targets a persistent API. ANPFUEL_TEST_DATABASE_URL must name disposable
loopback PostgreSQL; all API configuration is cleared before composition.
"""
import contextlib
from copy import deepcopy
import hashlib
import http.client
import itertools
import json
import mimetypes
import os
from pathlib import Path
import re
import secrets
import socket
import ssl
import subprocess
import tempfile
import threading
import time
import uuid
import zipfile
from urllib.parse import parse_qsl, urlparse, quote
import psycopg
from psycopg import sql
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from playwright.sync_api import Error as PlaywrightError, sync_playwright, expect
from panels import offered, open_section, walk

ROOT = Path(__file__).resolve().parents[2]
DIST = ROOT / "business-web/dist"
ADMIN_DIST = ROOT / "admin-web/dist"
CONTROL_DSN = os.environ.get("ANPFUEL_TEST_DATABASE_URL", "")
EXPORT_STORAGE = os.environ.get('EMP_EXPORT_BROWSER') == '1'
_SYNTHETIC_CLIENTS = itertools.count(1)


def synthetic_client():
    """A distinct benchmarking-range (198.18.0.0/15) client per account creation."""
    n = next(_SYNTHETIC_CLIENTS)
    return {"X-Forwarded-For": "198.18.%d.%d" % (n // 250, 1 + n % 250)}
control_location = urlparse(CONTROL_DSN)
if control_location.scheme not in ("postgres", "postgresql") or control_location.hostname not in ("127.0.0.1", "localhost"):
    raise SystemExit("An explicit disposable loopback ANPFUEL_TEST_DATABASE_URL is required")
control_options = parse_qsl(control_location.query, keep_blank_values=True)
if (len({key for key, _ in control_options}) != len(control_options) or
        any(key not in {"sslmode", "connect_timeout", "application_name"} for key, _ in control_options)):
    raise SystemExit("Disposable browser DSN cannot override its owned database or loopback destination")
if not (DIST / "index.html").is_file():
    raise SystemExit("Build business-web first")


def free_port():
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]


@contextlib.contextmanager
def disposable_database():
    """Migrations and fixtures use one owned database, never the control DB."""
    name = "emp_web_browser_" + secrets.token_hex(12)
    with psycopg.connect(CONTROL_DSN, autocommit=True) as control:
        control.execute(sql.SQL("CREATE DATABASE {}").format(sql.Identifier(name)))
        try:
            yield control_location._replace(path="/" + name).geturl()
        finally:
            # The literal random name is created above and never read from a URL
            # or external response. Only this harness's database is removed.
            control.execute(sql.SQL("DROP DATABASE {} WITH (FORCE)").format(sql.Identifier(name)))


@contextlib.contextmanager
def ordinary_runtime(dsn):
    """Exact local C1 test grants; runtime cannot own/bypass private tables."""
    role = "emp_web_runtime_" + secrets.token_hex(8)
    password = secrets.token_hex(24)
    parsed = urlparse(dsn)
    connection = psycopg.connect(dsn, autocommit=True)
    try:
        connection.execute(sql.SQL("CREATE ROLE {} LOGIN NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE NOINHERIT PASSWORD {}").format(sql.Identifier(role), sql.Literal(password)))
        # Apply the same schema gate and least-privilege inventory as the deploy runbook.
        # Resolve the two psql variables with psycopg quoting, never a DSN argument.
        grants = (ROOT / "infra/db/runtime-role.sql").read_text()
        grants = grants.replace(":'runtime_role'", sql.Literal(role).as_string(connection))
        grants = grants.replace(':"runtime_role"', sql.Identifier(role).as_string(connection))
        connection.execute(grants)
        runtime = parsed._replace(netloc=quote(role) + ":" + quote(password) + "@" + parsed.hostname + ":" + str(parsed.port or 5432)).geturl()
        with psycopg.connect(runtime) as ordinary:
            properties = ordinary.execute("SELECT current_user,rolsuper,rolbypassrls,rolcanlogin FROM pg_roles WHERE rolname=current_user").fetchone()
            assert properties == (role, False, False, True), "Browser API requires an ordinary non-bypass runtime login"
        yield runtime
    finally:
        # Failed schema gates can leave the script's explicit transaction aborted.
        connection.rollback()
        connection.execute(sql.SQL("DROP OWNED BY {}").format(sql.Identifier(role)))
        connection.execute(sql.SQL("DROP ROLE IF EXISTS {}").format(sql.Identifier(role)))
        connection.close()


def enable_test_operator_capability(dsn, org_id):
    # Explicit operator fixture in this disposable DB, never a runtime provider.
    with psycopg.connect(dsn, autocommit=True) as connection:
        connection.execute("INSERT INTO org_capabilities(org_id,capability,enabled) VALUES (%s,'organizations',true) ON CONFLICT(org_id,capability) DO UPDATE SET enabled=true,revision=org_capabilities.revision+1", (org_id,))


def storage_fixture():
    if not EXPORT_STORAGE:
        return None
    endpoint = urlparse(os.environ.get("ANPFUEL_TEST_STORAGE_ENDPOINT", ""))
    if endpoint.scheme != "http" or endpoint.hostname != "127.0.0.1" or not endpoint.port or endpoint.username is not None or \
            endpoint.path or endpoint.query or endpoint.fragment or endpoint.params:
        raise AssertionError("An explicit disposable MinIO loopback endpoint is required")
    return endpoint


@contextlib.contextmanager
def export_worker(temp, env):
    if not EXPORT_STORAGE:
        yield
        return
    # Keep the production HTTPS-only export adapter. The local TLS proxy
    # forwards the original signed Host to MinIO for signature validation.
    subprocess.run(["go", "build", "-o", str(temp / "worker"), "./cmd/worker"], cwd=ROOT / "backend", check=True)
    with (temp / "worker.log").open("w") as log:
        worker = subprocess.Popen([str(temp / "worker")], env=env, stdout=log, stderr=log)
        try:
            yield
        finally:
            early = worker.poll() is not None
            if not early:
                worker.terminate()
            try:
                status = worker.wait(timeout=15)
            except subprocess.TimeoutExpired:
                worker.kill()
                worker.wait()
                raise AssertionError("Disposable worker shutdown timed out") from None
            if early or status != 0:
                raise AssertionError("Local export worker failed to run cleanly")


def run(dsn, checks=None, admin_hash="", settings=None):
    """With an admin key digest, the same proxy also answers as the admin host."""
    if not urlparse(dsn).path.removeprefix("/").startswith("emp_web_browser_"):
        raise AssertionError("Browser acceptance requires its newly created owned database")
    api_port = free_port()
    storage = storage_fixture()
    bucket = os.environ.get("ANPFUEL_TEST_STORAGE_BUCKET", "")
    object_path = re.compile("/" + re.escape(bucket) + r"/org/[a-f0-9-]{36}/export/[a-f0-9-]{36}/[a-f0-9]{64}")
    class Handler(BaseHTTPRequestHandler):
        # Serve the module graph over persistent connections like the real panel.
        protocol_version = "HTTP/1.1"

        def log_message(self, *_args):
            pass  # Credentials, bodies and query strings never enter test logs.

        def serve(self):
            if storage and self.command in ("PUT", "GET") and object_path.fullmatch(self.path.split("?", 1)[0]):
                # Proxy only the private test bucket's exact export path.
                # No redirect following or signed request logging.
                connection = http.client.HTTPConnection(storage.hostname, storage.port, timeout=15)
                try:
                    size = int(self.headers.get("Content-Length", "0"))
                    if not 0 <= size <= 16 << 20:
                        self.send_error(413)
                        return
                    body = self.rfile.read(size) if size else None
                    headers = {k: v for k, v in self.headers.items() if k.lower() not in ("connection", "content-length")}
                    connection.request(self.command, self.path, body=body, headers=headers)
                    result = connection.getresponse()
                    raw = result.read((16 << 20) + 1)
                    self.send_response(result.status)
                    self.send_header("Cache-Control", "no-store")
                finally:
                    connection.close()
            elif self.command == "PUT":
                self.send_error(404)
                return
            elif self.path.startswith("/v1/"):
                connection = http.client.HTTPConnection("127.0.0.1", api_port, timeout=15)
                try:
                    body = self.rfile.read(int(self.headers.get("Content-Length", "0")))
                    headers = {k: v for k, v in self.headers.items() if k.lower() not in ("connection", "content-length")}
                    connection.request(self.command, self.path, body=body, headers=headers)
                    result = connection.getresponse()
                    raw = result.read()
                    self.send_response(result.status)
                    for k, v in result.getheaders():
                        if k.lower() not in ("connection", "content-length", "transfer-encoding"):
                            self.send_header(k, v)
                finally:
                    connection.close()
            else:
                path = self.path.split("?", 1)[0]
                local = path.removeprefix("/empresas/")
                administration = bool(admin_hash) and self.headers.get("Host", "").startswith("admin.localhost:")
                if administration:
                    local = path.removeprefix("/admin/")
                root = ADMIN_DIST if administration else DIST
                if self.path.startswith("/admin/" if administration else "/empresas/") and ".." not in local and "%" not in local:
                    if not administration and path == "/empresas/criar/" or re.fullmatch(r"/empresas/organizacoes/[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}/(?:configuracao/)?", path):
                        target = root / "index.html"
                    else:
                        target = root / (local + "index.html" if local.endswith("/") or local == "" else local)
                else:
                    target = root / "__absent__"
                raw = target.read_bytes() if target.is_file() else (root / "404.html").read_bytes()
                self.send_response(200 if target.is_file() else 404)
                self.send_header("Content-Type", mimetypes.guess_type(str(target))[0] or "text/html")
                self.send_header("Cache-Control", "no-store")
                self.send_header("X-Robots-Tag", "noindex, nofollow")
                self.send_header("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self'; connect-src 'self'; font-src 'self'; base-uri 'none'; frame-ancestors 'none'")
            self.send_header("Content-Length", str(len(raw)))
            try:
                self.end_headers()
                self.wfile.write(raw)
            except (BrokenPipeError, ConnectionResetError, ssl.SSLEOFError):
                # Cancellation is intentional in lost-ack/late-response cases;
                # the browser assertions still require each delivered result.
                pass

        do_GET = serve
        do_POST = serve
        do_PUT = serve
        do_DELETE = serve

    with tempfile.TemporaryDirectory(prefix="empresas-browser-") as directory:
        temp = Path(directory)
        subprocess.run(["openssl", "req", "-x509", "-newkey", "rsa:2048", "-nodes", "-days", "1",
                        "-subj", "/CN=localhost", "-addext", "subjectAltName=DNS:localhost",
                        "-keyout", str(temp / "key.pem"), "-out", str(temp / "cert.pem")],
                       check=True, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        web = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        tls = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
        tls.load_cert_chain(temp / "cert.pem", temp / "key.pem")
        web.socket = tls.wrap_socket(web.socket, server_side=True)
        origin = "https://localhost:" + str(web.server_port)
        thread = threading.Thread(target=web.serve_forever, daemon=True)
        thread.start()
        env = {k: v for k, v in os.environ.items() if not k.startswith("ANPFUEL_")}
        env.update(ANPFUEL_ENV="development", ANPFUEL_DATABASE_URL=dsn,
                   ANPFUEL_ANP_DISCOVERY_ENABLED="false", ANPFUEL_ENTERPRISE_ENABLED="true",
                   ANPFUEL_ENTERPRISE_BILLING_ENABLED="true",
                   ANPFUEL_HTTP_ADDR="127.0.0.1:" + str(api_port),
                   ANPFUEL_CANONICAL_HOST="localhost:" + str(web.server_port),
                   # The loopback proxy is the trusted peer; each synthetic account
                   # creation names its own client so the per-client creation
                   # allowance (5/hour) bills distinct clients, as behind Caddy.
                   ANPFUEL_TRUSTED_PROXIES="127.0.0.1/32")
        if admin_hash:
            env.update(ANPFUEL_ADMIN_KEY_SHA256=admin_hash, ANPFUEL_ADMIN_ORIGIN=origin.replace("//localhost", "//admin.localhost"))
        env.update(settings or {})
        if env["ANPFUEL_ENTERPRISE_ENABLED"] == "true" and env.get("ANPFUEL_FISCAL_ENABLED") != "false":
            # One synthetic key for this disposable Fiscal server and its worker.
            env.setdefault("ANPFUEL_CURSOR_SECRET", secrets.token_hex(32))
        subprocess.run(["go", "run", "./cmd/migrate"], cwd=ROOT / "backend", env=env,
                       check=True, stdout=subprocess.DEVNULL)
        subprocess.run(["go", "build", "-o", str(temp / "api"), "./cmd/api"], cwd=ROOT / "backend", env=env, check=True)
        with ordinary_runtime(dsn) as runtime_dsn, (temp / "api.log").open("w") as log:
            env["ANPFUEL_DATABASE_URL"] = runtime_dsn
            if storage:
                env.update(ANPFUEL_R2_ENDPOINT=origin, ANPFUEL_R2_BUCKET=bucket,
                           ANPFUEL_R2_REGION=os.environ.get("ANPFUEL_TEST_STORAGE_REGION", "us-east-1"),
                           ANPFUEL_R2_ACCESS_KEY_ID=os.environ["ANPFUEL_TEST_STORAGE_ACCESS_KEY_ID"],
                           ANPFUEL_R2_SECRET_ACCESS_KEY=os.environ["ANPFUEL_TEST_STORAGE_SECRET_ACCESS_KEY"],
                           SSL_CERT_FILE=str(temp / "cert.pem"))
            api = subprocess.Popen([str(temp / "api")], env=env, stdout=log, stderr=log)
            try:
                deadline = time.monotonic() + 30
                while True:
                    try:
                        with contextlib.closing(http.client.HTTPConnection("127.0.0.1", api_port, timeout=1)) as client:
                            client.request("GET", "/health/ready")
                            if client.getresponse().status == 200:
                                break
                    except OSError:
                        pass
                    if api.poll() is not None or time.monotonic() > deadline:
                        log.flush()
                        details = re.findall(r"permission denied for (?:table|sequence) [a-z0-9_]+", (temp / "api.log").read_text())
                        raise AssertionError("Local disposable API did not become ready" + (": " + ", ".join(sorted(set(details))) if details else ""))
                    time.sleep(.1)
                with export_worker(temp, env):
                    (checks or browser_checks)(origin, dsn)
            finally:
                api.terminate()
                if api.wait(timeout=15) != 0:
                    raise AssertionError("Local API did not stop cleanly")
                web.shutdown()
                web.server_close()


def capture_panel_response(page, suffix, trigger, expected=200):
    """Read the real TLS response before browser navigation can discard its body."""
    url = "**" + suffix
    result = {}

    def capture(route):
        response = route.fetch(max_redirects=0)
        if response.status == expected:
            result["body"] = response.json()
        route.fulfill(response=response)

    # Taking the last route away can lose the next request of the page: about one
    # sign-in in fourteen waited ten seconds. This one matches nothing and stays.
    if not getattr(page, "intercepts", False):
        page.route("**/intercepted-by-no-walk", lambda route: route.abort())
        page.intercepts = True
    page.route(url, capture)
    try:
        with page.expect_response(lambda response: response.url.endswith(suffix)) as observed:
            trigger()
        assert observed.value.status == expected and "body" in result, f"Actual panel request failed: {suffix} ({observed.value.status}, expected {expected})"
        return result["body"]
    finally:
        page.unroute(url, capture)


ANSWERS = {}  # the body of each answer of the API that let_through handed over


def let_through(route):
    """Hand over the real answer of the API and keep a copy for the walk.
    Chromium may drop the body of an answer that was intercepted."""
    if "/v1/" not in route.request.url:
        route.continue_()
        return
    try:
        answer = route.fetch(max_redirects=0)
        ANSWERS[route.request] = answer.body()
        route.fulfill(response=answer)
    except PlaywrightError:  # The page, or the whole browser, was left before the answer.
        if not route.request.frame.page.is_closed():
            route.abort()


def answer_text(response):
    """The body of an answer as the API sent it."""
    kept = ANSWERS.get(getattr(response, "request", None))
    return response.text() if kept is None else kept.decode()


def answer_json(response):
    return json.loads(answer_text(response))


def capture_panel_login(page, trigger):
    return capture_panel_response(page, "/v1/org-access/session/login", trigger)["csrf_token"]


def tracker_inventory_checks(page, context, origin, headers, dsn, org, foreign, asset):
    """A pending installation may be saved before an operator approves the hardware."""
    open_section(page, "connections")
    page.locator("#trackers-load").click()
    page.locator("#trackers-add").click()
    page.locator("#trackers-asset").select_option(asset)
    page.locator("#trackers-label").fill("Rastreador de teste")
    page.locator("#trackers-provider").fill("tracker-operator")
    page.locator("#trackers-device").fill("TRK-TEST")
    page.locator("#trackers-seconds").fill("3")
    first = capture_panel_response(page, "/trackers/save", lambda: page.locator("#trackers-save").click())
    assert not first["replayed"] and first["tracker"]["connection"] is None and first["tracker"]["revision"] == 1
    tracker = first["tracker"]["id"]
    roster = page.locator("#trackers-list")
    expect(roster).to_contain_text("Aguardando aprovação")
    denied = context.request.post(origin + "/v1/orgs/" + foreign + "/integrations/trackers/list",
                                  headers=headers, data={"asset_id": asset})
    assert denied.status in (403, 404, 200) and tracker not in denied.text() and "TRK-TEST" not in denied.text()
    if denied.status == 200:
        assert denied.json()["trackers"] == []
    approval, credential = str(uuid.uuid4()), str(uuid.uuid4())
    with psycopg.connect(dsn) as db:
        db.execute("SELECT set_config('anpfuel.org_id',%s,true)", (org,))
        db.execute("""
            INSERT INTO org_connector_approvals
                (org_id,id,revision,kind,provider_code,resource_id,credential_ref,maximum_bytes,maximum_items,decision,decision_ref,ready_at)
            VALUES (%s,%s,1,'TELEMATICS','tracker-operator',%s,%s,8192,4,'APPROVED','synthetic-tracker',clock_timestamp())
        """, (org, approval, asset, credential))
    pending = capture_panel_response(page, "/trackers/list", lambda: page.locator("#trackers-load").click())
    assert pending["trackers"][0]["connection"] is None
    assert re.fullmatch("[0-9a-f]{64}", pending["trackers"][0]["binding_token"])
    bind = roster.get_by_role("button", name="Confirmar vínculo de Rastreador de teste")
    second = capture_panel_response(page, "/trackers/save", bind.click)
    registered = second["tracker"]
    assert registered["id"] == tracker and registered["revision"] == 2 and registered["connection"]["state"] == "CONFIGURED"
    assert all(ref not in json.dumps(second) and ref not in page.content() for ref in [approval, credential])
    roster.get_by_role("button", name="Ativar Rastreador de teste", exact=True).click()
    expect(roster).to_contain_text("Sem recepção")
    reload = capture_panel_response(page, "/trackers/list", lambda: roster.get_by_role(
        "button", name="Conferir sinal de Rastreador de teste").click())
    assert reload["trackers"][0]["id"] == tracker and reload["trackers"][0]["last_received_at"] is None
    roster.get_by_role("button", name="Desativar Rastreador de teste").click()
    expect(roster).to_contain_text("Desativado")
    roster.get_by_role("button", name="Substituir aparelho de Rastreador de teste").click()
    page.locator("#trackers-device").fill("TRK-NEXT")
    replacement = capture_panel_response(page, "/trackers/save", lambda: page.locator("#trackers-save").click())
    new = replacement["tracker"]
    assert new["id"] != tracker and new["revision"] == 1 and new["connection"]["id"] == registered["connection"]["id"]
    assert new["connection"]["state"] == "DISABLED" and new["last_received_at"] is None
    inventory = capture_panel_response(page, "/trackers/list", lambda: page.locator("#trackers-load").click())
    assert [x["id"] for x in inventory["trackers"]] == [new["id"]]
    expect(roster).to_contain_text("TRK-NEXT")
    expect(roster).not_to_contain_text("TRK-TEST")
    open_section(page, "fleet")
    print("PASS: tracker registration, late approval, activation, empty receipt, replacement and company isolation")


def connector_checks(page, context, origin, headers, dsn, org, foreign):
    """An operator-reviewed synthetic card account exists only in this test DB."""
    approval, source = str(uuid.uuid4()), str(uuid.uuid4())
    root = origin + "/v1/orgs/" + org + "/integrations/connections/"
    fixture = dict(schema_version=1, operation_id=str(uuid.uuid4()), approval_id=approval, approval_revision=1, label="Cartão de teste")
    denied = context.request.post(root + "configure", headers=headers, data=fixture)
    assert denied.status == 403 and denied.json()["error"]["code"] == "ENTITLEMENT_REQUIRED"
    with psycopg.connect(dsn) as db:
        db.execute("SELECT set_config('anpfuel.org_id',%s,true)", (org,))
        db.execute("INSERT INTO org_capabilities(org_id,capability,enabled) VALUES (%s,'integrations',true)", (org,))
        db.execute("""
            INSERT INTO org_connector_approvals
                (org_id,id,revision,kind,provider_code,resource_id,maximum_bytes,maximum_items,decision,decision_ref,ready_at)
            VALUES (%s,%s,1,'FUEL_CARD_STATEMENT','synthetic-card',%s,4096,3,'APPROVED','synthetic-statement-v1',clock_timestamp())
        """, (org, approval, source))
    open_section(page, "connections")
    page.locator("#connections-new summary").click()
    page.locator("#connections-label").fill(fixture["label"])
    page.locator("#connections-approval").fill(approval)
    page.locator("#connections-revision").fill("1")
    configured = capture_panel_response(page, "/connections/configure", lambda: page.locator("#connections-configure").click())
    connection = str(uuid.UUID(configured["connection"]["id"]))
    assert configured["connection"]["state"] == "CONFIGURED" and approval not in json.dumps(configured)
    panel = page.locator("#connections-panel")
    page.locator("#connections-load").click()
    panel.get_by_role("button", name="Ativar Cartão de teste", exact=True).click()
    expect(page.locator("#connections-list")).to_contain_text("Ativa")
    path = connection + "/fuel-card/"
    data = "transaction_id,fueling_id,occurred_at,currency,paid_centavos\n" + str(uuid.uuid4()) + ",,2026-11-15T10:30:00Z,BRL,9750\n"
    payload = dict(schema_version=1, operation_id=str(uuid.uuid4()), source_account_id=str(uuid.uuid4()), csv=data)
    assert context.request.post(root + path + "preview", headers=headers, data=payload).status == 404
    payload["source_account_id"] = source
    elsewhere = origin + "/v1/orgs/" + foreign + "/integrations/connections/"
    assert context.request.post(elsewhere + path + "preview", headers=headers, data=payload).status in (403, 404)

    def check_rows(count):
        with psycopg.connect(dsn) as db:
            db.execute("SELECT set_config('anpfuel.org_id',%s,true)", (org,))
            assert db.execute("SELECT count(*) FROM org_card_statement_lines WHERE org_id=%s", (org,)).fetchone() == (count,)
            assert db.execute("SELECT count(*) FROM org_expenses WHERE org_id=%s", (org,)).fetchone() == (0,)
            assert db.execute("SELECT count(*) FROM org_fuelings WHERE org_id=%s", (org,)).fetchone() == (0,)

    for previous in (0, 1):
        open_section(page, "connections")
        page.locator("#connections-choice").select_option(connection)
        page.locator("#connections-source").fill(source)
        page.locator("#connections-file").set_input_files({"name": "extrato.csv", "mimeType": "text/csv", "buffer": data.encode()})
        preview = capture_panel_response(page, path + "preview", lambda: page.locator("#connections-preview").click())
        expect(page.locator("#connections-rows")).to_contain_text("Requer revisão")
        assert preview["preview_token"] not in page.content() and source not in panel.inner_text()
        assert not page.locator("#connections-file").input_value()
        check_rows(previous)
        open_section(page, "connections")
        page.locator("#connections-confirm").click()
        expect(page.locator("#connections-result-title")).to_have_text("Extrato confirmado")
        check_rows(1)
        open_section(page, "connections")
        page.locator("#connections-discard").click()
    panel.get_by_role("button", name="Desativar Cartão de teste", exact=True).click()
    expect(page.locator("#connections-list")).to_contain_text("Desativada")
    expect(page.locator("#connections-upload")).to_be_hidden()
    assert context.request.post(root + path + "preview", headers=headers, data=payload).status == 404
    print("PASS: disabled integration gate, reviewed connector activation, card preview and reconfirmation without duplicate cost, disabled and foreign sources denied")


def period_checks(page, context, origin, headers, dsn, org, foreign):
    """A calendar lock is company-wide, sequential, auditable and reversible."""
    month = "2026-10"
    root = "/finance/periods/" + month + "/"
    reason = "  Correção autorizada no mês contábil de teste  "
    open_section(page, "periods")
    page.locator("#periods-month").fill(month)
    page.locator("#periods-read").click()
    expect(page.locator("#periods-summary")).to_have_text("10/2026 · Aberto · Revisão 1")
    for n, (kind, state) in enumerate((("close", "Fechado"), ("reopen", "Reaberto"), ("close", "Fechado")), 2):
        if kind == "reopen":
            page.locator("#periods-reason").fill(reason)
        ack = capture_panel_response(page, root + kind, lambda: page.locator("#periods-change").click())
        assert ack["revision"] == n and not ack["replayed"]
        expect(page.locator("#periods-summary")).to_have_text(f"10/2026 · {state} · Revisão {n}")
        expect(page.locator("#periods-history li")).to_have_count(n - 1)
    page.locator("#periods-filter").select_option("LOCKED")
    page.locator("#periods-load").click()
    page.locator("#periods-list button").filter(has_text="10/2026 · Fechado").click()
    expect(page.locator("#periods-summary")).to_have_text("10/2026 · Fechado · Revisão 4")
    assert page.locator("#periods-history li").nth(1).locator("> p").text_content() == reason
    page.locator("#periods-month").fill("2026-09")
    expect(page.locator("#periods-detail")).to_be_hidden()
    url = origin + "/v1/orgs/"
    stale = context.request.post(url + org + root + "close", headers=headers,
                                 data=dict(schema_version=1, operation_id=str(uuid.uuid4()), revision=1))
    assert stale.status == 409
    other = context.request.post(url + foreign + root + "read", headers=headers, data={})
    assert other.status == 200 and other.json()["history"] == [] and other.json()["state"] == "OPEN"
    with psycopg.connect(dsn) as db:
        db.execute("SELECT set_config('anpfuel.org_id',%s,true)", (org,))
        rows = db.execute("SELECT action FROM org_audit_events WHERE org_id=%s AND action LIKE 'fin.period.%%'", (org,)).fetchall()
        assert sorted(r[0] for r in rows) == ["fin.period.locked", "fin.period.relocked", "fin.period.reopened"]


def inbox_checks(page, context, origin, headers, org, member, other_member):
    """The empty second fixture company can request and cancel a closure."""
    root = origin + "/v1/orgs/" + org

    def change(action, revision, **extra):
        response = context.request.post(root + "/lifecycle/change", headers=headers, data=dict(
            schema_version=1, operation_id=str(uuid.uuid4()), action=action, revision=revision, **extra))
        assert response.status == 200, f"Synthetic lifecycle command {action} failed ({response.status})"
        return response.json()

    preview = context.request.post(root + "/lifecycle/open-items", headers=headers, data={})
    assert preview.status == 200
    name = page.locator("#selected-company").text_content()
    pending = change("REQUEST_CLOSURE", preview.json()["revision"], confirmation=name, closure_days=7)
    assert pending["state"] == "ARCHIVED"
    try:
        open_section(page, "notices")
        page.locator("#notices-unread").click()
        messages = page.locator("#notices-list")
        expect(messages.locator("li")).to_have_count(1)
        expect(messages).to_contain_text("Encerramento da empresa")
        messages.locator("button").click()
        expect(page.locator("#notices-status")).to_have_text("Notificação marcada como lida.")
        expect(messages.locator("li")).to_have_count(0)
        page.locator("#notices-all").click()
        expect(messages).to_contain_text("Lida em")
        expect(messages.locator("button")).to_have_count(0)
        page.locator("#notices-preferences").click()
        choices = page.locator("#notices-options")
        expect(choices).to_contain_text("Obrigatório")
        closure = choices.locator("li").filter(has_text="Encerramento da empresa")
        expect(closure).to_contain_text("Obrigatório")
        expect(closure.locator("button")).to_have_count(0)
        optional = (
            "Achados para conferir",
            "Reembolsos de despesas que você pagou",
            "Adiantamentos que você recebeu",
            "Registros devolvidos ou recusados",
            "Variações de preços da ANP",
            "Manutenções preventivas vencidas",
            "Veículos sem leitura do medidor",
        )
        expect(choices.locator("button")).to_have_count(len(optional))
        for title in optional:
            expect(choices.get_by_role("button", name="Silenciar — " + title, exact=True)).to_have_count(1)
        # Verify each maintenance preference independently alongside the market setting.
        for title in ("Variações de preços da ANP", "Manutenções preventivas vencidas", "Veículos sem leitura do medidor"):
            row = choices.locator("li").filter(has_text=title)
            row.locator("button").click()
            expect(row).to_contain_text("Silenciado")
            page.locator("#notices-preferences").click()
            expect(page.locator("#notices-status")).to_have_text("Preferências consultadas.")
            expect(row.locator("button")).to_have_text("Voltar a receber")
            row.locator("button").click()
            expect(row.locator("button")).to_have_text("Silenciar")
        for suffix in ("/notifications/self/list", "/notification-preferences/self/read"):
            denied = context.request.post(root + "/memberships/" + other_member + suffix, headers=headers, data={})
            assert denied.status == 404 and not ({"notices", "preferences"} & denied.json().keys())
        missing = context.request.post(root + "/memberships/" + member + "/notifications/self/list", headers={"Origin": origin}, data={})
        assert missing.status in (401, 403)
    finally:
        cancelled = change("CANCEL_CLOSURE", pending["revision"])
        assert cancelled["closes_at"] is None
        assert change("RESTORE", cancelled["revision"])["state"] == "ACTIVE"
    print("PASS: own inbox and revisioned mute, mandatory closure reminder, missing CSRF and foreign membership refused")


def export_and_audit_checks(page, context, origin, headers, org, foreign, asset):
    """Run with the same manager session and mission as the operational panels."""
    open_section(page, "exports")
    # Unattended work is off here: the real list says so and offers no new schedule.
    schedules = capture_panel_response(page, "/reports/schedules/list", lambda: page.locator("#schedules-load").click())
    assert schedules["enabled"] is False and schedules["schedules"] == []
    expect(page.locator("#schedules-status")).to_contain_text("desligados")
    expect(page.locator("#schedules-create")).to_be_hidden()
    page.locator("#exports-kind").select_option("fleet.asset_list.csv")
    page.locator("#exports-kind-filter").select_option("VEHICLE")
    page.locator("#exports-state").select_option("ACTIVE")
    view = capture_panel_response(page, "/reports/exports/request", lambda: page.locator("#exports-request").click(), 202)
    job = view["export"]
    assert job["state"] == "QUEUED" and not view["replayed"]
    report = str(uuid.UUID(job["export_id"]))
    filters = {"kind": "VEHICLE", "state": "ACTIVE"}
    assert job["parameters"] == filters
    expect(page.locator("#exports-detail")).to_contain_text("Na fila")
    expect(page.locator("#exports-download")).to_be_hidden()
    listed = capture_panel_response(page, "/reports/exports/list", lambda: page.locator("#exports-load").click())
    route = "/reports/exports/" + report
    assert len(listed["items"]) == 1
    first = listed["items"][0]
    if first["state"] in ("QUEUED", "RUNNING"):
        assert all(first.get(key) is None for key in ("media_type", "sha256", "report_serial", "row_count", "byte_count"))
    detail = capture_panel_response(page, route + "/read", lambda: page.locator("#exports-list button").click())
    if detail["state"] in ("QUEUED", "RUNNING"):
        assert all(detail.get(key) is None for key in ("media_type", "sha256", "report_serial", "row_count", "byte_count"))
    for key in ("kind", "requested_at", "parameters", "parameters_digest", "export_id"):
        assert job[key] == listed["items"][0][key] == detail[key], key
    expect(page.locator("#exports-detail")).to_contain_text(report)
    foreign_file = origin + "/v1/orgs/" + foreign + route
    for suffix in ("/read", "/access"):
        denied = context.request.post(foreign_file + suffix, headers=headers, data={})
        assert denied.status == 404 and "capability" not in denied.json() and "export_id" not in denied.json()
    open_section(page, "audit")
    page.locator("#audit-action").fill("rpt.export.requested")
    page.locator("#audit-category").select_option("AUDIT")
    page.locator("#audit-target_id").fill(report)
    page.locator("#audit-load").click()
    log = page.locator("#audit-list")
    expect(log.locator("li")).to_have_count(1)
    expect(log).to_contain_text("Exportação solicitada")
    page.locator("#audit-target_id").fill(asset)
    page.locator("#audit-load").click()
    expect(page.locator("#audit-status")).to_contain_text("Nenhum evento encontrado")
    expect(log.locator("li")).to_have_count(0)
    print("PASS: requester export queue, cross-company refusal and exact audit filters")
    if not EXPORT_STORAGE:
        expect(page.locator("#exports-download")).to_be_hidden()
        refused = context.request.post(origin + "/v1/orgs/" + org + route + "/access", headers=headers, data={})
        assert refused.status == 409 and refused.json()["error"]["code"] == "EXPORT_NOT_READY"
        return

    deadline = time.monotonic() + 30
    while True:
        open_section(page, "exports")
        current = capture_panel_response(page, route + "/read", lambda: page.locator("#exports-refresh").click())
        if current["state"] == "READY":
            break
        assert current["state"] in ("QUEUED", "RUNNING") and time.monotonic() < deadline, "Local export did not become ready"
        page.wait_for_timeout(250)
    expect(page.locator("#exports-download")).to_be_visible()
    with page.expect_download() as saved:
        grant = capture_panel_response(page, route + "/access", lambda: page.locator("#exports-download").click())
    assert saved.value.suggested_filename.endswith("-frota.zip")
    private_file = Path(saved.value.path())
    assert private_file.stat().st_size == current["byte_count"]
    assert hashlib.sha256(private_file.read_bytes()).hexdigest() == current["sha256"]
    with zipfile.ZipFile(private_file) as archive:
        assert set(archive.namelist()) == {"assets.csv", "manifest.json"}
        manifest = json.loads(archive.read("manifest.json"))
        assert manifest["organization_id"] == org and manifest["export_id"] == report
        assert manifest["filters"] == filters and manifest["row_count"] == 1
        assert asset.encode() in archive.read("assets.csv")
    assert grant["capability"] not in page.content()
    denied = context.request.post(foreign_file + "/content", headers=headers, data={"capability": grant["capability"]})
    assert denied.status == 404 and "content_base64" not in denied.json()
    open_section(page, "audit")
    page.locator("#audit-category").select_option("SENSITIVE_ACCESS")
    page.locator("#audit-action").fill("")
    page.locator("#audit-target_id").fill(report)
    page.locator("#audit-load").click()
    expect(log.locator("li")).to_have_count(2)
    expect(log).to_contain_text("Acesso à exportação autorizado")
    expect(log).to_contain_text("Arquivo de exportação entregue")
    assert page.evaluate("localStorage.length + sessionStorage.length") == 0
    print("PASS: worker, private ZIP with one active vehicle, wrong-tenant grant refused and both sensitive access records")

    # The anonymous verifier receives a digest only, even on the same host as a signed-in manager.
    open_section(page, "exports")
    page.locator('.report-options button[value="rpt.period_summary.pdf"]').click()
    created = capture_panel_response(page, "/reports/exports/request", lambda: page.locator("#exports-request").click(), 202)
    report = str(uuid.UUID(created["export"]["export_id"]))
    assert "report_serial" not in created["export"]
    route = "/reports/exports/" + report
    deadline = time.monotonic() + 45
    while True:
        current = capture_panel_response(page, route + "/read", lambda: page.locator("#exports-refresh").click())
        if current["state"] == "READY":
            break
        assert current["state"] in ("QUEUED", "RUNNING") and time.monotonic() < deadline, "PDF not ready"
        page.wait_for_timeout(500)
    serial = current["report_serial"]
    assert re.fullmatch("[0-9a-f]{32}", serial)
    expect(page.locator("#exports-data")).to_contain_text(serial)
    with page.expect_download() as pdf:
        page.locator("#exports-download").click()
    data = Path(pdf.value.path()).read_bytes()
    assert data.startswith(b"%PDF-1.4") and hashlib.sha256(data).hexdigest() == current["sha256"]
    with context.expect_page() as tab:
        page.locator("#exports-verify").click()
    check = tab.value
    state = check.locator("#proof-state")
    expect(state).to_have_text("Emissão localizada")
    assert check.url == origin+"/empresas/verificar/#"+serial+"/1"
    for file, message in [(data, "Arquivo íntegro"), (data + b" ", "Arquivo diferente")]:
        check.locator("#document").set_input_files(dict(name="original.pdf", mimeType="application/pdf", buffer=file))
        with check.expect_response(origin + "/v1/reports/verify") as posted:
            check.locator("#verify").click()
        proof = posted.value
        assert proof.status == 200
        assert not ({"authorization", "referer", "cookie"} & proof.request.all_headers().keys())
        assert proof.request.post_data_json == dict(serial=serial, page=1, sha256=hashlib.sha256(file).hexdigest())
        expect(state).to_have_text(message)
        expect(check.locator("#proof-fields")).to_contain_text("Pixels da página")
        if file == data:
            expect(check.locator("#proof-preview")).to_be_visible()
        else:
            expect(check.locator("#proof-preview")).to_be_hidden()
    check.close()
    print("PASS: authenticated PDF issue, private download, public QR landing and byte-exact verification")

    # The stock flow above has one approved 40 L dispense. Bind its volume
    # to a real published index, checking both receipts and the private file.
    open_section(page, "exports")
    page.locator('.report-options button[value="rpt.fueling_statement.pdf"]').click()
    page.locator("#exports-period_start").fill("2000-01-01")
    page.locator("#exports-period_end").fill("2099-12-31")

    def issue_part(button):
        job = capture_panel_response(page, "/reports/exports/request", lambda: page.locator(button).click(), 202)
        suffix = "/reports/exports/" + str(uuid.UUID(job["export"]["export_id"])) + "/read"
        until = time.monotonic() + 45
        while True:
            item = capture_panel_response(page, suffix, lambda: page.locator("#exports-refresh").click())
            if item["state"] == "READY":
                break
            assert item["state"] in ("QUEUED", "RUNNING") and time.monotonic() < until, item["state"]
            page.wait_for_timeout(500)
        assert item["row_count"] == 1 and re.fullmatch("[0-9a-f]{32}", item["report_serial"])
        with page.expect_download() as part:
            page.locator("#exports-download").click()
        content = Path(part.value.path()).read_bytes()
        assert hashlib.sha256(content).hexdigest() == item["sha256"]
        return item["report_serial"], content

    index, contents = issue_part("#exports-request")
    assert b"volume=1 first=1 last=1 sha256=" in contents
    page.locator("#exports-volume").select_option("1")
    receipt, contents = issue_part("#exports-volume-issue")
    assert len({serial, index, receipt}) == 3
    assert contents.count(b"src=INTERNAL_TANK") == 1
    assert b"qty=40000(L) cents=24000" in contents and asset.encode() in contents
    page.locator("#exports-index").click()
    expect(page.locator("#exports-data")).to_contain_text(index)
    print("PASS: private index, volume and original internal fueling match across three independent PDF receipts")


def browser_checks(origin, dsn):
    with sync_playwright() as p:
        browser = p.chromium.launch(headless=True)
        context = browser.new_context(timezone_id="America/Sao_Paulo", ignore_https_errors=True, viewport={"width": 1440, "height": 1000})
        page = context.new_page()
        errors = []
        page.on("pageerror", lambda error: errors.append(str(error)))
        created = context.request.post(origin + "/v1/accounts/keys", data={"username": "emp" + secrets.token_hex(6)}, headers=synthetic_client())
        assert created.status == 201, "Synthetic account creation failed: " + str(created.status) + " " + str(created.json().get("error", {}).get("code", "unknown"))
        account_key = created.json()["account_key"]
        # Without the module, the form must not submit the key natively.
        blocked = context.new_page()
        blocked.route("**/assets/main.*.js", lambda route: route.abort())
        blocked.goto(origin + "/empresas/")
        blocked.locator("#account-key").fill(account_key)
        blocked.locator("#account-key").press("Enter")
        blocked.wait_for_timeout(300)
        assert account_key not in blocked.url and "account-key" not in blocked.url, "Key reached the URL"
        assert blocked.locator("#login-button").is_disabled(), "Native sign-in enabled without the module"
        blocked.close()
        page.on("requestfailed", lambda r: errors.append(r.failure) if "/empresas/assets/" in r.url else None)
        page.goto(origin + "/empresas/")
        assert not errors, errors
        expect(page.locator("#login-button")).to_be_enabled()
        expect(page.locator("#login-view")).to_be_visible()
        page.locator("#account-key").fill("abv_invalid_" + secrets.token_hex(8))
        page.locator("#account-key").press("Enter")
        expect(page.locator("#login-error")).to_contain_text("A chave tem 32 caracteres")
        page.locator("#account-key").fill("".join(secrets.choice("abcdefghjkmnpqrstuvwxyz23456789") for _ in range(32)))
        page.locator("#account-key").press("Enter")
        expect(page.locator("#login-error")).to_have_text("Nenhuma conta usa essa chave. Confira se você copiou a chave inteira.")
        expect(page.locator("#account-key")).to_have_value("")
        assert page.evaluate("document.activeElement.id") == "account-key", "Refused sign-in lost focus"
        assert page.locator("#live-status").inner_text() == "", "Refusal announced twice"
        page.locator("#account-key").fill(account_key)
        csrf = capture_panel_login(page, lambda: page.locator("#account-key").press("Enter"))
        expect(page.locator("#page-title")).to_have_text("Nenhuma empresa por aqui ainda")
        directory = context.request.post(origin + "/v1/org-access/contexts/list", data={"limit": 100}, headers={"Origin": origin, "X-CSRF": csrf})
        assert directory.status == 200, "Current context discovery failed: " + str(directory.status) + " " + str(directory.json().get("error", {}).get("code", "unknown"))
        expect(page.locator("#account-key")).to_have_value("")
        cookies = context.cookies()
        company = next(c for c in cookies if c["name"] == "__Host-empresas-session")
        assert company["secure"] and company["httpOnly"] and company["sameSite"] == "Strict" and company["path"] == "/"
        assert page.evaluate("localStorage.length + sessionStorage.length") == 0
        assert account_key not in page.locator("body").inner_text()
        with page.expect_response(lambda response: response.url.endswith("/org-access/session/logout")) as signed_out:
            page.locator("#logout-button").click()
        assert signed_out.value.ok, "Logout was not acknowledged: " + str(signed_out.value.status)
        expect(page.locator("#login-view")).to_be_visible()
        refused = context.request.post(origin + "/v1/org-access/session/read", data={},
                    headers={"Origin": origin, "X-CSRF": csrf, "Cookie": company["name"] + "=" + company["value"]})
        assert refused.status == 401, "Logged-out company cookie replay returned " + str(refused.status)
        assert refused.headers.get("cache-control") == "no-store"
        page.locator("#account-key").fill(account_key)
        page.locator("#login-button").click()
        expect(page.locator("#page-title")).to_have_text("Nenhuma empresa por aqui ainda")
        page.reload()
        expect(page.locator("#login-view")).to_be_visible()
        assert page.locator("#workspace").is_hidden(), "Reload restored private UI without in-memory CSRF"
        page.screenshot(path=Path(tempfile.gettempdir()) / "enterprise-plat008-login-desktop.png", full_page=True)
        page.set_viewport_size({"width": 390, "height": 844})
        assert page.evaluate("document.documentElement.scrollWidth <= innerWidth"), "Mobile horizontal overflow"
        page.screenshot(path=Path(tempfile.gettempdir()) / "enterprise-plat008-login-mobile.png", full_page=True)
        print("PASS: no native key submission, refused-login focus, actual TLS/PostGIS account login, company cookie, logout/reuse, reload guard and responsive login")

        page.set_viewport_size({"width": 1440, "height": 1000})
        # Shell-only injected ports isolate keyboard and stale-response behavior.
        # The shipped main.ts composes the real account-bound context API.
        shell = re.sub(r'<script type="module"[^>]+/main\.[^>]+></script>', "", (DIST / "index.html").read_text())
        page.route("**/empresas/", lambda request: request.fulfill(status=200, body=shell, content_type="text/html"))
        page.goto(origin + "/empresas/")
        # The menu and the search of the shared frame stay as shipped.
        app = next((DIST / "assets").glob("app.*.js")).name
        page.evaluate("""async ({app}) => {
          const {mountCompany} = await import('/empresas/assets/'+app);
          const accountId='7b0e2a54-0000-4000-8000-000000000001';
          const organizations=[
            {id:'7b0e2a54-0000-4000-8000-000000000002',membershipId:'7b0e2a54-0000-4000-8000-000000000003',name:'Empresa A sintética'},
            {id:'7b0e2a54-0000-4000-8000-000000000004',membershipId:'7b0e2a54-0000-4000-8000-000000000005',name:'Empresa B sintética'}
          ];
          const session={authenticated:true,deadline:Date.now()+3600000,async read(){return {accountId};},forget(){this.authenticated=false;},async signIn(){this.authenticated=true;return {accountId};},async signOut(){this.forget();}};
          window.fixtureMode='ready';
          const source={async list(){if(window.fixtureMode==='empty')return {accountId,organizations:[]};return {accountId,organizations};},
            async authorize(account,id){window.authorizeCalls=(window.authorizeCalls||0)+1;if(window.fixtureMode==='foreign')return {accountId:'7b0e2a54-0000-4000-8000-000000000009',organization:organizations[0]};return {accountId:account,organization:organizations.find(o=>o.id===id)};}};
          window.fixtureController=mountCompany(document,window,session,source);
        }""", {"app": app})
        expect(page.locator("#page-title")).to_have_text("Escolha sua empresa")
        select = page.get_by_label("Empresa atual", exact=True)
        # Arrow keys on the closed select only choose; the button opens (WCAG 3.2.2).
        select.focus()
        select.press("ArrowDown")
        select.press("ArrowDown")
        page.wait_for_timeout(200)
        expect(page.locator("#page-title")).to_have_text("Escolha sua empresa")
        assert page.evaluate("document.activeElement.id") == "organization-select", "Arrow key changed context"
        select.press("ArrowUp")
        page.keyboard.press("Tab")
        assert page.evaluate("document.activeElement.id") == "organization-open"
        page.keyboard.press("Enter")
        expect(page.locator("#selected-company")).to_have_text("Empresa A sintética")
        expect(page.locator("#selected-company")).to_be_visible()
        assert page.evaluate("document.activeElement.id") == "page-title"
        select.focus()
        select.press("ArrowDown")
        page.keyboard.press("Tab")
        page.keyboard.press("Enter")
        expect(page.locator("#selected-company")).to_have_text("Empresa B sintética")
        assert "Empresa A sintética" not in page.locator("#workspace").inner_text()
        # Returning to the tab rechecks authority without moving focus or
        # re-announcing an unchanged state.
        select.focus()
        page.evaluate("""() => {
          window.liveMutations = 0;
          new MutationObserver(() => window.liveMutations++).observe(document.getElementById('live-status'), {childList: true, characterData: true, subtree: true});
          window.recheckBase = window.authorizeCalls;
          document.dispatchEvent(new Event('visibilitychange'));
        }""")
        page.wait_for_function("window.authorizeCalls > window.recheckBase")
        page.wait_for_timeout(200)
        assert page.evaluate("document.activeElement.id") == "organization-select", "Tab return stole focus"
        assert page.evaluate("window.liveMutations") == 0, "Tab return re-announced an unchanged state"
        expect(page.locator("#selected-company")).to_have_text("Empresa B sintética")
        page.set_viewport_size({"width": 1440, "height": 1000})
        page.screenshot(path=Path(tempfile.gettempdir()) / "enterprise-plat008-workspace-desktop.png", full_page=True)
        page.set_viewport_size({"width": 390, "height": 844})
        page.screenshot(path=Path(tempfile.gettempdir()) / "enterprise-plat008-workspace-mobile.png", full_page=True)
        assert page.evaluate("document.documentElement.scrollWidth <= innerWidth"), "Workspace horizontal overflow"
        overview = page.locator("#overview-link")
        expect(overview).to_be_hidden()
        page.get_by_role("button", name="Menu", exact=True).click()
        expect(overview).to_be_visible()
        overview.click()
        expect(page.locator("#page-title")).to_have_text("Escolha sua empresa")
        assert page.evaluate("document.documentElement.scrollWidth <= innerWidth"), "Mobile navigation overflow"
        page.set_viewport_size({"width": 1440, "height": 1000})
        page.evaluate("window.fixtureMode='foreign'")
        select.select_option("7b0e2a54-0000-4000-8000-000000000002")
        page.locator("#organization-open").click()
        expect(page.locator("#page-title")).to_have_text("Acesso não disponível")
        expect(page.locator("#selected-company")).to_be_hidden()
        assert "Empresa B sintética" not in page.locator("#workspace").inner_text()
        page.evaluate("window.fixtureMode='empty'; history.replaceState({},'', '/empresas/'); dispatchEvent(new PopStateEvent('popstate'))")
        expect(page.locator("#page-title")).to_have_text("Nenhuma empresa por aqui ainda")
        assert page.locator("h1:visible").count() == 1
        # A tab-return recheck that changes the state still announces and focuses it.
        page.evaluate("window.fixtureMode='ready'; document.dispatchEvent(new Event('visibilitychange'))")
        expect(page.locator("#page-title")).to_have_text("Escolha sua empresa")
        expect(page.locator("#live-status")).to_have_text("Escolha sua empresa")
        assert page.evaluate("document.activeElement.id") == "page-title", "Changed recheck lost focus"
        page.evaluate("dispatchEvent(new PageTransitionEvent('pageshow', {persisted:true}))")
        expect(page.locator("#login-view")).to_be_visible()
        expect(page.locator("#selected-company")).to_be_hidden()
        expect(page.locator("#account-key")).to_have_value("")
        assert not errors, "Browser JavaScript errors occurred"
        print("PASS: keyboard selection, A/B isolation, quiet tab-return recheck, mobile overview link, authority denial, empty state, focus, responsive shell and restored-page guard")
        context.close()
        employee_checks(browser, origin, dsn)
        setup_checks(browser, origin, dsn)
        browser.close()


def setup_checks(browser, origin, dsn):
    """Actual setup/settings HTTP and browser behavior; all records are synthetic."""
    context = browser.new_context(timezone_id="America/Sao_Paulo", ignore_https_errors=True, viewport={"width": 1440, "height": 1000})
    page = context.new_page()
    errors = []
    page.on("pageerror", lambda _error: errors.append("setup browser error"))
    page.on("dialog", lambda dialog: dialog.accept())

    def create_account(prefix):
        response = context.request.post(origin + "/v1/accounts/keys", data={"username": prefix[:8] + secrets.token_hex(6)}, headers=synthetic_client())
        assert response.status == 201, "Synthetic setup account creation failed"
        created = response.json()
        personal = context.request.post(origin + "/v1/accounts/keys/login", data={"account_key": created["account_key"]})
        assert personal.status == 200, "Synthetic setup account identity was not issued by its source"
        return {"account_key": created["account_key"], "account_id": personal.json()["account"]["account_id"]}

    owner = create_account("setupowner")
    owner_key = owner["account_key"]
    csrf = ""

    def sign_in(key):
        nonlocal csrf
        try:
            page.locator("#account-key").fill(key)
        except PlaywrightError:
            raise AssertionError("Synthetic setup sign-in field unavailable") from None
        csrf = capture_panel_login(page, lambda: page.locator("#login-button").click())

    def post(path, body=None, status=200):
        response = context.request.post(origin + path, data=body or {}, headers={"Origin": origin, "X-CSRF": csrf})
        assert response.status == status, "Setup source request failed: " + path + " status " + str(response.status)
        assert response.headers.get("cache-control") == "no-store", "Setup source response is cacheable"
        return response.json()

    def read(org_id):
        return post("/v1/orgs/" + org_id + "/settings/read")

    def database_value(statement, args=()):
        with psycopg.connect(dsn) as connection:
            return connection.execute(statement, args).fetchone()[0]

    def change_fixture(statement, args=(), org_id=None):
        with psycopg.connect(dsn) as connection:
            if org_id:
                connection.execute("SELECT set_config('anpfuel.org_id',%s,true)", (org_id,))
            connection.execute(statement, args)

    def no_private_storage():
        assert page.evaluate("localStorage.length + sessionStorage.length") == 0, "Private browser state was persisted"
        assert owner_key not in page.locator("body").text_content(), "Account key entered private UI"

    def create_draft(name):
        page.locator("#setup-name").fill(name)
        page.locator("#setup-time-zone").select_option("America/Cuiaba")
        page.locator("#setup-unit-name").fill("Unidade sintética de configuração")
        for kind in ["delivery", "carrier", "services", "farm"]:
            page.locator("#setup-kind-" + kind).uncheck()
        page.locator("#setup-kind-other").check()
        page.locator("#setup-terms").check()

    # The first acknowledgement is dropped only after the real server commits.
    # The retry must preserve the exact submitted bytes, not just the visible fields.
    creation_requests, creations = [], []
    def creation_reply(route):
        creation_requests.append(route.request.post_data)
        response = route.fetch()
        assert response.status == 201, "Source creation failed before the simulated lost acknowledgement"
        creations.append(response.json())
        if len(creation_requests) in (1, 3):
            route.abort("failed")
        else:
            route.fulfill(response=response)

    page.route("**/v1/org-access/organizations/create", creation_reply)
    page.goto(origin + "/empresas/criar/")
    expect(page.locator("#login-view")).to_be_visible()
    sign_in(owner_key)
    expect(page.locator("#setup-create-form")).to_be_visible()
    expect(page.locator("h1:visible")).to_have_count(1)
    assert page.evaluate("document.activeElement.id") == "setup-title", "Setup entry did not focus its visible primary heading"
    name_a = "Empresa sintética de configuração A " + secrets.token_hex(3)
    create_draft(name_a)
    page.locator("#setup-create-submit").click()
    expect(page.locator("#setup-retry")).to_be_visible()
    page.locator("#setup-retry").click()
    expect(page.locator("#setup-detail")).to_be_visible()
    assert len(creation_requests) == 2 and creation_requests[0] == creation_requests[1], "Creation retry changed its immutable intent"
    org_a = creations[0]["organization_id"]
    creator_member = creations[0]["membership_id"]
    assert creations[1]["organization_id"] == org_a and creations[1].get("replayed") is True
    assert database_value("SELECT count(*) FROM org_onboarding_commands WHERE org_id=%s AND kind='CREATED'", (org_a,)) == 1
    expect(page.locator("#setup-organization-name")).to_have_text(name_a)
    assert read(org_a)["organization"]["state"] == "PENDING_SETUP"
    assert read(org_a)["context"]["capability_enabled"] is False
    expect(page.locator("#setup-capability-note")).to_contain_text("aprovação")
    assert read(org_a)["data_mode"] == "PILOT"
    expect(page.locator("#setup-reference")).to_contain_text(org_a)
    expect(page.locator("#setup-reference")).not_to_contain_text(owner_key)
    expect(page.locator("#setup-activate")).to_be_disabled()
    expect(page.locator("#setup-open-workspace")).to_be_hidden()
    native = post("/v1/org-access/contexts/list", {"limit": 100})
    assert all(item["id"] != org_a for item in native["organizations"]), "Setup changed operational context eligibility"
    no_private_storage()

    # A second committed creation loses its answer across reload. The fresh
    # directory resumes its persisted organization without a replacement create.
    page.locator("#create-company-link").click()
    expect(page.locator("#setup-create-form")).to_be_visible()
    name_b = "Empresa sintética de configuração B " + secrets.token_hex(3)
    create_draft(name_b)
    page.locator("#setup-create-submit").click()
    expect(page.locator("#setup-retry")).to_be_visible()
    assert len(creation_requests) == 3
    org_b = creations[-1]["organization_id"]
    page.reload()
    expect(page.locator("#login-view")).to_be_visible()
    assert name_a not in page.locator("body").text_content() and name_b not in page.locator("body").text_content()
    sign_in(owner_key)
    expect(page.locator("#setup-directory-list").get_by_role("button", name="Retomar " + name_b, exact=True)).to_be_visible()
    page.locator("#setup-directory-list").get_by_role("button", name="Retomar " + name_b, exact=True).click()
    expect(page.locator("#setup-organization-name")).to_have_text(name_b)
    assert len(creation_requests) == 3, "Reload recovery created a replacement organization"
    assert database_value("SELECT count(*) FROM org_onboarding_commands WHERE actor_id=%s AND kind='CREATED'", (read(org_b)["context"]["account_id"],)) == 2
    assert page.url.endswith("/empresas/organizacoes/" + org_b + "/configuracao/")
    page.reload()
    expect(page.locator("#login-view")).to_be_visible()
    sign_in(owner_key)
    expect(page.locator("#setup-detail")).to_be_visible()
    expect(page.locator("#setup-organization-name")).to_have_text(name_b)

    # The operator fixture, not the panel, enables only the owned test roots.
    enable_test_operator_capability(dsn, org_a)
    enable_test_operator_capability(dsn, org_b)
    change_fixture("UPDATE organizations SET display_name='',revision=revision+1 WHERE org_id=%s AND state='PENDING_SETUP'", (org_b,), org_b)
    page.locator("#setup-refresh").click()
    expect(page.locator("#setup-panel")).to_have_attribute("aria-busy", "false")
    assert "name" in read(org_b)["setup"]["missing"], "Persisted missing-name checklist was hidden"
    assert page.locator("#setup-checklist").inner_text().strip(), "Incomplete checklist is inaccessible"
    incomplete = post("/v1/orgs/" + org_b + "/organization/activate", {
        "schema_version": 1, "operation_id": str(uuid.uuid4()), "revision": read(org_b)["root_revision"]}, 409)
    assert incomplete["error"]["code"] == "ORG_SETUP_INCOMPLETE"
    assert read(org_b)["organization"]["state"] == "PENDING_SETUP", "Incomplete source activated early"
    # Repair only the synthetic corruption above before reading the directory.
    # A membership directory with an unnamed company is rejected as a whole.
    change_fixture("UPDATE organizations SET display_name=%s,revision=revision+1 WHERE org_id=%s AND state='PENDING_SETUP'", (name_b, org_b), org_b)
    assert read(org_b)["organization"]["name"] == name_b

    page.evaluate("path => {history.pushState({},'',path); dispatchEvent(new PopStateEvent('popstate'));}", "/empresas/organizacoes/" + org_a + "/configuracao/")
    expect(page.locator("#setup-organization-name")).to_have_text(name_a)
    expect(page.locator("#setup-activate")).to_be_enabled()
    expect(page.locator("#setup-reference")).to_be_hidden()
    expect(page.locator("#setup-reference")).to_be_empty()
    expect(page.locator("#setup-open-workspace")).to_be_hidden()
    activation_requests = []
    def activation_reply(route):
        activation_requests.append(route.request.post_data)
        response = route.fetch()
        assert response.status == 200, "Source activation failed"
        if len(activation_requests) == 1:
            route.abort("failed")
        else:
            route.fulfill(response=response)
    page.route("**/v1/orgs/" + org_a + "/organization/activate", activation_reply)
    page.locator("#setup-activate").click()
    expect(page.locator("#setup-retry")).to_be_visible()
    page.locator("#setup-retry").click()
    expect(page.locator("#setup-panel")).to_have_attribute("aria-busy", "false")
    expect(page.locator("#setup-retry")).to_be_hidden()
    assert len(activation_requests) == 2 and activation_requests[0] == activation_requests[1], "Activation retry changed identity or root revision"
    assert read(org_a)["organization"]["state"] == "ACTIVE"
    assert database_value("SELECT count(*) FROM org_onboarding_commands WHERE org_id=%s AND kind='ACTIVATED'", (org_a,)) == 1

    # A fresh membership read must succeed before entering a newly activated company.
    page.locator("#setup-open-workspace").press("Enter")
    expect(page.locator("#selected-company")).to_have_text(name_a)
    expect(page.locator("#scope-note")).to_contain_text("Piloto gratuito")
    assert not offered(page, "ops")
    tracks = "/v1/orgs/" + org_a + "/integrations/trackers/"
    expect(page.locator("#trackers-panel")).to_be_hidden()
    post(tracks + "list", status=404)
    # Write entitlement is checked before the pilot-specific route guard.
    denied = post(tracks + "save", {
        "schema_version": 1, "operation_id": str(uuid.uuid4()), "provider": "test-only",
        "asset_id": str(uuid.uuid4()), "label": "Test", "device_code": "TEST-1", "expected_seconds": 3,
    }, status=403)
    assert denied["error"]["code"] == "ENTITLEMENT_REQUIRED"
    assert database_value("SELECT count(*) FROM org_vehicle_trackers WHERE org_id=%s", (org_a,)) == 0
    print("PASS: pilot owner cannot read receipt times or register equipment via the panel or direct company API")
    open_section(page, "employees")
    page.locator("#employee-create > summary").click()
    expect(page.locator("#employee-email")).to_be_hidden()
    expect(page.locator("#employee-phone")).to_be_hidden()
    page.locator("#employee-name").fill("EQUIPE-001")
    page.locator("#employee-registration").fill("ID-001")
    page.locator("#employee-review").click()
    expect(page.locator("#employee-status")).to_have_text("Nenhum possível duplicado encontrado. Confirme para salvar.")
    page.locator("#employee-save").click()
    expect(page.locator("#employee-detail-name")).to_have_text("EQUIPE-001")
    expect(page.locator("#employee-access")).to_have_attribute("aria-busy", "false")
    # Exercise the manager-to-driver handoff with an independent account and cookie.
    page.locator("#invitation-role").select_option("DRIVER:SELF")
    page.locator("#invitation-issue").click()
    expect(page.locator("#invitation-delivery")).to_be_visible()
    qr = page.locator("#delivery-qr")
    expect(qr).to_be_visible()
    assert qr.evaluate("""c => {
        const pixel = (x, y) => c.getContext('2d').getImageData(x, y, 1, 1).data[0];
        return c.width >= 174 && c.width === c.height && pixel(0, 0) === 255 && pixel(25, 25) === 0;
    }""")
    code = page.locator("#delivery-code").input_value()
    assert code.startswith("AIN1.") and code not in page.url
    page.locator("#delivery-close").click()
    expect(page.locator("#delivery-code")).to_have_value("")
    expect(qr).to_be_hidden()
    assert qr.evaluate("c => c.width === 0 && c.height === 0")
    with browser.new_context(timezone_id="America/Sao_Paulo", ignore_https_errors=True) as recipient:
        user = create_account("pilotdrv")
        proof = recipient.request.post(origin + "/v1/accounts/keys/login", data={"account_key": user["account_key"], "purpose": "company_web"})
        assert proof.status == 200
        session = proof.json()["session"]
        signed_in = recipient.request.post(origin + "/v1/org-access/session/login", headers={"Origin": origin},
            data={"family_id": session["family_id"], "access_token": session["access_token"]})
        assert signed_in.status == 200
        headers = {"Origin": origin, "X-CSRF": signed_in.json()["csrf_token"]}
        def employee(path, payload):
            return recipient.request.post(origin + "/v1/org-access/" + path, headers=headers, data=payload)
        preview = employee("invitations/preview", {"code": code})
        assert preview.status == 200
        receipt = employee("invitations/accept", {"schema_version": 1, "operation_id": str(uuid.uuid4()),
                          "code": code, "consent": True, "consent_digest": preview.json()["consent_digest"]})
        assert receipt.status == 200 and receipt.json()["membership_state"] == "ACTIVE"
        companies = employee("contexts/list", {"limit": 100}).json()["organizations"]
        assert len(companies) == 1 and companies[0]["id"] == org_a and companies[0]["data_mode"] == "PILOT"
        membership = companies[0]["membership_id"]
        assert membership != creator_member
        current = employee("contexts/read", {"organization_id": org_a, "membership_id": membership})
        assert current.status == 200 and "idn.employee.manage" not in current.json()["permissions"]
        assert employee("invitations/preview", {"code": code}).status != 200
    print("PASS: approved PILOT owner creates an internal employee and issues a single-use driver invitation with isolated recipient context")
    open_section(page, "fleet")
    page.locator("#fleet-load").click()
    page.locator("#fleet-new").click()
    expect(page.locator("#fleet-plate")).to_be_hidden()
    expect(page.locator("#fleet-serial")).to_be_hidden()
    page.locator("#fleet-name").fill("FROTA-001")
    page.locator("#fleet-category").fill("Transporte")
    page.locator("#fleet-unit").select_option(index=1)
    page.locator("#fleet-product").select_option("DIESEL_S10")
    page.locator("#fleet-capacity").fill("180,5")
    page.locator("#fleet-number").fill("F-001")
    page.locator("#fleet-save").click()
    expect(page.locator("#fleet-heading")).to_have_text("FROTA-001")
    open_section(page, "overview")
    page.locator("#overview-load").click()
    expect(page.locator("#overview-next")).to_contain_text("veículo")
    page.locator("#company-settings-link").click()
    expect(page.locator("#setup-organization-name")).to_have_text(name_a)

    def named_member(account_id, label, role):
        employee, member, assignment = str(uuid.uuid4()), str(uuid.uuid4()), str(uuid.uuid4())
        with psycopg.connect(dsn) as connection:
            connection.execute("SELECT set_config('anpfuel.org_id',%s,true)", (org_a,))
            connection.execute("INSERT INTO org_employee_identities(org_id,id,state) VALUES(%s,%s,'ACTIVE')", (org_a, employee))
            connection.execute("INSERT INTO org_employee_profiles(org_id,employee_id,display_name) VALUES(%s,%s,%s)", (org_a, employee, label))
            connection.execute("INSERT INTO org_memberships(org_id,id,employee_id,account_id,access_model,state) VALUES(%s,%s,%s,%s,'EXISTING_ACCOUNT','INVITED')", (org_a, member, employee, account_id))
            connection.execute("INSERT INTO org_role_assignments(org_id,id,membership_id,role,scope_type,scope_target,valid_from,assigned_by,reason) VALUES(%s,%s,%s,%s,%s,%s,clock_timestamp(),%s,'Synthetic browser member')", (org_a, assignment, member, role, "SELF" if role == "DRIVER" else "ORG", member if role == "DRIVER" else org_a, creator_member))
            connection.execute("UPDATE org_memberships SET state='ACTIVE',revision=revision+1 WHERE org_id=%s AND id=%s", (org_a, member))
        return member

    reader, driver = create_account("setupreader"), create_account("setupdriver")
    reader_id = reader.get("account_id") or reader.get("account", {}).get("account_id")
    driver_id = driver.get("account_id") or driver.get("account", {}).get("account_id")
    assert reader_id and driver_id, "Synthetic account response lacks account binding"
    reader_member = named_member(reader_id, "Pessoa sintética de consulta", "APPROVER")
    driver_member = named_member(driver_id, "Pessoa sintética substituta", "DRIVER")
    page.locator("#setup-refresh").click()
    expect(page.locator("#setup-panel")).to_have_attribute("aria-busy", "false")
    page.locator("#setup-members-load").click()
    expect(page.locator("#setup-billing-primary option[value='" + reader_member + "']")).to_have_count(1)
    expected_values = deepcopy(read(org_a)["values"])
    expected_values.update(time_zone="America/Sao_Paulo")
    expected_values["policies"].update(intake_window_days=7, invitation_validity_days=14, require_invitation_confirmation=True)
    for responsibility in ["review_fallback", "platform_notices", "data_protection", "billing"]:
        expected_values["responsibilities"][responsibility] = {"primary": reader_member, "substitute": driver_member}
        page.locator("#setup-" + responsibility + "-primary").select_option(reader_member)
        page.locator("#setup-" + responsibility + "-substitute").select_option(driver_member)
    page.locator("#setup-billing-primary").focus()
    page.keyboard.press("Home")
    page.keyboard.press("ArrowDown")
    assert page.evaluate("document.activeElement.id") == "setup-billing-primary", "Named choice stole keyboard focus"
    assert page.url.endswith("/empresas/organizacoes/" + org_a + "/configuracao/"), "Named choice changed organization"
    page.locator("#setup-billing-primary").select_option(reader_member)
    page.locator("#setup-settings-time-zone").select_option("America/Sao_Paulo")
    for field, value in {"setup-intake-days": "7", "setup-invitation-days": "14"}.items():
        page.locator("#" + field).fill(value)
    page.locator("#setup-invitation-confirmation").check()
    page.locator("#setup-reason").fill("Alteração sintética completa de configuração")
    settings_requests, settings_responses = [], []
    role_state = database_value("SELECT jsonb_agg(to_jsonb(r) ORDER BY id)::text FROM org_role_assignments r WHERE org_id=%s", (org_a,))
    def settings_reply(route):
        settings_requests.append(route.request.post_data)
        response = route.fetch()
        settings_responses.append(response.json())
        assert response.status == 200, "Actual settings command failed"
        if len(settings_requests) == 1:
            route.abort("failed")
        else:
            route.fulfill(response=response)
    page.route("**/v1/orgs/" + org_a + "/settings/change", settings_reply)
    page.locator("#setup-save").click()
    expect(page.locator("#setup-retry")).to_be_visible()
    page.locator("#setup-retry").click()
    expect(page.locator("#setup-panel")).to_have_attribute("aria-busy", "false")
    expect(page.locator("#setup-retry")).to_be_hidden()
    assert len(settings_requests) == 2 and settings_requests[0] == settings_requests[1], "Settings retry changed complete intent"
    assert settings_responses[-1].get("replayed") is True
    assert read(org_a)["values"] == expected_values, "One or more current settings fields were lost or changed"
    assert database_value("SELECT jsonb_agg(to_jsonb(r) ORDER BY id)::text FROM org_role_assignments r WHERE org_id=%s", (org_a,)) == role_state, "Naming responsibilities granted or changed authority"
    assert reader_member not in page.locator("body").inner_text() and driver_member not in page.locator("body").inner_text(), "Picker exposed editable membership UUIDs"
    page.unroute("**/v1/orgs/" + org_a + "/settings/change", settings_reply)
    page.locator("#setup-history-load").click()
    expect(page.locator("#setup-history-list").get_by_role("button").first).to_be_visible()
    history = post("/v1/orgs/" + org_a + "/settings/history", {"limit": 100})
    assert len(history["items"]) >= 2, "Settings history omitted persisted versions"
    page.locator("#setup-history-list").get_by_role("button").last.click()
    expect(page.locator("#setup-history-detail")).to_be_visible()
    assert page.locator("#setup-history-values").inner_text().strip(), "Historical values are not accessible"
    assert read(org_a)["organization"]["state"] == "ACTIVE"

    # Another valid writer advances the server revision before this draft saves.
    page.locator("#setup-intake-days").fill("8")
    page.locator("#setup-reason").fill("Rascunho sintético em conflito")
    concurrent = read(org_a)
    changed = deepcopy(concurrent["values"])
    changed["policies"]["intake_window_days"] = 9
    post("/v1/orgs/" + org_a + "/settings/change", {"schema_version": 1, "operation_id": str(uuid.uuid4()), "revision": concurrent["revision"], "values": changed, "reason": "Alteração concorrente sintética"})
    with page.expect_response(lambda response: response.url.endswith("/settings/change")) as conflicted:
        page.locator("#setup-save").click()
    assert conflicted.value.status == 409, "Stale settings draft did not conflict"
    expect(page.locator("#setup-panel")).to_have_attribute("aria-busy", "false")
    expect(page.locator("#setup-status")).not_to_have_text("")
    assert read(org_a)["values"]["policies"]["intake_window_days"] == 9, "Stale draft overwrote current settings"
    page.locator("#setup-refresh").click()
    expect(page.locator("#setup-intake-days")).to_have_value("9")
    no_private_storage()
    page.screenshot(path=Path(tempfile.gettempdir()) / "enterprise-org014-settings-desktop.png", full_page=True)
    page.set_viewport_size({"width": 390, "height": 844})
    assert page.evaluate("document.documentElement.scrollWidth <= innerWidth"), "Setup/settings mobile overflow"
    page.locator("#setup-history-load").focus()
    page.keyboard.press("Enter")
    expect(page.locator("#setup-history-list").get_by_role("button").first).to_be_visible()
    page.screenshot(path=Path(tempfile.gettempdir()) / "enterprise-org014-settings-mobile.png", full_page=True)
    page.evaluate("path => {history.pushState({},'',path); dispatchEvent(new PopStateEvent('popstate'));}", "/empresas/organizacoes/" + org_b + "/configuracao/")
    expect(page.locator("#setup-detail")).to_be_visible()
    expect(page.locator("#setup-intake-days")).to_have_value("15")
    expect(page.locator("#setup-reason")).to_have_value("")
    assert page.locator("#setup-billing-primary option[value='" + reader_member + "']").count() == 0, "Organization A's named choices reached B"
    page.evaluate("path => {history.pushState({},'',path); dispatchEvent(new PopStateEvent('popstate'));}", "/empresas/organizacoes/" + org_a + "/configuracao/")
    expect(page.locator("#setup-organization-name")).to_have_text(name_a)
    expect(page.locator("#setup-intake-days")).to_have_value("9")

    # The UI was authorized before the server proof became stale; the real write
    # refusal must clear every private draft instead of leaving a reusable form.
    change_fixture("UPDATE company_web_sessions SET authenticated_at=authenticated_at-interval '20 minutes',created_at=created_at-interval '20 minutes',expires_at=expires_at-interval '20 minutes' WHERE account_id=%s AND revoked_at IS NULL", (read(org_a)["context"]["account_id"],))
    page.locator("#setup-reason").fill("Tentativa sintética com confirmação vencida")
    stale = capture_panel_response(page, "/settings/change", lambda: page.locator("#setup-save").click(), 401)
    assert stale["error"]["code"] == "FRESH_AUTH_REQUIRED"
    expect(page.locator("#login-view")).to_be_visible()
    expect(page.locator("#setup-detail")).to_be_hidden()
    assert name_a not in page.locator("body").text_content()
    assert "Pessoa sintética de consulta" not in page.locator("body").text_content()
    expect(page.locator("#setup-name")).to_have_value("")
    expect(page.locator("#setup-reason")).to_have_value("")
    no_private_storage()
    sign_in(reader["account_key"])
    page.evaluate("path => {history.pushState({},'',path); dispatchEvent(new PopStateEvent('popstate'));}", "/empresas/organizacoes/" + org_a + "/configuracao/")
    expect(page.locator("#setup-organization-name")).to_have_text(name_a)
    assert page.locator("#setup-save").is_hidden() or page.locator("#setup-save").is_disabled(), "Read-only member received write controls"
    page.locator("#setup-history-load").click()
    expect(page.locator("#setup-history-list").get_by_role("button").first).to_be_visible()
    page.locator("#logout-button").click()
    expect(page.locator("#login-view")).to_be_visible()
    expect(page.locator("#setup-name")).to_have_value("")
    expect(page.locator("#setup-reason")).to_have_value("")
    assert "Pessoa sintética de consulta" not in page.locator("body").text_content()
    no_private_storage()

    # Replaced-account, foreign URL and late response checks use the real API.
    outsider = create_account("setupoutsider")
    sign_in(owner_key)
    page.evaluate("path => {history.pushState({},'',path); dispatchEvent(new PopStateEvent('popstate'));}", "/empresas/organizacoes/" + org_a + "/configuracao/")
    expect(page.locator("#setup-detail")).to_be_visible()
    held = []
    def hold_read(route):
        response = route.fetch()
        assert response.status == 200
        held.append((route, response))
    page.route("**/v1/orgs/" + org_a + "/settings/read", hold_read)
    page.locator("#setup-refresh").click()
    deadline = time.monotonic() + 10
    while not held:
        assert time.monotonic() < deadline, "Late-response fixture did not reach the real source"
        page.wait_for_timeout(25)
    page.locator("#logout-button").click()
    expect(page.locator("#login-view")).to_be_visible()
    sign_in(outsider["account_key"])
    for route, response in held:
        try:
            route.fulfill(response=response)
        except PlaywrightError as failure:
            # The live transport aborts old work on logout; Chromium may have
            # already discarded that interception before its delayed reply.
            assert any(part in str(failure) for part in ("Invalid InterceptionId", "Request is already handled")), "Unexpected delayed-response completion failure"
    page.unroute("**/v1/orgs/" + org_a + "/settings/read", hold_read)
    page.wait_for_timeout(100)
    assert name_a not in page.locator("body").text_content(), "Late prior-account settings reappeared"
    with page.expect_response(lambda response: response.url.endswith("/settings/read")) as foreign:
        page.evaluate("path => {history.pushState({},'',path); dispatchEvent(new PopStateEvent('popstate'));}", "/empresas/organizacoes/" + org_a + "/configuracao/")
    assert foreign.value.status == 404, "Foreign setup selector disclosed source data"
    expect(page.locator("#setup-detail")).to_be_hidden()
    assert name_a not in page.locator("body").text_content()
    no_private_storage()

    # A dirty form must still lose private authority on tab return. Use an
    # ordinary ADMIN member so revocation never removes the last owner.
    editor = create_account("setupeditor")
    editor_id = editor.get("account_id") or editor.get("account", {}).get("account_id")
    assert editor_id, "Synthetic editor account lacks source identity"
    editor_member = named_member(editor_id, "Pessoa sintética de configuração", "ADMIN")
    probe_context = browser.new_context(timezone_id="America/Sao_Paulo", ignore_https_errors=True, viewport={"width": 1280, "height": 900})
    probe = probe_context.new_page()
    probe.on("pageerror", lambda _error: errors.append("dirty setup browser error"))
    probe.goto(origin + "/empresas/organizacoes/" + org_a + "/configuracao/")
    expect(probe.locator("#login-view")).to_be_visible()
    try:
        probe.locator("#account-key").fill(editor["account_key"])
    except PlaywrightError:
        raise AssertionError("Synthetic editor sign-in field unavailable") from None
    probe.locator("#login-button").click()
    expect(probe.locator("#setup-detail")).to_be_visible()
    expect(probe.locator("#setup-save")).to_be_enabled()
    probe.locator("#setup-intake-days").fill("10")
    probe.locator("#setup-reason").fill("Rascunho privado antes de revogação")
    change_fixture("UPDATE org_role_assignments SET ended_at=clock_timestamp(),revision=revision+1 WHERE org_id=%s AND membership_id=%s AND ended_at IS NULL", (org_a, editor_member), org_a)
    with probe.expect_response(lambda response: response.url.endswith("/settings/read")) as rechecked:
        probe.evaluate("document.dispatchEvent(new Event('visibilitychange'))")
    assert rechecked.value.status == 403, "Dirty tab return skipped current role authority"
    expect(probe.locator("#setup-detail")).to_be_hidden()
    expect(probe.locator("#setup-reason")).to_have_value("")
    assert name_a not in probe.locator("body").text_content(), "Revoked dirty setup retained private source metadata"
    assert probe.evaluate("localStorage.length + sessionStorage.length") == 0
    probe_context.close()
    assert not errors, "Setup browser JavaScript errors occurred"
    context.close()
    print("PASS: actual TLS/ordinary PostGIS setup creation/retry/reload recovery, default-off capability, persisted incomplete checklist, activation replay, all settings/pickers/history/conflict, read-only/foreign/session/dirty-revocation/late-response isolation, keyboard and mobile")

def budget_checks(page, context, origin, headers, dsn, org, foreign, asset):
    """Only server-listed active targets are offered; decimal text stays exact."""
    root = origin + "/v1/orgs/"
    endpoint = "/budgets/lines/"
    open_section(page, "budgets")
    page.locator("#budgets-load").click()
    expect(page.locator("#budgets-status")).to_have_text("Ainda não há limites cadastrados.")
    page.locator("#budgets-new summary").click()
    dimension = page.locator("#budgets-dimension")
    target = page.locator("#budgets-target")
    dimension.select_option("UNIT")
    expect(target).to_contain_text("Unidade de teste")
    dimension.select_option("EMPLOYEE")
    expect(target).to_contain_text("Pessoa sintética")
    dimension.select_option("COST_CENTRE")
    expect(target).not_to_contain_text("Pessoa sintética")
    dimension.select_option("ASSET")
    target.select_option(asset)
    expect(target.locator("option:checked")).to_contain_text("SYN-01")
    page.locator("#budgets-start").fill("2026-08-01")
    page.locator("#budgets-end").fill("2026-09-01")
    page.locator("#budgets-limit").fill("1200,35")
    page.locator("#budgets-category").select_option("FUEL")
    created = capture_panel_response(page, endpoint + "create", lambda: page.locator("#budgets-save").click())
    assert not created["replayed"]
    expect(page.locator("#budgets-status")).to_contain_text("Limite cadastrado")
    listing = page.locator("#budgets-list")
    expect(listing).to_contain_text("1.200,35")
    expect(listing).to_contain_text("SYN-01")
    assert asset not in listing.inner_text()
    fields = dict(operation_id=created["line_id"], schema_version=1, dimension="ASSET", target_id=asset,
                  period_start="2026-08-01", period_end="2026-09-01", limit_centavos="120035", category="FUEL")
    replay = context.request.post(root + org + endpoint + "create", headers=headers, data=fields)
    assert replay.status == 200 and replay.json()["replayed"]
    fields["operation_id"] = str(uuid.uuid4())
    assert context.request.post(root + foreign + endpoint + "create", headers=headers, data=fields).status == 404
    with psycopg.connect(dsn) as db:
        db.execute("SELECT set_config('anpfuel.org_id',%s,true)", (org,))
        assert db.execute("""SELECT limit_centavos, category, asset_id::text, period_end::text
             FROM org_budget_lines WHERE org_id=%s""", (org,)).fetchall() == [(120035, "FUEL", asset, "2026-09-01")]
    print("PASS: authorized budget choices, exact decimal limit, exclusive boundary, one replay and foreign-asset denial")


def supplier_checks(page, dsn, org):
    """EMP-FLEET-009: register, refuse a taken document, keep a masked CPF, archive."""
    root = "/fleet/suppliers/"
    station = str(uuid.uuid4())
    with psycopg.connect(dsn) as db:
        db.execute("INSERT INTO directory_stations(id,display_name,state) VALUES(%s,'POSTO SINTÉTICO NORTE','MT')", (station,))
        db.execute("INSERT INTO directory_identifiers(id,station_id,kind,normalized_value) VALUES(gen_random_uuid(),%s,'CNPJ','12ABC34501DE35')", (station,))

    def field(key):
        return page.locator("#suppliers-" + key)

    status, listing = field("status"), field("list")
    open_section(page, "suppliers")
    field("load").click()
    expect(status).to_have_text("Ainda não há fornecedores cadastrados.")
    open_section(page, "suppliers")
    field("new").click()
    expect(field("heading")).to_be_focused()
    open_section(page, "suppliers")
    field("kind-workshop").check()
    expect(field("station-cnpj")).to_be_hidden()
    open_section(page, "suppliers")
    field("name").fill("Oficina Sintética")
    open_section(page, "suppliers")
    field("document").fill("529.982.247-25")
    open_section(page, "suppliers")
    created = capture_panel_response(page, root + "create", lambda: field("save").click(), 201)
    expect(status).to_have_text("Fornecedor cadastrado.")
    expect(field("detail")).to_be_hidden()
    expect(listing).to_contain_text("CPF ***.***.***-25")
    open_section(page, "suppliers")
    field("new").click()
    open_section(page, "suppliers")
    field("kind-station").check()
    open_section(page, "suppliers")
    field("name").fill("Posto Sintético")
    open_section(page, "suppliers")
    field("document").fill("52998224725")
    open_section(page, "suppliers")
    capture_panel_response(page, root + "create", lambda: field("save").click(), 409)
    expect(status).to_contain_text("já tem este documento")
    expect(field("name")).to_have_value("Posto Sintético")
    open_section(page, "suppliers")
    field("document").fill("12.ABC.345/01DE-35")
    open_section(page, "suppliers")
    field("station-cnpj").fill("12.ABC.345/01DE-35")
    open_section(page, "suppliers")
    field("station-find").click()
    expect(field("station")).to_have_text("Vinculado a POSTO SINTÉTICO NORTE")
    open_section(page, "suppliers")
    capture_panel_response(page, root + "create", lambda: field("save").click(), 201)
    expect(listing.locator("li")).to_have_count(2)
    expect(listing).to_contain_text("CNPJ 12.ABC.345/01DE-35")
    expect(listing).to_contain_text("No mapa como POSTO SINTÉTICO NORTE")
    page.get_by_label("Editar Oficina Sintética").click()
    expect(field("document")).to_have_value("***.***.***-25")
    open_section(page, "suppliers")
    field("city").fill("Sorriso")
    open_section(page, "suppliers")
    field("state").select_option("MT")
    open_section(page, "suppliers")
    capture_panel_response(page, root + created["supplier_id"] + "/update", lambda: field("save").click())
    expect(listing).to_contain_text("Sorriso · MT")
    if os.environ.get("EMP_PANEL_SCREENSHOTS"):
        open_section(page, "suppliers")
        page.locator("#suppliers-panel").screenshot(path=str(Path(os.environ["EMP_PANEL_SCREENSHOTS"]) / "suppliers.png"))
    field("kind").select_option("STATION")
    open_section(page, "suppliers")
    field("search").click()
    expect(listing.locator("li")).to_have_count(1)
    capture_panel_response(page, "/archive", lambda: page.get_by_label("Arquivar Posto Sintético").click())
    expect(status).to_contain_text("Fornecedor arquivado")
    open_section(page, "suppliers")
    field("kind").select_option("")
    open_section(page, "suppliers")
    field("situation").select_option("archived")
    open_section(page, "suppliers")
    field("search").click()
    expect(listing).to_contain_text("Arquivado em")
    expect(listing.get_by_role("button")).to_have_count(0)
    open_section(page, "suppliers")
    field("situation").select_option("use")
    open_section(page, "suppliers")
    field("search").click()
    expect(listing).to_contain_text("Oficina Sintética")
    with psycopg.connect(dsn) as db:
        db.execute("SELECT set_config('anpfuel.org_id',%s,true)", (org,))
        assert db.execute("SELECT document, municipality, revision FROM org_suppliers WHERE org_id=%s AND id=%s",
                          (org, created["supplier_id"])).fetchall() == [("52998224725", "Sorriso", 2)]
        assert db.execute("SELECT display_name FROM directory_stations WHERE id=%s", (station,)).fetchone() == ("POSTO SINTÉTICO NORTE",)
    print("PASS: supplier registry, taken document, masked CPF kept on edit, catalog station link, filters and archive")
    return created["supplier_id"]


def delegation_checks(page, dsn, org, browser, origin, member_name, member_key):
    """EMP-AUTH-007: the owner lends a role, the substitute gains it at once and loses it at once."""
    root = "/v1/orgs/" + org + "/delegations/"

    def field(key):
        return page.locator("#delegations-" + key)

    status, listing = field("status"), field("list")
    open_section(page, "delegations")
    field("load").click()
    expect(status).to_have_text("Nenhuma substituição valendo ou agendada.")
    open_section(page, "delegations")
    field("new").press("Enter")
    expect(field("heading")).to_be_focused()
    open_section(page, "delegations")
    field("reason").fill("Férias")
    open_section(page, "delegations")
    field("search").fill(member_name)
    open_section(page, "delegations")
    field("search").press("Enter")
    expect(field("member")).to_be_focused()
    expect(field("reason")).to_have_value("Férias")
    open_section(page, "delegations")
    field("member").select_option(label=member_name)
    expect(field("role").locator("option[value='OWNER'], option[value='ADMIN']")).to_have_count(0)
    open_section(page, "delegations")
    field("role").select_option("FLEET_MANAGER")
    open_section(page, "delegations")
    field("end").fill(field("end").get_attribute("max"))
    open_section(page, "delegations")
    created = capture_panel_response(page, root + "create", lambda: field("save").click(), 201)
    expect(status).to_contain_text("Substituição criada")
    expect(field("new")).to_be_focused()
    expect(listing).to_contain_text("Você passou para " + member_name + " · Valendo")
    context = browser.new_context(timezone_id="America/Sao_Paulo", ignore_https_errors=True)
    try:
        person, errors = context.new_page(), []
        person.on("pageerror", lambda error: errors.append(str(error)))
        person.goto(origin + "/empresas/")
        person.locator("#account-key").fill(member_key)
        capture_panel_login(person, lambda: person.locator("#login-button").click())

        def reopen():
            """The received role changes what the panel offers only after a new read of the company."""
            expect(person.locator("#organization-open")).to_be_enabled()
            person.locator("#organization-select").select_option(org)
            person.locator("#organization-open").click()
            open_section(person, "fleet")
            person.locator("#fleet-load").click()
            expect(person.locator("#fleet-list")).to_contain_text("Caminhão sintético")

        reopen()
        # Creating a vehicle also needs the names of the units (B-BR-EMP-730).
        open_section(person, "fleet")
        expect(person.locator("#fleet-new")).to_be_visible()
        open_section(person, "imports")
        assert offered(person, "imports") and not offered(person, "roles")
        open_section(person, "notices")
        person.locator("#notices-unread").click()
        expect(person.locator("#notices-list")).to_contain_text("recebeu por tempo limitado")
        capture_panel_response(page, root + created["id"] + "/revoke", lambda: listing.get_by_role("button").click())
        expect(status).to_contain_text("Substituição encerrada")
        expect(listing).to_be_hidden()
        reopen()
        expect(person.locator("#fleet-new")).to_be_hidden()
        assert not offered(person, "imports")
        assert not errors, "Browser error for the substitute: " + "; ".join(errors)
    finally:
        context.close()
    open_section(page, "delegations")
    field("history").click()
    expect(listing).to_contain_text("Encerrada em")
    expect(listing.get_by_role("button")).to_have_count(0)
    with psycopg.connect(dsn) as db:
        db.execute("SELECT set_config('anpfuel.org_id',%s,true)", (org,))
        assert db.execute("SELECT role, revision, ended_at IS NOT NULL FROM org_delegations WHERE org_id=%s AND id=%s",
                          (org, created["id"])).fetchall() == [("FLEET_MANAGER", 2, True)]
    print("PASS: a lent role reaches the substitute at once, never includes roles, and ends at once")


def structure_checks(page, dsn, org):
    """EMP-ORG-015: edit, team links, a refused archive and a restore on the actual API."""
    root = "/v1/orgs/" + org + "/"
    status, detail, saved = page.locator("#structure-status"), page.locator("#structure-detail"), "Alterações salvas."
    open_section(page, "structure")
    page.locator("#structure-load").click()
    expect(page.locator("#structure-list")).to_contain_text("Unidade")
    page.locator("#structure-new summary").click()
    page.locator("#structure-new-name").fill("Filial norte")
    page.locator("#structure-new-code").fill("FN-1")
    unit = capture_panel_response(page, root + "units/create", lambda: page.locator("#structure-create-save").click(), 201)["unit_id"]
    expect(status).to_have_text("Unidade: cadastro salvo.")
    # The same code again: the server names the field and the typed text stays.
    page.locator("#structure-new summary").click()
    page.locator("#structure-new-name").fill("Outra filial")
    page.locator("#structure-new-code").fill("fn-1")
    page.locator("#structure-create-save").click()
    expect(status).to_have_text("Este código já está em uso ou foi usado por outro cadastro.")
    expect(page.locator("#structure-new-name")).to_have_value("Outra filial")
    page.get_by_role("button", name="Abrir Filial norte").click()
    expect(page.locator("#structure-heading")).to_be_focused()
    page.locator("#structure-edit-name").fill("Filial centro-norte")
    page.locator("#structure-edit-save").click()
    expect(status).to_have_text(saved)
    page.locator("#structure-kind").select_option("teams")
    expect(status).to_have_text("Nenhum registro nesta consulta.")
    page.locator("#structure-new summary").click()
    page.locator("#structure-new-name").fill("Turno da noite")
    page.locator("#structure-new-unit").select_option(unit)
    team = capture_panel_response(page, root + "teams/create", lambda: page.locator("#structure-create-save").click(), 201)["team_id"]
    page.get_by_role("button", name="Abrir Turno da noite").click()
    expect(page.locator("#structure-members")).to_have_text("Nenhum integrante nesta equipe.")
    page.locator("#structure-find").click()
    person = page.locator("#structure-person option", has_text="Pessoa sintética").first
    who, name = person.get_attribute("value"), person.inner_text().split(" · ")[0]
    page.locator("#structure-person").select_option(who)
    page.locator("#structure-join-save").click()
    expect(page.locator("#structure-members")).to_contain_text(name)
    page.locator("#structure-move").click()
    expect(status).to_contain_text("ainda está em uso")
    expect(detail).to_be_visible()
    page.get_by_role("button", name="Retirar " + name + " da equipe").click()
    expect(page.locator("#structure-members")).to_have_text("Nenhum integrante nesta equipe.")
    page.locator("#structure-move").click()
    expect(status).to_have_text("Cadastro arquivado. O histórico foi mantido.")
    page.locator("#structure-filter").select_option("ARCHIVED")
    page.get_by_role("button", name="Abrir Turno da noite").click()
    page.locator("#structure-move").click()
    expect(status).to_have_text("Cadastro restaurado.")
    page.locator("#structure-kind").select_option("cost-centres")
    page.locator("#structure-filter").select_option("ACTIVE")
    page.locator("#structure-new summary").click()
    page.locator("#structure-new-name").fill("Entregas urbanas")
    page.locator("#structure-new-code").fill("CC-10")
    capture_panel_response(page, root + "cost-centres/create", lambda: page.locator("#structure-create-save").click(), 201)
    with psycopg.connect(dsn) as db:
        db.execute("SELECT set_config('anpfuel.org_id',%s,true)", (org,))
        assert db.execute("SELECT name,code FROM org_units WHERE org_id=%s AND id=%s", (org, unit)).fetchone() == ("Filial centro-norte", "FN-1")
        assert db.execute("SELECT state,(SELECT count(*) FROM org_team_links m WHERE (m.org_id,m.team_id)=(t.org_id,t.id)) FROM org_teams t WHERE org_id=%s AND id=%s", (org, team)).fetchone() == ("ACTIVE", 1)
    print("PASS: unit, team, member links and cost centre created, changed, archived and restored from the panel, with refusals explained")


def people_checks(page, context, origin, headers, org, person):
    """EMP-IDN: correct a record and join two records of one person, on the actual API."""
    status = page.locator("#people-status")
    open_section(page, "people")
    page.locator("#people-load").click()
    page.locator("#people-list li", has_text=person).get_by_role("button").click()
    expect(page.locator("#people-heading")).to_be_focused()
    page.locator("#people-job").fill("Motorista noturno")
    kept = capture_panel_response(page, "/change", lambda: page.locator("#people-save").click())["employee_id"]
    expect(status).to_contain_text("Cadastro salvo.")
    repeated = person + " repetida"
    created = context.request.post(origin + "/v1/orgs/" + org + "/employees/create", headers=headers, data={
        "schema_version": 1, "operation_id": str(uuid.uuid4()), "display_name": repeated, "registration_number": "", "work_email": "repetida@example.test",
        "work_phone": "", "job_title": "", "home_unit_id": ""})
    assert created.status == 201, created.text()
    open_section(page, "people")
    page.locator("#people-email").fill("repetida@example.test")
    page.locator("#people-save").click()
    expect(status).to_contain_text("Convites pendentes foram cancelados")
    page.locator("#people-load").click()
    page.locator("#people-list li", has_text=repeated).get_by_role("button").click()
    # The same name and address as another record is asked about before it is saved.
    page.locator("#people-name").fill(person)
    page.locator("#people-save").click()
    expect(status).to_contain_text("Já existe um cadastro parecido.")
    page.locator("#people-different").check()
    page.locator("#people-save").click()
    expect(page.locator("#people-other option").first).to_contain_text("Parecido: " + person)
    page.locator("#people-compare").click()
    expect(page.locator("#people-effect")).to_be_focused()
    page.locator("#people-join-reason").fill("Mesma pessoa, teste sintético")
    outcome = capture_panel_response(page, "/merge/confirm", lambda: page.locator("#people-join-save").click())
    expect(status).to_have_text("Cadastros unificados. O histórico dos dois foi mantido.")
    assert (outcome["source_id"], outcome["survivor_id"]) == (created.json()["employee_id"], kept)
    page.locator("#people-filter").select_option("TERMINATED")
    page.locator("#people-list").get_by_role("button").first.click()
    expect(page.locator("#people-facts")).to_contain_text("Unificado em outro cadastro")
    expect(page.locator("#people-edit")).to_be_hidden()
    print("PASS: employee record corrected, repeated record compared and joined, closed record kept read-only")


def licence_checks(page, dsn, org, person):
    """EMP-IDN-014: the control, a valid and an expired licence, and the removal, on the actual API."""
    def field(key):
        return page.locator("#people-licence" + key)

    open_section(page, "people")
    page.locator("#people-filter").select_option("ACTIVE")
    page.locator("#people-list li", has_text=person).get_by_role("button").click()
    expect(field("-state")).to_be_hidden()
    open_section(page, "people")
    field("-load").click()
    expect(field("-state")).to_have_text("O controle de CNH está desligado. Nenhum dado de CNH é guardado.")
    expect(field("-form")).to_be_hidden()
    open_section(page, "people")
    capture_panel_response(page, "/maintenance/plans/save", lambda: field("-control").click())
    expect(field("-state")).to_have_text("CNH não informada.")
    expect(field("-state")).to_be_focused()
    open_section(page, "people")
    field("-b").check()
    open_section(page, "people")
    field("-d").check()
    open_section(page, "people")
    field("-expiry").fill("2099-05-31")
    open_section(page, "people")
    capture_panel_response(page, "/driver-profile/change", lambda: field("-save").click())
    expect(field("-state")).to_contain_text("CNH válida até 31/05/2099. Categorias: B, D.")
    open_section(page, "people")
    field("-expiry").fill("2020-01-31")
    open_section(page, "people")
    capture_panel_response(page, "/driver-profile/change", lambda: field("-save").click())
    expect(field("-state")).to_contain_text("CNH vencida em 31/01/2020.")
    expect(page.locator("#people-status")).to_contain_text("a validade já passou")
    if os.environ.get("EMP_PANEL_SCREENSHOTS"):
        open_section(page, "people")
        field("").screenshot(path=str(Path(os.environ["EMP_PANEL_SCREENSHOTS"]) / "licence.png"))
    open_section(page, "people")
    capture_panel_response(page, "/driver-profile/change", lambda: field("-erase").click())
    expect(field("-state")).to_have_text("CNH não informada.")
    open_section(page, "people")
    capture_panel_response(page, "/maintenance/plans/save", lambda: field("-control").click())
    expect(field("-form")).to_be_hidden()
    with psycopg.connect(dsn) as db:
        db.execute("SELECT set_config('anpfuel.org_id',%s,true)", (org,))
        assert db.execute("SELECT licence_categories,licence_expiry_day,revision FROM org_driver_profiles WHERE org_id=%s", (org,)).fetchall() == [([], None, 3)]
    print("PASS: licence control turned on, licence saved, shown as expired, erased, control turned off")


def vehicle_checks(page, dsn, org, vehicle):
    """EMP-FLT: stop, return, reserve and block one vehicle on the actual API."""
    status = page.locator("#vehicles-status")
    open_section(page, "vehicles")
    page.locator("#vehicles-load").click()
    page.locator("#vehicles-list li", has_text=vehicle).get_by_role("button").click()
    expect(page.locator("#vehicles-heading")).to_be_focused()
    page.locator("#vehicles-book summary").click()
    page.locator("#vehicles-from").fill("2098-01-10T08:00")
    page.locator("#vehicles-to").fill("2098-01-10T18:00")
    page.locator("#vehicles-purpose").fill("Viagem sintética")
    page.locator("#vehicles-sure").check()
    capture_panel_response(page, "/reservations/request", lambda: page.locator("#vehicles-book-save").click(), 201)
    expect(page.locator("#vehicles-bookings")).to_contain_text("Viagem sintética")
    page.locator("#vehicles-bookings").get_by_role("button", name="Cancelar reserva").click()
    expect(page.locator("#vehicles-bookings")).to_contain_text("Cancelada")
    page.locator("#vehicles-hold summary").click()
    page.locator("#vehicles-hold-note").fill("Vistoria sintética")
    capture_panel_response(page, "/blocks/create", lambda: page.locator("#vehicles-hold-save").click(), 201)
    expect(page.locator("#vehicles-holds")).to_contain_text("Vistoria sintética")
    page.locator("#vehicles-free-reason").fill("Vistoria concluída")
    page.locator("#vehicles-holds").get_by_role("button").click()
    expect(page.locator("#vehicles-holds")).to_contain_text("Encerrado")
    with psycopg.connect(dsn) as db:
        db.execute("SELECT set_config('anpfuel.org_id',%s,true)", (org,))
        assert db.execute("SELECT count(*) FROM org_assets WHERE org_id=%s AND state='ACTIVE'", (org,)).fetchone()[0] >= 1
    expect(status).not_to_have_text("")
    print("PASS: vehicle reserved, cancelled, blocked and released from the panel")


def reach_checks(browser, page, origin, headers, dsn, org, vehicle, member_name, member_key):
    """B-BR-EMP-700 and 701: a supervisor of one unit works in the panel on that part only."""
    def post(tail, status=200, **data):
        reply = page.context.request.post(origin + "/v1/orgs/" + org + "/" + tail, headers=headers, data=data)
        assert reply.status == status, "Reach fixture failed: " + tail + " " + reply.text()[:200]
        return reply.json()

    with psycopg.connect(dsn) as db:
        db.execute("SELECT set_config('anpfuel.org_id',%s,true)", (org,))
        unit, asset = db.execute("SELECT unit_id::text,id::text FROM org_assets WHERE org_id=%s AND name=%s", (org, vehicle)).fetchone()
        member = db.execute("""SELECT m.id::text FROM org_memberships m JOIN org_employee_profiles p ON
            (p.org_id,p.employee_id)=(m.org_id,m.employee_id) WHERE m.org_id=%s AND p.display_name=%s""", (org, member_name)).fetchone()[0]
        away = db.execute("SELECT id::text FROM org_units WHERE org_id=%s AND id<>%s AND state='ACTIVE' LIMIT 1", (org, unit)).fetchone()
    away = away[0] if away else post("units/create", 201, schema_version=1, operation_id=str(uuid.uuid4()), name="Filial de outro alcance", code="FOA-1")["unit_id"]
    # Another branch's vehicle, which this supervisor must never see.
    hidden = "Veículo de outra filial " + secrets.token_hex(2)
    post("fleet/assets/create", 201, schema_version=1, operation_id=str(uuid.uuid4()), kind="VEHICLE", name=hidden, fleet_number="OUT-" + secrets.token_hex(2),
         plate="", serial_number="", usage_basis="DISTANCE", unit_id=away, category={"new_label": "Outro"},
         tanks=[{"role": "MAIN", "capacity_milli": "50000", "products": ["DIESEL_S10"]}], expected_consumption=[])
    post("roles/assign", 201, schema_version=1, operation_id=str(uuid.uuid4()), membership_id=member, role="SUPERVISOR", scope="UNIT", target_id=unit,
         reason="Supervisão da filial")
    context = browser.new_context(timezone_id="America/Sao_Paulo", ignore_https_errors=True)
    try:
        person, errors = context.new_page(), []
        person.on("pageerror", lambda error: errors.append(str(error)))
        person.goto(origin + "/empresas/")
        person.locator("#account-key").fill(member_key)
        capture_panel_login(person, lambda: person.locator("#login-button").click())
        person.locator("#organization-select").select_option(org)
        person.locator("#organization-open").click()
        expect(person.locator("#scope-note")).to_contain_text("cobre uma parte da empresa")
        for key in ("fleet", "missions", "trips", "checks"):
            assert offered(person, key), key
        for key in ("budgets", "roles", "fuels", "employees"):
            assert not offered(person, key), key
        person.locator("#overview-load").click()
        expect(person.locator("#overview-summary")).to_contain_text("Missões abertas")
        expect(person.locator("#overview-summary")).not_to_contain_text("Convites")
        expect(person.locator("#overview-progress")).not_to_contain_text(hidden)
        open_section(person, "fleet")
        person.locator("#fleet-type-filter").select_option("VEHICLE")
        person.locator("#fleet-load").click()
        expect(person.locator("#fleet-list")).to_contain_text(vehicle)
        expect(person.locator("#fleet-list")).not_to_contain_text(hidden)
        expect(person.locator("#fleet-new")).to_be_hidden()
        person.locator("#fleet-search").fill(hidden)
        person.locator("#fleet-filter button").click()
        expect(person.locator("#fleet-list")).to_have_text("Nenhum resultado nesta consulta.")
        person.locator("#fleet-search").fill(vehicle.upper())
        person.locator("#fleet-filter button").click()
        person.locator("#fleet-list li", has_text=vehicle).get_by_role("button").click()
        expect(person.locator("#fleet-heading")).to_have_text(vehicle)
        expect(person.locator("#fleet-fields")).to_contain_text("Disponibilidade agora")
        expect(person.locator("#fleet-mission")).to_be_hidden()
        assert not errors, "Browser error for the branch supervisor: " + "; ".join(errors)
    finally:
        context.close()
    print("PASS: a branch supervisor sees and searches only that branch, without creation")


def implement_checks(page, dsn, org, vehicle):
    """B-BR-EMP-672..674: a machine counted in hours, and an implement attached to a vehicle and taken off again."""
    def register(kind, name, number):
        open_section(page, "fleet")
        page.locator("#fleet-new").click()
        page.locator("#fleet-type").select_option(kind)
        page.locator("#fleet-name").fill(name)
        page.locator("#fleet-unit").select_option(index=1)
        page.locator("#fleet-category").fill("Agrícola")
        page.locator("#fleet-number").fill(number)

    open_section(page, "fleet")
    page.locator("#fleet-load").click()
    register("IMPLEMENT", "Arado sintético", "SYN-IMP")
    expect(page.locator("#fleet-product")).to_be_hidden()
    expect(page.locator("#fleet-basis")).to_be_hidden()
    open_section(page, "fleet")
    capture_panel_response(page, "/fleet/assets/create", lambda: page.locator("#fleet-save").click(), 201)
    expect(page.locator("#fleet-heading")).to_have_text("Arado sintético")
    expect(page.locator("#fleet-meter-form")).to_be_hidden()
    page.locator("#fleet-activate").click()
    expect(page.locator("#fleet-status")).to_have_text("Cadastro ativado.")
    register("MACHINE", "Trator sintético", "SYN-TRA")
    expect(page.locator("#fleet-basis")).to_have_value("HOURS")
    open_section(page, "fleet")
    page.locator("#fleet-product").select_option("DIESEL_S10")
    page.locator("#fleet-capacity").fill("90")
    page.locator("#fleet-save").click()
    expect(page.locator("#fleet-meter-label")).to_have_text("Horímetro atual em horas")
    page.locator("#fleet-meter").fill("1250:30")
    page.locator("#fleet-meter-form button").click()
    expect(page.locator("#fleet-status")).to_have_text("Leitura inicial registrada.")
    page.locator("#fleet-activate").click()
    expect(page.locator("#fleet-status")).to_have_text("Cadastro ativado.")

    open_section(page, "vehicles")
    page.locator("#vehicles-load").click()
    page.locator("#vehicles-list li", has_text=vehicle).get_by_role("button").click()
    expect(page.locator("#vehicles-links")).to_contain_text("Nenhum implemento engatado.")
    page.locator("#vehicles-acquisition summary").click()
    page.locator("#vehicles-acquired-at").fill("2026-01-10T08:00")
    capture_panel_response(page, "/acquisition/record", lambda: page.locator("#vehicles-acquisition-save").click())
    expect(page.locator("#vehicles-facts")).to_contain_text("Adquirido em 10/01/2026")
    page.locator("#vehicles-join summary").click()
    page.locator("#vehicles-pairs").click()
    page.locator("#vehicles-pair").select_option(label="Arado sintético · SYN-IMP")
    capture_panel_response(page, "/attachments/attach", lambda: page.locator("#vehicles-join-save").click(), 201)
    expect(page.locator("#vehicles-links")).to_contain_text("Arado sintético · Em vigor")
    page.locator("#vehicles-belonging-load").click()
    expect(page.locator("#vehicles-belongings")).to_contain_text("Unidade: Unidade de teste")
    if os.environ.get("EMP_PANEL_SCREENSHOTS"):
        page.locator("#vehicles-detail").screenshot(path=str(Path(os.environ["EMP_PANEL_SCREENSHOTS"]) / "implements.png"))
    page.locator("#vehicles-list li", has_text="Trator sintético").get_by_role("button").click()
    # Opening a record closes the forms of the one before it.
    expect(page.locator("#vehicles-heading")).to_have_text("Trator sintético")
    expect(page.locator("#vehicles-pairs")).to_be_enabled()
    page.locator("#vehicles-join summary").click()
    page.locator("#vehicles-pairs").click()
    page.locator("#vehicles-pair").select_option(label="Arado sintético · SYN-IMP")
    with page.expect_response(lambda r: r.url.endswith("/attachments/attach")) as refused:
        page.locator("#vehicles-join-save").click()
    assert refused.value.status == 409, refused.value.status
    page.locator("#vehicles-load").click()
    page.locator("#vehicles-list li", has_text=vehicle).get_by_role("button").click()
    page.locator("#vehicles-detach-reason").fill("Fim do plantio")
    page.locator("#vehicles-links").get_by_role("button", name="Desengatar").click()
    expect(page.locator("#vehicles-links")).to_contain_text("Arado sintético · Encerrado")
    expect(page.locator("#vehicles-links")).to_contain_text("Fim do plantio")
    with psycopg.connect(dsn) as db:
        db.execute("SELECT set_config('anpfuel.org_id',%s,true)", (org,))
        assert db.execute("SELECT r.value FROM org_meter_readings r JOIN org_meters m ON m.org_id=r.org_id AND m.id=r.meter_id WHERE m.org_id=%s AND m.kind='HOUR_METER'", (org,)).fetchall() == [(4501800,)]
    print("PASS: machine registered in hours, implement attached once, refused twice and taken off")
    transfer_checks(page, dsn, org)


def transfer_checks(page, dsn, org):
    """B-BR-EMP-675..678: the implement changes branch now, a second change is scheduled and undone."""
    open_section(page, "vehicles")
    page.locator("#vehicles-list li", has_text="Arado sintético").get_by_role("button").click()
    expect(page.locator("#vehicles-heading")).to_have_text("Arado sintético")
    expect(page.locator("#vehicles-move")).to_be_hidden()
    page.locator("#vehicles-belonging-load").click()
    page.locator("#vehicles-move summary").click()
    home = page.locator("#vehicles-move-unit option:checked").inner_text()
    away = page.locator("#vehicles-move-unit option:not(:checked)").first.inner_text()
    expect(page.locator("#vehicles-belongings")).to_contain_text(f"Unidade: {home}")
    page.locator("#vehicles-move-unit").select_option(label=away)
    page.locator("#vehicles-move-reason").fill("Safra no sul")
    capture_panel_response(page, "/transfers/create", lambda: page.locator("#vehicles-move-save").click(), 201)
    expect(page.locator("#vehicles-belongings")).to_contain_text(f"Unidade: {away}")
    expect(page.locator("#vehicles-moves")).to_contain_text(f"Transferência para {away} · sem centro de custo · Feita")
    page.locator("#vehicles-move summary").click()
    page.locator("#vehicles-move-unit").select_option(label=home)
    page.locator("#vehicles-move-at").fill("2099-01-10T08:00")
    page.locator("#vehicles-move-reason").fill("Volta para a matriz")
    capture_panel_response(page, "/transfers/create", lambda: page.locator("#vehicles-move-save").click(), 201)
    expect(page.locator("#vehicles-moves")).to_contain_text(f"{home} · sem centro de custo · Agendada")
    expect(page.locator("#vehicles-belongings")).to_contain_text("A partir de 10/01/2099")
    if os.environ.get("EMP_PANEL_SCREENSHOTS"):
        page.locator("#vehicles-belonging").screenshot(path=str(Path(os.environ["EMP_PANEL_SCREENSHOTS"]) / "transfers.png"))
    page.locator("#vehicles-moves").get_by_role("button").click()
    expect(page.locator("#vehicles-moves")).to_contain_text("Desfeita antes do início")
    with psycopg.connect(dsn) as db:
        db.execute("SELECT set_config('anpfuel.org_id',%s,true)", (org,))
        assert db.execute("SELECT u.name FROM org_asset_unit_periods p JOIN org_units u ON(u.org_id,u.id)=(p.org_id,p.unit_id) JOIN org_assets a ON(a.org_id,a.id)=(p.org_id,p.asset_id) WHERE p.org_id=%s AND a.fleet_number='SYN-IMP' ORDER BY p.valid_from", (org,)).fetchall() == [(home,), (away,)]
    print("PASS: vehicle moved to another branch, next move scheduled and undone")


def tenure_checks(page, dsn, org, vehicle):
    """EMP-FLEET-004: a rented truck, the refusal without an owner, and the purchase that ends the rent."""
    def field(key):
        return page.locator("#vehicles-" + key)

    open_section(page, "vehicles")
    field("load").click()
    open_section(page, "vehicles")
    field("list").locator("li", has_text=vehicle).get_by_role("button").click()
    expect(field("heading")).to_have_text(vehicle)
    expect(field("own")).to_be_hidden()
    open_section(page, "vehicles")
    field("tenure-load").click()
    expect(field("tenures")).to_have_text("Veículo próprio. Nenhuma mudança de posse registrada.")
    open_section(page, "vehicles")
    field("own").locator("summary").click()
    expect(field("own-supplier")).to_be_hidden()
    open_section(page, "vehicles")
    field("own-kind").select_option("RENTED")
    open_section(page, "vehicles")
    expect(field("own-supplier")).to_be_visible()
    assert field("own-supplier").evaluate("e => e.required && !e.checkValidity()")
    open_section(page, "vehicles")
    field("own-supplier").select_option(label="Oficina Sintética")
    open_section(page, "vehicles")
    field("own-contract").fill("12/2026")
    open_section(page, "vehicles")
    field("own-end").fill("2099-06-30")
    open_section(page, "vehicles")
    capture_panel_response(page, "/tenures/change", lambda: field("own-save").click(), 201)
    expect(field("status")).to_contain_text("Posse registrada")
    expect(field("tenures")).to_contain_text("Alugado · Oficina Sintética · em vigor")
    expect(field("tenures")).to_contain_text("Contrato 12/2026 · Término previsto em 30/06/2099")
    open_section(page, "vehicles")
    field("own").locator("summary").click()
    expect(field("own-supplier")).to_be_hidden()
    open_section(page, "vehicles")
    capture_panel_response(page, "/tenures/change", lambda: field("own-save").click(), 201)
    expect(field("tenures")).to_contain_text("Próprio · em vigor")
    expect(field("tenures").locator("li")).to_have_count(3)
    if os.environ.get("EMP_PANEL_SCREENSHOTS"):
        open_section(page, "vehicles")
        field("own").locator("summary").click()
        open_section(page, "vehicles")
        field("own-kind").select_option("LEASED")
        open_section(page, "vehicles")
        field("tenure").screenshot(path=str(Path(os.environ["EMP_PANEL_SCREENSHOTS"]) / "tenure.png"))
    with psycopg.connect(dsn) as db:
        db.execute("SELECT set_config('anpfuel.org_id',%s,true)", (org,))
        assert db.execute("SELECT kind,contract_reference FROM org_asset_tenures WHERE org_id=%s ORDER BY sequence", (org,)).fetchall() == [("RENTED", "12/2026"), ("OWNED", "")]
    print("PASS: rented vehicle needs its owner, then is bought, and the first period stays")


def import_checks(page, dsn, org):
    """UC-IMPORT-01: a pasted sheet is checked on the page, confirmed once, and each line answers for itself."""
    def field(key):
        return page.locator("#imports-" + key)

    def rows(db, query):
        db.execute("SELECT set_config('anpfuel.org_id',%s,true)", (org,))
        return db.execute(query, (org,)).fetchall()

    open_section(page, "imports")
    field("kind").select_option("VEHICLES")
    open_section(page, "imports")
    unit = capture_panel_response(page, "/settings/places/list", lambda: (field("text").fill(
        "Nome;Frota;Categoria;Combustível;Tanque;Hodômetro\n"
        "Caminhão importado;IMP-1;Pesados;Diesel S10;1.200;125.300,5\n"
        "Carro sem tanque;IMP-2;Leves;;;\n"
        "Repetido;IMP-1;Leves;;;\n"), field("read").click()), 200)["items"][0]
    expect(field("status")).to_contain_text("2 linhas prontas e 1 com problema")
    expect(field("problems-list")).to_contain_text("Linha 4 · Repetido")
    expect(field("problems-list")).to_contain_text("frota repetida na linha 2")
    open_section(page, "imports")
    field("unit").select_option(unit["id"])
    expect(field("waiting-list").locator("li").first).to_contain_text(unit["name"])
    if os.environ.get("EMP_PANEL_SCREENSHOTS"):
        open_section(page, "imports")
        page.locator("#imports-panel").screenshot(path=str(Path(os.environ["EMP_PANEL_SCREENSHOTS"]) / "imports-preview.png"))
    with psycopg.connect(dsn) as db:
        assert rows(db, "SELECT count(*) FROM org_assets WHERE org_id=%s AND fleet_number LIKE 'IMP-%%'") == [(0,)]
    open_section(page, "imports")
    field("save").click()
    expect(field("status")).to_contain_text("2 linhas cadastradas, 1 para completar", timeout=30000)
    expect(field("results-list")).to_contain_text("Ativa e pronta para uso")
    expect(field("results-list")).to_contain_text("falta o tanque e a leitura do medidor")
    expect(field("save")).to_be_hidden()
    if os.environ.get("EMP_PANEL_SCREENSHOTS"):
        open_section(page, "imports")
        page.locator("#imports-panel").screenshot(path=str(Path(os.environ["EMP_PANEL_SCREENSHOTS"]) / "imports-result.png"))
    # The same sheet again creates nothing: the identifiers are taken.
    field("other").click()
    open_section(page, "imports")
    field("kind").select_option("VEHICLES")
    open_section(page, "imports")
    field("file").set_input_files({"name": "frota.csv", "mimeType": "text/csv", "buffer": "Nome;Frota;Categoria\nCaminhão importado;IMP-1;Pesados\n".encode("windows-1252")})
    open_section(page, "imports")
    field("read").click()
    expect(field("waiting-list")).to_contain_text("Caminhão importado")
    open_section(page, "imports")
    field("save").click()
    expect(field("results-list")).to_contain_text("Já existe")
    open_section(page, "imports")
    field("other").click()
    open_section(page, "imports")
    field("kind").select_option("EMPLOYEES")
    open_section(page, "imports")
    field("text").fill("nome\tmatrícula\tcargo\nPessoa Importada\tIMP-77\tMotorista\nOutra Pessoa\tIMP-77\t\nTerceira Pessoa\tIMP-78\t")
    open_section(page, "imports")
    field("read").click()
    expect(field("status")).to_contain_text("2 linhas prontas e 1 com problema")
    open_section(page, "imports")
    field("save").click()
    expect(field("status")).to_contain_text("2 linhas cadastradas", timeout=30000)
    with psycopg.connect(dsn) as db:
        assert rows(db, "SELECT fleet_number,state FROM org_assets WHERE org_id=%s AND fleet_number LIKE 'IMP-%%' ORDER BY fleet_number") == [("IMP-1", "ACTIVE"), ("IMP-2", "DRAFT")]
        assert rows(db, "SELECT registration_number FROM org_employee_profiles WHERE org_id=%s AND registration_number LIKE 'IMP-%%' ORDER BY 1") == [("IMP-77",), ("IMP-78",)]
    open_section(page, "imports")
    field("other").click()
    expect(field("review")).to_be_hidden()
    print("PASS: pasted and uploaded sheets are checked, confirmed and answered line by line")


def company_checks(page, dsn, org):
    """UC-ORG-02/08/09 and EMP-GPS: documents, trip location rule, transfer, archive and reopen, on the actual API."""
    name = page.locator("#selected-company").inner_text()
    open_section(page, "legal")
    page.locator("#legal-load").click()
    page.locator("#legal-new summary").click()
    page.locator("#legal-name").fill("Empresa sintética Ltda")
    page.locator("#legal-number").fill("11.222.333/0001-82")
    page.locator("#legal-create-save").click()
    expect(page.locator("#legal-status")).to_contain_text("os dígitos não são válidos")
    page.locator("#legal-number").fill("11.222.333/0001-81")
    page.locator("#legal-new-role").select_option("HEAD_OFFICE")
    capture_panel_response(page, "/legal-entities/create", lambda: page.locator("#legal-create-save").click(), 201)
    expect(page.locator("#legal-heading")).to_have_text("Empresa sintética Ltda")
    expect(page.locator("#legal-places")).to_contain_text("11.222.333/0001-81 · Matriz")
    page.locator("#legal-places").get_by_role("button").click()
    page.locator("#legal-edit-trade").fill("Sede sintética")
    capture_panel_response(page, "/change", lambda: page.locator("#legal-edit-save").click())
    expect(page.locator("#legal-places")).to_contain_text("Sede sintética")
    open_section(page, "gps")
    page.locator("#gps-load").click()
    expect(page.locator("#gps-facts")).to_contain_text("Desligada")
    page.locator("#gps-policy").select_option("OPTIONAL")
    page.locator("#gps-notice").fill("aviso-sintetico-1")
    page.locator("#gps-notice-from").fill("2026-01-05T08:00")
    capture_panel_response(page, "/tracking/policy/change", lambda: page.locator("#gps-save").click())
    expect(page.locator("#gps-facts")).to_contain_text("Aviso aviso-sintetico-1")
    expect(page.locator("#gps-stationary")).to_have_value("4")
    page.locator("#gps-stationary").select_option("2")
    capture_panel_response(page, "/tracking/policy/change", lambda: page.locator("#gps-save").click())
    expect(page.locator("#gps-facts")).to_contain_text("Pausa automática: 2 horas")
    expect(page.locator("#gps-facts")).to_contain_text("Aviso aviso-sintetico-1")
    open_section(page, "ownership")
    page.locator("#ownership-load").click()
    expect(page.locator("#ownership-facts")).to_have_text("Ativa")
    page.locator("#ownership-offer summary").click()
    page.locator("#ownership-people").click()
    expect(page.locator("#ownership-person option").first).to_be_attached()
    page.locator("#ownership-propose-save").click()
    expect(page.locator("#ownership-pending")).to_contain_text("Aguardando resposta · De você para")
    page.locator("#ownership-refuse").click()
    expect(page.locator("#ownership-pending")).to_contain_text("Cancelada")
    page.locator("#ownership-end summary").click()
    page.locator("#ownership-confirmation").fill(name + " x")
    page.locator("#ownership-close-save").click()
    expect(page.locator("#ownership-status")).to_contain_text("exatamente como aparece")
    print("PASS: declared company and branch, trip location rule with its notice, ownership proposed and cancelled, closure refused without the exact name")


def field_planning_checks(page, mission):
    """Round-trip keyboard-entered coordinates against the signed-in company API."""
    open_section(page, "ops")
    q = page.locator
    q("#ops-geofences details summary").click()
    q("#ops-fence-kind").select_option("POLYGON")
    q("#ops-fence-name").fill("Pátio sintético")
    for i, (lat, lon) in enumerate([("-23.561", "-46.655"), ("-23.562", "-46.652"), ("-23.565", "-46.654")], 1):
        q("#ops-vertex-add").click()
        q(f"#ops-vertex-{i}-lat").fill(lat)
        q(f"#ops-vertex-{i}-lon").fill(lon)
    expect(q("#ops-geofence-form")).to_contain_text("Contorno válido")
    capture_panel_response(page, "/tracking/geofences/create", lambda: q("#ops-geofence-form button[type=submit]").click())
    expect(q("#ops-geofence-list")).to_contain_text("Pátio sintético")
    q("#ops-route-plan > summary").click()
    q("#ops-route-kind").select_option("MISSION")
    q("#ops-route-owner").fill(mission)
    capture_panel_response(page, "/routes/plans/read", lambda: q("#ops-route-read").click())
    expect(q("#ops-route-form")).to_contain_text("Nenhum roteiro")
    for name, value in dict(origin="Base", olat="-23.562", olon="-46.6547", dest="Entrega", dlat="-23.5638", dlon="-46.6563").items():
        q("#ops-route-"+name).fill(value)
    q("#ops-stop-add").click()
    q("#ops-stop-1-name").fill("Coleta")
    q("#ops-stop-1-lat").fill("-23.5629")
    q("#ops-stop-1-lon").fill("-46.6555")
    q("#ops-route-form").get_by_label("Evitar pedágios").check()
    saved = capture_panel_response(page, "/routes/plans/save", lambda: q("#ops-route-form button[type=submit]").click())
    expect(q("#ops-route-revision")).to_have_value("1")
    current = capture_panel_response(page, "/routes/plans/read", lambda: q("#ops-route-read").click())
    assert current["plan"] == saved["plan"] and current["plan"]["owner_id"] == mission
    assert current["plan"]["options"]["avoid_toll"] and current["plan"]["waypoints"][1]["label"] == "Coleta"
    expect(q("#ops-route-form")).to_contain_text("revisão 1 carregada")
    print("PASS: polygon geofence and ordered mission route round-trip through the company API")


def maintenance_checks(page, context, origin, headers, dsn, org, asset, approver, supplier):
    """Use ordinary sessions for a requester and a different, admitted reviewer."""
    def field(key, current=page):
        return current.locator("#maintenance-" + key)

    def select(current, tab, state):
        open_section(page, "maintenance")
        field(tab, current).click()
        row = field("list", current).locator("button").filter(has_text=state)
        expect(row).to_have_count(1)
        open_section(page, "maintenance")
        row.click()

    # BR-MAINT-003/012. The browser has already verified the real initial
    # reading. Give this disposable meter a week of usage, as in the service
    # history tests. Only the fixture setup writes historical timestamps.
    with psycopg.connect(dsn) as db:
        db.execute("SELECT set_config('anpfuel.org_id',%s,true)", (org,))
        meter, opening = db.execute("""
            SELECT m.id, s.opening_reading_id FROM org_meters m JOIN org_meter_segments s
             ON (s.org_id,s.meter_id)=(m.org_id,m.id)
             WHERE m.org_id=%s AND m.asset_id=%s AND m.kind='ODOMETER' AND m.removed_at IS NULL
        """, (org, asset)).fetchone()
        db.execute("SET LOCAL session_replication_role=replica")
        at = "2026-09-14T15:00:00Z"
        db.execute("UPDATE org_meters SET installed_at=%s, installed_submicro=0 WHERE org_id=%s AND id=%s", (at, org, meter))
        db.execute("UPDATE org_meter_segments SET opened_at=%s, opened_submicro=0 WHERE org_id=%s AND opening_reading_id=%s",
                   (at, org, opening))
        db.execute("UPDATE org_meter_readings SET occurred_at=%s, occurred_submicro=0 WHERE org_id=%s AND id=%s", (at, org, opening))
        db.execute("""
            INSERT INTO org_meter_readings
            SELECT r.* FROM org_meter_readings a, jsonb_populate_record(a, jsonb_build_object(
                'id',gen_random_uuid(),'operation_id',gen_random_uuid(),'state','VALID',
                'occurred_at','2026-09-21T15:00:00Z','value',12555678)) r
            WHERE a.org_id=%s AND a.id=%s AND a.value=12345678
        """, (org, opening))
        db.execute("SET LOCAL session_replication_role=origin")
        db.execute("SELECT org_meter_current_rebuild(%s)", (org,))
    open_section(page, "maintenance")
    field("load").click()
    open_section(page, "maintenance")
    field("asset").select_option(asset)
    expect(field("asset").locator("option:checked")).to_contain_text("Caminhão sintético")
    open_section(page, "maintenance")
    field("new-plan").locator("summary").click()
    for key, text in {"name": "Inspeção da frota", "baseline": "2026-09-10", "date": "2026-09-20",
                      "baseKm": "11575", "km": "11950", "distance": "1000", "leadKm": "100"}.items():
        open_section(page, "maintenance")
        field(key).fill(text)
    open_section(page, "maintenance")
    capture_panel_response(page, "/maintenance/plans/save", lambda: field("save").click())
    expect(field("list").locator("button").filter(has_text="Inspeção da frota")).to_contain_text("Vencendo")
    open_section(page, "maintenance")
    field("list").locator("button").filter(has_text="Inspeção da frota").click()
    open_section(page, "maintenance")
    field("evaluation").fill("2026-09-21")
    open_section(page, "maintenance")
    field("odometer").fill("11980")
    open_section(page, "maintenance")
    field("window-day").fill("2026-09-14")
    open_section(page, "maintenance")
    field("window-km").fill("11770")
    open_section(page, "maintenance")
    # The typed estimate disagrees with the actual meter. The confirmed
    # 210 km in seven days leave 19.322 km, hence one further day.
    recalculated = capture_panel_response(page, "/maintenance/plans/save", lambda: field("run").click())
    assert recalculated["result"]["projected_due_day"] == "2026-09-22"
    expect(field("detail")).to_be_hidden()
    open_section(page, "maintenance")
    field("list").locator("button").filter(has_text="Inspeção da frota").click()
    expect(field("detail")).to_contain_text("Estimativa de vencimento pelo uso em 22/09/2026")
    open_section(page, "maintenance")
    field("new-order").locator("summary").click()
    open_section(page, "maintenance")
    field("description").fill("Troca de pastilhas")
    expect(field("supplier")).not_to_contain_text("Posto Sintético")
    open_section(page, "maintenance")
    field("supplier").select_option(supplier)
    open_section(page, "maintenance")
    created = capture_panel_response(page, "/maintenance/work-orders/save", lambda: field("create").click())
    work_order = created["result"]["work_order_id"]
    expect(field("list")).to_contain_text("Solicitada")
    open_section(page, "maintenance")
    field("list").locator("button").filter(has_text="Solicitada").click()
    expect(field("detail")).to_contain_text("Fornecedor · Oficina Sintética")

    def apply(current, action, state, **values):
        open_section(page, "maintenance")
        field("action", current).select_option(action)
        if action == "COMPLETE":
            field("add-stock-part").click()
            field("line-2-quantity").fill("1")
            expect(field("detail")).to_contain_text("Custo desta peça")
        for key, text in values.items():
            open_section(page, "maintenance")
            field(key, current).fill(text)
        suffix = "review/decide" if current == approver else "save"
        open_section(page, "maintenance")
        result = capture_panel_response(current, "/maintenance/work-orders/" + suffix, lambda: field("apply", current).click())
        expect(field("detail", current)).to_be_hidden()
        if action == "APPROVE":
            expect(field("list", current)).to_be_empty()
            expect(field("status", current)).to_contain_text("Aprovação registrada")
            assert result["work_order"]["state"] == "APPROVED" and result["work_order"]["approved_cents"] == 48000
        else:
            expect(field("list", current)).to_contain_text(state)
        return result

    open_section(page, "maintenance")
    field("list").locator("button").click()
    apply(page, "QUOTE", "Orçada", quote="500,00")
    base = origin + "/v1/orgs/" + org
    denied = context.request.post(base + "/maintenance/work-orders/review/decide", headers=headers, data=dict(
        schema_version=1, operation_id=str(uuid.uuid4()), work_order_id=work_order, revision=2, decision="APPROVE", approved_cents=50000))
    assert denied.status == 409 and denied.json()["error"]["code"] == "SELF_APPROVAL"
    select(page, "review", "Orçada")
    expect(field("action")).to_have_count(0)
    select(approver, "review", "Orçada")
    reason = "Conferir o valor orçado"
    apply(approver, "RETURN", "Orçada", reason=reason)
    select(page, "orders", "Orçada")
    expect(field("detail")).to_contain_text(reason)
    apply(page, "QUOTE", "Orçada", quote="480,00")
    select(approver, "review", "Orçada")
    expect(field("apply", approver)).to_contain_text("480,00")
    apply(approver, "APPROVE", "Aprovada")
    select(page, "orders", "Aprovada")
    apply(page, "SCHEDULE", "Agendada")
    open_section(page, "maintenance")
    field("list").locator("button").click()
    apply(page, "START", "Em execução")
    available = base + "/fleet/assets/" + asset + "/availability/read"
    assert context.request.post(available, headers=headers, data={}).json()["availability"] == "IN_MAINTENANCE"
    open_section(page, "maintenance")
    # Serialized parts have their own analytical lines and never add a
    # second charge to the workshop invoice.
    field("components").locator("summary").click()
    field("component-serial").fill("BAT-SYN")
    field("search-component").click()
    field("enable-components").click()
    field("component-kind").select_option("BATTERY")
    field("component-order").select_option(work_order)
    field("component-position").fill("Caixa A")
    field("component-cost").fill("19,99")
    field("save-component").click()
    expect(field("components")).to_contain_text("Leituras insuficientes")
    expect(field("components")).to_contain_text("CAIXA A")
    field("disable-components").click()
    field("enable-components").click()
    expect(field("components")).to_contain_text("CAIXA A")
    field("components").locator("summary").click()
    # A free part still leaves stock, without changing the approved invoice.
    field("parts").locator("summary").click()
    field("part-code").fill("FILTER-SYN")
    field("search-part").click()
    field("enable-parts").click()
    field("part-name").fill("Filtro sintético")
    field("part-quantity").fill("2")
    field("part-value").fill("0,00")
    field("save-part").click()
    expect(field("parts")).to_contain_text("Saldo de 2 un.")
    field("list").locator("button").click()
    apply(page, "COMPLETE", "Concluída", **{"line-1-quantity": "1", "line-1-price": "480,00", "paid": "480,00", "step-unread": "Painel apagado"})
    open_section(page, "maintenance")
    field("list").locator("button").click()
    expect(field("action").locator("option[value='CLOSE']")).to_have_count(0)
    apply(page, "RELEASE_HOLD", "Concluída", **{"step-unread": "Painel apagado"})
    assert context.request.post(available, headers=headers, data={}).json()["availability"] != "IN_MAINTENANCE"
    open_section(page, "maintenance")
    field("list").locator("button").click()
    result = apply(page, "CLOSE", "Fechada")
    assert result["result"]["recognized_expense_cents"] == 48000
    open_section(page, "maintenance")
    field("list").locator("button").click()
    expect(field("detail")).to_contain_text("BAT-SYN")
    expect(field("detail")).to_contain_text("19,99")
    expect(field("action")).to_have_count(0)
    with psycopg.connect(dsn) as db:
        db.execute("SELECT set_config('anpfuel.org_id',%s,true)", (org,))
        assert db.execute("""SELECT quantity_milli, value_centavos, last_movement_kind FROM org_parts_stock_items
            WHERE org_id=%s AND code='FILTER-SYN' AND work_order_id=%s""",
                          (org, work_order)).fetchall() == [(1000, 0, "ISSUE")]
        assert db.execute("""SELECT company_centavos, review_state FROM org_operating_cost_entries
            WHERE org_id=%s AND asset_id=%s AND work_order_id=%s AND origin_kind='WORK_ORDER'""",
                          (org, asset, work_order)).fetchall() == [(48000, "APPROVED")]
    print("PASS: maintenance schedule, due projection, independent quote return and approval, hold, release and one recognized cost")


def reimbursement_checks(page, dsn, org, asset):
    """An approved employee-paid expense is paid in two parts and one is reversed."""
    expense, operation = str(uuid.uuid4()), str(uuid.uuid4())
    with psycopg.connect(dsn) as db:
        db.execute("SELECT set_config('anpfuel.org_id',%s,true)", (org,))
        member, employee, name = db.execute("""SELECT m.id::text, m.employee_id::text, e.display_name FROM org_memberships m
            JOIN org_employee_profiles e ON (e.org_id,e.employee_id)=(m.org_id,m.employee_id)
            WHERE m.org_id=%s AND e.display_name LIKE 'Pessoa sintética%%' ORDER BY m.id LIMIT 1""", (org,)).fetchone()
        # The phone creates and the company approves this record elsewhere; both are covered on the server.
        db.execute("SET LOCAL session_replication_role=replica")
        db.execute("""INSERT INTO org_expenses(org_id,id,origin_kind,source_id,source_revision,operation_id,payload_digest,asset_id,author_membership_id,
            author_employee_id,enrollment_id,category,paid_centavos,company_centavos,payer,occurred_at,occurred_submicro,entry_zone,device_offset_seconds,
            reporting_day,reporting_zone,reporting_source,review_state,revision)
            VALUES(%s,%s,'DIRECT',%s,1,%s,'sha256:'||repeat('a',64),%s,%s,%s,%s,'TOLL',3250,3250,'EMPLOYEE',now()-interval '3 days',0,'America/Sao_Paulo',-10800,
            (now()-interval '3 days')::date,'America/Sao_Paulo','organization','SUBMITTED',1)""",
                   (org, expense, expense, operation, asset, member, employee, str(uuid.uuid4())))
        db.execute("""INSERT INTO org_expense_review_entries(org_id,expense_id,sequence,revision,kind,state,reason,actor_membership_id,operation_id,category,payer,paid_centavos,company_centavos)
            VALUES(%s,%s,3,1,'APPROVE','APPROVED','',%s,%s,'TOLL','EMPLOYEE',3250,3250)""", (org, expense, member, str(uuid.uuid4())))
    open_section(page, "reimbursements")
    page.locator("#reimbursements-load").click()
    expect(page.locator("#reimbursements-total")).to_contain_text("32,50 em 1 registro.")
    line = page.locator("#reimbursements-list li")
    expect(line).to_contain_text(name)
    expect(line).to_contain_text("A pagar")
    line.locator("button").click()
    expect(page.locator("#reimbursements-heading")).to_be_focused()
    amount, method = page.locator("#reimbursements-amount"), page.locator("#reimbursements-method")
    expect(amount).to_have_value("32,50")
    def pay(value):
        amount.fill(value)
        open_section(page, "reimbursements")
        page.locator("#reimbursements-day").fill(time.strftime("%Y-%m-%d", time.localtime(time.time() - 86400)))
        method.select_option("PIX")
        page.locator("#reimbursements-save").click()
    pay("32,51")
    expect(page.locator("#reimbursements-status")).to_contain_text("não pode superar")
    pay("20,00")
    expect(page.locator("#reimbursements-status")).to_have_text("Pagamento registrado.")
    expect(line).to_contain_text("Pago em parte")
    pay("12,50")
    expect(page.locator("#reimbursements-list li")).to_have_count(0)
    expect(page.locator("#reimbursements-facts")).to_contain_text("Falta pagar")
    expect(page.locator("#reimbursements-pay")).to_be_hidden()
    open_section(page, "reimbursements")
    page.locator("#reimbursements-entry").select_option(index=2)
    page.locator("#reimbursements-reason").fill("Pagamento feito a outra pessoa")
    page.locator("#reimbursements-undo").click()
    expect(page.locator("#reimbursements-status")).to_have_text("Estorno registrado.")
    expect(page.locator("#reimbursements-entries li")).to_have_count(3)
    expect(page.locator("#reimbursements-total")).to_contain_text("12,50 em 1 registro.")
    with psycopg.connect(dsn) as db:
        db.execute("SELECT set_config('anpfuel.org_id',%s,true)", (org,))
        assert db.execute("SELECT kind,amount_centavos FROM org_reimbursement_entries WHERE org_id=%s AND expense_id=%s ORDER BY sequence", (org, expense)).fetchall() == \
            [("PAYMENT", 2000), ("PAYMENT", 1250), ("REVERSAL", 1250)]
    print("PASS: reimbursement paid in two parts, one reversed with a reason, exact remaining amount")


def advance_checks(page, dsn, org):
    """Money given before the trip settles what is left of the reimbursement above, and the rest comes back."""
    with psycopg.connect(dsn) as db:
        db.execute("SELECT set_config('anpfuel.org_id',%s,true)", (org,))
        employee, owed = db.execute("SELECT employee_id::text, due_centavos-paid_centavos FROM org_reimbursements WHERE org_id=%s AND due_centavos>paid_centavos", (org,)).fetchone()
    assert owed == 1250, owed
    at = lambda name: page.locator("#advances-" + name)
    open_section(page, "advances")
    at("start").click()
    expect(at("employee")).to_be_focused()
    at("employee").select_option(employee)
    open_section(page, "advances")
    at("given").fill("50,00")
    at("given-method").select_option("PIX")
    at("purpose").fill("Viagem de teste")
    at("give-save").click()
    expect(at("status")).to_have_text("Adiantamento registrado.")
    expect(at("heading")).to_be_focused()
    at("cost").select_option(index=1)
    expect(at("settled")).to_have_value("12,50")
    at("settle-save").click()
    expect(at("status")).to_have_text("Acerto registrado.")
    expect(at("costs-none")).to_be_visible()
    expect(at("returned")).to_have_value("37,50")
    at("returned-method").select_option("CASH")
    at("return-save").click()
    expect(at("status")).to_have_text("Devolução registrada.")
    expect(at("entries").locator("li")).to_have_count(3)
    expect(at("list").locator("li")).to_have_count(0)
    open_section(page, "reimbursements")
    page.locator("#reimbursements-all").click()
    page.locator("#reimbursements-list li button").first.click()
    expect(page.locator("#reimbursements-entries li").last).to_contain_text("Pagamento · R$ 12,50 · Adiantamento")
    with psycopg.connect(dsn) as db:
        db.execute("SELECT set_config('anpfuel.org_id',%s,true)", (org,))
        assert db.execute("SELECT given_centavos,settled_centavos,returned_centavos,open_centavos FROM org_advances WHERE org_id=%s", (org,)).fetchall() == [(5000, 1250, 3750, 0)]
        assert db.execute("SELECT due_centavos-paid_centavos FROM org_reimbursements WHERE org_id=%s AND paid_centavos>0", (org,)).fetchall() == [(0,)]
    print("PASS: advance given, settled with an approved cost and returned, with one payment behind both balances")


def finding_limit_checks(page, dsn, org):
    """The limits in use are shown with their range and one change is saved over its revision."""
    open_section(page, "findinglimits")
    page.locator("#findinglimits-load").click()
    expect(page.locator("#findinglimits-status")).to_have_text("A empresa usa os limites iniciais.")
    window = page.locator("#findinglimits-duplicate_window_minutes")
    expect(window).to_have_value("30")
    expect(page.locator("#findinglimits-duplicate_window_minutes-range")).to_contain_text("De 5 a 1.440")
    window.fill("4")
    page.locator("#findinglimits-save").click()
    expect(page.locator("#findinglimits-status")).to_have_text("A empresa usa os limites iniciais.")
    window.fill("10")
    page.locator("#findinglimits-FT-002").uncheck()
    page.locator("#findinglimits-save").click()
    expect(page.locator("#findinglimits-status")).to_contain_text("Limites salvos")
    expect(window).to_have_value("10")
    expect(page.locator("#findinglimits-FT-002")).not_to_be_checked()
    today = time.strftime("%Y-%m-%d", time.gmtime())
    page.locator("#findinglimits-from").fill(today)
    page.locator("#findinglimits-to").fill(today)
    page.locator("#findinglimits-run").click()
    expect(page.locator("#findinglimits-status")).to_contain_text("Período conferido:")
    with psycopg.connect(dsn) as db:
        db.execute("SELECT set_config('anpfuel.org_id',%s,true)", (org,))
        assert db.execute("SELECT revision,duplicate_window_minutes,max_speed_kmh,enabled_types_json FROM org_finding_settings WHERE org_id=%s", (org,)).fetchone() == \
            (1, 10, 150, ["FT-001", "FT-003", "FT-004", "FT-005", "FT-006"])
    print("PASS: finding limits read with their range, one changed and the hidden choices kept")


def finding_checks(page, dsn, org, asset):
    finding = str(uuid.uuid4())
    with psycopg.connect(dsn) as db:
        db.execute("SELECT set_config('anpfuel.org_id',%s,true)", (org,))
        db.execute("""INSERT INTO org_findings(org_id,id,finding_type,subject_key,asset_id,severity,state,method_version,title,non_proof_note,evidence_json)
            VALUES(%s,%s,'FT-004',%s,%s,'MEDIUM','OPEN','findings-v1','Consumo fora da faixa histórica do ativo','Não comprova irregularidade.',
            '{"source":"detector","usage":500000,"usage_unit":"METRE","quantity_milli":200000,"baseline_usage":3600000,"baseline_quantity_milli":1050000,"baseline_spans":6}')""",
                   (org, finding, "interval:" + finding, asset))
    open_section(page, "intel")
    page.locator("#intel-load").click()
    line = page.locator("#intel-finding-list li").filter(has_text="2,50 km/L neste intervalo")
    expect(line).to_contain_text("3,43 km/L nos 6 intervalos anteriores")
    form = page.locator("#intel-finding-decide")
    form.locator("#intel-finding-choice").select_option(value=finding)
    form.locator("#intel-finding-decision").select_option(value="EXPLAIN")
    form.locator("button").click()
    expect(line).to_contain_text("Aberto")
    form.locator("#intel-finding-reason").fill("Trecho com serra e carga cheia")
    form.locator("button").click()
    expect(line).to_contain_text("Justificado")
    expect(form.locator("option[value='" + finding + "']")).to_have_count(0)
    with psycopg.connect(dsn) as db:
        db.execute("SELECT set_config('anpfuel.org_id',%s,true)", (org,))
        assert db.execute("SELECT state,decision_reason FROM org_findings WHERE org_id=%s AND id=%s", (org, finding)).fetchone() == \
            ("EXPLAINED", "Trecho com serra e carga cheia")
    print("PASS: finding evidence in plain words and one written decision")


def stock_checks(page, dsn, org, asset):
    open_section(page, "intel")
    page.locator("#intel-tank-create summary").click()
    tanks = page.locator("#intel-stock-list")
    for name in ["Base de teste", "Reserva de teste"]:
        page.locator("#intel-tank-name").fill(name)
        page.locator("#intel-tank-form button").click()
        expect(tanks).to_contain_text(name)
    page.locator("#stock-entry summary").click()
    source = page.locator("#stock-tank")
    source.select_option(value=source.locator("option", has_text="Base de teste").get_attribute("value"))
    lines = page.locator("#stock-ledger li")
    status = page.locator("#stock-status")

    def submit(volume, message="Movimentação confirmada"):
        open_section(page, "intel")
        page.locator("#stock-volume").fill(volume)
        page.locator("#stock-save").click()
        expect(status).to_contain_text(message)
        expect(page.locator("#stock-history")).to_be_enabled()

    calls = []

    def lose_receipt(route):
        response = route.fetch(max_redirects=0)
        assert response.status in [200, 201]
        calls.append((route.request.post_data_json, response.json()["replayed"]))
        if len(calls) == 1:
            route.abort()
        else:
            route.fulfill(response=response)

    path = "**/v1/orgs/" + org + "/stock/movements/record"
    page.route(path, lose_receipt)
    open_section(page, "intel")
    page.locator("#stock-amount").fill("600,00")
    submit("100,000", "Resultado não confirmado")
    expect(page.locator("#stock-save")).to_be_disabled()
    open_section(page, "intel")
    page.locator("#stock-retry").click()
    expect(status).to_contain_text("Movimentação confirmada")
    expect(tanks).to_contain_text("600,00")
    assert len(calls) == 2 and calls == [(calls[0][0], False), (calls[0][0], True)]
    page.unroute(path, lose_receipt)

    kind = page.locator("#stock-kind")
    open_section(page, "intel")
    kind.select_option("DISPENSE")
    page.locator("#stock-asset").select_option(asset)
    page.locator("#stock-fill").select_option("FULL")
    submit("200", "Saldo insuficiente")
    submit("40")
    expect(tanks).to_contain_text("360,00")
    expect(page.locator("#intel-kpi-list li").filter(has_text="Gasto com combustível")).to_contain_text("240,00")
    open_section(page, "intel")
    page.locator("#stock-history").click()
    expect(lines).to_have_count(2)
    kind.select_option("TRANSFER")
    page.locator("#stock-destination").select_option(index=1)
    submit("10")
    open_section(page, "intel")
    kind.select_option("RECONCILE")
    page.locator("#stock-apply").check()
    page.locator("#stock-reason").fill("Conferência sintética")
    submit("49")
    open_section(page, "intel")
    kind.select_option("ADJUST")
    page.locator("#stock-reason").fill("Diferença sintética")
    submit("1")
    open_section(page, "intel")
    page.locator("#stock-history").click()
    expect(lines).to_have_count(6)
    expect(page.locator("#stock-ledger")).to_contain_text("Ajustada")
    with psycopg.connect(dsn) as db:
        db.execute("SELECT set_config('anpfuel.org_id',%s,true)", (org,))
        assert db.execute("SELECT quantity_milli FROM org_fuel_tanks WHERE org_id=%s ORDER BY 1",
                          (org,)).fetchall() == [(10000,), (50000,)]
        assert db.execute("SELECT count(*) FROM org_fuel_tank_movements WHERE org_id=%s", (org,)).fetchone() == (6,)
        assert db.execute("SELECT quantity_milli FROM org_internal_fuelings WHERE org_id=%s AND asset_id=%s",
                          (org, asset)).fetchall() == [(40000,)]
        assert db.execute("""SELECT company_centavos, review_state FROM org_operating_cost_entries
            WHERE org_id=%s AND asset_id=%s AND origin_kind='INTERNAL_STOCK_DISPENSE'""",
                          (org, asset)).fetchall() == [(24000, "APPROVED")]
    print("PASS: lost receipt reply, shortage, one recognized dispense cost, transfer, measurement and reasoned adjustment")
    # The approved full tank has no meter reading, so nothing can be measured yet.
    open_section(page, "consumption")
    page.locator("#consumption-load").click()
    expect(page.locator("#consumption-status")).to_have_text("Consumo consultado.")
    expect(page.locator("#consumption-list li")).to_have_count(1)
    expect(page.locator("#consumption-list")).to_contain_text("Ainda sem início de medição: há abastecimento sem leitura do medidor.")
    expect(page.locator("#consumption-list button")).to_have_count(0)
    print("PASS: the consumption of a vehicle says what is missing instead of a figure")


def employee_checks(browser, origin, dsn):
    import json
    import uuid
    context = browser.new_context(timezone_id="America/Sao_Paulo", ignore_https_errors=True, viewport={"width": 1440, "height": 1000})
    page = context.new_page()
    errors = []
    page.on("pageerror", lambda error: errors.append(str(error)))
    page.on("dialog", lambda dialog: dialog.accept())
    owner = context.request.post(origin + "/v1/accounts/keys", data={"username": "own" + secrets.token_hex(6)}, headers=synthetic_client())
    assert owner.status == 201, "Synthetic manager creation failed"
    page.clock.install()
    page.goto(origin + "/empresas/")
    page.locator("#account-key").fill(owner.json()["account_key"])
    csrf = capture_panel_login(page, lambda: page.locator("#login-button").click())
    expect(page.locator("#page-title")).to_have_text("Nenhuma empresa por aqui ainda")
    headers = {"Origin": origin, "X-CSRF": csrf}
    terms_source = (ROOT / "backend/internal/modules/organization/domain/onboarding.go").read_text()
    terms_version = re.search(r'SyntheticTermsVersion = "([^"]+)"', terms_source)[1]
    terms_digest = re.search(r'SyntheticTermsDigest = "([^"]+)"', terms_source)[1]
    organization = context.request.post(origin + "/v1/org-access/organizations/create", headers=headers, data={
        "schema_version": 1, "operation_id": str(uuid.uuid4()), "name": "Empresa de teste IDN016 " + secrets.token_hex(3),
        "time_zone": "America/Cuiaba", "kinds": ["OTHER"], "unit_name": "Unidade sintética",
        "terms": {"version": terms_version, "digest": terms_digest, "accepted": True}})
    assert organization.status == 201, f"Synthetic organization setup failed (HTTP {organization.status})"
    org_id = organization.json()["organization_id"]
    enable_test_operator_capability(dsn, org_id)
    activated = context.request.post(origin + "/v1/orgs/" + org_id + "/organization/activate", headers=headers,
        data={"schema_version": 1, "operation_id": str(uuid.uuid4()), "revision": organization.json()["revision"]})
    assert activated.status == 200, "Synthetic organization activation failed"
    second_name = "Empresa B sintética IDN016 " + secrets.token_hex(3)
    other = context.request.post(origin + "/v1/org-access/organizations/create", headers=headers, data={
        "schema_version": 1, "operation_id": str(uuid.uuid4()), "name": second_name,
        "time_zone": "America/Cuiaba", "kinds": ["OTHER"], "unit_name": "Unidade B sintética",
        "terms": {"version": terms_version, "digest": terms_digest, "accepted": True}})
    assert other.status == 201, f"Second synthetic organization setup failed (HTTP {other.status})"
    other_org = other.json()["organization_id"]
    enable_test_operator_capability(dsn, other_org)
    other_active = context.request.post(origin + "/v1/orgs/" + other_org + "/organization/activate", headers=headers,
        data={"schema_version": 1, "operation_id": str(uuid.uuid4()), "revision": other.json()["revision"]})
    assert other_active.status == 200, "Second synthetic organization activation failed"
    with psycopg.connect(dsn) as connection:
        connection.execute("SELECT set_config('anpfuel.org_id',%s,true)", (org_id,))
        connection.execute("""
            INSERT INTO enterprise_plan_catalog
                (product_code,plan_code,revision,display_name,capabilities,active_vehicles,storage_bytes)
            VALUES ('fleet','browser-plan',1,'Plano sintético do navegador',ARRAY['organizations'],0,4096)
        """)
        trial_id = str(uuid.uuid4())
        # Migration 000296 requires an opening proof for a TRIALING event:
        # the reviewed trial grant and its audit event (see orgtest/subscription.go).
        connection.execute("""
            INSERT INTO org_billing_trial_grants
                (org_id,id,product_code,plan_code,plan_revision,eligible_from,eligible_until,duration_seconds,approval_ref)
            VALUES (%s,%s,'fleet','browser-plan',1,now()-interval '1 minute',now()+interval '1 minute',86400,'synthetic-browser-policy')
        """, (org_id, trial_id))
        connection.execute("""
            INSERT INTO org_audit_events (org_id,operation_id,actor_id,action,target_type,target_id,request_hash)
            VALUES (%s,%s,%s,'billing.trial.started','subscription',%s,encode(sha256(convert_to(%s||':'||%s,'UTF8')),'hex'))
        """, (org_id, str(uuid.uuid4()), str(uuid.uuid4()), trial_id, org_id, trial_id))
        connection.execute("""
            INSERT INTO org_billing_subscription_events
                (org_id,subscription_id,revision,product_code,plan_code,plan_revision,from_state,state,prior_state,
                 event_kind,event_source,evidence_reference,occurred_at,term_start,term_end)
            VALUES (%s,%s,1,'fleet','browser-plan',1,'','TRIALING','','START_TRIAL','TRIAL_POLICY',
                    'synthetic-browser-policy',now(),now(),now()+interval '1 day')
        """, (org_id, trial_id))
    private_plan = context.request.post(origin + "/v1/orgs/" + org_id + "/subscriptions/plan/read", headers=headers, data={})
    assert private_plan.status == 200 and private_plan.headers["cache-control"] == "no-store", private_plan.status
    fleet_plan = private_plan.json()["plans"][0]
    assert fleet_plan["confirmed_paid"] is False and fleet_plan["active_vehicles_used"] == "0"
    assert "synthetic-browser-policy" not in private_plan.text(), "Approval evidence escaped through the plan view"
    assert context.request.post(origin + "/v1/orgs/" + org_id + "/subscriptions/plan/read",
                                headers=headers, data={"organization_id": other_org}).status == 400
    data_path = origin + "/v1/orgs/" + org_id + "/data/keys/"
    foreign_path = origin + "/v1/orgs/" + other_org + "/data/keys/"
    expires = private_plan.json()["plans"][0]["term_end"]
    issue = {"schema_version": 1, "operation_id": str(uuid.uuid4()),
             "label": "Synthetic browser key", "scopes": ["regional.read"], "expires_at": expires}
    denied = context.request.post(data_path + "issue", headers=headers, data=issue)
    assert denied.status == 403 and "ENTITLEMENT_REQUIRED" in denied.text(), "A company without Data access could issue a key"
    with psycopg.connect(dsn) as connection:
        connection.execute("SELECT set_config('anpfuel.org_id',%s,true)", (org_id,))
        connection.execute("""
            INSERT INTO enterprise_plan_catalog
                (product_code,plan_code,revision,display_name,capabilities,api_calls)
            VALUES ('data','browser-data-plan',1,'Data sintético',ARRAY['data'],5)
        """)
        connection.execute("""
            INSERT INTO enterprise_data_rate_policies
                (product_code,plan_code,plan_revision,window_seconds,window_calls,approval_ref)
            VALUES ('data','browser-data-plan',1,60,12,'synthetic-browser-rate')
        """)
        connection.execute("""
            INSERT INTO enterprise_data_source_reviews
                (source_code,source_digest,revision,status,decision_ref,license_ref,attribution)
            VALUES ('S-ESP-01','sha256:'||repeat('a',64),1,'APPROVED','synthetic-browser-review','Synthetic registry license','Synthetic registry'),
                   ('S-ESP-02','sha256:'||repeat('b',64),1,'APPROVED','synthetic-browser-review','Synthetic survey license','Synthetic survey')
        """)
        connection.execute("""
            INSERT INTO enterprise_regional_datasets
                (dataset_key,revision,display_name,state_code,minimum_stations,method_version,snapshot_digest,official_revision,
                 registry_digest,registry_review,price_digest,price_review)
            VALUES ('browser-data-mt',1,'Série sintética de preços','MT',5,'abastevo-metrics-v1','sha256:'||repeat('c',64),%s,
                    'sha256:'||repeat('a',64),1,'sha256:'||repeat('b',64),1)
        """, (uuid.uuid4(),))
        # The API reads a series only when its stored digest matches its content.
        survey = {"SurveyStart": "2026-12-06", "SurveyEnd": "2026-12-12", "PublishedAt": "2026-12-15T12:00:00Z",
                  "SourceURL": "https://example.invalid/synthetic-survey",
                  "Samples": [{"fuel": "DIESEL_S10", "unit": "L", "stations": 5, "observations": 5, "sum_milli_brl": 30000, "min_milli_brl": 5900, "max_milli_brl": 6100}]}
        connection.execute("""
            INSERT INTO enterprise_regional_series
                (dataset_key,dataset_revision,survey_start,survey_end,published_at,source_url,result_sha256)
            VALUES ('browser-data-mt',1,%s,%s,%s,%s,%s)
        """, (survey["SurveyStart"], survey["SurveyEnd"], survey["PublishedAt"], survey["SourceURL"],
              hashlib.sha256(json.dumps(survey, separators=(",", ":")).encode()).hexdigest()))
        connection.execute("""
            INSERT INTO enterprise_regional_series_samples
                (dataset_key,dataset_revision,fuel_product,unit_code,stations,observations,sum_milli_brl,minimum_milli_brl,maximum_milli_brl)
            VALUES ('browser-data-mt',1,%s,%s,%s,%s,%s,%s,%s)
        """, tuple(survey["Samples"][0].values()))
        connection.execute("""
            INSERT INTO enterprise_data_plan_datasets
                (product_code,plan_code,plan_revision,dataset_key,dataset_revision,approval_ref)
            VALUES ('data','browser-data-plan',1,'browser-data-mt',1,'synthetic-browser-scope')
        """)
        offer_id, subscription_id = str(uuid.uuid4()), str(uuid.uuid4())
        connection.execute("""
            INSERT INTO enterprise_billing_offers
                (id,product_code,plan_code,plan_revision,channel,environment,merchant,provider_offer_ref,amount_centavos,term,approval_ref)
            VALUES (%s,'data','browser-data-plan',1,'stripe_card','test','synthetic-provider-merchant',
                    'synthetic-provider-offer',4567,'P1M','synthetic-provider-approval')
        """, (offer_id,))
        connection.execute("""
            INSERT INTO org_billing_charge_bindings
                (org_id,provider,environment,merchant,resource_ref,subscription_id,offer_id,customer_ref,contract_ref,term_start,term_end)
            VALUES (%s,'stripe','test','synthetic-provider-merchant','synthetic-provider-invoice',%s,%s,
                    'synthetic-provider-customer','synthetic-provider-contract',now(),now()+interval '1 month')
        """, (org_id, subscription_id, offer_id))
        connection.execute("""
            INSERT INTO org_billing_subscription_events
                (org_id,subscription_id,revision,product_code,plan_code,plan_revision,from_state,state,prior_state,
                 event_kind,event_source,evidence_reference,occurred_at,term_start,term_end)
            VALUES (%s,%s,1,'data','browser-data-plan',1,'','ACTIVE','','CONFIRM_SETTLEMENT','VERIFIED_BILLING',
                    'synthetic-browser-data-settlement',now(),now(),now()+interval '1 month')
        """, (org_id, subscription_id))
        connection.execute("""
            INSERT INTO org_billing_settlement_receipts
                (org_id,provider,environment,merchant,event_id,payload_hash,resource_ref,charge_ref,subscription_id,applied_revision,settled_at)
            VALUES (%s,'stripe','test','synthetic-provider-merchant','synthetic-provider-event',repeat('a',64),
                    'synthetic-provider-invoice','synthetic-provider-charge',%s,1,now())
        """, (org_id, subscription_id))
    receipt_view = context.request.post(origin + "/v1/orgs/" + org_id + "/subscriptions/plan/read", headers=headers, data={})
    assert receipt_view.status == 200 and "synthetic-provider-" not in receipt_view.text()
    receipt = next(plan["receipt"] for plan in receipt_view.json()["plans"] if plan["product"] == "data")
    assert receipt["amount_centavos"] == "4567" and receipt["fiscal_status"] == "NOT_CONSULTED"
    issued = context.request.post(data_path + "issue", headers=headers, data=issue)
    assert issued.status == 200 and issued.headers["cache-control"] == "no-store", f"Scoped Data key issuance failed: HTTP {issued.status}"
    issued_json = issued.json()
    assert issued_json["key"]["id"] == issue["operation_id"] and issued_json["bearer"].startswith("abv_data_")
    reissued = context.request.post(data_path + "issue", headers=headers, data=issue)
    assert reissued.status == 200 and reissued.json()["replayed"] and "bearer" not in reissued.json()
    rotation = dict(issue, operation_id=str(uuid.uuid4()), revision=1)
    rotated = context.request.post(data_path + issue["operation_id"] + "/rotate", headers=headers, data=rotation)
    assert rotated.status == 200 and rotated.json()["key"]["id"] == rotation["operation_id"], "Scoped Data key rotation failed"
    listing = context.request.post(data_path + "list", headers=headers, data={"limit": 1})
    assert listing.status == 200 and listing.json()["next_cursor"] and "bearer" not in listing.text()
    assert context.request.post(foreign_path + "list", headers=headers,
                                data={"cursor": listing.json()["next_cursor"]}).status == 400
    assert context.request.post(foreign_path + "list", headers=headers, data={}).json()["keys"] == []
    revoke = {"schema_version": 1, "operation_id": str(uuid.uuid4()), "revision": 2}
    revoked = context.request.post(data_path + issue["operation_id"] + "/revoke", headers=headers, data=revoke)
    assert revoked.status == 200 and revoked.json()["key"]["state"] == "REVOKED" and "bearer" not in revoked.json()
    page.locator("#retry-button").click()
    expect(page.locator("#page-title")).to_have_text("Escolha sua empresa")
    page.locator("#organization-select").select_option(org_id)
    page.locator("#organization-open").click()
    open_section(page, "employees")
    expect(page.locator("#employee-access")).to_be_visible()
    expect(page.locator("#employee-access")).to_have_attribute("aria-busy", "false")
    expect(page.locator("#subscription-title")).to_have_text("Plano e cobrança")
    expect(page.locator("#subscription-list")).to_contain_text("Plano sintético do navegador")
    expect(page.locator("#subscription-list")).to_contain_text("Veículos ativos: 0")
    trial_item = page.locator("#subscription-list > li").filter(has_text="Plano sintético do navegador")
    expect(trial_item).not_to_contain_text("Cobrança liquidada")
    expect(trial_item).to_contain_text("Armazenamento: 0 bytes de 4 KB usados")
    paid_item = page.locator("#subscription-list > li").filter(has_text="Data sintético")
    expect(paid_item).to_contain_text("45,67")
    expect(paid_item).to_contain_text("Situação fiscal não consultada.")

    # Keep the real company cookie and test the explicit selection UI against
    # a synthetic downgrade. The PostGIS integration tests exercise the same
    # request and both database transactions through the real API and device.
    plan_url = "**/v1/orgs/" + org_id + "/subscriptions/plan/read"
    fleet_url = "**/v1/orgs/" + org_id + "/fleet/assets/list"
    choice_url = "**/v1/orgs/" + org_id + "/subscriptions/vehicles/select"
    selection_subscription = str(uuid.uuid4())
    candidates = [str(uuid.uuid4()) for _ in range(3)]
    browser_choice = []

    def comparison_plan(route):
        stamp = "2026-11-21T18:30:00Z"
        choice = {"subscription_id": selection_subscription, "revision": 2, "active": 3, "ceiling": 2}
        plan = {"product": "fleet", "name": "Plano de seleção sintético", "revision": "2", "state": "ACTIVE",
                "term_start": stamp, "term_end": "2026-12-21T18:30:00Z", "term_current": True,
                "confirmed_paid": True, "capabilities": ["organizations"], "limits": {"active_vehicles": "2"}}
        if not browser_choice:
            plan["vehicle_selection"] = choice
        route.fulfill(json={"observed_at": stamp, "plans": [plan]}, headers={"Cache-Control": "no-store"})

    def selection_roster(route):
        if route.request.post_data_json.get("kind") != "VEHICLE":
            route.fallback()
            return
        route.fulfill(json={"items": [{"id": item, "kind": "VEHICLE", "state": "ACTIVE",
            "name": "Veículo sintético " + str(index + 1)} for index, item in enumerate(candidates)], "next_cursor": ""},
            headers={"Cache-Control": "no-store"})

    def commit_selection(route):
        request = route.request.post_data_json
        assert request["schema_version"] == 1 and uuid.UUID(request["operation_id"])
        assert request["revision"] == 2 and request["subscription_id"] == selection_subscription
        assert request["keep_active"] == sorted([candidates[0], candidates[2]])
        assert route.request.headers.get("x-csrf"), "Company CSRF proof absent on the selection"
        browser_choice.append(request["operation_id"])
        route.fulfill(json={"kept": request["keep_active"], "archived": [candidates[1]], "replayed": False},
            headers={"Cache-Control": "no-store"})

    page.route(plan_url, comparison_plan)
    page.route(fleet_url, selection_roster)
    page.route(choice_url, commit_selection)
    open_section(page, "subscription")
    page.locator("#subscription-refresh").click()
    page.get_by_role("button", name="Escolher veículos ativos").click()
    confirm_selection = page.get_by_role("button", name="Confirmar veículos ativos")
    expect(confirm_selection).to_be_disabled()
    page.get_by_role("checkbox", name="Veículo sintético 1").check()
    expect(confirm_selection).to_be_disabled()
    page.get_by_role("checkbox", name="Veículo sintético 3").check()
    expect(confirm_selection).to_be_enabled()
    confirm_selection.click()
    expect(page.locator("#subscription-status")).to_contain_text("Seleção confirmada")
    expect(page.get_by_role("button", name="Escolher veículos ativos")).to_have_count(0)
    assert len(browser_choice) == 1
    page.unroute(plan_url, comparison_plan)
    page.unroute(fleet_url, selection_roster)
    page.unroute(choice_url, commit_selection)
    open_section(page, "subscription")
    page.locator("#subscription-refresh").click()
    expect(page.locator("#subscription-list")).to_contain_text("Plano sintético do navegador")
    expect(page.locator("#data-panel")).to_have_attribute("aria-busy", "false")
    expect(page.locator("#data-usage")).to_contain_text("0 de 5 chamadas")
    expect(page.locator("#data-usage")).to_contain_text("12 chamadas a cada 60 s")
    open_section(page, "data")
    expect(page.locator("#data-key-section")).to_be_visible()
    expect(page.locator("#data-keys")).to_contain_text("Synthetic browser key")
    expiry = page.evaluate("new Date(Date.now() + 3600000 - new Date().getTimezoneOffset() * 60000).toISOString().slice(0,16)")
    page.locator("#data-key-label").fill("Chave sintética do painel")
    page.locator("#data-key-expiry").fill(expiry)
    page.locator("#data-key-save").click()
    expect(page.locator("#data-secret-box")).to_be_visible()
    expect(page.locator("#data-secret")).to_have_value(re.compile(r"^abv_data_[0-9a-f-]{36}\.[0-9a-f]{64}$"))
    page.locator("#data-hide-secret").click()
    expect(page.locator("#data-secret")).to_have_value("")
    expect(page.locator("#data-panel")).to_have_attribute("aria-busy", "false")
    item = page.locator("#data-keys > li").filter(has_text="Chave sintética do painel")
    item.get_by_role("button", name="Rotacionar").click()
    page.locator("#data-key-label").fill("Chave sintética substituta")
    page.locator("#data-key-expiry").fill(expiry)
    page.locator("#data-key-save").click()
    expect(page.locator("#data-secret-box")).to_be_visible()
    page.locator("#data-hide-secret").click()
    expect(page.locator("#data-panel")).to_have_attribute("aria-busy", "false")
    replacement = page.locator("#data-keys > li").filter(has_text="Chave sintética substituta")
    replacement.get_by_role("button", name="Revogar").click()
    expect(replacement).to_contain_text("Revogada")
    expect(page.locator("#data-datasets")).to_contain_text("Série sintética de preços")
    # A series is followed through the real API; a fuel without a sample is not.
    open_section(page, "pricewatches")
    page.locator("#pricewatches-load").click()
    expect(page.locator("#pricewatches-status")).to_contain_text("ainda não acompanha")
    for fuel in ("ETHANOL", "DIESEL_S10"):
        page.locator("#pricewatches-series").select_option("browser-data-mt")
        page.locator("#pricewatches-fuel").select_option(fuel)
        page.locator("#pricewatches-save").click()
        expect(page.locator("#pricewatches-status")).to_contain_text("não tem amostra oficial" if fuel == "ETHANOL" else "Acompanhamento criado")
    watched = page.locator("#pricewatches-list > li")
    expect(watched).to_have_count(1)
    expect(watched).to_contain_text("Diesel S10")
    expect(watched).to_contain_text("Série sintética de preços · MT")
    if os.environ.get("EMP_PANEL_SCREENSHOTS"):
        page.locator("#pricewatches-panel").screenshot(path=str(Path(os.environ["EMP_PANEL_SCREENSHOTS"]) / "pricewatches.png"))
    watched.get_by_role("button", name="Parar de acompanhar").click()
    expect(page.locator("#pricewatches-status")).to_contain_text("deixou de acompanhar")
    expect(watched).to_have_count(0)
    print("PASS: a member follows and stops one approved price series; a fuel without a sample is refused")
    with psycopg.connect(dsn) as connection:
        connection.execute("""
            INSERT INTO enterprise_data_source_reviews
                (source_code,source_digest,revision,status,decision_ref)
            VALUES ('S-ESP-02','sha256:'||repeat('b',64),2,'WITHDRAWN','synthetic-browser-withdrawal')
        """)
    expect(page.locator("#data-panel")).to_have_attribute("aria-busy", "false")
    open_section(page, "data")
    page.locator("#data-refresh").click()
    expect(page.locator("#data-docs")).to_be_hidden()
    expect(page.locator("#data-datasets")).to_be_empty()
    expect(page.locator("#data-usage")).to_contain_text("0 de 5 chamadas")
    expect(replacement).to_contain_text("Revogada")
    print("PASS: committed Data rights withdrawal removes the dataset from the company panel and preserves quota and key state")
    created_employees = []

    def add_employee(suffix):
        name = "Pessoa sintética IDN016 " + suffix + secrets.token_hex(3)
        page.locator("#employee-create").evaluate("element => element.open = true")
        open_section(page, "employees")
        page.locator("#employee-name").fill(name)
        page.locator("#employee-registration").fill("SYN-" + secrets.token_hex(4))
        page.locator("#employee-email").fill("")
        page.locator("#employee-phone").fill("")
        page.locator("#employee-job").fill("Motorista sintético")
        page.locator("#employee-review").click()
        expect(page.locator("#employee-status")).to_have_text("Nenhum possível duplicado encontrado. Confirme para salvar.")
        saved = capture_panel_response(page, "/employees/create", lambda: page.locator("#employee-save").click(), 201)
        created_employees.append(saved["employee_id"])
        expect(page.locator("#employee-detail-name")).to_have_text(name)
        expect(page.locator("#employee-access")).to_have_attribute("aria-busy", "false")
        return name

    def issue(role):
        open_section(page, "employees")
        page.locator("#invitation-role").select_option(role)
        value = capture_panel_response(page, "/invitations/issue", lambda: page.locator("#invitation-issue").click())
        expect(page.locator("#invitation-delivery")).to_be_visible()
        expect(page.locator("#delivery-code")).to_have_value(value["delivery"]["code"])
        assert value["delivery"]["code"] not in page.url, "Invitation code reached navigation"
        assert page.evaluate("localStorage.length + sessionStorage.length") == 0
        assert page.evaluate("document.activeElement.id") == "delivery-title"
        expect(page.locator("#employee-fields")).to_contain_text("Convidado")
        return value

    def close_delivery():
        open_section(page, "employees")
        page.locator("#delivery-close").click()
        expect(page.locator("#delivery-code")).to_have_value("")
        expect(page.locator("#delivery-link")).to_have_value("")

    first_name = add_employee("A")
    first = issue("DRIVER:SELF")
    first_code = first["delivery"]["code"]
    close_delivery()
    resent = capture_panel_response(page, "/resend", lambda: page.get_by_role("button", name="Reemitir convite", exact=True).click())
    second_code = resent["delivery"]["code"]
    assert second_code != first_code, "Resend reused the old secret"
    expect(page.locator("#delivery-code")).to_have_value(second_code)
    page.locator("#organization-select").select_option(other_org)
    page.locator("#organization-open").click()
    open_section(page, "employees")
    expect(page.locator("#employee-access")).to_be_visible()
    expect(page.locator("#employee-access")).to_have_attribute("aria-busy", "false")
    expect(page.locator("#delivery-code")).to_have_value("")
    assert first_name not in page.locator("#workspace").inner_text(), "Prior organization employee survived the switch"
    expect(page.locator("#subscription-status")).to_have_text("Nenhum plano empresarial registrado.")
    expect(page.locator("#subscription-list")).not_to_contain_text("Plano sintético do navegador")
    expect(page.locator("#data-usage")).to_contain_text("Esta empresa ainda não tem acesso à API de dados.")
    expect(page.locator("#data-keys")).not_to_contain_text("Chave sintética")
    expect(page.locator("#data-secret")).to_have_value("")
    page.locator("#organization-select").select_option(org_id)
    page.locator("#organization-open").click()
    expect(page.locator("#organization-select")).to_have_value(org_id)
    open_section(page, "employees")
    expect(page.locator("#employee-access")).to_be_visible()
    expect(page.locator("#employee-access")).to_have_attribute("aria-busy", "false")
    expect(page.locator("#employee-list")).to_contain_text(first_name)
    page.get_by_role("button", name="Abrir " + first_name, exact=True).click()
    expect(page.locator("#employee-detail-name")).to_have_text(first_name)
    expect(page.locator("#employee-access")).to_have_attribute("aria-busy", "false")
    with page.expect_response(lambda response: response.url.endswith("/revoke")) as revoked:
        page.get_by_role("button", name="Revogar convite", exact=True).click()
    assert revoked.value.status == 200, "Panel invitation revocation failed"
    expect(page.locator("#employee-status")).to_have_text("Revogação confirmada no servidor.")
    expect(page.locator("#employee-fields")).to_contain_text("Sem acesso")
    assert first_code not in page.locator("body").inner_text() and second_code not in page.locator("body").inner_text()

    def redeem(value, expected_state="INVITED"):
        recipient = browser.new_context(timezone_id="America/Sao_Paulo", ignore_https_errors=True)
        created = recipient.request.post(origin + "/v1/accounts/keys", data={"username": "rec" + secrets.token_hex(6)}, headers=synthetic_client())
        assert created.status == 201, "Synthetic recipient creation failed"
        personal = recipient.request.post(origin + "/v1/accounts/keys/login", data={"account_key": created.json()["account_key"]})
        assert personal.status == 200
        proof = personal.json()["session"]
        signed_in = recipient.request.post(origin + "/v1/org-access/session/login", headers={"Origin": origin}, data={"family_id": proof["family_id"], "access_token": proof["access_token"]})
        assert signed_in.status == 200
        recipient_headers = {"Origin": origin, "X-CSRF": signed_in.json()["csrf_token"]}
        code = value["delivery"]["code"]
        preview = recipient.request.post(origin + "/v1/org-access/invitations/preview", headers=recipient_headers, data={"code": code})
        assert preview.status == 200
        accepted = recipient.request.post(origin + "/v1/org-access/invitations/accept", headers=recipient_headers, data={"schema_version": 1, "operation_id": str(uuid.uuid4()), "code": code, "consent": True, "consent_digest": preview.json()["consent_digest"]})
        assert accepted.status == 200 and accepted.json()["membership_state"] == expected_state, "Unexpected invitation admission state"
        if expected_state == "ACTIVE":
            inbox = "/memberships/" + other.json()["membership_id"] + "/notifications/self/list"
            foreign = recipient.request.post(origin + "/v1/orgs/" + other_org + inbox, headers=recipient_headers, data={})
            assert foreign.status == 404 and "notices" not in foreign.json()
            for tail in ("/reports/exports/list", "/audit/events/list", "/integrations/connections/list", "/finance/periods/list", "/budgets/lines/list"):
                denied = recipient.request.post(origin + "/v1/orgs/" + other_org + tail, headers=recipient_headers, data={"limit": 10})
                assert denied.status == 403 and not ({"items", "events", "connections", "lines"} & denied.json().keys()), "Driver gained manager access"
        key = created.json()["account_key"]
        recipient.close()
        return key

    def open_employee(name):
        open_section(page, "employees")
        page.locator("#employees-refresh").click()
        expect(page.locator("#employee-access")).to_have_attribute("aria-busy", "false")
        page.get_by_role("button", name="Abrir " + name, exact=True).click()
        expect(page.locator("#employee-detail-name")).to_have_text(name)
        expect(page.locator("#employee-access")).to_have_attribute("aria-busy", "false")

    for action, result in [("confirm", "Confirmação registrada pelo servidor."), ("reject", "Recusa registrada pelo servidor.")]:
        name = add_employee(action)
        if action == "confirm":
            page.locator("#invitation-add").click()
            page.get_by_label("Papel adicional e alcance").select_option("DRIVER:SELF")
        value = issue("ADMIN:ORG")
        if action == "confirm":
            assert {(v["role"], v["scope"]) for v in value["invitation"]["grants"]} == {("ADMIN", "ORG"), ("DRIVER", "SELF")}
        close_delivery()
        redeem(value)
        open_employee(name)
        page.get_by_role("button", name="Consultar aceite", exact=True).click()
        open_section(page, "employees")
        expect(page.locator("#invitation-admission")).to_be_visible()
        expect(page.locator("#admission-description")).to_contain_text("Aguardando confirmação")
        with page.expect_response(lambda response: response.url.endswith("/" + action)) as managed:
            page.locator("#admission-" + action).click()
        assert managed.value.status == 200, "Manager admission action failed"
        expect(page.locator("#employee-status")).to_have_text(result)
        expect(page.locator("#employee-fields")).to_contain_text("Sem acesso" if action == "reject" else "Ativo")

    # JRN-01: the owner receives a real retry result after losing a committed
    # response. The other organization has no subscription or roster fixture.
    page.locator("#organization-select").select_option(other_org)
    page.locator("#organization-open").click()
    expect(page.locator("#employee-access")).to_have_attribute("aria-busy", "false")
    # The previous panel can still be idle during context validation.
    # Wait for the verified target before sending a name-confirmed request.
    expect(page.locator("#selected-company")).to_have_text(second_name)
    expect(page.locator("#workspace")).to_have_attribute("aria-busy", "false")
    inbox_checks(page, context, origin, headers, other_org, other.json()["membership_id"], organization.json()["membership_id"])
    connector_checks(page, context, origin, headers, dsn, other_org, org_id)
    period_checks(page, context, origin, headers, dsn, other_org, org_id)
    driver = add_employee("driver")
    invite = issue("DRIVER:SELF")
    close_delivery()
    redeem(invite, "ACTIVE")
    open_employee(driver)
    expect(page.locator("#employee-fields")).to_contain_text("Ativo")
    page.locator("#employee-search").fill("sintetico")
    page.locator("#employee-access-filter").select_option("ACTIVE")
    jobs = capture_panel_response(page, "/employees/list", lambda: page.locator("#employee-load-jobs").click())
    assert any(j["title"] == "Motorista sintético" and j["employees"] >= 1 for j in jobs["jobs"])
    expect(page.locator("#employee-list")).to_contain_text(driver)
    page.locator("#employee-job-summary button").filter(has_text="Motorista sintético").click()
    expect(page.locator("#employee-access")).to_have_attribute("aria-busy", "false")
    page.get_by_role("button", name="Abrir " + driver, exact=True).click()
    page.get_by_role("button", name="Papéis e vínculo", exact=True).click()
    expect(page.locator("#roles-heading")).to_contain_text(driver)
    expect(page.locator("#roles-list")).to_contain_text("Motorista")
    page.locator("#roles-guide summary").click()
    page.locator("#roles-activity").fill("checklist")
    expect(page.locator("#roles-guide ul")).to_contain_text("Executar checklist")
    if os.environ.get("EMP_FLEET_SCREENSHOTS"):
        page.locator("#roles-guide").evaluate("e => e.scrollIntoView({block:'center'})")
        page.screenshot(path=Path(os.environ["EMP_FLEET_SCREENSHOTS"]) / "permissoes.png")
    page.locator("#roles-filter").select_option("DRIVER")
    capture_panel_response(page, "/roles/list", lambda: page.locator("#roles-load").click())
    expect(page.locator("#roles-list")).to_contain_text("Motorista")
    open_section(page, "employees")
    page.get_by_role("button", name="Editar cadastro", exact=True).click()
    expect(page.locator("#people-heading")).to_contain_text(driver)
    open_section(page, "employees")
    page.get_by_role("button", name="Limpar filtros", exact=True).click()
    expect(page.locator("#employee-access")).to_have_attribute("aria-busy", "false")
    print("PASS: combined job and access lookup, multi-role admission, employee links, role guide and filtering")
    open_section(page, "overview")
    page.locator("#overview-load").click()
    expect(page.locator("#overview-summary")).to_contain_text("Convites aceitos1")
    expect(page.locator("#overview-next")).to_have_text("Preparar um veículo da frota")
    page.locator("#overview-next").press("Enter")
    expect(page.locator("#fleet-title")).to_be_focused()
    page.locator("#fleet-load").press("Enter")
    expect(page.locator("#fleet-new")).to_be_visible()
    page.locator("#fleet-unit-add").click()
    page.locator("#fleet-unit-name").fill("Unidade de teste")
    page.locator("#fleet-unit-code").fill("SYN2")
    page.locator("#fleet-unit-form button").click()
    expect(page.locator("#fleet-status")).to_have_text("Unidade cadastrada.")
    page.locator("#fleet-new").click()
    page.locator("#fleet-name").fill("Caminhão sintético")
    page.locator("#fleet-category").fill("Transporte")
    page.locator("#fleet-unit").select_option(label="Unidade de teste · SYN2")
    page.locator("#fleet-product").select_option("DIESEL_S10")
    page.locator("#fleet-capacity").fill("180,5")
    page.locator("#fleet-save").click()
    expect(page.locator("#fleet-number")).to_have_attribute("aria-invalid", "true")
    page.locator("#fleet-number").fill("SYN-01")
    created = []

    def lose_first_reply(route):
        response = route.fetch(max_redirects=0)
        assert response.status == 201
        created.append(response.json())
        if len(created) == 1:
            route.abort()
        else:
            route.fulfill(response=response)

    create_path = "**/v1/orgs/" + other_org + "/fleet/assets/create"
    page.route(create_path, lose_first_reply)
    open_section(page, "fleet")
    page.locator("#fleet-save").click()
    expect(page.locator("#fleet-retry")).to_be_visible()
    expect(page.locator("#fleet-save")).to_be_disabled()
    page.locator("#fleet-retry").click()
    expect(page.locator("#fleet-heading")).to_have_text("Caminhão sintético")
    page.unroute(create_path, lose_first_reply)
    asset = created[0]["asset_id"]
    assert len(created) == 2 and not created[0]["replayed"] and created[1]["replayed"]
    assert asset == created[1]["asset_id"]
    foreign = context.request.post(origin + "/v1/orgs/" + org_id + "/fleet/assets/" + asset + "/read", data={}, headers=headers)
    assert foreign.status == 404 and "Caminhão" not in foreign.text()
    open_section(page, "fleet")
    page.locator("#fleet-meter").fill("12345,678")
    page.locator("#fleet-meter-form button").click()
    expect(page.locator("#fleet-status")).to_have_text("Leitura inicial registrada.")
    page.locator("#fleet-activate").click()
    expect(page.locator("#fleet-status")).to_have_text("Veículo ativado.")
    tracker_inventory_checks(page, context, origin, headers, dsn, other_org, org_id, asset)
    page.locator("#fleet-driver").select_option(created_employees[-1])
    page.locator("#fleet-assign-submit").click()
    expect(page.locator("#fleet-assigned")).to_contain_text(driver)
    page.locator("#fleet-agenda").click()
    expect(page.locator("#vehicles-heading")).to_have_text("Caminhão sintético")
    expect(page.locator("#vehicles-bookings")).to_contain_text("Nenhuma reserva")
    page.go_back()
    page.locator("#fleet-service-checklist").click()
    expect(page.locator("#templates-match")).to_contain_text("Caminhão sintético")
    expect(page.locator("#templates-asset")).to_have_value(asset)
    open_section(page, "fleet")
    page.locator("#fleet-service-oil").click()
    expect(page.locator("#maintenance-asset")).to_have_value(asset)
    expect(page.locator("#maintenance-name")).to_have_value("Troca de óleo")
    expect(page.locator("#maintenance-km")).to_have_value("12345,678")
    for key, text in {"baseline": "2026-09-10", "date": "2026-09-20", "baseKm": "11000",
                      "distance": "5000", "leadKm": "500"}.items():
        page.locator("#maintenance-" + key).fill(text)
    expect(page.locator("#maintenance-forecast")).to_contain_text("3.654,322 km")
    if os.environ.get("EMP_FLEET_SCREENSHOTS"):
        size = page.viewport_size
        page.set_viewport_size({"width": 1440, "height": 1590})
        page.locator("#maintenance-new-plan").evaluate("e => e.scrollIntoView({block:'center'})")
        page.screenshot(path=Path(os.environ["EMP_FLEET_SCREENSHOTS"]) / "oleo.png")
        page.set_viewport_size(size)
    capture_panel_response(page, "/maintenance/plans/save", lambda: page.locator("#maintenance-save").click())
    expect(page.locator("#maintenance-list")).to_contain_text("Troca de óleo")
    page.locator("#maintenance-calendar > summary").click()
    expect(page.locator("#maintenance-calendar .workshop-days")).to_contain_text("Troca de óleo")
    page.locator("#maintenance-calendar > summary").click()
    open_section(page, "fleet")
    page.locator("#fleet-service-inspection").click()
    expect(page.locator("#maintenance-name")).to_have_value("Revisão periódica")
    open_section(page, "fleet")
    print("PASS: departure checklist and oil plan use the selected vehicle and confirmed odometer")
    page.locator("#fleet-mission").click()
    expect(page.locator("#mission-vehicle")).to_have_value(asset)
    expect(page.locator("#mission-title")).to_be_focused()
    page.locator("#mission-title").fill("Entrega sintética")
    for name, hours in [("start", 1), ("end", 3)]:
        local = page.evaluate("""h => {
            const d = new Date(Date.now()+h*3600000);
            return new Date(+d-d.getTimezoneOffset()*60000).toISOString().slice(0,16)
        }""", hours)
        page.locator("#mission-" + name).fill(local)
        if name == "start":
            start_local = local
    mission = capture_panel_response(page, "/missions/create", lambda: page.locator("#mission-create-submit").click(), 201)["mission_id"]
    expect(page.locator("#mission-detail-title")).to_have_text("Entrega sintética")
    page.locator("#plan-destination").fill("Depósito sintético")
    page.locator("#plan-reason").fill("Retirada")
    page.locator("#mission-plan-submit").click()
    expect(page.locator("#mission-fields")).to_contain_text("Planejada")
    page.locator("#assign-employee").select_option(created_employees[-1])
    page.locator("#mission-assign-submit").click()
    expect(page.locator("#mission-fields")).to_contain_text("aguardando resposta")
    page.locator("#mission-back").click()
    page.locator("#mission-search").fill("entrega sintetica SYN-01")
    page.locator("#mission-filter-state").select_option("ASSIGNED")
    expect(page.locator("#mission-list")).to_contain_text("Entrega sintética")
    page.locator("#mission-filter-state").select_option("CANCELLED")
    expect(page.locator("#mission-count")).to_contain_text("0 de")
    page.locator("#mission-clear").click()
    page.locator("#mission-capacity > summary").click()
    page.locator("#capacity-from").fill(start_local)
    page.locator("#capacity-to").fill(local)
    page.locator(f'#capacity-assets input[value="{asset}"]').check()
    page.locator("#capacity-form button[type=submit]").click()
    expect(page.locator("#capacity-result")).to_contain_text("Caminhão sintético")
    page.locator("#capacity-result summary").click()
    expect(page.locator("#capacity-result details")).to_contain_text("Nenhuma reserva")
    field_planning_checks(page, mission)
    open_section(page, "overview")
    page.locator("#overview-load").click()
    expect(page.locator("#overview-next")).to_have_text("Acompanhar missões em aberto")
    expect(page.locator("#overview-summary")).to_contain_text("Missões concluídas0")
    # Each dimension must be backed by a server-confirmed target. No company
    # totals may survive while switching from one dimension to another.
    dimension = page.locator("#intel-dimension")
    target = page.locator("#intel-target")
    readings = page.locator("#intel-kpi-list")
    expect(readings).to_contain_text("Gasto com combustível")
    for scope, choice in [("UNIT", {"label": "Unidade de teste · SYN2"}), ("ASSET", {"value": asset})]:
        open_section(page, "intel")
        dimension.select_option(scope)
        expect(readings).to_contain_text("Selecione uma opção")
        expect(readings).not_to_contain_text("Gasto com combustível")
        target.select_option(**choice)
        expect(readings).to_contain_text("Gasto com combustível")
        expect(readings).to_contain_text("método de cálculo não disponível para este recorte")
        # IND-001 through IND-020 are direct children. Each can have a list of its own breakdowns.
        indicators = readings.locator(":scope > li")
        expect(indicators).to_have_count(20)
        expect(indicators.filter(has_text="Gasto com combustível").first).to_be_visible()
    page.locator("#intel-include-pending").check()
    expect(readings).to_contain_text("0 pendentes")
    stock_checks(page, dsn, other_org, asset)
    finding_checks(page, dsn, other_org, asset)
    with psycopg.connect(dsn) as db:
        db.execute("SELECT set_config('anpfuel.org_id',%s,true)", (other_org,))
        assert db.execute("SELECT count(*) FROM org_assets WHERE org_id=%s", (other_org,)).fetchone() == (1,)
        assert db.execute("""SELECT r.value FROM org_meter_readings r JOIN org_meters m ON
            (r.org_id,r.meter_id)=(m.org_id,m.id) WHERE m.org_id=%s AND m.asset_id=%s""",
            (other_org, asset)).fetchall() == [(12345678,)]
        assert db.execute("""SELECT m.state FROM org_trip_missions m JOIN org_asset_assignments a ON
            (m.org_id,m.asset_id,m.assignee_employee_id)=(a.org_id,a.asset_id,a.employee_id)
            WHERE m.org_id=%s AND a.asset_id=%s AND a.employee_id=%s""",
            (other_org, asset, created_employees[-1])).fetchall() == [("ASSIGNED",)]
    export_and_audit_checks(page, context, origin, headers, other_org, org_id, asset)
    approver_name = add_employee("approver")
    approver_invite = issue("APPROVER:ORG")
    close_delivery()
    approver_key = redeem(approver_invite)
    open_employee(approver_name)
    page.get_by_role("button", name="Consultar aceite", exact=True).click()
    open_section(page, "employees")
    page.locator("#admission-confirm").click()
    expect(page.locator("#employee-fields")).to_contain_text("Ativo")
    reviewer = browser.new_context(timezone_id="America/Sao_Paulo", ignore_https_errors=True)
    try:
        approver = reviewer.new_page()
        approver.on("dialog", lambda dialog: dialog.accept())
        approver.on("pageerror", lambda error: errors.append(str(error)))
        approver.goto(origin + "/empresas/")
        approver.locator("#account-key").fill(approver_key)
        capture_panel_login(approver, lambda: approver.locator("#login-button").click())
        approver.locator("#organization-select").select_option(other_org)
        approver.locator("#organization-open").click()
        open_section(approver, "maintenance")
        expect(approver.locator("#maintenance-review")).to_be_visible()
        assert not offered(approver, "budgets")
        structure_checks(page, dsn, other_org)
        people_checks(page, context, origin, headers, other_org, approver_name)
        licence_checks(page, dsn, other_org, approver_name)
        vehicle_checks(page, dsn, other_org, "Caminhão sintético")
        implement_checks(page, dsn, other_org, "Caminhão sintético")
        company_checks(page, dsn, other_org)
        supplier = supplier_checks(page, dsn, other_org)
        tenure_checks(page, dsn, other_org, "Caminhão sintético")
        import_checks(page, dsn, other_org)
        supervisor_name = add_employee("supervisor")
        supervisor_invite = issue("DRIVER:SELF")
        close_delivery()
        supervisor_key = redeem(supervisor_invite, "ACTIVE")
        reach_checks(browser, page, origin, headers, dsn, other_org, "Caminhão sintético", supervisor_name, supervisor_key)
        delegation_checks(page, dsn, other_org, browser, origin, supervisor_name, supervisor_key)
        maintenance_checks(page, context, origin, headers, dsn, other_org, asset, approver, supplier)
        budget_checks(page, context, origin, headers, dsn, other_org, org_id, asset)
        reimbursement_checks(page, dsn, other_org, asset)
        advance_checks(page, dsn, other_org)
        finding_limit_checks(page, dsn, other_org)
    finally:
        reviewer.close()
    for width, height, theme in [(360, 800, "dark"), (768, 1024, "light"), (1440, 1000, "light")]:
        page.set_viewport_size({"width":width,"height":height})
        page.emulate_media(color_scheme=theme)
        page.locator("html").evaluate("e => e.style.fontSize = '200%'")
        assert page.evaluate("document.documentElement.scrollWidth <= innerWidth"), "Fleet panel overflow at large text"
        page.locator("html").evaluate("e => e.style.removeProperty('font-size')")
    page.locator("#organization-select").select_option(org_id)
    page.locator("#organization-open").click()
    expect(page.locator("#employee-access")).to_have_attribute("aria-busy", "false")
    expect(page.locator("#fleet-detail")).to_be_hidden()
    expect(page.locator("#fleet-heading")).to_be_empty()
    expect(target).to_be_hidden()
    expect(target).not_to_contain_text("SYN-01")
    expect(page.locator("#stock-tank")).to_be_empty()
    expect(page.locator("#stock-ledger")).to_be_empty()
    expect(page.locator("#budgets-list")).to_be_empty()
    expect(page.locator("#suppliers-list")).to_be_empty()
    expect(page.locator("#suppliers-text")).to_have_value("")
    expect(page.locator("#suppliers-detail")).to_be_empty()
    expect(page.locator("#maintenance-supplier")).not_to_contain_text("Oficina Sintética")
    expect(page.locator("#reimbursements-list")).to_be_empty()
    expect(page.locator("#reimbursements-entries")).to_be_empty()
    expect(page.locator("#findinglimits-duplicate_window_minutes")).to_have_value("")
    expect(page.locator("#budgets-target")).not_to_contain_text("SYN-01")
    expect(page.locator("#budgets-limit")).to_have_value("")
    expect(page.locator("#maintenance-list")).to_be_empty()
    expect(page.locator("#maintenance-description")).to_have_value("")
    expect(page.locator("#maintenance-asset")).not_to_contain_text("SYN-01")
    expect(page.locator("#periods-history")).to_be_empty()
    expect(page.locator("#stock-reason")).to_have_value("")
    expect(page.locator("#overview-summary")).to_be_empty()
    expect(page.locator("#fleet-name")).to_have_value("")
    expect(page.locator("#connections-list")).to_be_empty()
    expect(page.locator("#connections-rows")).to_be_empty()
    expect(page.locator("#notices-list")).to_be_empty()
    expect(page.locator("#notices-options")).to_be_empty()
    expect(page.locator("#exports-detail")).to_be_hidden()
    expect(page.locator("#exports-data")).to_be_empty()
    expect(page.locator("#audit-target_id")).to_have_value("")
    expect(page.locator("#audit-list")).to_be_empty()
    expect(page.locator("#mission-list")).to_be_empty()
    assert driver not in page.locator("#workspace").inner_text()
    print("PASS: two organizations, accepted driver, unit, vehicle replay, exact meter, activation, assignment and planned mission persisted once")

    page.set_viewport_size({"width": 390, "height": 844})
    assert page.evaluate("document.documentElement.scrollWidth <= innerWidth"), "Employee panel mobile overflow"
    page.screenshot(path=Path(tempfile.gettempdir()) / "enterprise-idn016-employees-mobile.png", full_page=True)
    page.set_viewport_size({"width": 1440, "height": 1000})
    page.screenshot(path=Path(tempfile.gettempdir()) / "enterprise-idn016-employees-desktop.png", full_page=True)
    # Keyboard reaches the selected employee and native actions remain operable.
    open_section(page, "employees")
    page.locator("#employees-refresh").focus()
    page.keyboard.press("Enter")
    expect(page.locator("#employee-access")).to_have_attribute("aria-busy", "false")
    assert page.locator("#employee-detail").is_hidden()
    page.clock.fast_forward(20 * 60 * 1000)
    page.locator("#employees-refresh").click()
    expect(page.locator("#employee-access")).to_have_attribute("aria-busy", "false")
    page.clock.fast_forward(11 * 60 * 1000)
    expect(page.locator("#employee-access")).to_be_visible()
    expect(page.locator("#login-view")).to_be_hidden()
    page.locator("#logout-button").click()
    expect(page.locator("#employee-access")).to_be_hidden()
    assert first_name not in page.locator("body").inner_text()
    assert page.locator("#delivery-code").input_value() == ""
    page.locator("#account-key").fill(owner.json()["account_key"])
    page.locator("#login-button").click()
    expect(page.locator("#page-title")).to_have_text("Escolha sua empresa")
    page.locator("#organization-select").select_option(org_id)
    page.locator("#organization-open").click()
    open_section(page, "employees")
    expect(page.locator("#employee-access")).to_be_visible()
    expect(page.locator("#employee-access")).to_have_attribute("aria-busy", "false")
    captures = os.environ.get("EMP_PANEL_SCREENSHOTS")
    panels, problems = walk(page, Path(captures) if captures else None)
    assert not problems, "\n".join(sorted(set(problems)))
    print("PASS: " + str(len(panels)) + " company panels with names, labels, contrast, target size and reflow at three widths, both themes and 200% text")
    add_employee("fresh-refusal")
    issue("DRIVER:SELF")
    page.route("**/v1/orgs/" + org_id + "/employees/list", lambda route: route.fulfill(status=401, content_type="application/json", headers={"Cache-Control": "no-store"}, body='{"error":{"code":"FRESH_AUTH_REQUIRED"}}'))
    open_section(page, "employees")
    page.locator("#employees-refresh").click()
    expect(page.locator("#login-view")).to_be_visible()
    expect(page.locator("#employee-access")).to_be_hidden()
    expect(page.locator("#selected-company")).to_be_hidden()
    expect(page.locator("#delivery-code")).to_have_value("")
    assert not errors, "Employee panel JavaScript errors occurred"
    print("PASS: actual account/context/employee APIs, employee create, current grant options, first-only delivery, resend/revoke, WAITING confirmation/rejection, keyboard actions, responsive panel, active idle deadline, logout and immediate fresh-refusal clearing")
    context.close()


if __name__ == "__main__":
    with disposable_database() as test_dsn:
        run(test_dsn)
