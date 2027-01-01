"""Shared folders and one cached synthetic corpus for the tests."""

import atexit
import copy
import gzip
import hashlib
import io
import json
import os
import re
import shutil
import subprocess
import sys
import tempfile
import unittest
from contextlib import redirect_stderr, redirect_stdout
from functools import cache, wraps
from pathlib import Path

HOME = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(HOME))

from market_audit import cases, cli, synthetic
from market_audit.edition import Edition, Sources
from market_audit.places import Geography
from market_audit.report import Report
from market_audit.verify import verify


def documented():
    """The statuses that the tables of README.md allow for each class."""
    text = (HOME / "README.md").read_text(encoding="utf-8")
    found = {}
    for title, status in (
        ("| Class | Condition |", "review"),
        ("| Class of `compare` |", "review"),
        ("| Class | What is missing |", "unverified"),
    ):
        for line in text.split(title)[1].split("\n\n")[0].splitlines():
            if line.startswith("| `"):
                for label in re.findall("`([a-z-]+)`", line.split("|")[1]):
                    found[label] = {status}
    # The text of these rows gives them another status.
    found["name-style"] = {"review", "info"}
    found["address-moved"] = found["spelling-only"] = {"info"}
    found["not-comparable"] = found["types-not-comparable"] = {"unverified"}
    return found


DOCUMENTED = documented()


def checked(row):
    """A question, missing evidence and a proven difference are three things.

    Two of them end with exit 3, so a test that reads only the exit cannot tell
    them apart. Here every row of every test keeps its documented status.
    """

    @wraps(row)
    def same(report, *given, **fields):
        row(report, *given, **fields)
        label, status = (report.rows[-1][name] for name in ("class", "status"))
        if status not in DOCUMENTED.get(label, {status}):
            raise AssertionError(f"{label} is {status} in a report")

    return same


Report.row = checked(Report.row)

READER = os.environ.get("MARKET_READER")
needs_reader = unittest.skipUnless(
    READER, "set MARKET_READER to the release build of prepare_market"
)


# The tests of the group of defects do not depend on the defects that exist today.
INVENTED = cases.Defect(
    "invented",
    "A behaviour that no document asks for",
    cases.corpus,
    now="accepted",
    wanted="refused",
    rule="None",
    impact="None.",
    priority="P3",
    fix="fleet.rs, `prepare`: nothing to correct.",
)


def _namespaces():
    try:
        done = subprocess.run(
            ["unshare", "-Urm", "true"], capture_output=True, timeout=20, check=False
        )
    except OSError:
        return False
    return done.returncode == 0


needs_namespaces = unittest.skipUnless(_namespaces(), "no user namespaces here")


@cache
def shared():
    """A coherent October edition with its sources, built once and never edited."""
    folder = Path(tempfile.mkdtemp(prefix="market-audit-"))
    atexit.register(shutil.rmtree, folder, True)
    return build(folder, synthetic.Corpus())


@cache
def september():
    """The edition of the month before, over the same world."""
    folder = Path(tempfile.mkdtemp(prefix="market-audit-"))
    atexit.register(shutil.rmtree, folder, True)
    return build(folder, synthetic.Corpus("2026-09"))


def build(folder, corpus, **options):
    folder.mkdir(exist_ok=True)
    for name in ("sources", "edition"):
        (folder / name).mkdir()
    corpus.sources(folder / "sources")
    corpus.edition(folder / "edition", **options)
    synthetic.geography(folder)
    return folder


def changed(folder, mutate, base=None):
    """The shared edition with one change, published again. It has no sources."""
    base = base or shared()
    manifest = json.loads((base / "edition/manifest.json").read_bytes())
    raw = (base / "edition" / (manifest.pop("sha256") + ".json.gz")).read_bytes()
    data = json.loads(gzip.decompress(raw))
    del data["metadata"]
    mutate(data["places"], manifest)
    (folder / "edition").mkdir(parents=True)
    synthetic.importer("release").publish(folder / "edition", data, manifest)
    synthetic.geography(folder)
    return folder


def pointed(folder, corpus, truth, **options):
    """The edition of `truth` over other files, which the importer would refuse."""
    digests = {k: hashlib.sha256(raw).hexdigest() for k, raw in corpus.files.items()}

    def point(_, manifest):
        for item in manifest["sources"]:
            item["sha256"] = digests[item["month"], item["kind"]]

    for name in ("sources", "edition"):
        (folder / name).mkdir(parents=True)
    corpus.sources(folder / "sources")
    truth.edition(folder / "edition", mutate=point, **options)
    synthetic.geography(folder)
    return folder


@cache
def _read(folder):
    return Edition(folder / "edition"), Geography(folder / "ibge.json")


def judge(change=None, *, folder=None, sources=False, deep=False):
    """The report of `verify` after `change(places, manifest)` in memory."""
    folder = folder or shared()
    edition, geography = _read(folder)
    if change:
        edition = copy.deepcopy(edition)
        change(edition.places, edition.manifest)
        edition.sources = edition.manifest["sources"]
        edition.metadata = {k: v for k, v in edition.manifest.items() if k != "sha256"}
    files = Sources([folder / "sources"]) if sources else None
    report = verify(edition, files, geography, deep=deep)
    report.verdict = report.finish()[2]
    report.found = {(r["check"], r["class"], r["status"]) for r in report.rows}
    return report


def without(world, month, code):
    """Both workbooks of one month, coherent with each other, without one place."""
    kept = synthetic.World([c for c in world.codes if c != code])
    kept.counts = world.counts
    return {
        (month, "city"): synthetic.workbook(kept.city_rows(month)),
        (month, "state"): synthetic.workbook(kept.state_rows(month)),
    }


def snapshot(folder):
    """Every byte and modification time below a folder."""
    return {
        str(path.relative_to(folder)): (path.read_bytes(), path.stat().st_mtime_ns)
        for path in sorted(Path(folder).rglob("*"))
        if path.is_file()
    }


class Case(unittest.TestCase):
    def setUp(self):
        self.root = Path(tempfile.mkdtemp(prefix="market-audit-"))
        self.addCleanup(shutil.rmtree, self.root, True)
        self.out = self.root / "report"

    def corpus(self, name, corpus, **options):
        return build(self.root / name, corpus, **options)

    def call(self, *args):
        """Run the command line in this process."""
        out, err = io.StringIO(), io.StringIO()
        with redirect_stdout(out), redirect_stderr(err):
            try:
                code = cli.main([str(a) for a in args])
            except SystemExit as exc:
                code = exc.code
        self.stdout, self.stderr = out.getvalue(), err.getvalue()
        return code

    def verify(self, folder, *extra, sources=True, edition=None):
        args = ["verify", "--edition", edition or folder / "edition"]
        args += ["--sources", folder / "sources"] if sources else ["--edition-only"]
        args += ["--geography", folder / "ibge.json", "--output", self.out, *extra]
        return self.call(*args)

    def compare(self, before, after, *extra, sources=True):
        args = ["compare", "--before", before / "edition", "--after", after / "edition"]
        if sources:
            for folder in {before, after}:
                args += ["--sources", folder / "sources"]
        args += ["--geography", after / "ibge.json", "--output", self.out, *extra]
        return self.call(*args)

    def report(self):
        return json.loads((self.out / "latest/report.json").read_bytes())

    def checks(self):
        return {c["id"]: c for c in self.report()["checks"]}

    def rows(self):
        import csv

        with (self.out / "latest/divergences.csv").open(encoding="utf-8") as handle:
            return list(csv.DictReader(handle))

    def classes(self):
        return {row["class"] for row in self.rows()}

    def assert_failed(self, check, status="divergence"):
        self.assertEqual(self.checks()[check]["status"], status, self.checks()[check])
