"""What a gap, a lost place or a small detail of a row must say, and nothing more."""

import copy
import errno
import hashlib
import io
import json
import signal
import subprocess
import sys
import tempfile
import time
import unittest
import zipfile
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import patch

from support import (
    HOME,
    READER,
    Case,
    changed,
    judge,
    needs_reader,
    pointed,
    september,
    shared,
)
from test_checks import CITY, MONTH, World, source, workbook
from test_replay import Replay

from market_audit import bundle, cli, measure, renavam, replay, synthetic
from market_audit import verify as verify_module
from market_audit import workbook as reading
from market_audit.compare import Comparison
from market_audit.edition import Edition, Sources
from market_audit.places import Geography, match
from market_audit.synthetic import Corpus
from market_audit.verify import Verifier, exchanged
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


class Usual(Case):
    """What looks like a finding and is not one."""

    def test_two_types_that_both_move_are_not_exchanged(self):
        self.assertEqual(list(exchanged([3000, 900], [905, 3010])), [(0, 1)])
        self.assertEqual(list(exchanged([3000, 900], [4000, 1200])), [])

    def test_a_break_without_a_similar_type_has_no_note(self):
        world = World()
        for month in synthetic.window(MONTH):
            world.revise(month, CITY, 0, 90_000 if month == MONTH else 40_000)
        self.verify(self.corpus("break", Corpus(world=world)))
        found = [r for r in self.rows() if r["class"] == "type-break"]
        self.assertEqual([(r["type"], r["note"]) for r in found], [("Automóvel", "")])

    def test_a_uf_can_have_more_than_its_cities_list(self):
        def more(places, _):
            for code in ("MT", "BR"):
                places[code]["models"]["top"][0]["count"] += 5

        self.assertEqual(rows(judge(more), "larger-than-parent"), [])

    def test_a_gap_of_a_neighbour_does_not_hide_a_jump(self):
        """Only the total of a UF depends on which places it has."""

        def change(places, _):
            places[OTHER]["history"]["2026-05"] = None
            places[CITY]["history"]["2026-05"] *= 9

        found = rows(judge(change), "total-break")
        self.assertIn((CITY, "2026-05"), {(r["code"], r["month"]) for r in found})

    def test_a_spelling_of_a_place_in_the_original_rows(self):
        world = World()
        world.names[CITY] = "SORISO"
        folder = pointed(self.root / "spelling", Corpus(world=world), Corpus())
        self.assertEqual(self.verify(folder, "--deep"), 0, self.stdout)
        titles = {t["title"] for t in self.report()["tables"]}
        self.assertIn("Labels that are not the IBGE name", titles)
        self.assertEqual(self.verify(shared()), 0)
        titles = {t["title"] for t in self.report()["tables"]}
        self.assertNotIn("Labels that are not the IBGE name", titles)

    def test_two_unusual_spellings_of_two_ufs_are_not_exchanged(self):
        """The UF of the row already tells them apart."""
        geography = Geography(shared() / "ibge.json")
        far = next(c for c, uf in geography.uf.items() if len(c) == 7 and uf != "MT")
        lines = [("MT", geography.name[far] + "X", 1)]
        lines += [(geography.uf[far], "SORRISOX", 2)]
        found = match(lines, geography, {CITY: 1, far: 2}, int)
        self.assertEqual(set(found.spellings), {CITY, far})
        self.assertEqual(found.crossed(), [])


class Details(Case):
    def test_a_wrong_fuel_count_that_is_not_the_plated_fleet(self):
        def wrong(places, _):
            for code in (CITY, "MT", "BR"):
                places[code]["modelTotal"] += 1

        report = judge(wrong, sources=True)
        found = {r["class"] for r in report.rows if r["check"] == "fuel-total"}
        self.assertIn("count-mismatch", found)
        self.assertNotIn("denominator-swapped", found)

    def test_a_wrong_variation_shows_the_published_value(self):
        report = judge(lambda p, m: p[CITY]["monthly"].update(delta=12345))
        row = next(r for r in rows(report, "variation-differs"))
        history = Edition(shared() / "edition").places[CITY]["history"]
        right = history[MONTH] - history["2026-09"]
        self.assertEqual(
            (row["type"], row["expected"], row["observed"]), ("monthly", right, 12345)
        )

    def test_a_base_without_one_type_has_no_sum(self):
        report = judge(lambda p, m: p[CITY]["types"][0].pop("previous"))
        row = next(
            r for r in rows(report, "base-types-differ-from-total") if r["code"] == CITY
        )
        self.assertIsNone(row["observed"])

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
        second = world.state_rows(MONTH)
        at = next(i for i, r in enumerate(second) if str(r[0]).startswith("Tabela 2"))
        second[at] = ["Tabela 2 - Outras palavras - OUT/2026"]
        corpus = Corpus()
        corpus.files[MONTH, "state"] = workbook(second)
        self.verify(pointed(self.root / "second", corpus, Corpus()))
        found = {r["source"] for r in self.rows() if r["class"] == "title-changed"}
        self.assertEqual(found, {"state"})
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

    def test_a_published_month_without_a_source_does_not_stop_it(self):
        def gone(_, manifest):
            manifest["sources"].remove(source(manifest, "city", "2026-05"))

        view = self.compared(gone, september() / "sources", shared() / "sources")
        found = [r for r in rows(view.report, "types-not-comparable")]
        self.assertIn(
            ("2026-05", "no-source"), {(r["month"], r["note"]) for r in found}
        )
        self.assertEqual(view.report.scope["sources"], "available")
        scope = self.compared(lambda p, m: None).report.scope
        self.assertEqual(scope["sources"], "not given")

    def test_only_a_movement_is_a_line_of_the_types(self):
        report = self.compared(lambda p, m: None).report
        lines = [r for r in report.lists["movement.csv"][1] if r["type"]]
        self.assertTrue(lines)
        self.assertEqual([r for r in lines if r["movement"] == 0], [])
        table = next(
            t for t in report.tables if t["title"] == "National RENAVAM rankings"
        )
        for row in table["rows"]:
            if None not in row[2:4]:
                self.assertEqual(row[4], row[3] - row[2])

    def test_the_table_of_months_says_what_each_one_is(self):
        table = self.compared(lambda p, m: None).report.tables[0]
        self.assertEqual(table["title"], "Periods")
        found = {row[0]: (row[1], row[4]) for row in table["rows"]}
        months = synthetic.window(MONTH)
        self.assertEqual(
            found.pop(synthetic.window("2026-09")[0])[0], "left the window"
        )
        self.assertEqual(found.pop(MONTH)[0], "new")
        self.assertEqual(found, dict.fromkeys(months[:-1], ("compared", "equal")))

    def test_a_brand_that_leaves_the_list_of_a_city_has_no_size(self):
        """Its count outside the list is unknown, so it cannot be put in order."""
        gone = {}

        def left(places, _):
            top = places[CITY]["brands"]["top"]
            gone.update(top.pop())
            places[CITY]["brands"]["other"] += gone["count"]

        before = Edition(shared() / "edition")
        after = copy.deepcopy(before)
        left(after.places, after.manifest)
        view = Comparison(before, after, None, Geography(shared() / "ibge.json"))
        view.run()
        found = [r for r in rows(view.report, "count-revision") if r["code"] == CITY]
        self.assertEqual(
            [(r["type"], r["expected"], r["observed"]) for r in found],
            [(f"brands: {gone['name']}", gone["count"], None)],
        )
        self.assertEqual(view.revisions, [])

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

    # A busy computer can stop the helper right after it started the command.
    SLOW = (
        "import os, runpy, sys, time; real = os.posix_spawnp\n"
        "def slow(*args, **options):\n"
        "    pid = real(*args, **options); end = time.monotonic() + 1\n"
        "    while time.monotonic() < end: time.sleep(0.05)\n"
        "    return pid\n"
        "os.posix_spawnp = slow; del sys.argv[0]\n"
        "runpy.run_path(sys.argv[0], run_name='__main__')"
    )

    # Some hosts do not let one process read the counters of another.
    HIDDEN = (
        "import builtins, runpy, sys; real = open\n"
        "def hidden(name, *args, **options):\n"
        "    if str(name).endswith('/io'): raise PermissionError(13, 'hidden')\n"
        "    return real(name, *args, **options)\n"
        "builtins.open = hidden; del sys.argv[0]\n"
        "runpy.run_path(sys.argv[0], run_name='__main__')"
    )

    def start(self, *command, before=""):
        code = HOME / "market_audit/measure.py"
        ends = (self.root / "out", self.root / "err")
        first = ("-c", before) if before else ()
        # A job in the background starts with this signal ignored, and a new
        # process inherits that. With a handler here, the helper has the default.
        old = signal.signal(signal.SIGINT, signal.default_int_handler)
        self.addCleanup(signal.signal, signal.SIGINT, old)
        return subprocess.Popen(
            [sys.executable, *first, code, "60", *ends, *command],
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

    def test_the_helper_can_measure_when_only_its_own_counters_are_visible(self):
        private = self.HIDDEN.replace(
            "if str(name).endswith('/io')",
            "if str(name).endswith('/io') and name != '/proc/self/io'",
        )
        data = self.root / "input"
        data.write_bytes(b"x" * 70_000)
        # Exercise read and write explicitly. A file copy utility can transfer
        # the contents without issuing those system calls on the runner.
        copy = (
            "import os, sys; fd = os.open(sys.argv[1], os.O_RDONLY); "
            "os.write(1, os.read(fd, 70000)); os.close(fd)"
        )
        with self.start(
            sys.executable, "-ISB", "-c", copy, data, before=private
        ) as run:
            found = json.loads(run.stdout.read())
        self.assertEqual((run.returncode, found["exit"]), (0, 0))
        self.assertEqual((self.root / "out").read_bytes(), data.read_bytes())
        self.assertEqual(found["bytesWritten"], 70_000)
        self.assertGreaterEqual(found["bytesRead"], 70_000)
        self.assertGreaterEqual(found["bytesFromDisk"], 0)

    def test_the_helpers_own_read_is_excluded_from_the_delta(self):
        samples = [
            ({}, 0),
            ({"rchar": 20, "wchar": 1, "read_bytes": 4}, 102),
            ({"rchar": 122, "wchar": 10, "read_bytes": 3}, 105),
        ]
        with patch.object(measure, "counters", side_effect=samples), patch("os.wait4"):
            _, found = measure.reap(42)
        self.assertEqual(found, {"rchar": 0, "wchar": 9})

    def test_a_counter_that_cannot_be_read_is_not_zero(self):
        with self.start("/bin/true", before=self.HIDDEN) as run:
            found = json.loads(run.stdout.read())
        self.assertEqual(found["exit"], 0)
        names = ("bytesRead", "bytesFromDisk", "bytesWritten")
        self.assertEqual([found[name] for name in names], [None] * 3)
        self.assertGreater(found["peakRssKiB"], 0)

    def test_an_interrupted_measurement_stops_the_command(self):
        for slow in (False, True):
            with self.subTest(slow=slow):
                self.setUp()
                self.interrupt(slow)

    def interrupt(self, slow):
        seen = self.root / "out"
        script = "echo $$; exec sleep 60"
        with self.start("/bin/sh", "-c", script, before=slow and self.SLOW) as run:
            while not seen.exists() or not seen.read_text():
                self.assertIsNone(run.poll())
                time.sleep(0.02)
            run.send_signal(signal.SIGINT)
            self.assertEqual(run.stdout.read(), "")
        self.assertNotEqual(run.returncode, 0)
        limit = time.monotonic() + 20
        while self.runs(int(seen.read_text())):
            self.assertLess(time.monotonic(), limit, "the command is still running")
            time.sleep(0.02)

    @staticmethod
    def runs(pid):
        try:
            return Path(f"/proc/{pid}/cmdline").read_bytes() != b""
        except OSError:  # It ended, perhaps between the two steps of the reading.
            return False

    def test_the_command_can_be_interrupted_too(self):
        """A blocked signal would pass from the helper to the command."""
        text = "SigBlk:\\t0000000000000000"
        with self.start("/bin/grep", "-c", "-P", text, "/proc/self/status") as run:
            self.assertEqual(json.loads(run.stdout.read())["exit"], 0)


class Books(unittest.TestCase):
    TYPES = tuple(verify_module.TYPES)

    def test_a_long_header_that_is_no_type(self):
        for label in ("Hovercraft anfibio", "Automóvel de luxo"):
            with self.subTest(label), self.assertRaises(Unreadable) as seen:
                reading.Columns({0: "TOTAL", 1: label}, self.TYPES, ())
            self.assertEqual(str(seen.exception), "header")

    def test_a_header_cut_at_the_same_letters_of_two_types(self):
        header = {0: "TOTAL", 1: "Caminhone"}
        types = ("Caminhonete", "Caminhoneta")
        with self.assertRaises(Unreadable) as seen:
            reading.Columns(header | {2: "Caminhoneta"}, types, ())
        self.assertEqual(str(seen.exception), "header")

    def test_a_workbook_without_a_table_of_texts(self):
        with zipfile.ZipFile(io.BytesIO(workbook([[7]]))) as book:
            parts = [(n, book.read(n)) for n in book.namelist()]
        parts = [(n, b) for n, b in parts if n != "xl/sharedStrings.xml"]
        self.assertEqual(list(reading.rows(synthetic.archive(parts))), [{0: "7"}])

    def test_a_cell_with_only_spaces_is_an_empty_cell(self):
        self.assertEqual(
            list(reading.rows(workbook([["a", " "], [" "], [7]]))), [{0: "a"}, {0: "7"}]
        )


class Rows(unittest.TestCase):
    HEAD = b"UF;MUNICIPIO;MARCAMODELO;ANOFABRICACAOVEICULOCRV;QTDVEICULOS\n"

    def test_a_file_with_only_a_header_has_no_group(self):
        self.assertEqual(list(renavam._groups(io.BytesIO(self.HEAD))), [])

    def test_a_header_without_a_delimiter(self):
        with self.assertRaises(Unreadable) as seen:
            renavam._header(self.HEAD.replace(b";", b" "))
        self.assertEqual(str(seen.exception), "header")

    def test_a_line_without_an_end_is_refused_early(self):
        """The rest of the file must not be kept in memory first."""
        with patch.object(renavam, "CHUNK", 5000):
            stream = io.BytesIO(self.HEAD + b"A" * 1_000_000)
            with self.assertRaises(Unreadable) as seen:
                list(renavam._groups(stream))
        self.assertEqual(str(seen.exception), "line")
        self.assertLess(stream.tell(), 10_000)


class Kept(unittest.TestCase):
    def test_a_failed_write_keeps_an_empty_folder_that_existed(self):
        with tempfile.TemporaryDirectory() as name:
            folder = Path(name) / "report"
            for exists in (False, True):
                if exists:
                    folder.mkdir()
                with (
                    self.subTest(exists),
                    patch.object(bundle, "write", side_effect=OSError(28, "full")),
                    self.assertRaises(replay.Problem) as seen,
                ):
                    bundle.publish(folder, {"report.json": b"{}"}, {})
                self.assertEqual(seen.exception.data["class"], "no-space")
                self.assertEqual(folder.exists(), exists)
            with (
                patch.object(bundle, "write", side_effect=KeyboardInterrupt),
                self.assertRaises(KeyboardInterrupt),
            ):
                bundle.publish(folder, {"report.json": b"{}"}, {})
            self.assertTrue(folder.exists())


class Words(Case):
    """What a person reads when little or nothing is wrong."""

    def test_an_error_of_the_disk_is_not_always_a_full_disk(self):
        args = ("verify", "--edition", shared() / "edition", "--edition-only")
        for number, name in (
            (errno.EACCES, "system"),
            (errno.ENOSPC, "no-space"),
            (errno.EDQUOT, "no-space"),
        ):
            with patch.object(cli, "execute", side_effect=OSError(number, "x")):
                self.assertEqual(self.call(*args, "--output", self.out), 2)
            self.assertEqual(json.loads(self.stderr)["class"], name)

    def test_only_a_lost_interruption_is_silent(self):
        for kind, times in ((KeyboardInterrupt, 0), (ValueError, 1)):
            lost = SimpleNamespace(exc_type=kind)
            with patch.object(cli.sys, "__unraisablehook__") as shown:
                cli.dropped(lost)
            self.assertEqual(shown.call_count, times, kind)

    def test_a_wrong_command_line_without_a_known_option(self):
        args = ("--edition", self.root, "--edition-only", "--output", self.out)
        self.assertEqual(self.call("verify", *args, "surplus"), 2)
        self.assertNotIn("option", json.loads(self.stderr))

    def test_a_short_report_leaves_nothing_out(self):
        folder = changed(self.root / "wrong", lambda p, m: p[CITY].update(uf="SP"))
        args = ("verify", "--edition", folder / "edition", "--edition-only")
        args += ("--geography", folder / "ibge.json", "--output", self.out)
        self.assertEqual(self.call(*args), 1, self.stderr)
        self.assertEqual(len(self.rows()), 1)
        text = (self.out / "latest/report.md").read_text()
        self.assertNotIn(" of 1 rows", text)
        self.assertNotIn("the worst status first", text)
        self.assertEqual(self.verify(shared()), 0)
        text = (self.out / "latest/report.md").read_text()
        self.assertTrue(text.endswith("## Differences\n\nNone.\n"), text[-200:])
        checks = self.report()["checks"]
        self.assertEqual([c["id"] for c in checks if c.get("note") == ""], [])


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

    def test_a_reader_that_dies_and_one_that_fails(self):
        for body, label, ended in (
            ("os.kill(os.getpid(), 9)\n", "reader-killed", "stopped"),
            ("sys.exit(7)\n", "reader-failed", "failed"),
        ):
            with self.subTest(label):
                self.setUp()
                self.assertEqual(self.replay(shared(), reader=self.stub(body)), 3)
                self.assertEqual(self.classes(), {label})
                self.assertEqual(self.report()["verdict"], "incomplete")
                self.assertEqual(self.report()["tables"][0]["rows"][0][1], ended)

    def test_only_one_output_is_kept_during_the_runs(self):
        """An output has some 8 MB, and nobody limits the number of runs."""
        seen = self.root / "seen"
        reader = self.stub(
            f"""
            with open({str(seen)!r}, "a") as handle:
                print(len(list(output.parent.parent.glob("*/output"))), file=handle)
            output.mkdir()
            for name in ("fleet.json", "models.json"):
                (output / name).write_text("{{}}")
            """
        )
        self.replay(shared(), reader=reader)
        self.assertEqual(seen.read_text().split(), ["0", "1", "1"])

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
