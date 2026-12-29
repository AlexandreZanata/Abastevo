"""Exercise Fiscal provisioning offline with a private disposable state directory."""

import fcntl
import io
import json
import os
import tempfile
import unittest
from contextlib import redirect_stdout
from copy import deepcopy
from pathlib import Path
from unittest.mock import patch

import fiscal


class StripeDouble:
    """Return saved objects on GET. Fail any update or non-Fiscal creation."""

    def __init__(self):
        self.account = {"id": "acct_Example", "country": "BR", "charges_enabled": True}
        self.identity = {
            "authorized": True,
            "account_id": "acct_Example",
            "mode": "test",
            "authorized_accounts": [{"id": "acct_Example", "modes": ["test"]}],
        }
        self.resources = {}
        self.posts = []

    def __call__(self, method, endpoint, *args):
        if method == "whoami":
            assert (endpoint, *args) == ("--format", "json")
            return self.identity
        if method == "get":
            if endpoint == "/v1/account":
                return self.account
            if endpoint.endswith("/line_items"):
                link = self.resources[endpoint.removesuffix("/line_items")]
                return {"has_more": False, "data": link["items"]}
            return deepcopy(self.resources[endpoint])
        assert method == "post" and "--confirm" in args
        key = args[args.index("-i") + 1]
        mode = "live" if "--live" in args else "test"
        assert key.startswith(f"abastevo-fiscal-{mode}-v1-")
        assert key not in self.posts
        self.posts.append(key)
        data = {}
        for i, arg in enumerate(args):
            if arg != "-d":
                continue
            name, value = args[i + 1].split("=", 1)
            parts = name.replace("]", "").split("[")
            obj = data
            for part in parts[:-1]:
                obj = obj.setdefault(part, {})
            obj[parts[-1]] = {"true": True, "false": False}.get(value, value)
        prefix = {
            "/v1/products": "prod",
            "/v1/prices": "price",
            "/v1/payment_links": "plink",
            "/v1/billing_portal/configurations": "bpc",
            "/v1/webhook_endpoints": "we",
        }[endpoint]
        identifier = f"{prefix}_{len(self.posts)}"
        data.update(id=identifier, livemode=mode == "live", active=True)
        assert data["metadata"]["abastevo_billing_scope"] == "fiscal"
        suffix = ("" if mode == "live" else "test_") + identifier
        if prefix == "price":
            data["unit_amount"] = int(data["unit_amount"])
            data["recurring"].update(interval_count=1, usage_type="licensed")
            data["billing_scheme"] = "per_unit"
        if prefix == "plink":
            item = data.pop("line_items")["0"]
            assert item["quantity"] == "1"
            data["items"] = [{"quantity": 1, "price": {"id": item["price"]}}]
            data["url"] = "https://buy.stripe.com/" + suffix
            data["payment_method_types"] = list(data["payment_method_types"].values())
        if prefix == "bpc":
            data["login_page"]["url"] = "https://billing.stripe.com/p/login/" + suffix
        if prefix == "we":
            data["status"] = "enabled"
            data["enabled_events"] = sorted(data["enabled_events"].values())
        self.resources[endpoint + "/" + identifier] = deepcopy(data)
        if prefix == "we":
            data["secret"] = "whsec_synthetic_fixture_only"
        return data


class Provisioning(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.root = Path(directory.name)
        self.state = self.root / "fiscal-test.json"
        self.provider = StripeDouble()
        self.output = io.StringIO()
        self.enterContext(redirect_stdout(self.output))
        self.enterContext(
            patch.dict(
                os.environ,
                {"STRIPE_API_KEY": "", "STRIPE_ACCOUNT": "", "STRIPE_API_BASE": ""},
            )
        )
        self.enterContext(patch.object(fiscal, "cli", side_effect=self.provider))

    def run_plan(self, mode="test", webhook=True, verify_only=False):
        fiscal.provision(self.root, mode, "acct_Example", webhook, verify_only)

    def test_reuses_exact_fiscal_offers_and_redacts_state(self):
        self.run_plan(webhook=False)
        self.assertEqual(len(self.provider.posts), 8)
        self.run_plan()
        self.run_plan(verify_only=True)
        self.run_plan()
        self.assertEqual(len(self.provider.posts), 9)
        data = json.loads(self.state.read_text())
        self.assertEqual(self.state.stat().st_mode & 0o777, 0o600)
        for plan, amount in (
            ("starter", 29990),
            ("business", 59990),
            ("scale", 159990),
        ):
            price = self.provider.resources["/v1/prices/" + data["price_" + plan]["id"]]
            self.assertEqual(price["unit_amount"], amount)
            self.assertEqual(price["lookup_key"], f"abastevo_fiscal_{plan}_monthly_v1")
            self.assertEqual(price["currency"], "brl")
            self.assertEqual(price["recurring"]["interval"], "month")
            self.assertIn("test_", data["link_" + plan]["url"])
        endpoint = self.provider.resources[
            "/v1/webhook_endpoints/" + data["webhook"]["id"]
        ]
        self.assertEqual(endpoint["url"], "https://abastevo.com.br/v1/fiscal/webhook")
        self.assertEqual(endpoint["api_version"], "2026-09-30.endive")
        self.assertEqual(len(endpoint["enabled_events"]), 10)
        for private in ("acct_", "whsec_", "plink_", "stripe.com"):
            self.assertNotIn(private, self.output.getvalue())

    def test_wrong_account_country_and_live_mode_block_writes(self):
        account = self.provider.account
        with self.assertRaises(SystemExit):
            self.run_plan("live")
        for override in ({"id": "wrong"}, {"country": "PT"}):
            self.provider.account = account | override
            with self.assertRaises(SystemExit):
                self.run_plan()
        self.assertEqual(self.provider.posts, [])

    def test_preflight_has_no_writes_and_requires_a_unique_test_only_grant(self):
        fiscal.preflight("acct_Example")
        self.assertFalse(self.state.exists())
        base = self.provider.identity
        grants = base["authorized_accounts"]
        for override in (
            {"mode": "live"},
            {"account_id": "acct_Other"},
            {"authorized": False},
            {"authorized": 1},
            {"authorized_accounts": []},
            {"authorized_accounts": None},
            {"authorized_accounts": grants + grants},
            {
                "authorized_accounts": [
                    {"id": "acct_Example", "modes": ["test", "live"]}
                ]
            },
        ):
            self.provider.identity = base | override
            with self.assertRaises(SystemExit):
                self.run_plan()
        self.provider.identity = base
        with (
            patch.dict(os.environ, {"STRIPE_API_KEY": "synthetic-override"}),
            self.assertRaises(SystemExit),
        ):
            self.run_plan()
        self.assertFalse(self.state.exists())
        self.assertEqual(self.provider.posts, [])

    def test_selection_change_after_first_post_stops_next_write(self):
        def switching(method, *args):
            reply = self.provider(method, *args)
            if method == "post":
                self.provider.identity["mode"] = "live"
            return reply

        with (
            patch.object(fiscal, "cli", side_effect=switching),
            self.assertRaises(SystemExit),
        ):
            self.run_plan()
        self.assertEqual(len(self.provider.posts), 1)
        self.assertIn("product", json.loads(self.state.read_text()))
        self.provider.identity["mode"] = "test"
        self.run_plan()
        self.assertEqual(len(self.provider.posts), 9)

    def test_refuses_unsafe_or_unrelated_state(self):
        self.root.chmod(0o755)
        with self.assertRaises(SystemExit):
            self.run_plan()
        self.root.chmod(0o700)
        with self.assertRaises(SystemExit):
            self.run_plan(verify_only=True)
        self.state.write_text('{"account":"other"}')
        self.state.chmod(0o600)
        with self.assertRaises(SystemExit):
            self.run_plan()
        self.assertEqual(self.provider.posts, [])

    def test_concurrent_operator_cannot_issue_another_post(self):
        fd = os.open(self.root, os.O_DIRECTORY | os.O_RDONLY)
        self.addCleanup(os.close, fd)
        fcntl.flock(fd, fcntl.LOCK_EX)
        with self.assertRaisesRegex(SystemExit, "already running"):
            self.run_plan()
        self.assertEqual(self.provider.posts, [])

    def test_bad_state_permissions_or_empty_signing_secret_fail_closed(self):
        self.run_plan()
        self.state.chmod(0o644)
        with self.assertRaises(SystemExit):
            self.run_plan()
        self.state.chmod(0o600)
        data = json.loads(self.state.read_text())
        data["webhook"]["secret"] = ""
        self.state.write_text(json.dumps(data))
        with self.assertRaises(SystemExit):
            self.run_plan()
        self.assertEqual(len(self.provider.posts), 9)

    def test_drift_never_updates_existing_offers(self):
        self.run_plan()
        data = json.loads(self.state.read_text())
        for key, changes in (
            ("product", {"livemode": True}),
            (
                "product",
                {"metadata": {"app": "abastevo", "abastevo_billing_scope": "revendas"}},
            ),
            ("price_business", {"unit_amount": 100}),
            ("price_scale", {"recurring": {"interval": "year"}}),
            ("portal", {"features": {"subscription_update": {"enabled": True}}}),
            ("link_starter", {"url": "https://example.org/test_plink"}),
            ("link_starter", {"payment_method_types": ["pix"]}),
            ("link_business", {"items": []}),
            ("link_scale", {"allow_promotion_codes": True}),
            ("link_scale", {"automatic_tax": {"enabled": True}}),
            ("link_scale", {"optional_items": [{}]}),
            ("link_scale", {"subscription_data": {"trial_period_days": 3}}),
            ("webhook", {"enabled_events": ["*"]}),
            ("webhook", {"api_version": "other"}),
        ):
            path = next(
                p for p in self.provider.resources if p.endswith("/" + data[key]["id"])
            )
            with (
                self.subTest(key=key, changes=changes),
                patch.dict(self.provider.resources[path], changes),
                self.assertRaises(SystemExit),
            ):
                self.run_plan()
        self.assertEqual(len(self.provider.posts), 9)
