import hashlib
import json
import unittest
from unittest.mock import patch

import smoke


class SmokeTests(unittest.TestCase):
    def setUp(self):
        self.catalog = {
            "amount_centavos": 4990,
            "currency": "BRL",
            "interval": "month",
            "free_limit": 10,
            "sales": False,
        }

    def test_catalog_requires_price_allowance_and_explicit_sales_state(self):
        smoke.catalog(self.catalog, "off")
        smoke.catalog(dict(self.catalog, sales=True), "on")
        for key, bad in [
            ("amount_centavos", 4900),
            ("free_limit", 0),
            ("sales", True),
            ("sales", 0),
            ("currency", "USD"),
        ]:
            with self.subTest(key=key), self.assertRaises(ValueError):
                smoke.catalog(dict(self.catalog, **{key: bad}), "off")

    def test_refuses_missing_places_and_stale_api(self):
        edition = {
            "metadata": {"month": "2026-10", "areas": 3},
            "places": {code: {"month": "2026-10"} for code in smoke.ROUTES},
        }
        pages = {
            "/": b'<a href="/mercado/"><a href="/mercado/pro/">',
            "/mercado/routes.json": b'{"version":1,"routes":{}}',
            "/v1/market/fleet/BR": b'{"month":"2026-09"}',
        }
        with self.assertRaisesRegex(smoke.CheckFailed, "coverage"):
            smoke.check(pages.__getitem__, edition, "off", False)
        pages["/mercado/routes.json"] = json.dumps(
            {"version": 1, "routes": smoke.ROUTES}
        ).encode()
        with self.assertRaisesRegex(smoke.CheckFailed, "fleet mismatch"):
            smoke.check(pages.__getitem__, edition, "off", False)

    def test_status_requires_exact_denial_and_no_store(self):
        with patch.object(smoke.http.client, "HTTPConnection") as connection:
            request = connection.return_value
            response = request.getresponse.return_value
            response.status = 400
            response.getheader.return_value = "no-store"
            response.read.return_value = b""
            smoke.fetch(smoke.LOCAL, smoke.STATUS)
            method, path, body, headers = request.request.call_args.args
            self.assertEqual((method, path, body), ("POST", smoke.STATUS, b"{}"))
            self.assertEqual(
                headers, {"Origin": smoke.LOCAL, "Content-Type": "application/json"}
            )
            for code in [200, 302, 404, 500]:
                response.status = code
                with self.assertRaises(ValueError):
                    smoke.fetch(smoke.LOCAL, smoke.STATUS)
            response.status = 400
            response.getheader.return_value = "public"
            with self.assertRaises(ValueError):
                smoke.fetch(smoke.LOCAL, smoke.STATUS)

    def test_public_origin_rejects_wrong_error_and_masks_transport_failure(self):
        with patch.object(smoke.http.client, "HTTPSConnection") as connection:
            client = connection.return_value
            response = client.getresponse.return_value
            response.status = 400
            response.getheader.return_value = "no-store"
            response.read.return_value = b'{"error":{"code":"market-pro.request"}}'
            smoke.fetch(smoke.PUBLIC, smoke.STATUS)
            response.read.return_value = b'{"error":{"code":"other"}}'
            with self.assertRaisesRegex(smoke.CheckFailed, "unexpected"):
                smoke.fetch(smoke.PUBLIC, smoke.STATUS)
            client.getresponse.side_effect = TimeoutError("private transport detail")
            with self.assertRaisesRegex(
                smoke.CheckFailed, "^/mercado/ transport failure$"
            ):
                smoke.fetch(smoke.PUBLIC, "/mercado/")

    def test_refuses_redirects_and_oversized_responses(self):
        with patch.object(smoke.http.client, "HTTPSConnection") as connection:
            response = connection.return_value.getresponse.return_value
            for status, body in [(302, b""), (200, b"x" * ((1 << 20) + 1))]:
                response.status = status
                response.read.return_value = body
                with self.assertRaises(ValueError):
                    smoke.fetch(smoke.PUBLIC, "/mercado/")

    def test_assets_must_match_the_local_fingerprint_in_the_link(self):
        body = b"example"
        digest = hashlib.sha256(body).hexdigest()[:8]
        name = f"market.{digest}.js"
        tag = f'<script src="/assets/{name}"></script>'
        self.assertEqual(smoke.asset(lambda path: body, tag, "market.js"), "example")
        for html, served in [
            (tag, b"corrupt"),
            (tag.replace("/assets/", "https://elsewhere.invalid/assets/"), body),
            ("", body),
        ]:
            with self.assertRaises(ValueError):
                smoke.asset(lambda path, body=served: body, html, "market.js")

    def test_portal_requires_the_same_geography_and_a_return_link(self):
        routes = {"BR": "/mercado/", "5107925": "/mercado/mt/sorriso/"}
        pages = {"/precos/mt/sorriso/": b'<a href="/mercado/mt/sorriso/">'}

        def check(route):
            pages[smoke.PRICES] = json.dumps(
                {"version": 1, "routes": {"5107925": route}}
            ).encode()
            smoke.portal(pages.__getitem__, routes)

        check("/precos/mt/sorriso/")
        with self.assertRaises(ValueError):
            check("/precos/mt/sinop/")
        pages["/precos/mt/sorriso/"] = b'<a href="/mercado/">'
        with self.assertRaises(ValueError):
            check("/precos/mt/sorriso/")


if __name__ == "__main__":
    unittest.main()
