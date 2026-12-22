"""The release comparison notices every kind of difference and covers the contract."""
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
import contextlib
import copy
import importlib.util
import io
import json
import re
import threading
import unittest
import urllib.parse

ROOT = Path(__file__).resolve().parents[2]
spec = importlib.util.spec_from_file_location("parity", ROOT / "scripts/api-parity.py")
parity = importlib.util.module_from_spec(spec)
spec.loader.exec_module(parity)
parity.STATES = ["MT", "SP"]  # The fake servers do not need the whole country.

STATION = {"station_id": "a0000000-0000-4000-8000-000000000001", "state": "MT", "municipality_code": "5107925",
           "cnpj_normalized": "11222333000181", "coordinates": {"lat": -12.54, "lon": -55.71}, "display_name": "Posto Alfa"}
PRICE = {"amount_milli_brl": 6290, "survey_week": {"start": "2026-01-11", "end": "2026-01-17"}}


@contextlib.contextmanager
def server(change=lambda path, status, body, etag: (status, body, etag)):
    """A small API; `change` alters one of its answers."""
    class Handler(BaseHTTPRequestHandler):
        def do_GET(self):
            path = urllib.parse.urlsplit(self.path).path
            body, status = {"items": [], "generated_at": str(id(self)), "next_cursor": None}, 200
            if path == "/v1/stations":
                body["items"] = [copy.deepcopy(STATION)]
            elif path.endswith("/official-prices"):
                body["items"] = [copy.deepcopy(PRICE)]
            elif path == "/v1/no-such-route":
                body, status = {"error": {"code": "x", "trace_id": str(id(self))}}, 404
            status, body, etag = change(path, status, body, '"v1"')
            if etag and self.headers.get("If-None-Match") == etag:
                self.send_response(304)
                self.end_headers()
                return
            raw = json.dumps(body).encode()
            self.send_response(status)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(raw)))
            if etag:
                self.send_header("ETag", etag)
            self.end_headers()
            self.wfile.write(raw)

        def log_message(self, *_):
            pass
    httpd = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
    threading.Thread(target=httpd.serve_forever, daemon=True).start()
    try:
        yield f"http://127.0.0.1:{httpd.server_port}"
    finally:
        httpd.shutdown()
        httpd.server_close()


def run(change=None):
    out = io.StringIO()
    with server() as reference, (server(change) if change else server()) as candidate, contextlib.redirect_stdout(out):
        code = parity.main(["--reference", reference, "--candidate", candidate, "--stations", "1", "--pages", "2"])
    return code, out.getvalue()


class ParityTests(unittest.TestCase):
    def test_equal_versions_pass_although_clocks_and_traces_differ(self):
        code, out = run()
        self.assertEqual(code, 0, out)
        self.assertRegex(out, r"\d{3,} answers compared")

    def test_each_kind_of_difference_fails(self):
        def removed(path, status, body, etag):
            for row in body.get("items", []):
                row.pop("display_name", None)
            return status, body, etag

        def price(path, status, body, etag):
            if path.endswith("/official-prices"):
                body["items"][0]["amount_milli_brl"] += 1
            return status, body, etag

        def text(path, status, body, etag):
            if path.endswith("/official-prices"):
                body["items"][0]["amount_milli_brl"] = "6290"
            return status, body, etag
        cases = {
            "fields removed": removed,
            "value changed": price,
            "int became str": text,
            "1 items became 0": lambda p, s, b, e: (s, {**b, "items": []} if p == "/v1/stations" else b, e),
            "200 application/json became 500": lambda p, s, b, e: (500 if p == "/v1/forum/categories" else s, b, e),
            "no longer answered with 304": lambda p, s, b, e: (s, b, ""),
        }
        for message, change in cases.items():
            with self.subTest(message):
                code, out = run(change)
                self.assertEqual(code, 1)
                self.assertIn(message, out)

    def test_an_empty_reference_is_refused(self):
        empty = lambda p, s, b, e: (s, {**b, "items": []}, e)
        with server(empty) as reference, server() as candidate, self.assertRaises(SystemExit):
            parity.main(["--reference", reference, "--candidate", candidate])

    def test_every_anonymous_read_of_the_contract_is_compared(self):
        contract = (ROOT / "contracts/openapi/v1.yaml").read_text()
        paths = contract.split("\npaths:\n", 1)[1].split("\ncomponents:\n", 1)[0]
        blocks = re.split(r"(?m)^  (/\S+):\n", paths)[1:]
        reads = {path for path, block in zip(blocks[::2], blocks[1::2]) if re.search(r"(?m)^    get:", block)}
        reads = {p for p in reads if not p.startswith(("/v1/admin/", "/v1/orgs/", "/v1/integrations/"))} - parity.STREAMS
        self.assertGreater(len(reads), 50)
        singles, listings = parity.plan([STATION], "2026-01-11")
        requests = singles + listings + [route.format("x") for _, _, routes in parity.DETAILS for route in routes]
        plain = [r.partition("?")[0] for r in requests]
        missing = [p for p in sorted(reads) if not any(re.fullmatch(re.sub(r"\{[^}]+\}", "[^/]+", p), r) for r in plain)]
        self.assertEqual(missing, [])


if __name__ == "__main__":
    unittest.main()
