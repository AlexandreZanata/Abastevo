"""What a gap, a lost place or a small detail of a row must say, and nothing more."""

import copy
import hashlib
import io
import json
import signal
import subprocess
import sys
import time
import unittest
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import patch

from support import HOME, READER, Case, judge, needs_reader, pointed, september, shared
from test_checks import CITY, MONTH, World, source, workbook
from test_replay import Replay

from market_audit import renavam, replay
from market_audit import verify as verify_module
from market_audit.compare import Comparison
from market_audit.edition import Edition, Sources
from market_audit.places import Geography
from market_audit.synthetic import Corpus
from market_audit.verify import Verifier
from market_audit.workbook import Unreadable

OTHER = "5107909"


def rows(report, label):
    return [r for r in report.rows if r["class"] == label]


class Series(unittest.TestCase):
    def repeat(self, places, months=("2026-02", "2026-03")):
        """Every municipality of a month equals the month before. No UF does."""
        for code, place in places.items():
            if len(code) == 7:
                place["history"][months[1]] = place["history"][months[0]]

    def test_a_repeated_month_depends_only_on_the_municipalities(self):
        def one_unknown(places, _):
            self.repeat(places)
            places[CITY]["history"]["2026-02"] = None

        for change in (lambda p, m: self.repeat(p), one_unknown):
            found = rows(judge(change), "repeated-month")
            self.assertEqual([r["month"] for r in found], ["2026-03"])

    def test_an_absent_month_is_one_row_and_not_one_for_each_place(self):
        def gap(places, manifest):
            for place in places.values():
                place["history"]["2026-03"] = None
            manifest["sources"] = [
                s for s in manifest["sources"] if s["month"] != "2026-03"
            ]

        report = judge(gap)
        self.assertEqual(report.verdict, "review")
        self.assertEqual({r["class"] for r in report.rows}, {"missing-month"})
        self.assertEqual(len(report.rows), 1)

    def test_only_a_municipality_is_a_place_without_observation(self):
        def change(places, _):
            for code in (CITY, "RO"):
                places[code]["history"]["2026-04"] = None

        found = rows(judge(change), "place-without-observation")
        self.assertEqual([r["code"] for r in found], [CITY])

    def test_the_figures_count_municipalities(self):
        """One city falls so much that its UF falls too."""

        def fall(places, _):
            for code in (CITY, "MT"):
                places[code]["total"] = 1
                places[code]["history"][MONTH] = 1
            for code in (OTHER, "RO"):
                places[code]["history"]["2026-05"] = None

        figures = judge(fall).figures
        self.assertEqual(figures["placesWithSmallerFleet"], 1)
        self.assertEqual(figures["placesWithoutObservation"], {"2026-05": 1})


class Lost(Case):
    def test_an_edition_without_a_uf_is_judged_to_the_end(self):
        for sources in (False, True):
            report = judge(lambda p, m: p.pop("MT"), sources=sources, deep=sources)
            self.assertEqual(report.verdict, "divergence")
            self.assertEqual([r["code"] for r in rows(report, "place-missing")], ["MT"])
            self.assertIn("ranking-hierarchy", report.checks)
            self.assertIn("areas", report.figures)

    def test_a_lost_municipality_is_named_once(self):
        report = judge(lambda p, m: p.pop(CITY), sources=True)
        self.assertEqual([r["code"] for r in rows(report, "place-missing")], [CITY])
        self.assertEqual(rows(report, "lost-observation"), [])


class Details(Case):
    def test_a_wrong_variation_shows_the_published_value(self):
        report = judge(lambda p, m: p[CITY]["monthly"].update(delta=12345))
        row = next(r for r in rows(report, "variation-differs"))
        self.assertEqual((row["type"], row["observed"]), ("monthly", 12345))

    def test_the_unknown_part_has_two_limits(self):
        """A name without a slash can be a bare brand, so the range is not a point."""
        folder = shared()
        for published, bound in ((3, 5), (9, 7), (5, None), (7, None)):
            edition = copy.deepcopy(Edition(folder / "edition"))
            view = Verifier(edition, None, Geography(folder / "ibge.json"))
            view.types = list(verify_module.TYPES)
            view.sources = SimpleNamespace(path=lambda s: (folder / "ibge.json", ""))
            for place in view.places.values():
                place["models"] = {"top": [], "other": 0, "unknown": published}
            data = SimpleNamespace(
                rows=0,
                total=0,
                unplaced={},
                found=verify_module.match([], view.geography, {}, int),
                listed={code: {} for code in view.places},
                unknown={code: (5, 7) for code in view.places},
                omitted=dict.fromkeys(view.places, 0),
            )
            with patch.object(renavam, "read", return_value=data):
                view.raw(folder / "ibge.json")
            found = {r["expected"] for r in rows(view.report, "unknown-out-of-range")}
            self.assertEqual(found, {bound} - {None}, published)

    def test_a_title_names_its_own_file(self):
        world = World()
        titles = {
            "city": world.city_rows(MONTH, title="Frota por Município - SETEMBRO/2026"),
            "state": world.state_rows(MONTH, title="Frota por UF - SET/2026"),
        }
        for kind, lines in titles.items():
            with self.subTest(kind):
                self.setUp()
                corpus = Corpus()
                corpus.files[MONTH, kind] = workbook(lines)
                folder = pointed(self.root / "title", corpus, Corpus())
                self.assertEqual(self.verify(folder), 1)
                for label in ("other-period", "title-changed"):
                    found = {r["source"] for r in self.rows() if r["class"] == label}
                    self.assertEqual(found, {kind}, label)

    def test_the_table_of_months_names_both_files(self):
        self.assertEqual(self.verify(shared()), 0)
        table = next(t for t in self.report()["tables"] if t["title"] == "Months")
        manifest = json.loads((shared() / "edition/manifest.json").read_bytes())
        for row in table["rows"]:
            wanted = [
                source(manifest, k, row[0])["sha256"][:12] for k in ("city", "state")
            ]
            self.assertEqual(row[-2:], wanted)


class Compared(Case):
    def compared(self, change, *folders):
        """`compare` in memory, after a change of the later edition."""
        before = Edition(september() / "edition")
        after = copy.deepcopy(Edition(shared() / "edition"))
        change(after.places, after.manifest)
        after.metadata = {k: v for k, v in after.manifest.items() if k != "sha256"}
        after.sources = after.manifest["sources"]
        files = Sources(folders) if folders else None
        view = Comparison(before, after, files, Geography(shared() / "ibge.json"))
        view.run()
        return view

    def test_a_place_without_a_count_has_no_types_to_compare(self):
        view = self.compared(
            lambda p, m: p[CITY]["history"].update({"2025-10": None}),
            *(september() / "sources", shared() / "sources"),
        )
        self.assertEqual(
            [r["code"] for r in rows(view.report, "coverage-lost")], [CITY]
        )
        self.assertEqual(rows(view.report, "types-not-comparable"), [])

    def test_the_distance_between_the_bases_is_of_a_uf_or_brazil(self):
        def far(places, _):
            for code in (CITY, "MT", "BR"):
                places[code]["modelTotal"] += 100_000

        found = rows(self.compared(far).report, "bases-relation-changed")
        self.assertEqual({r["code"] for r in found}, {"MT", "BR"})

    def test_the_reason_is_of_the_file_that_nobody_has(self):
        """Only the earlier file is absent. The note is a word and never a table."""

        def replaced(places, manifest):
            source(manifest, "city", "2026-05")["sha256"] = other

        world = World()
        raw = workbook(world.city_rows("2026-05"), tab="Outra")
        folder = self.root / "later"
        folder.mkdir()
        other = hashlib.sha256(raw).hexdigest()
        (folder / f"{other}.xlsx").write_bytes(raw)
        manifest = json.loads((shared() / "edition/manifest.json").read_bytes())
        state = source(manifest, "state", "2026-05")["sha256"] + ".xlsx"
        (folder / state).write_bytes((shared() / "sources" / state).read_bytes())
        view = self.compared(replaced, folder)
        found = [
            r
            for r in rows(view.report, "types-not-comparable")
            if r["check"] == "types"
        ]
        self.assertEqual(
            [(r["month"], r["note"]) for r in found], [("2026-05", "source-missing")]
        )

    def test_a_lost_month_counts_as_one_question(self):
        """The other months have one for each place. This one has only Brazil."""

        def lost(places, _):
            for place in places.values():
                place["history"]["2026-05"] = None

        whole = self.compared(lambda p, m: None).report.checks["history"]
        view = self.compared(lost)
        self.assertEqual([r["code"] for r in rows(view.report, "month-lost")], ["BR"])
        self.assertEqual(
            view.report.checks["history"]["examined"],
            whole["examined"] - len(view.shared) + 1,
        )

    def test_types_of_the_earlier_edition_need_the_same_total(self):
        """Equal files, no copy of them, and one total that is not the same."""

        def moved(places, _):
            for code in (CITY, "MT", "BR"):
                places[code]["history"]["2026-09"] += 1

        view = self.compared(moved)
        found = view.basis("2026-09")
        self.assertNotIn(CITY, found)
        self.assertIn(OTHER, found)


class Measure(Case):
    """The small process that runs a reader and measures it."""

    def start(self, *command):
        code = HOME / "market_audit/measure.py"
        ends = (self.root / "out", self.root / "err")
        return subprocess.Popen(
            [sys.executable, code, "60", *ends, *command],
            stdin=subprocess.PIPE,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            text=True,
        )

    def test_bytes_written_are_measured(self):
        with self.start("/bin/sh", "-c", f"printf %70000d 1 > {self.root}/file") as run:
            found = json.loads(run.stdout.read())  # Its input stays open until here.
        self.assertEqual((run.returncode, found["exit"]), (0, 0))
        self.assertEqual((self.root / "file").stat().st_size, 70_000)
        self.assertGreaterEqual(found["bytesFromDisk"], 0)
        self.assertGreaterEqual(found["bytesWritten"], 70_000)
        self.assertLess(found["bytesWritten"], 80_000)

    def test_an_interrupted_measurement_gives_no_result(self):
        with self.start("/bin/sh", "-c", "echo $$; exec sleep 60") as run:
            limit = time.monotonic() + 30
            while not (seen := self.root / "out").exists() or not seen.read_text():
                self.assertLess(time.monotonic(), limit)
                time.sleep(0.02)
            run.send_signal(signal.SIGINT)
            self.assertEqual(run.stdout.read(), "")
        self.assertNotEqual(run.returncode, 0)
        command = Path(f"/proc/{int(seen.read_text())}/cmdline")
        while command.exists() and command.read_bytes():
            self.assertLess(time.monotonic(), limit, "the command is still running")
            time.sleep(0.02)


class Rows(unittest.TestCase):
    def test_a_line_without_an_end_is_refused_early(self):
        """The rest of the file must not be kept in memory first."""
        head = b"UF;MUNICIPIO;MARCAMODELO;ANOFABRICACAOVEICULOCRV;QTDVEICULOS\n"
        with patch.object(renavam, "CHUNK", 5000):
            stream = io.BytesIO(head + b"A" * 1_000_000)
            with self.assertRaises(Unreadable) as seen:
                list(renavam._groups(stream))
        self.assertEqual(str(seen.exception), "line")
        self.assertLess(stream.tell(), 10_000)


class Reader(Replay):
    def examined(self):
        return {name: c["examined"] for name, c in self.checks().items()}

    def test_a_helper_that_fails_says_nothing_about_the_edition(self):
        (self.root / "inputs.json").write_text("{}")
        reader = replay.Reader(self.stub("sys.exit(0)\n"), isolated=False)
        with (
            patch.object(replay.sys, "executable", "/bin/false"),
            self.assertRaises(replay.Problem) as seen,
        ):
            reader.run(self.root / "inputs.json", self.root / "output", self.root)
        self.assertEqual(seen.exception.data["class"], "reader-not-started")

    def test_what_could_not_be_compared_is_still_counted(self):
        """A check with a row and no item would look as if nobody had asked."""
        reader = self.stub(
            """
            output.mkdir()
            for name in ("fleet.json", "models.json"):
                (output / name).write_text("{}")
            """
        )
        manifest = json.loads((shared() / "edition/manifest.json").read_bytes())
        inputs = self.root / "inputs.json"
        call = ("replay", "--reader", reader, "--inputs", inputs, "--output", self.out)
        data = {k: manifest[k] for k in ("month", "sources")}
        inputs.write_text(json.dumps(data))
        wanted = ("--expect-output", f"2025-01/fleet.json={'0' * 64}")
        once = (*wanted, "--runs", 1, "--warmup", 0)
        self.assertEqual(self.call(*call, "--sources", shared() / "sources", *once), 3)
        found = self.examined()
        self.assertEqual((found["same-output"], found["expected-output"]), (3, 1))
        (self.root / "empty").mkdir()
        self.assertEqual(self.call(*call, "--sources", self.root / "empty"), 3)
        self.assertEqual(self.examined()["reader-exit"], 1)

    def test_facts_of_the_host(self):
        texts = {
            "/proc/cpuinfo": "processor\t: 0\nmodel name\t: Some CPU\nflags\t: a\n",
            "/proc/meminfo": "MemTotal:  10 kB\nMemAvailable:  4 kB\n",
        }
        governor = self.root / "governor"
        with (
            patch.object(
                replay, "open", lambda name, **_: io.StringIO(texts[name]), create=True
            ),
            patch.object(replay, "Path", lambda _: governor),
        ):
            self.assertIsNone(replay.host()["governor"])
            governor.write_text("powersave\n")
            found = replay.host()
        self.assertEqual(
            [found[k] for k in ("cpu", "memoryKiB", "availableKiB", "governor")],
            ["Some CPU", 10, 4, "powersave"],
        )

    @needs_reader
    def test_an_edition_without_its_annual_base_is_reproduced(self):
        """The types have no earlier count, and the reader says the same."""
        corpus = Corpus()
        for kind in ("city", "state"):
            del corpus.files["2025-10", kind]
        folder = self.corpus("gap", corpus)
        self.assertEqual(self.replay(folder, reader=READER), 0, self.stderr)
        self.assertEqual(self.checks()["edition-agreement"]["status"], "pass")


if __name__ == "__main__":
    unittest.main()
