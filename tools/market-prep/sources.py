"""Bounded acquisition shared by the Mercado scheduler and the daily source canary."""

import hashlib
import json
import os
import re
import ssl
import tempfile
import time
from concurrent.futures import ThreadPoolExecutor
from datetime import datetime, timezone
from http.client import HTTPException
from pathlib import Path
from subprocess import SubprocessError
from urllib.error import HTTPError, URLError
from urllib.parse import urlsplit
from urllib.request import Request, build_opener

import fleet
import models

import release


class Failure(Exception):
    """A closed reason code, with no upstream text in operator output."""

    def __init__(self, code, exit_code=1, *, kind=None, month=None):
        super().__init__(code)
        self.exit = exit_code
        self.kind = kind
        self.month = month


# A page or file with another form, also as json and html.parser report it.
CHANGED = (
    KeyError,
    TypeError,
    ValueError,
    IndexError,
    AssertionError,
    RecursionError,
)


def failure(exc):
    """The reason of any error. One that nobody foresaw is a reason too."""
    if isinstance(exc, Failure):
        return exc
    if isinstance(exc, HTTPError):
        return Failure(
            f"http-{exc.code}", 3 if exc.code in (408, 429) or exc.code >= 500 else 1
        )
    if isinstance(
        exc, (URLError, ConnectionError, TimeoutError, ssl.SSLError, HTTPException)
    ):
        return Failure("unreachable", 3)
    if isinstance(exc, release.Coverage):
        return Failure("incomplete-output")
    if isinstance(exc, CHANGED):
        return Failure("contract-changed")
    if isinstance(exc, (OSError, EOFError, SubprocessError)):
        return Failure("local-error", 2)
    if isinstance(exc, KeyboardInterrupt):
        return Failure("interrupted", 2)
    issue = Failure("internal-error", 2)
    issue.__cause__ = exc
    return issue


def select(annual, inventory, today, current=None, month=None):
    if not inventory or not annual:
        raise Failure("no-months")
    if not month and max(annual) != max(inventory):
        raise Failure("different-months")
    end = month or max(inventory)
    if current and end < current:
        raise Failure("regression")
    if end >= today.strftime("%Y-%m"):
        raise Failure("future-month")
    if not month and end < release.calendar(today.strftime("%Y-%m"), 3)[0]:
        raise Failure("stale")
    if end not in inventory:
        raise Failure("missing-link", kind="models", month=end)
    files = []
    for period in fleet.month_range(end, 13):
        for name in ("city", "state", "fuel") if period == end else ("city", "state"):
            url = annual.get(period, {}).get(name)
            kind = "models-control" if name == "fuel" else name
            if not url:
                raise Failure("missing-link", kind=kind, month=period)
            item = {"kind": kind, "month": period, "url": url}
            if name != "fuel":
                item["id"] = urlsplit(url).path.split(".xlsx")[0].split("/")[-1]
            files.append(item)
    files.append({**inventory[end], "kind": "models", "month": end})
    return end, files


def open_source(url, etag):
    headers = {"User-Agent": "abastevo-market/1", "Accept-Encoding": "identity"}
    if etag:
        headers["If-None-Match"] = etag
    redirect = (
        models.NoRedirect()
        if models.RESOURCE.fullmatch(url)
        else fleet.OfficialRedirect()
    )
    return build_opener(redirect).open(Request(url, headers=headers), timeout=90)


def verified(path, expected, limit, size):
    if not path.is_file() or not 0 < path.stat().st_size <= limit:
        return False
    return (not size or size == path.stat().st_size) and models.digest(path) == expected


def transfer(url, etag, directory, suffix, limit, size):
    for attempt in range(3):
        try:
            with (
                open_source(url, etag) as response,
                tempfile.TemporaryDirectory(dir=directory) as stage,
                (Path(stage) / "download").open("wb") as temp,
            ):
                length = response.headers.get("Content-Length")
                if response.status != 200 or (length and not 0 < int(length) <= limit):
                    raise Failure("invalid-length")
                checksum = hashlib.sha256()
                while block := response.read(1 << 20):
                    if temp.tell() + len(block) > limit:
                        raise Failure("invalid-length")
                    checksum.update(block)
                    temp.write(block)
                fleet.whole(response, temp.tell(), size)
                if (
                    not temp.tell()
                    or (length and int(length) != temp.tell())
                    or (size and temp.tell() != size)
                ):
                    raise Failure("invalid-length")
                temp.flush()
                sha = checksum.hexdigest()
                target = directory / (sha + suffix)
                # Keep the object immutable after installation, including on a
                # refresh that yields the same bytes without a validator.
                if not verified(target, sha, limit, size):
                    os.replace(temp.name, target)
                tag = response.headers.get("ETag", "")
                return sha, tag if re.fullmatch(r'(?:W/)?"[!-~]{1,200}"', tag) else None
        except (OSError, HTTPException) as exc:
            if etag and isinstance(exc, HTTPError) and exc.code == 304:
                return None
            issue = failure(exc)
            if issue.exit != 3 or attempt == 2:
                raise issue from exc
            time.sleep(attempt + 1)


def acquire(cache, item, previous, *, offline=False, refresh=False):
    archive = item["kind"] == "models"
    url, size = item["url"], item.get("size")
    if archive:
        if not models.RESOURCE.fullmatch(url):
            raise Failure("invalid-url")
    else:
        fleet.official(url)
    limit = models.MAX_ARCHIVE if archive else 4 << 20
    if size is not None and (type(size) is not int or not 0 < size <= limit):
        raise Failure("invalid-length")
    folder = cache / ("models" if archive else "fleet")
    suffix = ".zip" if archive else ".xlsx"
    folder.mkdir(parents=True, exist_ok=True)
    previous = previous or {}
    sha = previous.get("sha256", "")
    valid = bool(
        previous.get("url") == url
        and re.fullmatch("[0-9a-f]{64}", sha)
        and verified(folder / (sha + suffix), sha, limit, size)
    )
    if offline and not valid:
        raise Failure("cache-missing", 2)
    etag = previous.get("etag") if valid and not refresh else None
    if item.get("modified") != previous.get("modified") or (
        etag and not re.fullmatch(r'(?:W/)?"[!-~]{1,200}"', etag)
    ):
        etag = None
    action = "offline" if offline else "not-modified"
    if not offline:
        obtained = transfer(url, etag, folder, suffix, limit, size)
        if obtained:
            sha, etag = obtained
            action = "downloaded"
    path = folder / (sha + suffix)
    return {
        **item,
        "path": str(path.resolve()),
        "sha256": sha,
        "etag": etag,
        "obtainedAt": datetime.fromtimestamp(
            path.stat().st_mtime, timezone.utc
        ).isoformat(),
        "bytes": path.stat().st_size,
        "action": action,
    }


def previous_files(cache, files):
    index = cache / "inputs.json"
    if index.is_file():
        return {
            (s["month"], s["kind"]): s
            for s in json.loads(models.read_small(index))["sources"]
        }
    # Read the phase-one cache on the first offline rehearsal.
    receipts = cache / "fleet/receipts.json"
    prior = json.loads(models.read_small(receipts)) if receipts.exists() else {}
    result = {}
    for item in files:
        month, kind = item["month"], item["kind"]
        if kind in ("state", "city"):
            result[month, kind] = prior.get(month, {}).get(kind)
        elif kind == "models":
            receipt = cache / "models" / (month + ".json")
            if receipt.exists():
                previous = json.loads(models.read_small(receipt))
                result[month, kind] = {**previous["item"], "sha256": previous["sha256"]}
        else:
            path = cache / "models" / (month + "-control.xlsx")
            if path.exists():
                raw = models.read_small(path)
                checksum = fleet.digest(raw)
                release.replace(cache / "fleet" / (checksum + ".xlsx"), raw)
                result[month, kind] = {**item, "sha256": checksum}
    return result


def listings(cache, checks, today, month, offline):
    if offline and (cache / "inputs.json").is_file():
        # A failed attempt may already have fetched new annual pages. Replay
        # the last fully admitted inventory rather than those newer links.
        try:
            receipt = json.loads(models.read_small(cache / "inputs.json"))
            period = receipt["month"]
            files = receipt["sources"]
            if (
                receipt["version"] != 1
                or not re.fullmatch(r"20[0-9]{2}-(0[1-9]|1[0-2])", period)
                or len(files) != 28
                or len({(s["kind"], s["month"]) for s in files}) != len(files)
                or (month and month != period)
            ):
                raise Failure("invalid-receipt", 2)
            annual, inventory = {}, {}
            for item in files:
                kind, when = item["kind"], item["month"]
                if kind == "models":
                    inventory[when] = item
                else:
                    key = "fuel" if kind == "models-control" else kind
                    annual.setdefault(when, {})[key] = item["url"]
        except (KeyError, ValueError, TypeError) as exc:
            raise Failure("invalid-receipt", 2) from exc
        checks.append({"kind": "accepted-inputs", "month": period, "status": "ok"})
        return annual, inventory

    def listing(kind, year, loader):
        step = {"kind": kind, "month": str(year) if year else "", "status": "running"}
        checks.append(step)
        try:
            data = loader()
        except Exception as exc:
            issue = failure(exc)
            step.update(status="error", reason=str(issue))
            raise issue from exc
        step.update(status="ok", latest=max(data), entries=len(data))
        return data

    (cache / "models").mkdir(exist_ok=True, parents=True)
    inventory = listing(
        "renavam-list", None, lambda: models.discover(cache / "models", offline)
    )
    last_closed = release.calendar(today.strftime("%Y-%m"), 2)[0]
    end = month or max(inventory)
    years = {int(m[:4]) for m in fleet.month_range(end, 13)}
    if not month and not offline:
        years.add(int(last_closed[:4]))
    annual = {}
    for year in sorted(years):

        def fetch_year(y=year):
            try:
                return fleet.catalog(cache / "fleet", y, offline)
            except fleet.Unpublished as exc:
                raise Failure("no-months") from exc

        try:
            annual.update(listing("senatran-list", year, fetch_year))
        except Failure as exc:
            # At the year boundary, January may have no annual page or no file yet.
            if year > int(end[:4]) and str(exc) in ("http-404", "no-months"):
                checks[-1].update(status="pending")
                continue
            raise
    return annual, inventory


def collect(
    cache, checks, today, current=None, month=None, *, offline=False, refresh=False
):
    annual, inventory = listings(cache, checks, today, month, offline)
    end, files = select(annual, inventory, today, current, month)
    try:
        before = previous_files(cache, files)
    except (KeyError, ValueError, TypeError, AttributeError) as exc:
        raise Failure("invalid-receipt", 2) from exc

    def load(item):
        key = item["month"], item["kind"]
        status = {"kind": key[1], "month": key[0]}
        try:
            data = acquire(
                cache, item, before.get(key), offline=offline, refresh=refresh
            )
            status.update(
                status="ok", **{k: data[k] for k in ("action", "bytes", "sha256")}
            )
            known = before.get(key)
            if known and known.get("sha256") != data["sha256"]:
                status["revision"] = "changed"
            return status, data
        except Exception as exc:  # noqa: BLE001 - the report names this file
            issue = failure(exc)
            status.update(status="error", reason=str(issue))
            return status, issue

    inputs, failures = [], []
    pool = ThreadPoolExecutor(max_workers=3)
    try:
        for status, result in pool.map(load, files):
            checks.append(status)
            (failures if isinstance(result, Failure) else inputs).append(result)
    finally:
        # A stopped run writes its receipt now, not after a download that hangs.
        pool.shutdown(wait=False, cancel_futures=True)
    if failures:
        raise min(failures, key=lambda e: e.exit)
    return {
        "version": 1,
        "month": end,
        "months": release.calendar(end, 13),
        "sources": inputs,
    }
