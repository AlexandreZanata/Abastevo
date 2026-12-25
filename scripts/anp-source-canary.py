#!/usr/bin/env python3
"""Daily canary for the ANP weekly survey (LPC) source on gov.br.

ANP moves the survey (such as between .../precos/ and .../arquivos-precos/)
and renames files without notice; when the path or naming drifts, the Android
app and the backend worker stop finding new weeks. This canary reads the live
listing page and checks it against contracts/testdata/anp-source/source-v1.json,
the contract the app and the worker are tested against:

- the listing URL answers 200;
- every survey file link sits under the contract's files_base;
- the newest week is at most max_latest_week_age_days old and has a
  "dd/mm/yyyy a dd/mm/yyyy" header (the app groups its week picker by it);
- the newest station and summary names parse with the app's rules, and the
  worker finds the station file: linked under its week header, or under one of
  the two names that discovery tries without the page;
- the newest station file itself answers.

Exit 0 when the source matches, 1 on drift (each finding printed), 2 on a
usage error, 3 when the source could not be reached at all after retries
(a runner/network blip is not evidence that ANP moved anything). Standard
library only; the client names itself because gov.br edges refuse
anonymous scripted clients.
"""
from __future__ import annotations

import argparse
import datetime as dt
import html.parser
import json
import http.client
import re
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
DEFAULT_CONTRACT = ROOT / "contracts/testdata/anp-source/source-v1.json"
USER_AGENT = "abastevo-anp-source-canary/1"
TIMEOUT_SECONDS = 30
MAX_LISTING_BYTES = 4 * 1024 * 1024
# One retry round per entry: a runner that momentarily loses its route
# ("[Errno 101] Network is unreachable") must not read as source drift.
RETRY_DELAYS_SECONDS = (2, 6)

# Mirrors AnpPriceTableUrlParser (Android). Contract vectors keep both in step.
SEPARATED = re.compile(
    r"(resumo[_-]semanal|revendas)[_-]lpc[_-]"
    r"(\d{4})[-_.](\d{1,2})[-_.](\d{1,2})[-_](\d{4})[-_.](\d{1,2})[-_.](\d{1,2})(?:-\d+)?\.xlsx$",
    re.IGNORECASE,
)
COMPACT = re.compile(
    r"(resumo[_-]semanal|revendas)[_-]lpc[_-](\d{2})(\d{2})(\d{4})-a-(\d{2})(\d{2})(\d{4})\.xlsx$",
    re.IGNORECASE,
)
WEEK_HEADER = re.compile(r"(\d{1,2})/(\d{1,2})/(\d{4})\s+a\s+(\d{1,2})/(\d{1,2})/(\d{4})")


class Drift(Exception):
    """The source no longer matches the contract."""


class Transient(Exception):
    """The source could not be reached after retries; nothing was learned."""


def parse_file_name(name: str) -> tuple[str, dt.date, dt.date] | None:
    """Returns (kind, start, end) like the app parser, or None."""
    match = SEPARATED.search(name)
    if match:
        g = match.groups()
        dates = (int(g[1]), int(g[2]), int(g[3])), (int(g[4]), int(g[5]), int(g[6]))
    else:
        match = COMPACT.search(name)
        if not match:
            return None
        g = match.groups()
        dates = (int(g[3]), int(g[2]), int(g[1])), (int(g[6]), int(g[5]), int(g[4]))
    try:
        start, end = dt.date(*dates[0]), dt.date(*dates[1])
    except ValueError:
        return None
    if (end - start).days != 6:
        return None
    kind = "weekly_summary" if g[0].lower().replace("-", "_") == "resumo_semanal" else "station_detail"
    return kind, start, end


# Mirrors source.Weeks (Go), which reads the page for the worker. Both are tested
# with data/fixtures/anp-listing-full.html.
INLINE_TAGS = frozenset(("strong", "b", "em", "i", "span", "u", "font", "small", "sup"))
WORKER_HEADER = re.compile(
    r"^\D{0,20}(\d{1,2})/(\d{1,2})(?:/(\d{4}))?\s*(?:a|à|até|-|–)\s*(\d{1,2})/(\d{1,2})/(\d{4})\D{0,20}$",
    re.IGNORECASE,
)
SUMMARY = re.compile(r"resumo|m[eé]dios", re.IGNORECASE)


class _Weeks(html.parser.HTMLParser):
    """Collects the workbook links that follow each week header."""

    def __init__(self) -> None:
        super().__init__()
        self.weeks: dict[tuple[dt.date, dt.date], list[tuple[str, str]]] = {}
        self.current: list[tuple[str, str]] | None = None
        self.text = ""
        self.href = ""
        self.hidden = False

    def end_block(self) -> str:
        block, self.text = " ".join(self.text.split()), ""
        match = WORKER_HEADER.match(block)
        if match:
            self.current = None
            d1, m1, y1, d2, m2, y2 = match.groups()
            try:
                end = dt.date(int(y2), int(m2), int(d2))
                start = dt.date(int(y1 or y2), int(m1), int(d1))
                if not y1 and start > end:
                    start = dt.date(end.year - 1, int(m1), int(d1))
            except ValueError:
                return block
            self.current = self.weeks.setdefault((start, end), [])
        return block

    def handle_starttag(self, tag, attrs):
        if tag in INLINE_TAGS:
            return
        self.end_block()
        self.hidden = tag in ("script", "style")
        if tag == "a":
            self.href = (dict(attrs).get("href") or "").strip()

    def handle_endtag(self, tag):
        if tag in INLINE_TAGS:
            return
        label = self.end_block()
        self.hidden = False
        if tag == "a":
            if self.href and self.current is not None:
                self.current.append((self.href, label))
            self.href = ""

    def handle_data(self, data):
        if not self.hidden:
            self.text += data


def worker_weeks(contract: dict, page: str) -> dict[tuple[dt.date, dt.date], list[str]]:
    """The station workbooks that the worker takes from the page, by week."""
    parser = _Weeks()
    parser.feed(page)
    weeks = {}
    for week, links in parser.weeks.items():
        weeks[week] = found = []
        for href, label in links:
            url = urllib.parse.urljoin(contract["listing_url"], href)
            name = urllib.parse.unquote(url.rsplit("/", 1)[-1])
            if (url.startswith(contract["files_base"]) and name.lower().endswith(".xlsx")
                    and not SUMMARY.search(f"{label} {name}") and url not in found):
                found.append(url)
    return weeks


def backend_names(kind: str, start: dt.date, end: dt.date) -> list[str]:
    """Mirrors jobs.weekFileNames: the names the worker tries without the page.

    Discovery probes the station workbook only; it never imports the weekly
    summary, so a summary name is never one the worker looks for.
    """
    if kind != "station_detail":
        return []
    s, e = start.isoformat(), end.isoformat()
    return [f"revendas_lpc_{s.replace('-', '_')}-{e.replace('-', '_')}.xlsx", f"revendas_lpc_{s}_{e}.xlsx"]


class _Links(html.parser.HTMLParser):
    def __init__(self) -> None:
        super().__init__()
        self.hrefs: list[str] = []

    def handle_starttag(self, tag, attrs):
        if tag == "a":
            for key, value in attrs:
                if key == "href" and value:
                    self.hrefs.append(value.strip())


def survey_links(page: str, base_url: str) -> list[str]:
    """Absolute survey workbook links (an arquivos-lpc folder, .xlsx)."""
    parser = _Links()
    parser.feed(page)
    links = []
    for href in parser.hrefs:
        url = urllib.parse.urljoin(base_url, href)
        path = urllib.parse.urlsplit(url).path
        if "/arquivos-lpc/" in path and path.lower().endswith(".xlsx") and url not in links:
            links.append(url)
    return links


def check(contract: dict, page: str, today: dt.date) -> tuple[list[str], dict | None]:
    """Returns (findings, newest station link info) for a fetched listing."""
    findings: list[str] = []
    files_base = contract["files_base"]
    links = survey_links(page, contract["listing_url"])
    if not links:
        return ["NO_FILES: the listing has no arquivos-lpc workbook links; the page layout or location changed"], None

    off_root = [u for u in links if not u.startswith(files_base)]
    if off_root:
        sample = ", ".join(off_root[:3])
        findings.append(f"OFF_ROOT: {len(off_root)} survey links are outside {files_base} (e.g. {sample})")

    parsed = []
    for url in links:
        info = parse_file_name(urllib.parse.unquote(url.rsplit("/", 1)[-1]))
        if info:
            parsed.append((info, url))
    stations = [(info, url) for info, url in parsed if info[0] == "station_detail"]
    if not stations:
        findings.append("UNPARSED: no station workbook name parses with the app rules")
        return findings, None

    (kind, start, end), station_url = max(stations, key=lambda item: item[0][2])
    age = (today - end).days
    if age > contract["max_latest_week_age_days"]:
        findings.append(f"STALE: newest parsed week ends {end} ({age} days ago); a newer week may use an unknown name")

    headers = {
        (dt.date(int(m[2]), int(m[1]), int(m[0])), dt.date(int(m[5]), int(m[4]), int(m[3])))
        for m in WEEK_HEADER.findall(page)
    }
    if (start, end) not in headers:
        findings.append(f"NO_WEEK_HEADER: no '{start:%d/%m/%Y} a {end:%d/%m/%Y}' header; the app week picker groups by it")

    if not any(info[0] == "weekly_summary" and info[2] == end for info, _ in parsed):
        findings.append(f"NO_SUMMARY: the newest week {start}..{end} has no parseable summary workbook")

    station_name = urllib.parse.unquote(station_url.rsplit("/", 1)[-1])
    linked = worker_weeks(contract, page).get((start, end), [])
    if station_url not in linked and station_name not in backend_names(kind, start, end):
        findings.append(
            f"BACKEND_MISS: the worker reads no such link under the header of {start}..{end} and tries only "
            f"{backend_names(kind, start, end)}, ANP published {station_name}"
        )
    return findings, {"url": station_url, "start": start.isoformat(), "end": end.isoformat()}


def _open(url: str, method: str = "GET", headers: dict | None = None):
    request = urllib.request.Request(url, method=method, headers={"User-Agent": USER_AGENT, **(headers or {})})
    return urllib.request.urlopen(request, timeout=TIMEOUT_SECONDS)


def _is_transient_http(code: int) -> bool:
    return code in (408, 429) or code >= 500


def _get_bytes(url: str, limit: int, method: str = "GET", headers: dict | None = None) -> bytes:
    """Fetch up to `limit` bytes, retrying transient failures.

    Raises the definitive urllib.error.HTTPError unchanged (a 404 is drift
    evidence); raises Transient when every attempt failed without an HTTP
    answer, or with a transient one (408/429/5xx).
    """
    attempts = len(RETRY_DELAYS_SECONDS) + 1
    last: Exception | None = None
    for attempt in range(attempts):
        try:
            with _open(url, method=method, headers=headers) as response:
                return response.read(limit)
        except urllib.error.HTTPError as err:
            if not _is_transient_http(err.code):
                raise
            last = err
        except (urllib.error.URLError, TimeoutError, ConnectionError, http.client.HTTPException) as err:
            last = err
        if attempt < attempts - 1:
            time.sleep(RETRY_DELAYS_SECONDS[attempt])
    raise Transient(f"{url}: {last}") from last


def fetch_listing(url: str) -> str:
    try:
        body = _get_bytes(url, MAX_LISTING_BYTES + 1)
    except urllib.error.HTTPError as err:
        raise Drift(f"LISTING_UNREACHABLE: {url} answered HTTP {err.code}") from err
    except Transient as err:
        raise Transient(f"LISTING_TRANSIENT: {err}") from err
    if len(body) > MAX_LISTING_BYTES:
        raise Drift(f"LISTING_TOO_LARGE: {url} exceeds {MAX_LISTING_BYTES} bytes")
    return body.decode("utf-8", errors="replace")


def probe_file(url: str) -> str | None:
    """None when the newest station workbook answers, else a finding.

    Raises Transient when the workbook could not be reached at all.
    """
    try:
        _get_bytes(url, 1, headers={"Range": "bytes=0-0"})
    except urllib.error.HTTPError as err:
        return f"FILE_UNREACHABLE: newest station workbook {url} answered HTTP {err.code}"
    except Transient as err:
        raise Transient(f"FILE_TRANSIENT: newest station workbook {err}") from err
    return None


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__.split("\n\n")[0])
    parser.add_argument("--contract", type=Path, default=DEFAULT_CONTRACT)
    parser.add_argument("--listing-file", type=Path, help="check a saved listing page instead of fetching it (no network)")
    parser.add_argument("--today", type=dt.date.fromisoformat, default=dt.datetime.now(dt.timezone.utc).date())
    parser.add_argument("--report", type=Path, help="also write the result as Markdown (issue body)")
    args = parser.parse_args(argv)
    try:
        contract = json.loads(args.contract.read_text(encoding="utf-8"))
    except (OSError, ValueError) as err:
        print(f"cannot read contract {args.contract}: {err}", file=sys.stderr)
        return 2

    newest = None
    findings: list[str] = []
    transient: str | None = None
    try:
        page = (args.listing_file.read_text(encoding="utf-8") if args.listing_file
                else fetch_listing(contract["listing_url"]))
        findings, newest = check(contract, page, args.today)
        if newest and not args.listing_file and not findings:
            failure = probe_file(newest["url"])
            if failure:
                findings.append(failure)
    except Drift as drift:
        findings = [str(drift)]
    except Transient as err:
        transient = str(err)

    lines = [f"ANP source canary {args.today.isoformat()} against {args.contract.name}"]
    if newest:
        lines.append(f"newest week {newest['start']}..{newest['end']}: {newest['url']}")
    if transient:
        lines.append(f"- {transient}")
    else:
        lines += [f"- {finding}" for finding in findings] or ["source matches the contract"]
    print("\n".join(lines))
    if args.report:
        header = ("## ANP source transient failure" if transient
                  else "## ANP source drift" if findings else "## ANP source OK")
        fix = ("No source change is implied: the canary could not reach ANP after retries. "
               "The next scheduled run re-checks; investigate only if it keeps failing."
               if transient else
               "Fix: update `contracts/testdata/anp-source/source-v1.json` first, then the app "
               "(`AnpEndpoints`, `AnpPriceTableUrlParser`) and worker (`source.ANP*`, discovery names) "
               "until their contract tests pass. Runbook: docs/operations/anp-source-drift.md")
        body = [header, "", *lines, "", fix]
        args.report.write_text("\n".join(body) + "\n", encoding="utf-8")
    return 3 if transient else 1 if findings else 0


if __name__ == "__main__":
    sys.exit(main())
