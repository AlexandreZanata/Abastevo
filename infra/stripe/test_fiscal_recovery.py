"""A lost provider reply must not create a second sandbox object (B-BR-FIS-034)."""

import io
import json
import os
import subprocess
import tempfile
import unittest
from contextlib import redirect_stdout
from pathlib import Path
from unittest.mock import patch

import fiscal
from test_fiscal import StripeDouble


class InterruptedCreation(unittest.TestCase):
    start = 1_800_000_000

    def setUp(self):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.root = Path(directory.name)
        self.path = self.root / "fiscal-test.json"
        self.provider = StripeDouble()
        self.output = self.enterContext(redirect_stdout(io.StringIO()))
        self.enterContext(
            patch.dict(
                os.environ,
                {"STRIPE_API_KEY": "", "STRIPE_ACCOUNT": "", "STRIPE_API_BASE": ""},
            )
        )
        self.clock = self.enterContext(patch("time.time", return_value=self.start))
        self.calls = []
        self.blocked = "/v1/products"
        self.enterContext(patch.object(fiscal, "cli", side_effect=self.invoke))

    def invoke(self, method, endpoint, *args):
        if method == "post":
            self.calls.append((endpoint, args))
            if endpoint == self.blocked:
                raise subprocess.TimeoutExpired(["stripe", "private-marker"], 45)
        return self.provider(method, endpoint, *args)

    def run_plan(self, *, webhook=False, **kwargs):
        fiscal.provision(self.root, "test", "acct_Example", webhook, **kwargs)

    def interrupted(self, **kwargs):
        with self.assertRaises(SystemExit) as exc:
            self.run_plan(**kwargs)
        self.assertNotIn("private-marker", str(exc.exception))
        self.assertNotIn("private-marker", self.output.getvalue())
        return json.loads(self.path.read_text())["pending_create"]

    def test_repeated_timeouts_preserve_the_first_send_and_exact_arguments(self):
        pending = self.interrupted()
        self.assertEqual(pending["key"], "product")
        self.assertEqual(pending["started_at"], self.start)
        self.assertRegex(pending["request_sha256"], "^[a-f0-9]{64}$")
        self.assertEqual(pending["idempotency_key"], "abastevo-fiscal-test-v1-product")
        self.assertNotIn("description", str(pending))
        self.assertEqual(self.path.stat().st_mode & 0o777, 0o600)
        self.clock.return_value += 23 * 3600 + 55 * 60 - 1
        retried = self.interrupted()
        self.assertEqual(
            retried, pending | {"last_attempt_at": self.clock.return_value}
        )
        self.assertEqual(self.calls, [self.calls[0]] * 2)
        for offset in [23 * 3600 + 55 * 60, 86400, 3 * 86400, -1]:
            self.clock.return_value = self.start + offset
            with self.subTest(offset=offset), self.assertRaises(SystemExit):
                self.run_plan()
        self.assertEqual(len(self.calls), 2)
        self.assertEqual(
            json.loads(self.path.read_bytes())["pending_create"],
            retried | {"review": True},
        )

    def test_rolling_clock_back_after_expiry_cannot_restore_replay(self):
        self.interrupted()
        for offset in (86400, 23 * 3600, 20, 0):
            self.clock.return_value = self.start + offset
            with self.assertRaises(SystemExit):
                self.run_plan()
        self.assertEqual(len(self.calls), 1)

    def test_regression_after_an_earlier_retry_stays_blocked(self):
        self.interrupted()
        self.clock.return_value += 100
        self.interrupted()
        for offset in (90, 110, 120):
            self.clock.return_value = self.start + offset
            with self.assertRaises(SystemExit):
                self.run_plan()
        self.assertEqual(len(self.calls), 2)

    def test_drift_and_malformed_pending_stop_before_a_post(self):
        pending = self.interrupted()
        before = self.path.read_bytes()
        with patch.object(fiscal, "VERSION", "future"), self.assertRaises(SystemExit):
            self.run_plan()
        with (
            patch.object(fiscal, "SITE", "https://example.com"),
            self.assertRaises(SystemExit),
        ):
            self.run_plan()
        with self.assertRaises(SystemExit):
            self.run_plan(links_per_plan=2)
        with self.assertRaises(SystemExit):
            self.run_plan(verify_only=True)
        self.assertEqual(self.path.read_bytes(), before)
        for bad in [
            0,
            None,
            {},
            [],
            pending | {"key": "portal"},
            pending | {"started_at": True},
            pending | {"started_at": float(self.start)},
            pending | {"request_sha256": "a" * 64},
            pending | {"idempotency_key": "substitute"},
            pending | {"extra": 0},
        ]:
            with self.subTest(bad=bad):
                self.path.write_text(
                    json.dumps(json.loads(before) | {"pending_create": bad})
                )
                corrupt = self.path.read_bytes()
                with self.assertRaises(SystemExit):
                    self.run_plan()
                self.assertEqual(corrupt, self.path.read_bytes())
        self.assertEqual(len(self.calls), 1)

    def test_pending_webhook_cannot_disappear_on_a_different_command(self):
        self.blocked = "/v1/webhook_endpoints"
        pending = self.interrupted(webhook=True)
        self.assertEqual(pending["key"], "webhook")
        self.assertEqual(len(self.calls), 9)
        before = self.path.read_bytes()
        for options in [
            {},
            {"verify_only": True},
            {"links_per_plan": 2, "webhook": True},
        ]:
            with self.subTest(options=options), self.assertRaises(SystemExit):
                self.run_plan(**options)
        self.assertEqual(self.path.read_bytes(), before)
        self.assertEqual(len(self.calls), 9)
        self.blocked = None
        self.run_plan(webhook=True)
        self.assertEqual(self.calls[-1], self.calls[-2])
        self.assertNotIn("pending_create", json.loads(self.path.read_text()))
        self.run_plan(webhook=True, verify_only=True)
        self.assertEqual(len(self.calls), 10)
        self.assertEqual(len(self.provider.posts), 9)

    def test_persistence_failure_precedes_any_stripe_creation(self):
        with (
            patch.object(os, "fsync", side_effect=OSError("private-marker")),
            self.assertRaises(SystemExit),
        ):
            self.run_plan()
        self.assertEqual(self.calls, [])
        self.assertEqual(list(self.root.iterdir()), [])

    def test_refresh_failure_cannot_reset_retry_window(self):
        self.blocked = None

        def missing_read(method, endpoint, *args):
            if method == "get" and endpoint.startswith("/v1/products/"):
                raise subprocess.TimeoutExpired(["stripe", "private-marker"], 45)
            return self.invoke(method, endpoint, *args)

        with patch.object(fiscal, "cli", side_effect=missing_read):
            pending = self.interrupted()
        self.assertEqual(pending["key"], "product")
        self.clock.return_value += 86400
        with self.assertRaises(SystemExit):
            self.run_plan()
        self.assertEqual(
            json.loads(self.path.read_bytes())["pending_create"],
            pending | {"review": True},
        )
        self.assertEqual(len(self.calls), 1)
        self.assertEqual(len(self.provider.posts), 1)

    def test_mismatched_get_id_blocks_all_dependents(self):
        self.blocked = None

        def replaced(method, endpoint, *args):
            value = self.invoke(method, endpoint, *args)
            if method == "get" and endpoint.startswith("/v1/products/"):
                value["id"] = "prod_different"
            return value

        with patch.object(fiscal, "cli", side_effect=replaced):
            self.assertEqual(self.interrupted()["key"], "product")
        self.assertEqual(len(self.calls), 1)

    def test_ambiguous_json_state_cannot_drop_a_pending_request(self):
        self.interrupted()
        before = self.path.read_bytes()
        self.path.write_bytes(before[:-1] + b', "links_per_plan": 1}')
        with self.assertRaises(SystemExit):
            self.run_plan()
        self.assertEqual(len(self.calls), 1)
