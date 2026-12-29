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
        version = "v2" if endpoint == "/v1/payment_links" else "v1"
        assert key.startswith(f"abastevo-fiscal-{mode}-{version}-")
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
            # Stripe counts completed sessions. This field is response-only.
            policy = data["restrictions"]["completed_sessions"]
            assert policy == {"limit": "1"}
            policy.update(limit=1, count=0)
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

    def run_plan(self, mode="test", webhook=True, verify_only=False, **options):
        fiscal.provision(
            self.root, mode, "acct_Example", webhook, verify_only, **options
        )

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
            self.assertIn("test_", data[f"link_{plan}_01"]["url"])
            self.assertNotIn("link_" + plan, data)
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
            ("link_starter_01", {"url": "https://example.org/test_plink"}),
            ("link_starter_01", {"payment_method_types": ["pix"]}),
            ("link_business_01", {"items": []}),
            ("link_scale_01", {"allow_promotion_codes": True}),
            ("link_scale_01", {"automatic_tax": {"enabled": True}}),
            ("link_scale_01", {"optional_items": [{}]}),
            ("link_scale_01", {"subscription_data": {"trial_period_days": 3}}),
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

    # B-BR-FIS-026. Each verified slot funds at most one completed checkout.
    def test_slot_inventory_can_expand_but_never_shrink(self):
        self.run_plan()
        saved = json.loads(self.state.read_text())
        self.assertEqual(saved["links_per_plan"], 1)
        before = self.state.read_bytes()
        with self.assertRaises(SystemExit):
            self.run_plan(verify_only=True, links_per_plan=2)
        self.assertEqual(before, self.state.read_bytes())
        self.assertEqual(len(self.provider.posts), 9)
        self.run_plan(links_per_plan=16)
        self.run_plan(links_per_plan=16, verify_only=True)
        self.run_plan(links_per_plan=16)
        before = self.state.read_bytes()
        expanded = json.loads(before)
        self.assertEqual(expanded["links_per_plan"], 16)
        for key in saved.keys() - {"links_per_plan"}:
            self.assertEqual(saved[key], expanded[key])
        urls = set()
        for code in fiscal.PLANS:
            for number in range(1, 17):
                slot = f"{code}_{number:02}"
                key = "link_" + slot
                saved_link = expanded[key]
                self.assertIn("abastevo-fiscal-test-v2-" + key, self.provider.posts)
                obj = self.provider.resources["/v1/payment_links/" + saved_link["id"]]
                self.assertEqual(obj["url"], saved_link["url"])
                urls.add(obj["url"])
                self.assertEqual(obj["metadata"]["abastevo_fiscal_slot"], slot)
                self.assertEqual(
                    obj["metadata"]["abastevo_fiscal_link_policy"], "single_use_v1"
                )
                self.assertEqual(obj["subscription_data"]["metadata"], fiscal.META)
                self.assertEqual(obj["items"][0]["price"], expanded["price_" + code])
        self.assertEqual(len(urls), 48)
        for verify in (True, False):
            with self.assertRaises(SystemExit):
                self.run_plan(verify_only=verify)
        self.assertEqual(len(self.provider.posts), 54)
        self.assertEqual(before, self.state.read_bytes())

    def test_rejects_bad_capacity_before_creating_anything(self):
        for count in (0, 17, -1, "1", True, 1.0, None):
            with self.subTest(count=count), self.assertRaises(SystemExit):
                self.run_plan(links_per_plan=count)
        self.assertFalse(self.state.exists())
        self.assertEqual(self.provider.posts, [])

    def test_cli_count_applies_to_provisioning_and_verification(self):
        args = ["test", "--account", "acct_Example", "--state-dir", str(self.root)]
        fiscal.main(args + ["--links-per-plan", "2"])
        fiscal.main(args + ["--links-per-plan", "2", "--verify-only"])
        self.assertEqual(len(self.provider.posts), 11)
        with self.assertRaises(SystemExit):
            fiscal.main(args)
        self.assertEqual(len(self.provider.posts), 11)

    def test_legacy_links_must_be_retired_before_any_new_post(self):
        self.run_plan()
        saved = json.loads(self.state.read_text())
        del saved["links_per_plan"]
        for code in fiscal.PLANS:
            legacy = saved.pop(f"link_{code}_01")
            saved["link_" + code] = legacy
            item = self.provider.resources["/v1/payment_links/" + legacy["id"]]
            item.pop("restrictions")
            item.update(active=code == "scale", metadata=fiscal.META)
        self.state.write_text(json.dumps(saved))
        self.provider.posts = [
            k.replace("v2-link_", "v1-link_").removesuffix("_01")
            for k in self.provider.posts
        ]
        before = self.state.read_bytes()
        with self.assertRaises(SystemExit):
            self.run_plan()
        self.assertEqual(before, self.state.read_bytes())
        self.assertEqual(len(self.provider.posts), 9)
        self.provider.resources["/v1/payment_links/" + saved["link_scale"]["id"]][
            "active"
        ] = False
        self.run_plan()
        self.run_plan(verify_only=True)
        now = json.loads(self.state.read_text())
        self.assertEqual(len(self.provider.posts), 12)
        for key, value in saved.items():
            self.assertEqual(value, now[key])
        for code in fiscal.PLANS:
            self.assertNotEqual(now["link_" + code], now[f"link_{code}_01"])

    def test_rejects_used_or_unverified_slot_before_expansion(self):
        self.run_plan(links_per_plan=2)
        before = self.state.read_bytes()
        last = json.loads(before)["link_scale_02"]
        link = self.provider.resources["/v1/payment_links/" + last["id"]]
        for policy in (
            {"limit": 2, "count": 0},
            {"limit": 1},
            {"limit": True, "count": 0},
            {"limit": 1, "count": 1},
            {"limit": 1, "count": False},
            {"limit": 1, "count": "0"},
            {},
            None,
        ):
            with (
                self.subTest(policy=policy),
                patch.dict(link, restrictions={"completed_sessions": policy}),
                self.assertRaises(SystemExit),
            ):
                self.run_plan(links_per_plan=3)
        for drift in (
            {"active": False},
            {"restrictions": None},
            {"metadata": fiscal.META},
        ):
            with patch.dict(link, drift), self.assertRaises(SystemExit):
                self.run_plan(links_per_plan=3)
        self.assertEqual(len(self.provider.posts), 12)
        self.assertEqual(before, self.state.read_bytes())

    def test_resume_honors_the_original_requested_capacity(self):
        self.run_plan()

        def switching(method, *args):
            reply = self.provider(method, *args)
            if method == "post":
                self.provider.identity["mode"] = "live"
            return reply

        with (
            patch.object(fiscal, "cli", side_effect=switching),
            self.assertRaises(SystemExit),
        ):
            self.run_plan(links_per_plan=3)
        self.provider.identity["mode"] = "test"
        partial = json.loads(self.state.read_text())
        self.assertEqual(partial["links_per_plan"], 3)
        with self.assertRaises(SystemExit):
            self.run_plan(links_per_plan=2)
        self.run_plan(links_per_plan=3)
        self.assertEqual(len(self.provider.posts), 15)
        self.assertEqual(
            partial["link_starter_02"],
            json.loads(self.state.read_text())["link_starter_02"],
        )

    def test_first_resource_checkpoint_prevents_silent_shrink(self):
        def interrupt(method, *args):
            result = self.provider(method, *args)
            if method == "post":
                self.provider.identity["mode"] = "live"
            return result

        with (
            patch.object(fiscal, "cli", side_effect=interrupt),
            self.assertRaises(SystemExit),
        ):
            self.run_plan(links_per_plan=3)
        self.provider.identity["mode"] = "test"
        with self.assertRaises(SystemExit):
            self.run_plan()
        self.assertEqual(len(self.provider.posts), 1)

    def test_cached_creation_response_cannot_resurrect_a_spent_link(self):
        def spent(method, endpoint, *args):
            result = self.provider(method, endpoint, *args)
            if method == "post" and endpoint == "/v1/payment_links":
                current = self.provider.resources[endpoint + "/" + result["id"]]
                current["restrictions"]["completed_sessions"]["count"] = 1
            return result

        with (
            patch.object(fiscal, "cli", side_effect=spent),
            self.assertRaises(SystemExit),
        ):
            self.run_plan()
        self.assertNotIn("link_starter_01", json.loads(self.state.read_text()))

    def test_creation_without_an_unused_counter_cannot_be_saved(self):
        def missing(method, endpoint, *args):
            result = self.provider(method, endpoint, *args)
            if method == "post" and endpoint == "/v1/payment_links":
                del result["restrictions"]["completed_sessions"]["count"]
            return result

        with (
            patch.object(fiscal, "cli", side_effect=missing),
            self.assertRaises(SystemExit),
        ):
            self.run_plan()
        self.assertNotIn("link_starter_01", json.loads(self.state.read_text()))

    def test_refuses_duplicate_urls_and_partial_or_malformed_inventory(self):
        self.run_plan(links_per_plan=2)
        saved = json.loads(self.state.read_text())
        for key in ("link_starter_01", "price_business"):
            corrupt = deepcopy(saved)
            del corrupt[key]
            self.state.write_text(json.dumps(corrupt))
            with self.assertRaises(SystemExit):
                self.run_plan(links_per_plan=2)
        link = saved["link_scale_02"]
        link["url"] = saved["link_business_01"]["url"]
        self.provider.resources["/v1/payment_links/" + link["id"]]["url"] = link["url"]
        self.state.write_text(json.dumps(saved))
        with self.assertRaisesRegex(SystemExit, "Duplicate Fiscal link"):
            self.run_plan(links_per_plan=2)
        self.assertEqual(len(self.provider.posts), 12)

    def test_lost_creation_retries_same_post_and_verifies_current_resource(self):
        self._exercise_lost_creation(drift=False)

    def test_lost_creation_rejects_cached_success_after_provider_drift(self):
        self._exercise_lost_creation(drift=True)

    def _exercise_lost_creation(self, drift):
        for key, target in (
            ("product", "/v1/products"),
            ("portal", "/v1/billing_portal/configurations"),
            ("price_starter", "/v1/prices"),
            ("link_starter_01", "/v1/payment_links"),
            ("webhook", "/v1/webhook_endpoints"),
        ):
            with self.subTest(resource=key):
                self._lost_resource(key, target, drift)

    def _lost_resource(self, key, target, drift):
        from contextlib import redirect_stderr

        provider = StripeDouble()
        root = self.root / key
        state = root / "fiscal-test.json"
        errors = io.StringIO()
        cached = original_args = current_path = None
        retried = verified = False

        def lost_reply(method, endpoint, *args):
            nonlocal cached, original_args, current_path, retried, verified
            if method == "post" and endpoint == target and cached is None:
                # The provider accepted the request. Only its reply was lost.
                original_args = args
                cached = deepcopy(provider(method, endpoint, *args))
                current_path = endpoint + "/" + cached["id"]
                raise SystemExit("Synthetic lost creation response")
            if method == "post" and cached is not None and not retried:
                self.assertEqual(endpoint, target)
                self.assertEqual(
                    args[args.index("-i") + 1],
                    original_args[original_args.index("-i") + 1],
                )
                self.assertTrue(args == original_args, "changed retry body")
                retried = True
                return deepcopy(cached)
            if method == "get" and retried and endpoint == current_path:
                self.assertFalse(key in json.loads(state.read_text()))
                verified = True
            if method == "post" and retried:
                self.assertTrue(verified, "created a dependent before GET")
            return provider(method, endpoint, *args)

        def provision():
            fiscal.provision(root, "test", "acct_Example", webhook=True)

        with patch.object(fiscal, "cli", lost_reply), redirect_stderr(errors):
            with self.assertRaises(SystemExit) as lost:
                provision()
            self.assertIsNotNone(cached)
            self.assertFalse(key in json.loads(state.read_text()))
            self.assertFalse("whsec_" in state.read_text())
            accepted = list(provider.posts)
            if drift:
                current = provider.resources[current_path]
                if key == "product":
                    current["active"] = False
                elif key == "portal":
                    current["features"]["subscription_update"]["enabled"] = True
                elif key == "price_starter":
                    current["unit_amount"] += 1
                elif key == "link_starter_01":
                    current["restrictions"]["completed_sessions"]["count"] = 1
                else:
                    current["status"] = "disabled"
                with self.assertRaises(SystemExit) as refused:
                    provision()
                self.assertFalse("whsec_" in str(refused.exception))
                self.assertEqual(provider.posts, accepted)
                self.assertFalse(key in json.loads(state.read_text()))
                self.assertFalse("whsec_" in state.read_text())
            else:
                provision()
                self.assertEqual(len(provider.posts), 9)
                self.assertEqual(state.stat().st_mode & 0o777, 0o600)
                saved = json.loads(state.read_text())
                self.assertEqual(saved[key]["id"], cached["id"])
                self.assertTrue(
                    saved["webhook"]["secret"] == "whsec_synthetic_fixture_only"
                )
            self.assertTrue(retried and verified, "missing retry or fresh GET")
            self.assertFalse("whsec_" in str(lost.exception))
            output = self.output.getvalue() + errors.getvalue()
            self.assertFalse("whsec_" in output)
