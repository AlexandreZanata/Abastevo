"""Cases for catalogs and acquisition. They call the importer with local stand-ins.

No case opens a connection. `open_source` is replaced, and the audit refuses
every socket for the whole process.
"""

import io
import json
import tempfile
from datetime import date
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import patch
from urllib.error import HTTPError

from market_audit.cases import HTML, MONTH, Case, Defect
from market_audit.report import Problem
from market_audit.synthetic import MONTHS as PERIODS
from market_audit.synthetic import Corpus, address, importer, shift, window

TODAY = date(2026, 12, 30)
LABELS = {
    "state": "Frota por UF e tipo de veículo",
    "city": "Frota por município e tipo",
    "fuel": "Quantidade de veículos por UF município e combustível",
}


def catalogs(month=MONTH, size=13):
    """The two listings in the form that the importer's readers return."""
    annual = {}
    for period in window(month, size):
        annual[period] = {
            name: address(kind, period)[1]
            for name, kind in (
                ("city", "city"),
                ("state", "state"),
                ("fuel", "models-control"),
            )
        }
    ident, url = address("models", month)
    return annual, {month: {"id": ident, "url": url, "size": None, "modified": None}}


def select(annual, inventory, today=TODAY, **options):
    month, files = importer("sources").select(annual, inventory, today, **options)
    return f"{month} with {len(files)} files"


def newest(*, plated=MONTH, renavam=MONTH):
    return lambda: select(catalogs(plated)[0], catalogs(renavam)[1])


def partial():
    annual, inventory = catalogs()
    del annual[MONTH]["city"]
    return select(annual, inventory)


def missing_past():
    annual, inventory = catalogs()
    del annual["2026-03"]
    return select(annual, inventory)


def dated(today, **options):
    return lambda: select(*catalogs(), today, **options)


def files_page(months, year):
    """An annual page in the form that the importer reads."""
    lines = []
    for month in months:
        links = catalogs(month, 1)[0][month]
        name = PERIODS[int(month[5:]) - 1]
        lines.append(f"<p>Frota Nacional ({name} de {year})</p>")
        lines += [
            f'<p><a href="{links[key]}">{LABELS[key]}</a></p>'
            for key in ("state", "city", "fuel")
        ]
    return f"<html><body>{''.join(lines)}</body></html>".encode()


def new_year(january=None, newest="2026-12"):
    """The newest month is complete. `january` answers for the page of 2027."""

    def run():
        sources = importer("sources")
        inventory = catalogs(newest)[1]
        months = window(newest)

        def fetch(url):
            year = url[-4:]
            if year == "2027" and january:
                return january()
            return files_page([m for m in months if m[:4] == year], year)

        with (
            tempfile.TemporaryDirectory(prefix="market-admission-") as folder,
            patch.object(sources.models, "discover", lambda *_: inventory),
            patch.object(sources.fleet, "fetch", fetch),
        ):
            today = date(2027, 2, 10)
            found = sources.listings(Path(folder), [], today, None, False)
            return select(*found, today)

    return run


def absent():
    raise HTTPError("https://www.gov.br/", 404, "Not Found", {}, None)


def unchanged():
    raise HTTPError("https://www.gov.br/", 304, "Not Modified", {}, None)


class Reply(io.BytesIO):
    def __init__(self, body, *, length=None, tag='"1"', status=200):
        super().__init__(body)
        self.status = status
        size = len(body) if length is None else length
        self.headers = {"ETag": tag, "Content-Length": str(size)}


def item(kind="city"):
    ident, url = address(kind, MONTH)
    found = {"kind": kind, "month": MONTH, "url": url}
    return found | ({"id": ident} if ident else {})


def acquired(replies, *, kind="city", offline=False, known=True, refresh=False):
    """Take one file twice. The second reply can bring other bytes."""

    def run():
        sources = importer("sources")
        calls = iter(replies)
        opened = []

        def reply(url, etag):
            opened.append(bool(etag))
            return next(calls)()

        with tempfile.TemporaryDirectory(prefix="market-admission-") as folder:
            with (
                patch.object(sources, "open_source", reply),
                patch.object(sources.time, "sleep", lambda s: None),
            ):
                previous = None
                if known:
                    previous = sources.acquire(Path(folder), item(kind), None)
                again = sources.acquire(
                    Path(folder), item(kind), previous, offline=offline, refresh=refresh
                )
            kept = len(list(Path(folder).rglob("*.xlsx")))
        same = previous and previous["sha256"] == again["sha256"]
        state = "same" if same else "changed" if previous else "new"
        return f"{again['action']}, {state}, {kept} kept, {len(opened)} requests"

    return run


def broken_listing():
    """The open-data catalog answers with one resource that has no address."""
    sources = importer("sources")
    result = {"id": sources.models.PACKAGE, "license_id": "other-pd"}
    body = {"success": True, "result": {**result, "resources": [{"url": None}]}}

    def download(url, target, limit):
        target.write(json.dumps(body).encode())

    with (
        tempfile.TemporaryDirectory(prefix="market-admission-") as folder,
        patch.object(sources.models, "download", download),
    ):
        return sources.listings(Path(folder), [], TODAY, None, False)


def another_edition():
    """A forced run whose reader gives other counts for the same source files."""
    update, release = importer("update"), importer("release")
    with tempfile.TemporaryDirectory(prefix="market-admission-") as name:
        folder = Path(name)
        corpus = Corpus()
        corpus.edition(folder / "current")
        serving = release.read(folder / "current")
        meta = serving["metadata"]
        inputs = {"month": meta["month"], "sources": meta["sources"]}
        serving["places"]["5107925"]["name"] = "Sorrizo"
        args = SimpleNamespace(
            cache=folder / "cache",
            current=folder / "current",
            candidate=folder / "candidate",
            binary=folder / "none",
            month=None,
            force=True,
            offline=True,
            refresh=False,
        )
        args.cache.mkdir()
        health = {"sources": []}
        with (
            patch.object(update.sources, "collect", lambda *_, **__: inputs),
            patch.object(update, "native", lambda *_: ({}, {})),
            patch.object(update.release, "assemble", lambda *_: (serving, meta)),
            patch.object(update.geography, "CITIES", corpus.world.codes),
        ):
            update.run(args, health, TODAY)
        serving_sha = json.loads((args.current / "manifest.json").read_bytes())
        if health["changed"] or health["sha256"] == serving_sha["sha256"]:
            raise update.sources.Failure("different-edition")
        return f"{health['status']}, changed {health['changed']}, another digest"


def incomplete_edition():
    """The manual path. The sample has 29 of the 5,571 municipalities."""
    release = importer("release")
    with tempfile.TemporaryDirectory(prefix="market-admission-") as folder:
        Corpus().edition(Path(folder))
        return f"{release.read(Path(folder))['metadata']['areas']} areas"


def redirected():
    fleet = importer("fleet")
    request = SimpleNamespace(
        full_url=item()["url"], headers={}, get_method=lambda: "GET", origin_req_host=""
    )
    fleet.OfficialRedirect().redirect_request(
        request, None, 302, "Found", {}, "https://example.invalid/file.xlsx"
    )
    return "followed"


def outcome(case):
    """The documented reason of a refusal, or the result of an admission."""
    sources = importer("sources")
    try:
        return "accepted", case.make()
    except Problem:
        return "network", "a socket was requested"
    except sources.SOURCE_ERRORS as exc:
        return str(sources.failure(exc)), ""
    except (ArithmeticError, AssertionError, AttributeError, RecursionError) as exc:
        return "traceback", type(exc).__name__


BYTES = b"PK first"
ADMISSION = (
    Case(
        "catalogs-agree",
        "supported",
        "Both catalogs end in October",
        newest(),
        "accepted",
    ),
    Case(
        "catalog-plated-ahead",
        "reject",
        "Senatran lists November and RENAVAM ends in October",
        newest(plated=shift(MONTH, 1)),
        "different-months",
    ),
    Case(
        "catalog-renavam-ahead",
        "reject",
        "RENAVAM lists November and Senatran ends in October",
        newest(renavam=shift(MONTH, 1)),
        "different-months",
    ),
    Case(
        "month-partly-published",
        "reject",
        "The newest month has no municipal file",
        partial,
        "missing-link",
    ),
    Case(
        "past-month-unlisted",
        "reject",
        "One of the 13 months left the catalog",
        missing_past,
        "missing-link",
    ),
    Case(
        "month-going-back",
        "reject",
        "The catalogs end before the serving month",
        dated(TODAY, current="2026-11"),
        "regression",
    ),
    Case(
        "month-not-closed",
        "reject",
        "A catalog names the current month",
        dated(date(2026, 10, 30)),
        "future-month",
    ),
    Case(
        "catalog-old",
        "reject",
        "No new month for three months",
        dated(date(2027, 1, 4)),
        "stale",
    ),
    Case(
        "year-page-absent",
        "supported",
        "December is complete and the page of the new year does not exist",
        new_year(absent),
        "accepted",
        finds="2026-12 with 28 files",
    ),
    Case(
        "year-page-first-month",
        "supported",
        "January is the only month on the page of the new year",
        new_year(newest="2027-01"),
        "accepted",
        finds="2027-01 with 28 files",
    ),
    Case(
        "replacement-hidden",
        "review",
        "The server answers not modified. Other bytes would stay unseen",
        acquired([lambda: Reply(BYTES), unchanged]),
        "accepted",
        finds="not-modified, same, 1 kept, 2 requests",
    ),
    Case(
        "replacement-refreshed",
        "review",
        "The same file, requested again without the validator",
        acquired([lambda: Reply(BYTES), lambda: Reply(b"PK second")], refresh=True),
        "accepted",
        finds="downloaded, changed, 2 kept, 2 requests",
    ),
    Case(
        "same-address-new-bytes",
        "review",
        "The file was replaced under one address",
        acquired([lambda: Reply(BYTES), lambda: Reply(b"PK second", tag='"2"')]),
        "accepted",
        finds="downloaded, changed, 2 kept, 2 requests",
    ),
    Case(
        "length-differs",
        "reject",
        "Body shorter than Content-Length",
        acquired([lambda: Reply(BYTES, length=99)] * 3, known=False),
        "invalid-length|unreachable",
    ),
    Case(
        "offline-incomplete-cache",
        "reject",
        "Offline with a missing file. Nothing is requested",
        acquired([], known=False, offline=True),
        "cache-missing",
    ),
    Case(
        "html-with-status-200",
        "review",
        "HTML with status 200 is stored. Only the reader refuses it",
        acquired([lambda: Reply(HTML)], known=False),
        "accepted",
        finds="downloaded, new, 1 kept, 1 requests",
    ),
    Case(
        "redirect-to-another-host",
        "reject",
        "Redirect away from the official host",
        redirected,
        "contract-changed",
    ),
)


# Known defects of this layer. `cases.DEFECTS` lists those of the reader.

DEFECTS = (
    Defect(
        "year-page-empty",
        "December is complete and the page of the new year has no month yet",
        new_year(lambda: b"<html><body><p>Em breve</p></body></html>"),
        now="contract-changed",
        wanted="accepted",
        rule="docs/product/market-health.md, year boundary",
        impact="December waits for January, or for the operator's --month.",
        priority="P3",
        fix="sources.py, `listings`: read a page without any month section as an absent page while the older page is complete.",
    ),
    Defect(
        "short-body-without-retry",
        "The connection closes in the middle of a file",
        acquired([lambda: Reply(BYTES, length=99), lambda: Reply(BYTES)], known=False),
        now="invalid-length",
        wanted="accepted",
        rule="docs/product/market-health.md, exit 3 for a transport failure",
        impact="A dropped download opens a drift issue instead of a new attempt.",
        priority="P2",
        fix="sources.py, `transfer`: raise a transport failure for a body shorter than Content-Length, inside the loop of three attempts.",
    ),
    Defect(
        "malformed-listing-traceback",
        "One catalog entry has a null address",
        broken_listing,
        now="traceback",
        wanted="contract-changed",
        rule="docs/product/market-health.md, exit 1 with a health report",
        impact="No new receipt. The one of the day before still says prepared.",
        priority="P2",
        fix="models.py, `discover`: check the type of each field, or add AttributeError to SOURCE_ERRORS, so that a health report is always written.",
    ),
    Defect(
        "forced-run-hides-a-difference",
        "The same sources give an edition that is not the one being served",
        another_edition,
        now="accepted",
        wanted="different-edition",
        rule="docs/product/market-health.md, daily native validation",
        impact="The daily check says changed false when reader and service disagree.",
        priority="P2",
        fix="update.py, `run`: with the same month and sources, compare the new digest with the serving one and fail when they differ.",
    ),
    Defect(
        "manual-path-without-coverage",
        "The manual release accepts an edition without most municipalities",
        incomplete_edition,
        now="accepted",
        wanted="contract-changed",
        rule="docs/product/market-health.md, loss of geography",
        impact="Only the scheduled path compares the places with the IBGE table.",
        priority="P2",
        fix="release.py, `assemble`: require the IBGE codes, the UFs and BR, as update.py does before it publishes.",
    ),
)
