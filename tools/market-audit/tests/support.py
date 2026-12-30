"""Shared folders and one cached synthetic corpus for the tests."""

import atexit
import copy
import gzip
import hashlib
import io
import json
import os
import shutil
import subprocess
import sys
import tempfile
import unittest
from contextlib import redirect_stderr, redirect_stdout
from functools import cache
from pathlib import Path

HOME = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(HOME))

from market_audit import cli, synthetic
from market_audit.edition import Edition, Sources
from market_audit.places import Geography
from market_audit.verify import verify

READER = os.environ.get("MARKET_READER")
needs_reader = unittest.skipUnless(
    READER, "set MARKET_READER to the release build of prepare_market"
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
