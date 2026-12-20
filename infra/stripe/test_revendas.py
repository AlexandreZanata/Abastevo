"""Offline provisioning safeguards. Run via unittest discovery in this folder."""
from contextlib import redirect_stdout
import io
import json
import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import revendas


class Provisioning(unittest.TestCase):
    def setUp(self):
        prior = os.umask(0o077)
        self.addCleanup(os.umask, prior)
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.root = Path(directory.name)
        self.account = dict(id="expected", country="BR", charges_enabled=True)

    def test_wrong_merchant_or_disabled_account_prevents_writes(self):
        for override in (dict(id="other"), dict(country="PT"), dict(charges_enabled=False)):
            with patch.object(revendas, "cli", return_value=self.account | override) as provider:
                with self.assertRaises(SystemExit):
                    revendas.provision(self.root, "live", "expected", True)
                provider.assert_called_once_with("get", "/v1/account", "--live")

    def test_reject_public_directory_and_mismatched_state(self):
        with patch.object(revendas, "cli", return_value=self.account) as provider:
            self.root.chmod(0o755)
            with self.assertRaises(SystemExit):
                revendas.provision(self.root, "live", "expected", False)
            self.root.chmod(0o700)
            (self.root / "revendas-live.json").write_text(json.dumps({"account": "other"}))
            with self.assertRaises(SystemExit):
                revendas.provision(self.root, "live", "expected", False)
            self.assertEqual(provider.call_count, 2)

    def test_existing_price_drift_does_not_recreate_or_activate(self):
        def get(*args):
            self.assertEqual(args[0], "get")
            self.assertEqual(args[-1], "--live")
            if args[1] == "/v1/account":
                return self.account
            return dict(metadata=dict(app="abastevo", abastevo_billing_scope="revendas"),
                        active=True, livemode=True, id="product", product="product",
                        unit_amount=5000)

        state = dict(account="expected", product=dict(id="product"), price=dict(id="price"))
        (self.root / "revendas-live.json").write_text(json.dumps(state))
        with patch.object(revendas, "cli", side_effect=get), redirect_stdout(io.StringIO()):
            with self.assertRaisesRegex(SystemExit, "Unexpected price"):
                revendas.provision(self.root, "live", "expected", True)

    def test_unrelated_scope_is_not_saved(self):
        with patch.object(revendas, "cli", side_effect=[
                self.account, dict(metadata=dict(app="other"), livemode=True)]):
            with self.assertRaisesRegex(SystemExit, "scope mismatch"):
                revendas.provision(self.root, "live", "expected", True)
        self.assertFalse(list(self.root.iterdir()))

    def test_fixed_offer_rejects_portal_or_link_drift_without_writes(self):
        shared = dict(metadata=dict(app="abastevo", abastevo_billing_scope="revendas"),
                      active=True, livemode=True)
        price = dict(shared, product="product", id="price", currency="brl", unit_amount=7990,
                     recurring=dict(interval="month", interval_count=1, usage_type="licensed"))
        features = {k: {"enabled": flag} for k, flag in {
            "payment_method_update": True, "invoice_history": True,
            "subscription_update": False, "subscription_pause": False, "customer_update": False,
        }.items()}
        features["subscription_cancel"] = dict(enabled=True, mode="at_period_end", proration_behavior="none")
        portal = dict(shared, login_page=dict(url="login", enabled=True), features=features)
        link = dict(shared, id="link", url="checkout", allow_promotion_codes=False, payment_method_types=["card"],
                    subscription_data=dict(metadata=shared["metadata"]), automatic_tax=dict(enabled=False),
                    payment_method_collection="always", after_completion=dict(
                        redirect=dict(url=revendas.SITE + "/revendas/?pagamento=sucesso")))
        item = dict(quantity=1, price=price)
        state = dict(account="expected", product=dict(id="product"), price=dict(id="price"),
                     portal=dict(id="portal", url="login"), link=dict(id="link", url="checkout"))
        (self.root / "revendas-live.json").write_text(json.dumps(state))

        def read(profile=features, checkout=link, line=item):
            responses = [self.account, dict(shared, id="product"), price, dict(portal, features=profile),
                         checkout, dict(has_more=False, data=[line])]
            with patch.object(revendas, "cli", side_effect=responses) as provider, redirect_stdout(io.StringIO()):
                try:
                    revendas.provision(self.root, "live", "expected", False)
                finally:
                    self.assertTrue(all(call.args[0] == "get" for call in provider.call_args_list))

        read()
        for name in ("payment_method_update", "invoice_history", "subscription_pause", "customer_update"):
            with self.assertRaisesRegex(SystemExit, "Unexpected portal"):
                read(profile=features | {name: dict(enabled=not features[name]["enabled"])})
        for drift in (dict(subscription_data=dict(metadata=shared["metadata"], trial_period_days=7)),
                      dict(automatic_tax=dict(enabled=True)), dict(optional_items=[{}])):
            with self.assertRaisesRegex(SystemExit, "Unexpected payment link"):
                read(checkout=link | drift)
        with self.assertRaisesRegex(SystemExit, "Unexpected payment link"):
            read(line=item | dict(adjustable_quantity=dict(enabled=True)))
