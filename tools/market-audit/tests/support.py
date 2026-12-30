"""Shared folders and one cached synthetic corpus for the tests."""

import atexit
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


def build(folder, corpus, **options):
    folder.mkdir(exist_ok=True)
    for name in ("sources", "edition"):
        (folder / name).mkdir()
    corpus.sources(folder / "sources")
    corpus.edition(folder / "edition", **options)
    synthetic.geography(folder)
    return folder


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
