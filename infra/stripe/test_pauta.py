"""Offline provisioning safeguards. Run via unittest discovery in this folder."""
from contextlib import redirect_stdout
import io
import json
import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import pauta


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
            with patch.object(pauta, "cli", return_value=self.account | override) as provider:
                with self.assertRaises(SystemExit):
                    pauta.provision(self.root, "live", "expected", True)
                provider.assert_called_once_with("get", "/v1/account", "--live")

    def test_reject_public_directory_and_mismatched_state(self):
        with patch.object(pauta, "cli", return_value=self.account) as provider:
            self.root.chmod(0o755)
            with self.assertRaises(SystemExit):
                pauta.provision(self.root, "live", "expected", False)
            self.root.chmod(0o700)
            (self.root / "pauta-live.json").write_text(json.dumps({"account": "other"}))
            with self.assertRaises(SystemExit):
                pauta.provision(self.root, "live", "expected", False)
            self.assertEqual(provider.call_count, 2)

    def test_existing_price_drift_does_not_recreate_or_activate(self):
        def get(*args):
            self.assertEqual(args[0], "get")
            self.assertEqual(args[-1], "--live")
            if args[1] == "/v1/account":
                return self.account
            return dict(metadata=dict(app="abastevo", abastevo_billing_scope="pauta"),
                        active=True, livemode=True, id="product", product="product",
                        unit_amount=5000)

        state = dict(account="expected", product=dict(id="product"), price=dict(id="price"))
        (self.root / "pauta-live.json").write_text(json.dumps(state))
        with patch.object(pauta, "cli", side_effect=get), redirect_stdout(io.StringIO()):
            with self.assertRaisesRegex(SystemExit, "Unexpected price"):
                pauta.provision(self.root, "live", "expected", True)

    def test_unrelated_scope_is_not_saved(self):
        with patch.object(pauta, "cli", side_effect=[
                self.account, dict(metadata=dict(app="other"), livemode=True)]):
            with self.assertRaisesRegex(SystemExit, "scope mismatch"):
                pauta.provision(self.root, "live", "expected", True)
        self.assertFalse(list(self.root.iterdir()))
