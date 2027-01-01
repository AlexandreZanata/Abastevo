"""Synthetic source health, selective acquisition and job isolation checks."""

import errno
import io
import json
import re
import signal
import ssl
import subprocess
import sys
import tempfile
import textwrap
import threading
import time
import unittest
from contextlib import redirect_stderr
from datetime import date
from http.server import BaseHTTPRequestHandler, HTTPServer
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import patch
from urllib.error import HTTPError, URLError
from urllib.request import urlopen

import fleet
import geography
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
        self.assertEqual(sources.failure(ssl.SSLError("bad record")).exit, 3)
        self.assertEqual(sources.failure(PermissionError("private path")).exit, 2)
        for error, code, reason in [
            (AttributeError("private row"), 2, "internal-error"),
            (KeyboardInterrupt(), 2, "interrupted"),
            # html.parser and json on a page that is not what it was.
            (AssertionError("unknown keyword"), 1, "contract-changed"),
            (RecursionError(), 1, "contract-changed"),
        ]:
            issue = sources.failure(error)
            self.assertEqual((issue.exit, str(issue)), (code, reason))


class YearBoundaryTests(unittest.TestCase):
    """December 2026 is complete and the page of 2027 is being prepared."""

    EMPTY = "<html><body><h1>Frota de Veículos - 2027</h1><p>Em breve</p></body></html>"
    HEADING = "<p>Frota Nacional (Janeiro de 2027)</p>"
    LINK = '<p><a href="/transportes/f.xlsx">Frota por UF e Tipo de Veículo</a></p>'

    def listings(self, page, newest="2026-12", today=date(2027, 2, 10)):
        """Every page has the 12 months of its year, except the one of 2027."""

        def fetch(url):
            year = url[-4:]
            if year == "2027":
                if isinstance(page, Exception):
                    raise page
                return page.encode()
            return "".join(
                self.HEADING.replace("2027", year).replace("Janeiro", month)
                + "".join(
                    f'<p><a href="/transportes/{i}.xlsx">{label}</a></p>'
                    for i, label in enumerate(
                        (
                            "Frota por UF e Tipo de Veículo",
                            "Frota por Município e Tipo",
                            "Quantidade de Veículos por UF Município e Combustível",
                        )
                    )
                )
                for month in fleet.MONTHS
            ).encode()

        checks = []
        with (
            tempfile.TemporaryDirectory() as folder,
            patch("sources.fleet.fetch", fetch),
            patch("sources.models.discover", return_value={newest: {"url": ""}}),
        ):
            try:
                found = sources.listings(Path(folder), checks, today, None, False)
                return sources.select(*found, today)[0], checks
            except sources.Failure as exc:
                return str(exc), checks

    def test_december_does_not_wait_for_the_first_file_of_january(self):
        for page in (self.EMPTY, self.HEADING):
            with self.subTest(page):
                period, checks = self.listings(page)
                self.assertEqual(period, "2026-12")
                self.assertEqual(
                    checks[-1],
                    {
                        "kind": "senatran-list",
                        "month": "2027",
                        "status": "pending",
                        "reason": "no-months",
                    },
                )

    def test_december_does_not_wait_for_a_page_that_does_not_exist(self):
        absent, outage = (HTTPError("", n, "", {}, None) for n in (404, 503))
        period, checks = self.listings(absent)
        self.assertEqual(period, "2026-12")
        self.assertEqual(
            (checks[-1]["status"], checks[-1]["reason"]), ("pending", "http-404")
        )
        # Nobody knows what a server that is down would show.
        self.assertEqual(self.listings(outage)[0], "http-503")
        self.assertEqual(self.listings(absent, "2027-01")[0], "http-404")

    def test_files_under_a_heading_that_nobody_knows_are_a_new_layout(self):
        upper = self.LINK.replace("xlsx", "XLSX")
        for page in (self.LINK, upper, "<p>Frota 01/2027</p>" + self.LINK):
            with self.subTest(page):
                reason, checks = self.listings(page)
                self.assertEqual(reason, "contract-changed")
                self.assertEqual(checks[-1]["status"], "error")

    def test_an_empty_page_of_a_year_in_the_window_stops_the_check(self):
        reason, checks = self.listings(self.EMPTY, "2027-01")
        self.assertEqual(reason, "no-months")
        self.assertEqual(checks[-1]["status"], "error")

    def test_the_first_file_of_january_waits_for_both_catalogs(self):
        reason, _ = self.listings(self.HEADING + self.LINK)
        self.assertEqual(reason, "different-months")

    def test_in_january_the_new_page_is_not_even_requested(self):
        period, checks = self.listings("<![", today=date(2027, 1, 5))
        self.assertEqual(period, "2026-12")
        self.assertEqual([c["month"] for c in checks[1:]], ["2025", "2026"])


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


class Cutting(BaseHTTPRequestHandler):
    """Announces ten bytes and closes after four, for the first `cuts` requests."""

    def do_GET(self):
        server = self.server
        server.requests += 1
        body = b"0123456789"
        sent = body[:4] if server.requests <= server.cuts else body
        self.send_response(200)
        if server.form == "chunked":
            self.send_header("Transfer-Encoding", "chunked")
            sent = b"a\r\n" + sent + (b"\r\n0\r\n\r\n" if sent == body else b"")
        elif server.form == "length":
            self.send_header("Content-Length", "10")
        self.end_headers()
        self.wfile.write(sent)

    def log_message(self, *_):
        pass


class CutConnectionTests(unittest.TestCase):
    """A real server on this computer. Each reader of the importer asks for it."""

    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.cache = Path(temp.name)
        self.server = HTTPServer(("127.0.0.1", 0), Cutting)
        self.addCleanup(self.server.server_close)
        threading.Thread(target=self.server.serve_forever, daemon=True).start()
        self.addCleanup(self.server.shutdown)
        self.url = f"http://127.0.0.1:{self.server.server_port}/"
        for target, stand_in in (
            ("sources.time.sleep", lambda _: None),
            ("sources.open_source", lambda *_: urlopen(self.url, timeout=9)),
            ("fleet.official", lambda _: self.url),
            (
                "models.build_opener",
                lambda _: SimpleNamespace(
                    open=lambda *_, **__: urlopen(self.url, timeout=9)
                ),
            ),
        ):
            started = patch(target, stand_in)
            started.start()
            self.addCleanup(started.stop)

    def answer(self, form, cuts):
        self.server.form, self.server.cuts, self.server.requests = form, cuts, 0

    def file(self):
        item = {"kind": "models", "month": MONTH, "size": 10, "url": ""}
        with patch("sources.models.RESOURCE") as address:
            address.fullmatch.return_value = True
            return Path(sources.acquire(self.cache, item, None)["path"]).read_bytes()

    def workbook(self):
        item = {"kind": "city", "month": MONTH, "url": BOOK}
        return Path(sources.acquire(self.cache, item, None)["path"]).read_bytes()

    def page(self):
        return fleet.fetch(BOOK)

    def catalog(self):
        target = io.BytesIO()
        sources.models.download(sources.models.CKAN, target, 1 << 20)
        return target.getvalue()

    def test_a_cut_is_asked_for_again_and_is_never_a_change_of_the_source(self):
        readers = (self.file, self.workbook, self.page, self.catalog)
        for read, form in (
            *((read, form) for read in readers for form in ("length", "chunked")),
            # Only the catalog says how long this file is.
            (self.file, "nothing announced"),
        ):
            with self.subTest(read.__name__, form=form):
                self.answer(form, 2)
                self.assertEqual(read(), b"0123456789")
                self.assertEqual(self.server.requests, 3)
                self.answer(form, 9)
                with self.assertRaises(Exception) as caught:
                    read()
                issue = sources.failure(caught.exception)
                self.assertEqual((str(issue), issue.exit), ("unreachable", 3))
                self.assertEqual(self.server.requests, 3)

    def test_a_cut_catalog_falls_back_to_the_page_like_any_transport_error(self):
        self.answer("chunked", 3)
        with patch("sources.models.resources", return_value={MONTH: {}}) as read:
            self.assertEqual(sources.models.discover(self.cache), {MONTH: {}})
        self.assertEqual(read.call_args.args[0], b"0123456789")
        self.assertEqual(self.server.requests, 4)

    def test_a_complete_body_of_another_size_is_still_a_change(self):
        item = {"kind": "models", "month": MONTH, "size": 12, "url": ""}
        # Both forms say where the body ends. The size in the catalog is old.
        for form in ("length", "chunked"):
            self.answer(form, 0)
            with (
                self.subTest(form),
                patch("sources.models.RESOURCE"),
                self.assertRaisesRegex(sources.Failure, "invalid-length"),
            ):
                sources.acquire(self.cache, item, None)
            self.assertEqual(self.server.requests, 1)
        self.answer("length", 0)
        with self.assertRaisesRegex(ValueError, "size"):
            fleet.fetch(BOOK, limit=5)
        self.assertEqual(self.server.requests, 1)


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

    def test_a_forced_run_fails_when_the_same_sources_give_another_edition(self):
        def forced(places, **other):
            with (
                patch("sources.collect", return_value=self.inputs),
                patch("update.native", return_value=({}, {})),
                patch(
                    "release.assemble",
                    return_value=({"places": places}, dict(self.metadata, **other)),
                ),
            ):
                code = update.main([*self.argv, "--force"])
            return code, json.loads(self.health.read_bytes())

        for places, other in (({"BR": {"total": 1}}, {}), ({}, {"areas": 7})):
            with self.subTest(places=places, other=other):
                code, status = forced(places, **other)
                self.assertEqual(code, 2)
                self.assertEqual(status["status"], "failed")
                self.assertEqual(status["reason"], "different-edition")
                self.assertNotIn("sha256", status)
                self.assertFalse((self.cache / "inputs.json").exists())
                self.assertEqual(self.previous, self.initial.read_bytes())
                self.assertEqual(
                    self.previous, (self.current / "manifest.json").read_bytes()
                )
                self.assertEqual(1, len(list(self.candidate.glob("*.gz"))))
        code, status = forced({})
        self.assertEqual((code, status["status"]), (0, "prepared"))

    def test_another_compressor_is_not_another_edition(self):
        """A runner with another zlib packs the same content in other bytes."""
        compress = release.gzip.compress
        with (
            patch("sources.collect", return_value=self.inputs),
            patch("update.native", return_value=({}, {})),
            patch("release.assemble", return_value=({"places": {}}, self.metadata)),
            patch(
                "release.gzip.compress",
                lambda raw, **options: compress(raw, **options | {"compresslevel": 0}),
            ),
        ):
            self.assertEqual(update.main([*self.argv, "--force"]), 0)
        self.assertNotEqual(self.previous, self.initial.read_bytes())
        self.assertEqual(release.read(self.candidate), release.read(self.current))

    def test_force_preserves_review_date_and_replays_pending_correction(self):
        prepared = {"places": {}}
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

    def test_inputs_that_cannot_be_kept_are_refused_before_the_candidate_changes(self):
        """A catalog date that is not text ends in `inputs.json`, the last file."""
        self.inputs["sources"][0].update(sha256="2" * 64, modified=float("nan"))
        metadata = dict(self.metadata, sources=[dict(self.src, sha256="2" * 64)])
        with (
            patch("sources.collect", return_value=self.inputs),
            patch("update.native", return_value=({}, {})),
            patch("release.assemble", return_value=({"places": {}}, metadata)),
        ):
            self.assertEqual(update.main(self.argv), 1)
        status = json.loads(self.health.read_bytes())
        self.assertEqual(
            (status["status"], status["reason"]), ("drift", "contract-changed")
        )
        self.assertNotIn("sha256", status)
        self.assertEqual(self.previous, self.initial.read_bytes())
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

    def test_a_lost_municipality_has_its_own_reason_in_the_receipt(self):
        self.inputs["sources"][0]["sha256"] = "2" * 64
        areas = [*geography.CITIES, *geography.STATES, "BR"]
        part = {
            "month": MONTH,
            "months": [MONTH],
            "places": dict.fromkeys(a for a in areas if a != "5107925"),
        }
        with (
            patch("sources.collect", return_value=self.inputs),
            patch("update.native", return_value=(part, part)),
        ):
            self.assertEqual(update.main(self.argv), 1)
        status = json.loads(self.health.read_bytes())
        self.assertEqual(
            (status["status"], status["reason"]), ("drift", "incomplete-output")
        )
        self.assertEqual(self.previous, self.initial.read_bytes())

    def test_an_unforeseen_error_replaces_the_receipt_of_the_day_before(self):
        self.health.write_text('{"status":"prepared"}')
        report = self.health.with_suffix(".md")
        report.write_text("Result **prepared**")
        errors = io.StringIO()
        for where in ("sources.collect", "update.native", "release.assemble"):
            with (
                self.subTest(where),
                patch("sources.collect", return_value=self.inputs),
                patch("update.native", return_value=({}, {})),
                patch(where, side_effect=AttributeError("PRIVATE")),
                redirect_stderr(errors),
            ):
                code = update.main([*self.argv, "--force", "--report", str(report)])
                self.assertEqual(code, 2)
                status = json.loads(self.health.read_bytes())
                self.assertEqual(status["status"], "failed")
                self.assertEqual(status["reason"], "internal-error")
                self.assertIn("Result **failed**", report.read_text())
                self.assertEqual(self.previous, self.initial.read_bytes())
        self.assertRegex(errors.getvalue(), r"AttributeError at update\.py:\d+")
        self.assertNotIn("PRIVATE", errors.getvalue() + self.health.read_text())

    def test_a_catalog_entry_without_an_address_leaves_a_receipt(self):
        self.health.write_text('{"status":"prepared"}')
        package = {"id": sources.models.PACKAGE, "license_id": "other-pd"}
        body = {"success": True, "result": {**package, "resources": [{"url": None}]}}
        with patch(
            "sources.models.download",
            side_effect=lambda _, target, __: target.write(json.dumps(body).encode()),
        ):
            self.assertEqual(update.main(self.argv), 1)
        status = json.loads(self.health.read_bytes())
        self.assertEqual(
            (status["status"], status["reason"]), ("drift", "contract-changed")
        )
        (row,) = status["sources"]
        self.assertEqual((row["kind"], row["status"]), ("renavam-list", "error"))
        self.assertEqual(self.previous, self.initial.read_bytes())

    def test_an_error_inside_a_listing_or_a_file_names_it_in_the_report(self):
        annual, inventory = catalogs()
        report = self.health.with_suffix(".md")
        argv = [*self.argv[2:], "--report", str(report)]
        for where, kind in (
            ("sources.models.discover", "renavam-list"),
            ("sources.fleet.catalog", "senatran-list"),
            ("sources.acquire", "city"),
        ):
            with (
                self.subTest(where),
                patch("sources.models.discover", return_value=inventory),
                patch("sources.fleet.catalog", return_value=annual),
                patch(
                    "sources.select", return_value=sources.select(*catalogs(), TODAY)
                ),
                patch(where, side_effect=AttributeError("PRIVATE")),
                redirect_stderr(io.StringIO()) as errors,
            ):
                self.assertEqual(update.main(argv), 2)
                rows = json.loads(self.health.read_bytes())["sources"]
                self.assertIn(
                    (kind, "error", "internal-error"),
                    [(r["kind"], r["status"], r.get("reason")) for r in rows],
                )
                self.assertRegex(report.read_text(), rf"{kind} .* internal-error")
                self.assertRegex(errors.getvalue(), r"AttributeError at sources\.py")
                self.assertNotIn("PRIVATE", self.health.read_text())

    def test_a_damaged_local_receipt_is_not_a_change_of_the_source(self):
        annual, inventory = catalogs()
        self.cache.mkdir()
        for damaged in ("[]", "{", '{"sources":[7]}', '{"sources":null}'):
            (self.cache / "inputs.json").write_text(damaged)
            with (
                self.subTest(damaged),
                patch("sources.listings", return_value=(annual, inventory)),
                patch(
                    "sources.select", return_value=sources.select(*catalogs(), TODAY)
                ),
            ):
                self.assertEqual(update.main(self.argv), 2)
                status = json.loads(self.health.read_bytes())
                self.assertEqual(status["reason"], "invalid-receipt")

    def test_a_full_disk_does_not_leave_the_receipt_of_the_day_before(self):
        report = self.health.with_suffix(".md")
        for name in (self.health, report):
            name.write_text("prepared")
        for written in (0, 1, 2, 3):
            real = release.replace
            calls = iter([real] * written)

            def replace(*args, calls=calls):
                try:
                    return next(calls)(*args)
                except StopIteration:
                    raise OSError(errno.ENOSPC, "PRIVATE") from None

            with (
                self.subTest(written=written),
                patch("sources.collect", side_effect=URLError("")),
                patch("release.replace", replace),
                redirect_stderr(io.StringIO()) as errors,
            ):
                code = update.main([*self.argv, "--report", str(report)])
                self.assertEqual(code, 2)
                self.assertNotIn("PRIVATE", errors.getvalue())
            for name in (self.health, report):
                self.assertNotIn("prepared", name.read_text() if name.exists() else "")

    def test_a_cache_that_cannot_be_opened_leaves_its_own_receipt(self):
        report = self.health.with_suffix(".md")
        for name in (self.health, report):
            name.write_text("prepared")
        self.cache.write_text("a file where the folder should be")
        with redirect_stderr(io.StringIO()) as errors:
            code = update.main([*self.argv, "--report", str(report)])
        self.assertEqual(code, 2)
        status = json.loads(self.health.read_bytes())
        self.assertEqual(
            (status["status"], status["reason"]), ("failed", "local-error")
        )
        self.assertIn("Result **failed**", report.read_text())
        self.assertNotIn(str(self.cache), errors.getvalue() + self.health.read_text())
        self.assertEqual(self.previous, self.initial.read_bytes())

    def test_a_report_that_cannot_be_written_does_not_cost_the_receipt(self):
        report = self.cache.with_name("report")
        report.mkdir()
        self.health.write_text('{"status":"prepared"}')
        with redirect_stderr(io.StringIO()):
            code = update.main([*self.argv, "--report", str(report)])
        self.assertEqual(code, 2)
        status = json.loads(self.health.read_bytes())
        self.assertEqual(
            (status["status"], status["reason"]), ("failed", "local-error")
        )

    def test_a_run_that_is_stopped_leaves_its_own_receipt(self):
        code = (
            "import signal, sys, time, sources, update\n"
            # A task in the background starts with the interruption ignored.
            "signal.signal(signal.SIGINT, signal.default_int_handler)\n"
            "def collect(*a, **k): print('up', flush=True); time.sleep(15)\n"
            "sources.collect = collect\n"
            "update.entry()"
        )
        for number, status, reason in (
            (signal.SIGTERM, "failed", "interrupted"),
            (signal.SIGINT, "failed", "interrupted"),
            (signal.SIGKILL, "running", None),
        ):
            self.health.write_text('{"status":"prepared"}')
            with (
                self.subTest(number.name),
                subprocess.Popen(
                    [sys.executable, "-c", code, *self.argv],
                    cwd=Path(__file__).parent,
                    stdout=subprocess.PIPE,
                    stderr=subprocess.PIPE,
                ) as child,
            ):
                self.assertEqual(child.stdout.readline(), b"up\n")
                running = json.loads(self.health.read_bytes())
                self.assertEqual(running["status"], "running")
                child.send_signal(number)
                _, errors = child.communicate(timeout=30)
                found = json.loads(self.health.read_bytes())
                self.assertEqual(found["status"], status, errors)
                self.assertEqual(found.get("reason"), reason)
                self.assertEqual(found["checkedAt"], running["checkedAt"])
                self.assertNotIn(b"Traceback", errors)
                if reason:
                    self.assertEqual(child.returncode, 2)
                self.assertEqual(self.previous, self.initial.read_bytes())

    def test_a_download_that_hangs_does_not_hold_the_receipt_of_a_stopped_run(self):
        """systemd waits 30 seconds before SIGKILL and a silent server takes 90."""
        code = (
            "import time, fleet, sources, update, release\n"
            "book = fleet.BASE_URL + 'file.xlsx'\n"
            "item = {'kind': 'city', 'month': '2026-10', 'url': book}\n"
            "sources.listings = lambda *a: ({}, {})\n"
            "sources.select = lambda *a: ('2026-10', [item] * 9)\n"
            "def hang(*a, **k): print('up', flush=True); time.sleep(600)\n"
            "sources.acquire = hang\n"
            "update.entry()"
        )
        self.health.write_text('{"status":"prepared"}')
        with subprocess.Popen(
            [sys.executable, "-c", code, *self.argv],
            cwd=Path(__file__).parent,
            stdout=subprocess.PIPE,
            stderr=subprocess.DEVNULL,
        ) as child:
            try:
                self.assertEqual(child.stdout.readline(), b"up\n")
                child.send_signal(signal.SIGTERM)
                deadline = time.monotonic() + 10
                status = {"status": "running"}
                while status["status"] == "running" and time.monotonic() < deadline:
                    time.sleep(0.05)
                    status = json.loads(self.health.read_bytes())
            finally:
                child.kill()
        self.assertEqual(
            (status["status"], status.get("reason")), ("failed", "interrupted")
        )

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
