#!/usr/bin/env python3
"""Offline checks for scripts/anp-source-canary.py (synthetic listings, no network)."""
import contextlib
import datetime as dt
import importlib.util
import io
import json
import tempfile
import unittest
import urllib.error
from unittest import mock
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
spec = importlib.util.spec_from_file_location("canary", ROOT / "scripts/anp-source-canary.py")
canary = importlib.util.module_from_spec(spec)
spec.loader.exec_module(canary)

CONTRACT_PATH = ROOT / "contracts/testdata/anp-source/source-v1.json"
CONTRACT = json.loads(CONTRACT_PATH.read_text(encoding="utf-8"))
BASE = CONTRACT["files_base"]
RETIRED_BASE = "https://www.gov.br" + CONTRACT["retired_roots"][0]["root"] + "arquivos-lpc/"
TODAY = dt.date(2026, 12, 6)


def listing(*weeks, base=BASE, header=True):
    """A minimal gov.br-shaped listing: one header and two links per week."""
    parts = ["<html><body>"]
    for start, end, station, summary in weeks:
        s, e = dt.date.fromisoformat(start), dt.date.fromisoformat(end)
        if header:
            parts.append(f"<h3>{s.day}/{s.month:02d}/{s.year} a {e.day}/{e.month}/{e.year}</h3>")
        parts.append(f'<ul><li><a href="{base}{s.year}/{summary}">Preços médios semanais</a></li>')
        parts.append(f'<li><a href="{base}{s.year}/{station}">Preços por posto revendedor</a></li></ul>')
    parts.append("</body></html>")
    return "\n".join(parts)


CURRENT = ("2026-11-29", "2026-12-05",
           "revendas_lpc_2026_11_29-2026_12_05.xlsx", "resumo_semanal_lpc_2026_11_29-2026_12_05.xlsx")
PREVIOUS = ("2026-11-22", "2026-11-28",
            "revendas_lpc_2026_11_22-2026_11_28.xlsx", "resumo_semanal_lpc_2026_11_22-2026_11_28.xlsx")


def codes(findings):
    return sorted(f.split(":", 1)[0] for f in findings)


class ContractVectors(unittest.TestCase):
    def test_parser_and_backend_names_agree_with_every_vector(self):
        for vector in CONTRACT["file_names"]:
            with self.subTest(vector["id"]):
                kind, start, end = canary.parse_file_name(vector["file"])
                self.assertEqual((kind, start.isoformat(), end.isoformat()),
                                 (vector["kind"], vector["start"], vector["end"]))
                predicted = vector["file"] in canary.backend_names(kind, start, end)
                self.assertEqual(predicted, vector["backend_predicts"])

    def test_rejects_non_week_ranges_and_foreign_names(self):
        for name in ("revendas_lpc_2026-01-01_2026-01-31.xlsx", "resumo_semanal_triad_2022-09-18_2022-09-24.xlsx",
                     "agendadirigentesate2020.xlsx", "revendas_lpc_2026-02-30_2026-03-06.xlsx"):
            self.assertIsNone(canary.parse_file_name(name), name)


class ListingChecks(unittest.TestCase):
    def test_healthy_listing_has_no_findings(self):
        findings, newest = canary.check(CONTRACT, listing(CURRENT, PREVIOUS), TODAY)
        self.assertEqual(findings, [])
        self.assertEqual(newest["end"], "2026-12-05")
        self.assertTrue(newest["url"].endswith(CURRENT[2]))

    def test_links_under_a_moved_root_are_drift(self):
        findings, _ = canary.check(CONTRACT, listing(CURRENT, base=RETIRED_BASE), TODAY)
        self.assertIn("OFF_ROOT", codes(findings))

    def test_newest_week_with_unknown_name_shape_reads_as_stale(self):
        renamed = ("2026-11-29", "2026-12-05", "revendas-lpc-29112026-05122026.xlsx", "resumo-lpc-29112026.xlsx")
        old = ("2026-11-15", "2026-11-21",
               "revendas_lpc_2026_11_15-2026_11_21.xlsx", "resumo_semanal_lpc_2026_11_15-2026_11_21.xlsx")
        findings, newest = canary.check(CONTRACT, listing(renamed, old), dt.date(2026, 12, 6) + dt.timedelta(days=10))
        self.assertIn("STALE", codes(findings))
        self.assertEqual(newest["end"], "2026-11-21")

    def test_worker_takes_any_name_that_the_page_links_under_its_week(self):
        hyphens = ("2026-11-29", "2026-12-05",
                   "revendas-lpc-2026-11-29-2026-12-05.xlsx", "resumo_semanal_lpc_2026_11_29-2026_12_05.xlsx")
        findings, _ = canary.check(CONTRACT, listing(hyphens), TODAY)
        self.assertEqual(findings, [])
        # Without the header only the two usual names are left to the worker.
        findings, _ = canary.check(CONTRACT, listing(hyphens, header=False), TODAY)
        self.assertEqual(codes(findings), ["BACKEND_MISS", "NO_WEEK_HEADER"])

    def test_newest_week_is_late_after_eleven_days(self):
        end = dt.date(2026, 12, 5)
        findings, _ = canary.check(CONTRACT, listing(CURRENT, PREVIOUS), end + dt.timedelta(days=11))
        self.assertEqual(findings, [])
        findings, _ = canary.check(CONTRACT, listing(CURRENT, PREVIOUS), end + dt.timedelta(days=12))
        self.assertEqual(codes(findings), ["STALE"])

    def test_worker_rule_reads_the_whole_published_page_like_the_worker(self):
        """The same page and the same answers as TestWeeksReadsTheWholePublishedPage in Go."""
        page = (ROOT / "data/fixtures/anp-listing-full.html").read_text(encoding="utf-8")
        weeks = canary.worker_weeks(CONTRACT, page)
        self.assertEqual(len(weeks), 202)
        without = [(start.isoformat(), end.isoformat()) for (start, end), links in weeks.items() if not links]
        self.assertEqual(without, [("2022-09-18", "2022-09-24")])
        for start, file in (("2025-12-28", "2026/revendas_lpc_2025-12-28_2026-01-03.xlsx"),
                            ("2024-12-29", "2025/revendas_lpc_2024-12-29_2025-01-04.xlsx"),
                            ("2023-12-31", "2023/Revendas_LPC_2023.12.31_2024.01.06.xlsx"),
                            ("2022-07-31", "2022/revendas-lpc-3107-06082022.xlsx")):
            day = dt.date.fromisoformat(start)
            self.assertEqual(weeks[day, day + dt.timedelta(days=6)], [BASE + file])

    def test_missing_week_header_breaks_the_app_week_picker(self):
        findings, _ = canary.check(CONTRACT, listing(CURRENT, header=False), TODAY)
        self.assertEqual(codes(findings), ["NO_WEEK_HEADER"])

    def test_missing_summary_is_reported(self):
        page = listing(CURRENT).replace(CURRENT[3], "outro_arquivo.xlsx")
        findings, _ = canary.check(CONTRACT, page, TODAY)
        self.assertEqual(codes(findings), ["NO_SUMMARY"])

    def test_page_without_workbooks_is_drift(self):
        findings, newest = canary.check(CONTRACT, "<html><body><p>Página não encontrada</p></body></html>", TODAY)
        self.assertEqual(codes(findings), ["NO_FILES"])
        self.assertIsNone(newest)

    def test_relative_links_resolve_against_the_listing(self):
        root = CONTRACT["price_root"]
        page = listing(CURRENT).replace("https://www.gov.br" + root, root)
        findings, _ = canary.check(CONTRACT, page, TODAY)
        self.assertEqual(findings, [])


class _FakeResponse:
    def __init__(self, body=b"<html></html>"):
        self._body = io.BytesIO(body)

    def __enter__(self):
        return self

    def __exit__(self, *exc):
        return False

    def read(self, _limit=-1):
        return self._body.read()


def _http_error(code):
    return urllib.error.HTTPError(CONTRACT["listing_url"], code, "error", hdrs=None, fp=io.BytesIO(b""))


class TransientFetch(unittest.TestCase):
    """A network blip on the runner must neither fake nor hide a real drift."""

    def no_delays(self):
        self.enterContext(mock.patch.object(canary, "RETRY_DELAYS_SECONDS", (0, 0)))

    def test_listing_fetch_retries_transient_errors_then_succeeds(self):
        self.no_delays()
        calls = []

        def flaky(url, method="GET", headers=None):
            calls.append(url)
            if len(calls) < 3:
                raise urllib.error.URLError(OSError(101, "Network is unreachable"))
            return _FakeResponse()

        with mock.patch.object(canary, "_open", flaky):
            self.assertEqual(canary.fetch_listing(CONTRACT["listing_url"]), "<html></html>")
        self.assertEqual(len(calls), 3)

    def test_persistent_network_unreachable_is_transient_not_drift(self):
        self.no_delays()
        with tempfile.TemporaryDirectory() as tmp:
            report = Path(tmp, "report.md")
            out = io.StringIO()
            with mock.patch.object(canary, "_open",
                                   side_effect=urllib.error.URLError(OSError(101, "Network is unreachable"))), \
                 contextlib.redirect_stdout(out):
                code = canary.main(["--report", str(report)])
            body = report.read_text(encoding="utf-8")
        self.assertEqual(code, 3)
        self.assertIn("LISTING_TRANSIENT", out.getvalue())
        self.assertTrue(body.startswith("## ANP source transient failure"))

    def test_listing_http_404_stays_drift(self):
        self.no_delays()
        with tempfile.TemporaryDirectory() as tmp:
            report = Path(tmp, "report.md")
            out = io.StringIO()
            with mock.patch.object(canary, "_open", side_effect=_http_error(404)), \
                 contextlib.redirect_stdout(out):
                code = canary.main(["--report", str(report)])
            body = report.read_text(encoding="utf-8")
        self.assertEqual(code, 1)
        self.assertIn("LISTING_UNREACHABLE", out.getvalue())
        self.assertTrue(body.startswith("## ANP source drift"))


class CommandLine(unittest.TestCase):
    def run_main(self, page):
        with tempfile.TemporaryDirectory() as tmp:
            listing_file, report = Path(tmp, "listing.html"), Path(tmp, "report.md")
            listing_file.write_text(page, encoding="utf-8")
            out = io.StringIO()
            with contextlib.redirect_stdout(out):
                code = canary.main(["--listing-file", str(listing_file), "--today", TODAY.isoformat(),
                                    "--report", str(report)])
            return code, out.getvalue(), report.read_text(encoding="utf-8")

    def test_exit_codes_and_report(self):
        code, out, report = self.run_main(listing(CURRENT))
        self.assertEqual(code, 0)
        self.assertIn("source matches the contract", out)
        self.assertTrue(report.startswith("## ANP source OK"))

        code, out, report = self.run_main(listing(CURRENT, base=RETIRED_BASE))
        self.assertEqual(code, 1)
        self.assertIn("OFF_ROOT", out)
        self.assertTrue(report.startswith("## ANP source drift"))
        self.assertIn("source-v1.json", report)

    def test_unreadable_contract_is_a_usage_error(self):
        with contextlib.redirect_stdout(io.StringIO()), tempfile.TemporaryDirectory() as tmp:
            stderr = io.StringIO()
            with contextlib.redirect_stderr(stderr):
                code = canary.main(["--contract", str(Path(tmp, "missing.json")), "--listing-file", "x"])
        self.assertEqual(code, 2)


if __name__ == "__main__":
    unittest.main()
