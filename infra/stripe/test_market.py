"""Offline provisioning safeguards. Run via unittest discovery in this folder."""

import io
import json
import os
import tempfile
import unittest
from contextlib import redirect_stdout
from pathlib import Path
from unittest.mock import patch

import market


class Provisioning(unittest.TestCase):
    def setUp(self):
        prior = os.umask(0o077)
        self.addCleanup(os.umask, prior)
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.root = Path(directory.name)
        self.account = {"id": "expected", "country": "BR", "charges_enabled": True}

    def test_wrong_merchant_or_disabled_account_prevents_writes(self):
        for override in (
            {"id": "other"},
            {"country": "PT"},
            {"charges_enabled": False},
        ):
            with patch.object(
                market, "cli", return_value=self.account | override
            ) as provider:
                with self.assertRaises(SystemExit):
                    market.provision(self.root, "live", "expected", True)
                provider.assert_called_once_with("get", "/v1/account", "--live")

    def test_reject_public_directory_and_mismatched_state(self):
        with patch.object(market, "cli", return_value=self.account) as provider:
            self.root.chmod(0o755)
            with self.assertRaises(SystemExit):
                market.provision(self.root, "live", "expected", False)
            self.root.chmod(0o700)
            (self.root / "market-live.json").write_text(
                json.dumps({"account": "other"})
            )
            with self.assertRaises(SystemExit):
                market.provision(self.root, "live", "expected", False)
            self.assertEqual(provider.call_count, 2)

    def test_existing_price_drift_does_not_recreate_or_activate(self):
        def get(*args):
            self.assertEqual(args[0], "get")
            self.assertEqual(args[-1], "--live")
            if args[1] == "/v1/account":
                return self.account
            return {
                "metadata": {"app": "abastevo", "abastevo_billing_scope": "market_pro"},
                "active": True,
                "livemode": True,
                "id": args[1].split("/")[-1],
                "product": "product",
                "unit_amount": 5000,
            }

        state = {
            "account": "expected",
            "product": {"id": "product"},
            "price": {"id": "price"},
        }
        (self.root / "market-live.json").write_text(json.dumps(state))
        with (
            patch.object(market, "cli", side_effect=get),
            redirect_stdout(io.StringIO()),
            self.assertRaisesRegex(SystemExit, "Unexpected price"),
        ):
            market.provision(self.root, "live", "expected", True)

    def test_unrelated_scope_is_not_saved(self):
        with (
            patch.object(
                market,
                "cli",
                side_effect=[
                    self.account,
                    {"metadata": {"app": "other"}, "livemode": True},
                ],
            ),
            self.assertRaisesRegex(SystemExit, "scope mismatch"),
        ):
            market.provision(self.root, "live", "expected", True)
        self.assertFalse(list(self.root.iterdir()))

    def test_provision_then_verify_and_refuse_portal_drift(self):
        shared = {
            "metadata": {"app": "abastevo", "abastevo_billing_scope": "market_pro"},
            "active": True,
            "livemode": True,
        }
        features = {
            k: {"enabled": flag}
            for k, flag in {
                "payment_method_update": True,
                "invoice_history": True,
                "subscription_update": False,
                "subscription_pause": False,
                "customer_update": False,
            }.items()
        }
        features["subscription_cancel"] = {
            "enabled": True,
            "mode": "at_period_end",
            "proration_behavior": "none",
        }
        objects = [
            self.account,
            dict(shared, id="product"),
            dict(
                shared,
                product="product",
                id="price",
                currency="brl",
                unit_amount=4990,
                recurring={
                    "interval": "month",
                    "interval_count": 1,
                    "usage_type": "licensed",
                },
            ),
            dict(
                shared,
                id="portal",
                features=features,
                default_return_url=market.SITE + "/mercado/pro/?pagamento=portal",
            ),
            dict(
                shared,
                id="webhook",
                status="enabled",
                api_version=market.VERSION,
                url=market.SITE + "/v1/market/pro/webhook",
                enabled_events=market.EVENTS,
                secret="whsec_" + "synthetic",
            ),
        ]
        with (
            patch.object(market, "cli", side_effect=objects) as provider,
            redirect_stdout(io.StringIO()) as output,
        ):
            market.provision(self.root, "live", "expected", True)
            self.assertNotIn("whsec_", output.getvalue())
            for call in provider.call_args_list[1:]:
                self.assertIn("-i", call.args)
                self.assertIn("--live", call.args)
        with (
            patch.object(market, "cli", side_effect=objects) as provider,
            redirect_stdout(io.StringIO()),
        ):
            market.provision(self.root, "live", "expected", True)
            self.assertTrue(
                all(call.args[0] == "get" for call in provider.call_args_list)
            )
        features["subscription_update"]["enabled"] = True
        with (
            patch.object(market, "cli", side_effect=objects),
            redirect_stdout(io.StringIO()),
            self.assertRaisesRegex(SystemExit, "Unexpected portal"),
        ):
            market.provision(self.root, "live", "expected", True)
