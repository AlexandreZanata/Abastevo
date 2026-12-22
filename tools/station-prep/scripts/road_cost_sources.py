#!/usr/bin/env python3
"""Fetch the public sources of docs/product/road-costs.md into a new directory.

This is a local, bounded acquisition step, not a production service. Every
address is reviewed in road_cost_sources.json; a source that moved, grew past its
bound or answers another kind of file stops the run.

Usage: python3 -I road_cost_sources.py NEW_RAW_DIR

Then review run.json (act in force, dates, map edition) by hand and run
extract_road_network and prepare_road_costs.
"""
import concurrent.futures
import hashlib
import json
from pathlib import Path
import re
import subprocess
import sys
import urllib.error
import urllib.parse
import urllib.request

TABLE = Path(__file__).resolve().with_suffix(".json")
HOSTS = {
    "anttlegis.antt.gov.br",
    "dados.antt.gov.br",
    "dadosabertos.aneel.gov.br",
    "raw.githubusercontent.com",
    "servicodados.ibge.gov.br",
    "www.gov.br",
}
AGENT = "Mozilla/5.0 (compatible; open-data-research/1.0)"
WORKERS = 4


class SourceError(Exception):
    """Safe operator message without source bodies."""


class ReviewedRedirects(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        check_address(newurl)
        return super().redirect_request(req, fp, code, msg, headers, newurl)


def check_address(url):
    parsed = urllib.parse.urlsplit(url)
    if parsed.scheme != "https" or parsed.hostname not in HOSTS or parsed.username or parsed.port:
        raise SourceError(f"address outside the reviewed hosts: {parsed.hostname}")


def load_table(path=TABLE):
    table = json.loads(path.read_text(encoding="utf-8"))
    names = set()
    for row in table["sources"]:
        check_address(row["url"])
        name = row["file"]
        if name in names or not re.fullmatch(r"(tariffs/)?[A-Za-z0-9_-]+\.(csv|json|geojson|html|pdf)", name):
            raise SourceError(f"invalid file name in the table: {name}")
        if not 0 < row["max_bytes"] <= 16 << 20:
            raise SourceError(f"{name} has no reviewed size limit")
        names.add(name)
    return table["sources"]


def fetch(url, opener=None):
    request = urllib.request.Request(url, headers={"User-Agent": AGENT})
    opener = opener or urllib.request.build_opener(ReviewedRedirects()).open
    try:
        return opener(request, timeout=90)
    except urllib.error.HTTPError as error:
        raise SourceError(f"HTTP status {error.code}") from None
    except (urllib.error.URLError, OSError):
        raise SourceError("transport failed") from None


def check_body(name, body, contains):
    if name.endswith(".pdf"):
        if not body.startswith(b"%PDF-"):
            raise SourceError("not a PDF")
        return
    if name.endswith(("json",)):
        try:
            json.loads(body)
        except ValueError:
            raise SourceError("not JSON") from None
    if contains.encode() not in body and contains.encode("latin-1") not in body:
        raise SourceError("the expected content is missing")


def acquire(row, directory, opener=None):
    """Write one source, or raise; a refused body never reaches the disk."""
    name = row["file"]
    try:
        with fetch(row["url"], opener) as response:
            body = response.read(row["max_bytes"] + 1)
        if len(body) > row["max_bytes"]:
            raise SourceError("larger than the reviewed limit")
        check_body(name, body, row.get("contains", ""))
    except SourceError as error:
        raise SourceError(f"{name}: {error}") from None
    target = directory / name
    target.parent.mkdir(exist_ok=True)
    target.write_bytes(body)
    return name, len(body), hashlib.sha256(body).hexdigest()


def concessions(page):
    """The concession list ANTT embeds as a JavaScript value in its map page."""
    found = re.search(r"\b(?:const|var|let)\s+CONC\s*=\s*", page)
    if not found:
        raise SourceError("antt_map.html: the concession list is missing")
    try:
        value, _ = json.JSONDecoder().raw_decode(page[found.end() :])
    except ValueError:
        raise SourceError("antt_map.html: the concession list is not JSON") from None
    if not isinstance(value, list) or not value:
        raise SourceError("antt_map.html: the concession list is empty")
    return value


def main(arguments):
    if len(arguments) != 1:
        raise SourceError("usage: road_cost_sources.py NEW_RAW_DIR")
    directory = Path(arguments[0])
    rows = load_table()
    directory.mkdir()
    with concurrent.futures.ThreadPoolExecutor(WORKERS) as pool:
        for name, size, digest in pool.map(lambda row: acquire(row, directory), rows):
            print(f"{digest[:16]} {size:>9} {name}")
    page = (directory / "antt_map.html").read_text(encoding="utf-8", errors="replace")
    (directory / "antt_concessions.json").write_text(
        json.dumps(concessions(page), ensure_ascii=False, indent=1), encoding="utf-8"
    )
    # The fuel-economy table is a PDF; its layout text is what the parser reads.
    subprocess.run(
        ["pdftotext", "-layout", str(directory / "pbev.pdf"), str(directory / "pbev_2026.txt")], check=True, timeout=120
    )


if __name__ == "__main__":
    try:
        main(sys.argv[1:])
    except SourceError as error:
        sys.exit(f"road-cost sources: {error}")
