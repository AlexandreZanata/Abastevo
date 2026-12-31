"""What README promises about commands, reports, the matrix and comparisons."""

import copy
import errno
import hashlib
import json
import os
import subprocess
import sys
import textwrap
import unittest
from pathlib import Path
from unittest.mock import patch

from support import HOME, READER, Case, needs_reader, september, shared
from test_replay import Replay

from market_audit import admission, bundle, cases, cli, matrix, replay, workbook
from market_audit.compare import compare
from market_audit.edition import Edition
from market_audit.places import Geography
from market_audit.report import Problem, Report, relative, table
from market_audit.synthetic import Corpus, World, archive
from market_audit.synthetic import workbook as book

CITY, OTHER, MONTH = "5107925", "5107909", "2026-10"


class Command(Case):
    def refused(self, *args):
        self.assertEqual(self.call(*args), 2, self.stdout)
        return json.loads(self.stderr)["class"]

    def test_a_second_writer_does_not_wait(self):
        import fcntl
        from concurrent.futures import ThreadPoolExecutor

        self.out.mkdir()
        fd = os.open(self.out, os.O_DIRECTORY)
        fcntl.flock(fd, fcntl.LOCK_EX)
        with ThreadPoolExecutor(1) as pool:
            done = pool.submit(bundle.publish, self.out, {"report.json": b"a"}, {})
            try:
                problem = done.exception(timeout=5)
            finally:
                os.close(fd)
        self.assertEqual(problem.data["class"], "output-busy")

    def test_an_output_that_is_a_link(self):
        (self.root / "real").mkdir()
        self.out.symlink_to(self.root / "real")
        code = self.refused(
            "verify",
            "--edition",
            shared() / "edition",
            "--edition-only",
            "--output",
            self.out,
        )
        self.assertEqual(code, "output-not-a-folder")

    def test_deep_needs_the_sources(self):
        code = self.refused(
            "verify",
            "--edition",
            shared() / "edition",
            "--edition-only",
            "--deep",
            "--output",
            self.out,
        )
        self.assertEqual(code, "deep-needs-sources")

    def test_only_the_owner_reads_a_report(self):
        old = os.umask(0o022)
        self.addCleanup(os.umask, old)
        self.verify(shared(), sources=False)
        for path in (self.out / "latest/").iterdir():
            self.assertEqual(path.stat().st_mode & 0o077, 0, path.name)

    def test_an_unexpected_error_keeps_its_text_private(self):
        with patch.object(cli, "execute", side_effect=ValueError("/private/row;1")):
            self.assertEqual(self.verify(shared(), sources=False), 2)
        self.assertNotIn("private", self.stderr)
        self.assertEqual(json.loads(self.stderr)["class"], "internal")

    def test_every_command_runs_behind_the_guard(self):
        code = """
            import socket, sys
            sys.path.insert(0, sys.argv[1])
            from market_audit import cli
            cli.execute = lambda args: socket.getaddrinfo("example.invalid", 80)
            sys.exit(cli.main(["verify", "--edition", "x", "--edition-only", "--output", "y"]))
            """
        done = subprocess.run(
            [sys.executable, "-c", textwrap.dedent(code), HOME],
            capture_output=True,
            text=True,
            check=False,
        )
        self.assertEqual(json.loads(done.stderr)["class"], "network-attempt")

    def test_an_edition_whose_manifest_was_edited_is_not_compared(self):
        after = self.corpus("after", Corpus())
        path = after / "edition/manifest.json"
        manifest = json.loads(path.read_bytes())
        manifest["total"] += 1
        path.write_text(json.dumps(manifest))
        self.assertEqual(self.compare(shared(), after), 2)
        self.assertEqual(json.loads(self.stderr)["class"], "invalid-edition")

    def test_a_truncated_archive_with_a_right_digest(self):
        import gzip

        folder = self.corpus("cut", Corpus())
        path = folder / "edition/manifest.json"
        manifest = json.loads(path.read_bytes())
        old = folder / "edition" / (manifest["sha256"] + ".json.gz")
        # The deflate data is complete and its CRC and size are gone.
        raw = gzip.compress(gzip.decompress(old.read_bytes()))[:-8]
        manifest["sha256"] = hashlib.sha256(raw).hexdigest()
        old.with_name(manifest["sha256"] + ".json.gz").write_bytes(raw)
        path.write_text(json.dumps(manifest))
        self.assertEqual(self.verify(folder, sources=False), 2)
        self.assertEqual(json.loads(self.stderr)["class"], "invalid-archive")

    def test_a_manifest_above_the_limit(self):
        folder = self.corpus("large", Corpus())
        path = folder / "edition/manifest.json"
        path.write_bytes(path.read_bytes() + b" " * (256 << 10))
        self.assertEqual(self.verify(folder, sources=False), 2)

    def test_cli_argument_validators_and_fail_fast_checks(self):
        import argparse

        for fn, bad in (
            (cli.figure, "bad=1"),
            (cli.figure, "areas=abc"),
            (cli.output_digest, "2026-10/bad.json=" + "0" * 64),
            (cli.output_digest, "2026-10/fleet.json=short"),
        ):
            with self.assertRaises(argparse.ArgumentTypeError):
                fn(bad)
        for fn, bad in ((cli.positive, "0"), (cli.natural, "-1")):
            with self.assertRaises(ValueError):
                fn(bad)

        reader = self.root / "reader"
        reader.write_text("#!/bin/sh\nexit 0\n")
        reader.chmod(0o755)
        missing = self.root / "no-such-work"
        inputs = self.root / "inputs.json"
        manifest = json.loads((shared() / "edition/manifest.json").read_bytes())
        inputs.write_text(json.dumps({k: manifest[k] for k in ("month", "sources")}))
        for args in (
            ("matrix", "--reader", reader, "--work", missing, "--output", self.out),
            (
                "replay",
                "--reader",
                reader,
                "--inputs",
                inputs,
                "--sources",
                shared() / "sources",
                "--work",
                missing,
                "--output",
                self.out,
            ),
        ):
            self.assertEqual(self.refused(*args), "missing-folder")

        # Non-owned output stops each command before doing real work.
        self.out.mkdir()
        (self.out / "foreign.txt").write_text("keep")
        with patch.object(cli, "verify", side_effect=AssertionError("called")):
            self.assertEqual(
                self.refused(
                    "verify",
                    "--edition",
                    shared() / "edition",
                    "--edition-only",
                    "--output",
                    self.out,
                ),
                "output-not-owned",
            )
        with patch.object(cli, "compare", side_effect=AssertionError("called")):
            self.assertEqual(
                self.refused(
                    "compare",
                    "--before",
                    september() / "edition",
                    "--after",
                    shared() / "edition",
                    "--sources",
                    shared() / "sources",
                    "--output",
                    self.out,
                ),
                "output-not-owned",
            )
        with patch.object(cli.Battery, "run", side_effect=AssertionError("called")):
            self.assertEqual(
                self.refused(
                    "replay",
                    "--reader",
                    reader,
                    "--inputs",
                    inputs,
                    "--sources",
                    shared() / "sources",
                    "--output",
                    self.out,
                ),
                "output-not-owned",
            )
        with patch.object(cli.Bench, "run", side_effect=AssertionError("called")):
            self.assertEqual(
                self.refused(
                    "matrix",
                    "--reader",
                    reader,
                    "--output",
                    self.out,
                ),
                "output-not-owned",
            )

    def test_cli_matrix_groups_and_compare_sources_and_measurements_started(self):
        reader = self.root / "reader"
        reader.write_text("#!/bin/sh\nexit 0\n")
        reader.chmod(0o755)
        captured = {}

        def fake_run(self_bench, groups, only=()):
            captured["groups"] = list(groups)
            captured["only"] = list(only)
            r = Report("matrix", {})
            r.check("ok", 1)
            return r

        with patch.object(matrix.Bench, "run", fake_run):
            self.assertEqual(
                self.call("matrix", "--reader", reader, "--output", self.out), 0
            )
            self.assertNotIn("defects", captured["groups"])
            self.setUp()
            self.assertEqual(
                self.call(
                    "matrix",
                    "--reader",
                    reader,
                    "--case",
                    "control-grand-total",
                    "--output",
                    self.out,
                ),
                0,
            )
            self.assertEqual(captured["groups"], ["defects"])
            self.setUp()
            self.assertEqual(
                self.call(
                    "matrix",
                    "--reader",
                    reader,
                    "--case",
                    "no-such-case",
                    "--output",
                    self.out,
                ),
                2,
            )
            self.assertEqual(json.loads(self.stderr)["class"], "unknown-case")

        self.setUp()
        self.assertEqual(
            self.compare(september(), shared(), sources=True), 0, self.stderr
        )
        self.assertEqual(self.report()["scope"]["sources"], "available")

        self.setUp()
        inputs = self.root / "inputs.json"
        manifest = json.loads((shared() / "edition/manifest.json").read_bytes())
        inputs.write_text(json.dumps({k: manifest[k] for k in ("month", "sources")}))
        stub = self.root / "stub"
        stub.write_text(
            f"#!{sys.executable}\nimport pathlib, sys\n"
            "out = pathlib.Path(sys.argv[4]); out.mkdir()\n"
            "(out / 'fleet.json').write_text('{}')\n"
            "(out / 'models.json').write_text('{}')\n"
        )
        stub.chmod(0o755)
        self.assertEqual(
            self.call(
                "replay",
                "--reader",
                stub,
                "--inputs",
                inputs,
                "--sources",
                shared() / "sources",
                "--runs",
                "2",
                "--warmup",
                "0",
                "--output",
                self.out,
            ),
            0,
            self.stderr,
        )
        started = json.loads((self.out / "latest/run.json").read_bytes())["startedAt"]
        self.assertIn(started, (self.out / "latest/measurements.md").read_text())

    def test_bundle_publish_checks_ownership_before_and_under_lock(self):
        self.out.mkdir()
        (self.out / "notes.txt").write_text("mine")
        with (
            patch.object(bundle, "locked", side_effect=AssertionError("locked")),
            self.assertRaises(Problem) as seen,
        ):
            bundle.publish(self.out, {"report.json": b"a"}, {})
        self.assertEqual(seen.exception.data["class"], "output-not-owned")

        self.setUp()
        real_locked = bundle.locked
        from contextlib import contextmanager

        @contextmanager
        def tamper(path):
            with real_locked(path) as fd:
                (path / "other.txt").write_text("intruder")
                yield fd

        with (
            patch.object(bundle, "locked", tamper),
            self.assertRaises(Problem) as seen,
        ):
            bundle.publish(self.out, {"report.json": b"a"}, {})
        self.assertEqual(seen.exception.data["class"], "output-not-owned")


class Reports(Case):
    def test_a_check_that_examined_nothing_is_not_a_pass(self):
        report = Report("verify", {})
        report.check("city-history", 0)
        self.assertEqual(report.finish()[1:], (3, "incomplete"))

    def test_the_order_of_discovery_does_not_change_the_bytes(self):
        found = []
        for codes in ("abc", "cba"):
            report = Report("verify", {})
            report.figures = {k: 1 for k in codes}
            for code in codes:
                report.row("places", "place-missing", code=code)
            found.append(report.finish()[0])
        self.assertEqual(*found)

    def test_long_reports_say_what_they_leave_out(self):
        report = Report("verify", {})
        for i in range(21):
            report.row("places", "place-missing", code=str(i))
        self.assertIn(b"20 of 21 rows", report.finish()[0]["report.md"])

    def test_percent_of_the_older_count(self):
        self.assertEqual((relative(200, 300), relative(300, 200)), (50.0, -33.333333))

    def test_a_label_that_starts_with_a_tab(self):
        self.assertEqual(table(("a",), [{"a": "\t=1"}]), b"a\n'\t=1\n")

    def test_every_file_and_the_pointer_reach_the_disk_in_order(self):
        steps, real = [], os.fsync

        def fsync(fd):
            steps.append(
                (os.readlink(f"/proc/self/fd/{fd}"), (self.out / "latest").exists())
            )
            real(fd)

        with patch.object(os, "fsync", fsync):
            bundle.publish(self.out, {"report.json": b"a"}, {"run.json": b"b"})
        names = [Path(p).name for p, _ in steps]
        self.assertLessEqual({"report.json", "run.json"}, set(names))
        self.assertTrue(all(not live for p, live in steps if p.endswith(".json")))
        self.assertEqual(steps[-1], (str(self.out), True))

    def test_a_report_is_never_visible_half_written(self):
        real = os.replace

        def replace(a, b):
            if Path(b).parent.name == "runs":
                self.assertFalse(Path(b).exists())
                self.assertEqual(
                    {p.name for p in Path(a).iterdir()}, {"report.json", "run.json"}
                )
                self.moved = True
            real(a, b)

        self.moved = False
        with patch.object(os, "replace", replace):
            bundle.publish(self.out, {"report.json": b"a"}, {"run.json": b"b"})
        self.assertTrue(self.moved)

    def test_a_full_quota_is_no_space(self):
        with (
            patch.object(bundle, "write", side_effect=OSError(errno.EDQUOT, "x")),
            self.assertRaises(Problem) as seen,
        ):
            bundle.publish(self.out, {"report.json": b"a"}, {})
        self.assertEqual(seen.exception.data["class"], "no-space")

    def test_summary_info_note_cell_formatting_and_empty_table(self):
        from market_audit.report import cell

        self.assertEqual(cell(None), "—")
        self.assertEqual(cell(True), "yes")
        self.assertEqual(cell(False), "no")
        self.assertEqual(cell(12345), "12,345")
        self.assertEqual(cell({"a": 1, "b": 2}), "1 · 2")
        self.assertEqual(cell(["x", "y"]), "x, y")
        self.assertEqual(cell([]), "—")

        report = Report("verify", {})
        report.check("c", 1, note="kept note")
        report.row("c", "minor", "info")
        report.tables.append({"title": "Empty", "columns": ["A"], "rows": []})
        files, code, verdict = report.finish()
        self.assertEqual((code, verdict), (0, "pass"))
        data = json.loads(files["report.json"])
        self.assertEqual(data["checks"][0]["status"], "pass")
        self.assertEqual(data["checks"][0]["note"], "kept note")
        self.assertIn("## Empty\n\nNone.", files["report.md"].decode())


class Workbooks(unittest.TestCase):
    TYPES = ("A TYPE", "B TYPE")

    def city(self, *cells):
        head = ["UF", "MUNICIPIO", "TOTAL", *self.TYPES]
        return workbook.city_sheet(
            book([["T"], [None, None, 3], head, ["MT", "X", *cells]]), self.TYPES
        )

    def test_an_empty_count_is_not_zero(self):
        self.assertEqual(self.city(3, 1, 2).lines, [("MT", "X", 3, [1, 2])])
        with self.assertRaises(workbook.Unreadable):
            self.city(3, None, 3)

    def test_a_row_after_the_grand_total(self):
        rows = World().fuel_rows(MONTH)
        rows += [[None, None, None, 5], list(rows[1])]
        with self.assertRaises(workbook.Unreadable):
            workbook.fuel_table(book(rows))

    def test_a_document_type_is_refused(self):
        import io
        import zipfile

        with zipfile.ZipFile(io.BytesIO(book([["a"]]))) as old:
            parts = [(n, old.read(n)) for n in old.namelist()]
        parts = [
            (n, b.replace(b"<worksheet", b"<!DOCTYPE x><worksheet", 1))
            for n, b in parts
        ]
        with self.assertRaises(workbook.Unreadable):
            list(workbook.rows(archive(parts)))


class Battery(Replay):
    def test_isolation_that_the_host_refuses(self):
        reader = self.stub("sys.exit(0)\n")
        with patch.object(replay, "ISOLATION", ["false"]):
            self.assertEqual(self.replay(shared(), reader=reader), 2)
        self.assertEqual(json.loads(self.stderr)["class"], "no-isolation")

    def test_medians_of_complete_runs(self):
        battery = object.__new__(replay.Battery)
        runs = [
            {"exit": code, **dict.fromkeys(replay.MEASURES, n)}
            for code, n in ((0, 1), (0, 2), (0, 9), (1, 900))
        ]
        battery.measured = [{"month": MONTH, "runs": runs}]
        row = battery.measurements()[0]
        self.assertEqual((row["least"], row["median"], row["greatest"]), (1, 2, 9))


@needs_reader
class Judgement(Case):
    """The matrix must fail for each part of an expectation, not only for one."""

    def matrix(self, group, case):
        args = ("matrix", "--reader", READER, "--output", self.out, "--group", group)
        if group in cases.GROUPS:
            with patch.dict(cases.GROUPS, {group: (case,)}):
                return self.call(*args)
        owner, name = {
            "admission": (admission, "ADMISSION"),
            "process": (matrix, "PROCESS"),
        }[group]
        with patch.object(owner, name, (case,)):
            return self.call(*args)

    def test_each_wrong_part(self):
        C = cases.Case
        html = cases.replace("city", lambda b: cases.HTML)
        for name, group, case in (
            ("numbers", "fleet", C("a", "supported", "x", cases.smaller_fleet)),
            (
                "verdict",
                "fleet",
                C("b", "review", "x", cases.repeated_month, "accepted", audit="pass"),
            ),
            (
                "class",
                "fleet",
                C(
                    "c",
                    "review",
                    "x",
                    cases.repeated_month,
                    "accepted",
                    audit="review",
                    finds="sudden-zero",
                ),
            ),
            ("kind", "fleet", C("d", "reject", "x", html, "invalid_archive", "models")),
            (
                "detail",
                "admission",
                C("e", "supported", "x", admission.newest(), "accepted", finds="other"),
            ),
            (
                "process",
                "process",
                C("f", "contained", "x", lambda *_: "other", "wanted"),
            ),
        ):
            with self.subTest(name):
                self.assertEqual(self.matrix(group, case), 1)

    def test_a_refused_file_that_leaves_an_output(self):
        reader = self.root / "reader"
        text = f"#!{sys.executable}\nimport json, pathlib, sys\nout = pathlib.Path(sys.argv[4])\n"
        text += "out.mkdir(); (out / 'fleet.json').write_text('{}')\n"
        text += "print(json.dumps({'error': 'invalid_archive', 'kind': 'city'}), file=sys.stderr); sys.exit(1)\n"
        reader.write_text(text)
        reader.chmod(0o755)
        code = self.call(
            "matrix",
            "--reader",
            reader,
            "--output",
            self.out,
            "--case",
            "workbook-html",
        )
        self.assertEqual(code, 1)

    def test_a_defect_with_another_behaviour_is_told_apart(self):
        defect = next(d for d in cases.DEFECTS if d.name == "control-grand-total")
        from dataclasses import replace

        with patch.object(matrix, "DEFECTS", (replace(defect, now="duplicate"),)):
            args = (
                "matrix",
                "--reader",
                READER,
                "--output",
                self.out,
                "--group",
                "defects",
            )
            self.assertEqual(self.call(*args), 1)
        notes = {r["type"]: r["note"] for r in self.rows()}
        self.assertTrue(notes[defect.name].startswith("another behaviour"))


class Compared(unittest.TestCase):
    """Two editions in memory. `change` receives the earlier and the later one."""

    def judge(self, change=lambda a, b: None, *, same_month=False):
        later = Edition(shared() / "edition")
        a = copy.deepcopy(later if same_month else Edition(september() / "edition"))
        b = copy.deepcopy(later)
        change(a, b)
        for e in (a, b):
            e.metadata = {k: v for k, v in e.manifest.items() if k != "sha256"}
        self.result = compare(a, b, None, Geography(shared() / "ibge.json"))
        return {(r["check"], r["class"], r["status"]) for r in self.result.rows}

    def table(self, title):
        return next(t["rows"] for t in self.result.tables if t["title"] == title)

    def movement(self):
        columns, rows = self.result.lists["movement.csv"]
        self.assertEqual(columns, tuple(rows[0]))
        return {(r["base"], r["code"], r["type"]): r for r in rows}

    def test_what_a_comparison_examines(self):
        counts = {
            "comparable": 1,
            "places": 57,
            "source-files": 24,
            "rules": 2,
            "history": 684,
            "types": 684,
            "denominators": 1,
            "bases-relation": 57,
            "national-ranking": 10,
            "movement": 57,
        }
        self.assertEqual(self.judge(), set())
        self.assertEqual({k: c["examined"] for k, c in self.checks().items()}, counts)
        self.assertEqual(self.judge(same_month=True), set())
        counts |= {"source-files": 28, "history": 741, "types": 3021}
        counts |= {"renavam-revision": 57}
        self.assertEqual({k: c["examined"] for k, c in self.checks().items()}, counts)

    def checks(self):
        return self.result.checks

    def test_what_the_two_manifests_say(self):
        def moved(a, b):
            b.source("2026-05", "city")["url"] += "x"

        def rules(a, b):
            b.manifest["geographyRules"] = "other"

        self.assertEqual(self.judge(moved), {("source-files", "address-moved", "info")})
        self.assertEqual(self.judge(rules), {("rules", "rules-changed", "review")})

    def test_renavam_of_one_month_and_of_one_place(self):
        def total(a, b):
            b.source(MONTH, "models")["total"] += 1

        self.assertIn(
            ("denominators", "count-revision", "divergence"),
            self.judge(total, same_month=True),
        )
        self.assertIn(
            ("denominators", "coverage-lost", "review"),
            self.judge(lambda a, b: b.places[CITY].update(modelTotal=0)),
        )

    def test_movement_has_both_bases_and_no_invented_zero(self):
        self.judge(lambda a, b: b.places[CITY]["history"].update({"2026-09": None}))
        lines = self.movement()
        row = lines["plated", CITY, ""]
        self.assertEqual(
            (row["before"], row["movement"], row["revision"]), (None, None, None)
        )
        old, new = (
            Edition(september() / "edition").places[OTHER],
            Edition(shared() / "edition").places[OTHER],
        )
        self.assertEqual(
            lines["renavam", OTHER, ""]["movement"],
            new["modelTotal"] - old["modelTotal"],
        )
        self.assertEqual(
            self.result.figures["placesWithoutMovement"], [CITY, "BR", "MT"]
        )

    def test_rankings_of_movement(self):
        def smaller(a, b):
            b.places[CITY]["total"] = 1

        self.judge(smaller)
        rows = self.table("Largest absolute movement")
        self.assertEqual(rows[0][1], CITY)
        sizes = [abs(r[7]) for r in rows]
        self.assertEqual(sizes, sorted(sizes, reverse=True))
        falls = sum(
            r["movement"] < 0
            for (base, code, kind), r in self.movement().items()
            if base == "plated" and len(code) == 7 and not kind
        )
        self.assertEqual(self.result.figures["placesWithSmallerFleet"], falls)

    def test_revised_municipalities_are_counted_without_their_uf(self):
        def revise(a, b):
            for code in (CITY, "MT", "BR"):
                b.places[code]["history"]["2026-05"] += 1

        self.judge(revise)
        row = next(r for r in self.table("Periods") if r[0] == "2026-05")
        self.assertEqual(row[-1], 1)

    def test_other_bytes_and_other_counts_are_not_hash_only(self):
        def revise(a, b):
            b.source("2026-05", "city")["sha256"] = "0" * 64
            b.places[CITY]["history"]["2026-05"] += 1

        self.assertNotIn("hash-only", {c for _, c, _ in self.judge(revise)})

    def test_a_new_code_in_another_uf_is_not_the_old_place(self):
        def move(a, b):
            b.places["3599999"] = {**b.places.pop(CITY), "id": "3599999", "uf": "SP"}

        self.judge(move)
        row = next(r for r in self.result.rows if r["class"] == "code-added")
        self.assertEqual(row["note"], "")

    def test_a_brand_that_was_just_below_the_list_does_not_break(self):
        def swap(a, b):
            for e, name in ((a, "OLD"), (b, "NEW")):
                rank = e.places["BR"]["brands"]
                rank["top"] = [
                    {"name": "VW", "count": 9000, "percent": 16.0},
                    {"name": name, "count": 5000, "percent": 9.0},
                ]
                rank["other"], rank["unknown"] = 40000, 0

        self.assertNotIn(
            ("national-ranking", "national-break", "review"), self.judge(swap)
        )


if __name__ == "__main__":
    unittest.main()
