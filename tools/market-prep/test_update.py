"""Synthetic source health, selective acquisition and job isolation checks."""

import io
import json
import re
import subprocess
import tempfile
import textwrap
import unittest
from datetime import date
from pathlib import Path
from unittest.mock import patch
from urllib.error import HTTPError, URLError

import fleet
import sources
import update

import release

MONTH = "2026-10"
TODAY = date(2026, 12, 30)
BOOK = fleet.BASE_URL + "file.xlsx"


def catalogs():
    annual = {
        m: {"state": BOOK, "city": BOOK, "fuel": BOOK}
        for m in release.calendar(MONTH, 13)
    }
    return annual, {
        MONTH: {
            "id": "a",
            "size": 5,
            "url": "https://dados.transportes.gov.br/test.zip",
        }
    }


class SelectionTests(unittest.TestCase):
    def test_require_every_month_and_latest_mutually_available_inventory(self):
        annual, inventory = catalogs()
        period, files = sources.select(annual, inventory, TODAY)
        self.assertEqual(period, MONTH)
        self.assertEqual(len(files), 28)
        self.assertEqual(files[0]["month"], "2025-10")
        for changed in ("state", "city", "fuel"):
            broken = dict(annual)
            broken[MONTH] = {k: v for k, v in annual[MONTH].items() if k != changed}
            with self.assertRaisesRegex(sources.Failure, "missing-link"):
                sources.select(broken, inventory, TODAY)
        with self.assertRaisesRegex(sources.Failure, "different-months"):
            sources.select({**annual, "2026-11": annual[MONTH]}, inventory, TODAY)
        del annual["2026-01"]
        with self.assertRaisesRegex(sources.Failure, "missing-link"):
            sources.select(annual, inventory, TODAY)

    def test_no_regression_or_future_inventory_even_when_chosen_by_hand(self):
        annual, inventory = catalogs()
        with self.assertRaisesRegex(sources.Failure, "regression"):
            sources.select(annual, inventory, TODAY, current="2026-11")
        with self.assertRaisesRegex(sources.Failure, "future-month"):
            sources.select(annual, inventory, date(2026, 10, 20), month=MONTH)
        with self.assertRaisesRegex(sources.Failure, "stale"):
            sources.select(annual, inventory, date(2027, 1, 4))

    def test_http_errors_distinguish_drift_outage_and_local_faults(self):
        for status, expected in [(404, 1), (410, 1), (429, 3), (503, 3)]:
            exc = HTTPError(BOOK, status, "private response", {}, None)
            self.assertEqual(sources.failure(exc).exit, expected)
        self.assertEqual(sources.failure(URLError("network")).exit, 3)
        self.assertEqual(sources.failure(PermissionError("private path")).exit, 2)


class Response(io.BytesIO):
    def __init__(self, payload):
        super().__init__(payload)
        self.status = 200
        self.headers = {"ETag": '"v1"', "Content-Length": str(len(payload))}


class AcquisitionTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.cache = Path(temp.name)
        self.item = {"kind": "city", "url": BOOK, "month": MONTH, "id": "file"}

    def test_304_reuses_verified_bytes_but_missing_cache_requires_full_request(self):
        not_modified = HTTPError(BOOK, 304, "", {}, None)
        with patch(
            "sources.open_source",
            side_effect=[Response(b"one"), not_modified, Response(b"two")],
        ) as opened:
            one = sources.acquire(self.cache, self.item, None)
            same = sources.acquire(self.cache, self.item, one)
            self.assertEqual(same["sha256"], one["sha256"])
            self.assertEqual(opened.call_args.args[1], '"v1"')
            Path(one["path"]).write_bytes(b"bad")
            two = sources.acquire(self.cache, self.item, one)
            self.assertIsNone(opened.call_args.args[1])
            self.assertNotEqual(one["sha256"], two["sha256"])
            with self.assertRaises(sources.Failure):
                sources.acquire(self.cache, self.item, one, offline=True)

    def test_retry_temporary_errors_only(self):
        with (
            patch("sources.time.sleep"),
            patch(
                "sources.open_source",
                side_effect=[
                    URLError("private"),
                    HTTPError(BOOK, 503, "", {}, None),
                    Response(b"one"),
                ],
            ) as opened,
        ):
            sources.acquire(self.cache, self.item, None)
            self.assertEqual(3, opened.call_count)
        with patch(
            "sources.open_source", side_effect=HTTPError(BOOK, 404, "", {}, None)
        ) as opened:
            with self.assertRaisesRegex(sources.Failure, "http-404"):
                sources.acquire(self.cache, self.item, None)
            self.assertEqual(1, opened.call_count)

    def test_offline_replay_uses_last_accepted_receipt_after_failed_new_listing(self):
        annual, inventory = catalogs()
        inventory[MONTH].update(
            url="https://dados.transportes.gov.br/dataset/"
            + sources.models.PACKAGE
            + "/resource/"
            + "a" * 36
            + "/download/file.zip"
        )
        with (
            patch("sources.models.discover", return_value=inventory),
            patch("sources.fleet.catalog", return_value=annual),
            patch("sources.open_source", side_effect=lambda *_: Response(b"bytes")),
        ):
            prepared = sources.collect(self.cache, [], TODAY)
        release.replace(self.cache / "inputs.json", release.encode(prepared))
        with patch(
            "sources.models.discover", side_effect=AssertionError("live listing used")
        ):
            replay = sources.collect(self.cache, [], TODAY, offline=True)
        self.assertEqual(
            update.identity(replay["sources"]), update.identity(prepared["sources"])
        )
        self.assertTrue(all(r["action"] == "offline" for r in replay["sources"]))

    def test_wrong_length_or_oversize_does_not_create_a_receipt(self):
        for body in (b"", b"x" * (1 + (4 << 20))):
            with (
                patch("sources.open_source", return_value=Response(body)),
                self.assertRaises(sources.Failure),
            ):
                sources.acquire(self.cache, self.item, None)
        self.assertFalse(list(self.cache.rglob("*.xlsx")))


class UpdateTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        root = Path(temp.name)
        self.cache = root / "cache"
        self.current = root / "reviewed"
        self.candidate = root / "candidate"
        self.health = root / "health.json"
        self.argv = [
            "--current",
            str(self.current),
            "--candidate",
            str(self.candidate),
            "--cache",
            str(self.cache),
            "--health",
            str(self.health),
            "--binary",
            "prepare_market",
        ]
        self.src = {
            "month": MONTH,
            "kind": "city",
            "sha256": "1" * 64,
            "url": BOOK,
            "id": "file",
        }
        self.inputs = {"month": MONTH, "sources": [self.src.copy()]}
        self.metadata = {
            "month": MONTH,
            "version": 1,
            "reviewed": "2026-11-30",
            "sources": [self.src],
        }
        release.publish(self.current, {"places": {}}, self.metadata)
        self.previous = (self.current / "manifest.json").read_bytes()
        release.publish(self.candidate, {"places": {}}, self.metadata)
        self.initial = self.candidate / "manifest.json"
        self.initial.write_bytes(self.previous)

    def test_unchanged_skips_native_processing_and_preserves_timestamps(self):
        with (
            patch("sources.collect", return_value=self.inputs),
            patch("update.native") as run,
        ):
            self.assertEqual(update.main(self.argv), 0)
            run.assert_not_called()
            self.assertEqual(
                "unchanged", json.loads(self.health.read_bytes())["status"]
            )
            self.assertEqual(
                self.previous, (self.current / "manifest.json").read_bytes()
            )
            self.assertEqual(self.previous, self.initial.read_bytes())

    def test_disallow_aliasing_current_or_candidate(self):
        for key, path in (
            ("--candidate", self.current / "unsafe"),
            ("--cache", self.current),
            ("--health", self.current / "manifest.json"),
            ("--health", self.cache / "inputs.json"),
            ("--health", self.candidate / "manifest.json"),
        ):
            args = list(self.argv)
            args[args.index(key) + 1] = str(path)
            with patch("sources.collect") as loaded:
                self.assertEqual(update.main(args), 2)
                loaded.assert_not_called()
            self.assertEqual(
                self.previous, (self.current / "manifest.json").read_bytes()
            )
            self.assertEqual(self.previous, self.initial.read_bytes())

    def test_force_preserves_review_date_and_replays_pending_correction(self):
        prepared = {"places": {"BR": {}}}
        with (
            patch("sources.collect", return_value=self.inputs),
            patch("update.native", return_value=({}, {})) as run,
            patch(
                "release.assemble",
                side_effect=lambda _, __, reviewed: (
                    prepared,
                    dict(
                        self.metadata, sources=self.inputs["sources"], reviewed=reviewed
                    ),
                ),
            ),
            patch("geography.CITIES", {}),
            patch("geography.STATES", {}),
        ):
            self.assertEqual(0, update.main([*self.argv, "--force"]))
            self.assertEqual(
                self.metadata["reviewed"],
                json.loads(self.initial.read_bytes())["reviewed"],
            )
            self.inputs["sources"][0]["sha256"] = "2" * 64
            self.assertEqual(0, update.main(self.argv))
            first = self.initial.read_bytes()
            self.assertNotEqual(self.previous, first)
            self.assertEqual(0, update.main(self.argv))
            self.assertEqual(2, run.call_count)
            self.assertEqual(first, self.initial.read_bytes())
            self.assertTrue(json.loads(self.health.read_bytes())["reused"])
            self.assertEqual(
                self.previous, (self.current / "manifest.json").read_bytes()
            )

    def test_changed_bytes_trigger_reprocessing_same_month(self):
        self.inputs["sources"][0]["sha256"] = "2" * 64
        with (
            patch("sources.collect", return_value=self.inputs),
            patch("update.native", side_effect=sources.Failure("mismatch")) as run,
        ):
            self.assertEqual(update.main(self.argv), 1)
            run.assert_called_once()
            self.assertEqual(self.previous, self.initial.read_bytes())
            self.assertEqual(
                self.previous, (self.current / "manifest.json").read_bytes()
            )
            self.assertEqual("drift", json.loads(self.health.read_bytes())["status"])
            self.assertFalse((self.cache / "inputs.json").exists())

    def test_transient_and_local_failures_do_not_replace_current_or_expose_text(self):
        for error, code in [(URLError("PRIVATE"), 3), (PermissionError("PRIVATE"), 2)]:
            with patch("sources.collect", side_effect=error):
                self.assertEqual(update.main(self.argv), code)
                self.assertNotIn("PRIVATE", self.health.read_text())
                self.assertEqual(self.previous, self.initial.read_bytes())
        with release.exclusive(self.cache):
            previous = self.health.read_bytes()
            self.assertEqual(2, update.main(self.argv))
            self.assertEqual(previous, self.health.read_bytes())

    def test_native_rejection_identifies_the_file_without_forwarding_the_error_text(
        self,
    ):
        response = '{"error":"invalid_schema","month":"2026-10","kind":"city","other":"private"}'
        with (
            patch("subprocess.run") as run,
            patch("sources.collect", return_value=self.inputs),
        ):
            run.return_value.returncode = 1
            run.return_value.stderr = response.encode()
            self.assertEqual(1, update.main([*self.argv, "--force"]))
            status = json.loads(self.health.read_bytes())
            self.assertEqual(status["reason"], "invalid_schema")
            self.assertNotIn("private", self.health.read_text())
            self.assertEqual(self.previous, self.initial.read_bytes())

    def test_every_refusal_of_the_reader_leaves_a_receipt_and_the_serving_edition(self):
        source = (
            Path(__file__).resolve().parents[1]
            / "station-prep/src/bin/prepare_market/main.rs"
        ).read_text()
        names = re.search(r"enum Error \{(.*?)\}", source, re.DOTALL)[1]
        codes = {
            re.sub(r"(?<!^)(?=[A-Z])", "_", name).lower()
            for name in re.findall(r"\w+", names)
        }
        # These two are faults of this host, not of a source.
        self.assertEqual(update.DRIFT, codes - {"output_exists", "io"})
        for code in sorted(update.DRIFT):
            with (
                self.subTest(code),
                patch("subprocess.run") as run,
                patch("sources.collect", return_value=self.inputs),
            ):
                self.inputs["sources"][0]["sha256"] = "2" * 64
                words = {"error": code, "month": MONTH, "kind": "city"}
                run.return_value.returncode = 1
                run.return_value.stderr = json.dumps(words).encode()
                self.assertEqual(1, update.main(self.argv))
                receipt = json.loads(self.health.read_bytes())
                self.assertEqual(
                    ("drift", code), (receipt["status"], receipt["reason"])
                )
                self.assertIn(
                    {"kind": "city", "month": MONTH, "status": "error", "reason": code},
                    receipt["sources"],
                )
                self.assertEqual(
                    self.previous, (self.current / "manifest.json").read_bytes()
                )
                self.assertEqual(self.previous, self.initial.read_bytes())


class CanaryTests(unittest.TestCase):
    def test_issue_actions_never_use_live_github_or_report_transport_as_drift(self):
        workflow = (
            Path(__file__).resolve().parents[2]
            / ".github/workflows/market-source-canary.yml"
        )
        script = textwrap.dedent(workflow.read_text().rsplit("run: |", 1)[1])
        stub = """
        gh() {
            [[ $1 == issue ]]
            echo "$2" >> "$RUNNER_TEMP/actions"
            if [[ $2 == list ]]; then printf '%s' "$OPEN"; fi
        }
        """
        for code, open_id, expected in [
            (0, "", ["list"]),
            (0, "42", ["list", "comment", "close"]),
            (1, "", ["list", "create"]),
            (1, "42", ["list", "comment"]),
            (2, "42", []),
            (3, "42", []),
        ]:
            with (
                self.subTest(code=code, open_id=open_id),
                tempfile.TemporaryDirectory() as temp,
            ):
                log = Path(temp) / "actions"
                log.touch()
                completed = subprocess.run(
                    ["/bin/bash", "-c", stub + script],
                    env={
                        "PATH": temp,
                        "RUNNER_TEMP": temp,
                        "RUN_URL": "local",
                        "EXIT": str(code),
                        "OPEN": open_id,
                    },
                    check=False,
                    capture_output=True,
                )
                self.assertEqual(completed.returncode, int(code != 0))
                self.assertEqual(log.read_text().splitlines(), expected)
