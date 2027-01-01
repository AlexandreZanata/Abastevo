"""BUC-MARKET-AUDIT-MATRIX. Known defects run apart from the required behaviour."""

import contextlib
import io
import json
import os
import shutil
import signal
import subprocess
import sys
import time
import unittest
import unittest.mock
from pathlib import Path
from types import SimpleNamespace

from support import (
    HOME,
    INVENTED,
    READER,
    Case,
    needs_namespaces,
    needs_reader,
    september,
    snapshot,
)
from test_replay import Replay

from market_audit import admission, cases, matrix, replay, synthetic
from market_audit.report import Problem

REQUIRED = {
    "header-repeated",
    "columns-reordered",
    "header-spaces-accents",
    "place-accents",
    "tab-other-month",
    "title-other-month",
    "percentages-absent",
    "percentages-without-marker",
    "column-missing",
    "text-delimiter-comma",
    "text-delimiter-colon",
    "text-bom",
    "text-invalid-utf8",
    "count-negative",
    "text-negative",
    "text-decimal-zero",
    "text-fraction",
    "row-repeated",
    "text-row-repeated",
    "place-unknown",
    "month-missing",
    "new-year",
    "archive-truncated",
    "archive-extra-member",
    "archive-digest",
    "workbook-digest",
    "workbook-html",
    "archive-html",
    "year-page-first-month",
    "replacement-hidden",
    "killed-while-writing",
}


class List(unittest.TestCase):
    def test_every_requested_change_has_a_case_and_names_are_unique(self):
        names = [c.name for g in matrix.NAMES for c in matrix.Bench.cases(g)]
        self.assertEqual(len(names), len(set(names)))
        self.assertLessEqual(REQUIRED, set(names))
        for group in ("fleet", "renavam", "admission"):
            for case in matrix.Bench.cases(group):
                self.assertIn(case.decision, ("supported", "reject", "review"), case)
                if case.decision == "supported" and case.audit != "pass":
                    self.assertTrue(case.finds, case.name)

    def test_a_defect_is_never_also_a_required_behaviour(self):
        """Its correction would then look like a regression."""
        defects = {d.make for d in cases.DEFECTS}
        self.assertFalse([c.name for c in cases.FLEET if c.make in defects])
        inputs = {d.name: d.make().files for d in cases.DEFECTS}
        for group in ("fleet", "renavam"):
            for case in matrix.Bench.cases(group):
                self.assertNotIn(case.make().files, inputs.values(), case.name)

    def test_every_refusal_of_the_importer_is_known_here(self):
        self.assertEqual(replay.REFUSALS, synthetic.importer("update").DRIFT)

    def test_every_defect_has_a_proposed_correction(self):
        for defect in matrix.Bench.cases("defects"):
            self.assertRegex(defect.fix, r"^[a-z]+\.(rs|py), `\w+`: .+\.$", defect.name)

    def test_admission_never_opens_a_socket(self):
        import socket

        def stop(*_, **__):
            raise Problem("network-attempt", "offline")

        with unittest.mock.patch.object(socket, "create_connection", stop):
            for case in admission.ADMISSION:
                with self.subTest(case.name):
                    self.assertNotEqual(admission.outcome(case)[0], "network")


@needs_reader
class Matrix(Case):
    def matrix(self, *groups):
        args = ["matrix", "--reader", READER, "--output", self.out]
        for group in groups:
            args += ["--group", group]
        return self.call(*args)

    def result(self):
        return {
            row[0]: row[-1]
            for table in self.report()["tables"]
            for row in table["rows"]
            if table["title"].startswith("Group")
        }

    def test_fleet_workbooks(self):
        self.assertEqual(self.matrix("fleet"), 0, self.stdout)
        self.assertEqual(len(self.result()), len(cases.FLEET))
        (table,) = self.report()["tables"]
        said = {row[0]: row[3:5] for row in table["rows"]}
        for name, *words in (
            ("baseline", "same numbers", "pass"),
            ("title-two-periods", "unexpected_title · city", "—"),
            ("place-very-small-becomes-zero", "accepted", "review · sudden-zero"),
            ("header-in-the-middle", "invalid_location · city", "—"),
        ):
            self.assertEqual(said[name], words)

    def test_renavam_files(self):
        self.assertEqual(self.matrix("renavam"), 0, self.stdout)
        self.assertEqual(len(self.result()), len(cases.RENAVAM))

    def test_admission_and_process(self):
        self.assertEqual(self.matrix("admission", "process"), 0, self.stdout)

    def test_a_wrong_expectation_is_reported(self):
        """The matrix must be able to fail."""
        wrong = cases.Case("wrong", "reject", "x", cases.corpus, "invalid_count")
        with unittest.mock.patch.dict(cases.GROUPS, {"fleet": (wrong,)}):
            self.assertEqual(self.matrix("fleet"), 1)
        self.assertEqual(self.result(), {"wrong": "DIFFERENT"})
        self.assertEqual(self.classes(), {"unexpected-behaviour"})

    def test_an_accepted_file_with_other_numbers_is_named(self):
        def more():
            world = synthetic.World()
            first = world.counts(cases.MONTH, world.codes[0])[0]
            world.revise(cases.MONTH, world.codes[0], 0, first + 1)
            return cases.of(world, models=True)

        other = cases.Case("other", "supported", "x", more, "same")
        with unittest.mock.patch.dict(cases.GROUPS, {"fleet": (other,)}):
            self.assertEqual(self.matrix("fleet"), 1)
        (row,) = self.report()["tables"][0]["rows"]
        self.assertEqual(row[3:], ["other numbers", "pass", "DIFFERENT"])

    def test_one_case_is_found_in_any_group(self):
        """A known defect stays a divergence when it is asked for by name."""
        args = ("matrix", "--reader", READER, "--output", self.out, "--case")
        for name, code, group in (
            ("new-year", 0, "fleet"),
            ("invented", 1, "defects"),
        ):
            with (
                self.subTest(name),
                unittest.mock.patch.object(matrix, "DEFECTS", (INVENTED,)),
            ):
                self.assertEqual(self.call(*args, name), code, self.stderr)
                self.assertEqual(self.report()["subject"], {"groups": [group]})
                self.assertEqual(list(self.result()), [name])

    def test_a_known_defect_of_the_admission_is_reported(self):
        args = ("matrix", "--reader", READER, "--output", self.out, "--case", "late")
        for now, note in (("accepted", "another behaviour"), ("stale", "reproduced")):
            late = cases.Defect(
                *("late", "x", admission.dated(admission.date(2027, 1, 4))),
                now=now,
                wanted="regression",
                rule="",
                impact="",
                priority="P3",
                fix="sources.py, `select`: none.",
            )
            with unittest.mock.patch.object(admission, "DEFECTS", (late,)):
                self.assertEqual(self.call(*args), 1, self.stderr)
            (row,) = self.rows()
            self.assertEqual((row["class"], row["type"]), ("known-defect", "late"))
            self.assertTrue(row["note"].startswith(note), row["note"])

    def test_an_unknown_case_is_an_operational_error(self):
        code = self.call(
            *("matrix", "--reader", READER, "--output", self.out, "--case", "none")
        )
        self.assertEqual(code, 2)
        self.assertFalse(Path(self.out).exists())


@needs_reader
class Unattended(Case):
    """The daily run of the importer with the real reader, which nobody watches."""

    def daily(self, case):
        """One run of a candidate for October while September is being served."""
        update = synthetic.importer("update")
        (self.root / "files").mkdir()
        shutil.copytree(september() / "edition", self.root / "current")
        before = snapshot(self.root / "current")
        args = ["--binary", READER, "--health", str(self.root / "health.json")]
        for name in ("cache", "current", "candidate"):
            args += [f"--{name}", str(self.root / name)]
        inputs = case.make().inputs(self.root / "files")
        with (
            unittest.mock.patch.object(update.sources, "collect", return_value=inputs),
            contextlib.redirect_stdout(io.StringIO()),
        ):
            code = update.main(args)
        self.assertEqual(snapshot(self.root / "current"), before)
        return code, json.loads((self.root / "health.json").read_bytes())

    def test_a_refusal_keeps_the_serving_edition_and_says_why(self):
        for name, month in (
            ("coverage-previous-month", "2026-09"),
            ("coverage-year-ago", "2025-10"),
            ("title-two-periods", "2026-10"),
            ("month-repeated", "2026-10"),
            ("place-becomes-zero", "2026-06"),
            ("control-grand-total-wrong", "2026-10"),
        ):
            with self.subTest(name):
                self.setUp()
                case = next(c for c in (*cases.FLEET, *cases.RENAVAM) if c.name == name)
                code, receipt = self.daily(case)
                self.assertEqual(
                    (code, receipt["status"], receipt["reason"]),
                    (1, "drift", case.reader),
                )
                where = {"kind": case.kind, "month": month}
                self.assertEqual(
                    receipt["sources"],
                    [where | {"status": "error", "reason": case.reader}],
                )
                self.assertFalse((self.root / "candidate").exists())
                self.assertFalse((self.root / "cache/inputs.json").exists())


PROCESS = ("killed", "killed-while-writing", "concurrent", "disk-full")


@needs_namespaces
class Process(Replay):
    """The cases that start the reader themselves keep the same guarantees."""

    def cases(self, body, *extra, names=PROCESS):
        args = ["matrix", "--reader", self.stub(body), "--output", self.out]
        for name in names:
            args += ["--case", name]
        return self.call(*args, *extra)

    def test_every_start_has_no_network_and_a_minimal_environment(self):
        log = self.root / "log"
        body = f"""
        with open({str(log)!r}, "a") as handle:
            net = os.readlink("/proc/self/ns/net")
            handle.write(json.dumps([net, sorted(os.environ)]) + "\\n")
        output.mkdir()
        for name in ("fleet.json", "models.json"):
            (output / name).write_text("{{}}")
        """
        with unittest.mock.patch.dict(os.environ, {"SECRET_TOKEN": "x"}):
            self.cases(body)
        lines = [json.loads(v) for v in log.read_text().splitlines()]
        self.assertGreater(len(lines), 20)
        self.assertNotIn(os.readlink("/proc/self/ns/net"), {net for net, _ in lines})
        names = {name for _, environment in lines for name in environment}
        self.assertLessEqual(names, {"PATH", "LC_ALL", "LC_CTYPE", "PWD", "SHLVL", "_"})

    def test_a_reader_that_never_ends_is_stopped(self):
        started = time.monotonic()
        code = self.cases("time.sleep(300)\n", "--timeout", 1)
        self.assertIn(code, (1, 3))
        self.assertLess(time.monotonic() - started, 90)
        self.assert_none_left()

    # A reader that answers alone, and afterwards writes until somebody stops it.
    ENDLESS = """
    if "alone" in output.parts:
        output.mkdir()
        for name in ("fleet.json", "models.json"):
            (output / name).write_text("{}")
        sys.exit()
    while True:
        output.mkdir(parents=True, exist_ok=True)
        (output / "fleet.json").write_text("{}")
        time.sleep(0.01)
    """

    # A busy computer can deliver a signal at the start number `left` of a reader.
    SIGNAL = (
        "import os, subprocess, sys; sys.path.insert(0, sys.argv[1])\n"
        "number, left = int(sys.argv[2]), [int(sys.argv[3])]\n"
        "real = subprocess.Popen._execute_child\n"
        "def start(self, command, *rest):\n"
        "    real(self, command, *rest)\n"
        "    text = str(command)\n"
        "    left[0] -= '--inputs' in text and 'measure.py' not in text\n"
        "    if left[0] == 0: os.kill(os.getpid(), number)\n"
        "subprocess.Popen._execute_child = start\n"
        "from market_audit import cli\n"
        "sys.argv = ['audit.py', *sys.argv[4:]]; sys.exit(cli.entry())"
    )

    def alone(self, name, *first):
        """One case in its own process, with a private folder for its files."""
        self.work = self.root / "work"
        self.work.mkdir()
        command = [sys.executable, *(first or [HOME / "audit.py"]), "matrix"]
        command += ["--reader", self.stub(self.ENDLESS), "--output", self.out]
        command += ["--case", name, "--work", self.work]
        return subprocess.Popen(
            [str(c) for c in command], stdout=subprocess.PIPE, stderr=subprocess.PIPE
        )

    def readers(self):
        """The folders of the readers of this test that still run, by process."""
        found = {}
        for path in Path("/proc").glob("[0-9]*/cmdline"):
            try:
                command = path.read_bytes().decode().split("\0")
            except OSError:
                continue
            if "--inputs" in command and str(self.root / "reader") in command:
                found[int(path.parent.name)] = command[-2]
        return found

    def assert_none_left(self, seconds=20):
        limit = time.monotonic() + seconds
        while (found := self.readers()) and time.monotonic() < limit:
            time.sleep(0.02)
        for pid in found:
            os.kill(pid, signal.SIGKILL)
        self.assertEqual(found, {})

    def test_a_signal_at_the_start_of_a_reader_leaves_nothing(self):
        for name, start, number in (
            ("concurrent", 1, signal.SIGINT),
            ("concurrent", 3, signal.SIGTERM),
            ("killed", 1, signal.SIGHUP),
            ("killed-while-writing", 1, signal.SIGTERM),
        ):
            with self.subTest(name, start=start):
                self.setUp()
                first = ("-c", self.SIGNAL, HOME, int(number), start)
                with self.alone(name, *first) as child:
                    _, err = child.communicate(timeout=60)
                self.assertEqual(child.returncode, 130, err)
                self.assertEqual(json.loads(err)["class"], "interrupted")
                self.assert_none_left(0)
                self.assertEqual(list(self.work.iterdir()), [])

    def test_a_signal_before_the_block_stops_the_reader_at_once(self):
        """Otherwise it writes until the audit ends, also into a removed folder."""
        bench = SimpleNamespace(reader=SimpleNamespace(prefix=[]))
        child = matrix.started(bench, ["sleep", "60"])
        self.addCleanup(child.wait)
        self.addCleanup(child.kill)
        self.addCleanup(child.listen)
        with (
            unittest.mock.patch.object(child, "listen", side_effect=KeyboardInterrupt),
            self.assertRaises(KeyboardInterrupt),
            child,
        ):
            self.fail("the block may not begin")
        self.assertEqual(child.returncode, -signal.SIGKILL)

    def test_a_reparented_launcher_refuses_to_start_the_reader(self):
        """Simulate losing the auditor before setpriv armed the death signal."""
        output = self.root / "unexpected"
        bench = SimpleNamespace(reader=SimpleNamespace(prefix=replay.ISOLATION))
        with (
            unittest.mock.patch.object(matrix.os, "getpid", return_value=os.getppid()),
            matrix.started(bench, ["touch", str(output)]) as child,
        ):
            code = child.wait(timeout=10)
        self.assertFalse(output.exists())
        self.assertEqual(code, 125)

    def test_a_reader_ends_with_the_audit_that_started_it(self):
        """After SIGKILL nobody removes the folder, but no reader may stay behind."""
        for name in PROCESS:
            for number in (signal.SIGTERM, signal.SIGKILL):
                with self.subTest(name, signal=number.name):
                    self.setUp()
                    with self.alone(name) as child:
                        while all("alone" in v for v in self.readers().values()):
                            self.assertIsNone(child.poll())
                            time.sleep(0.01)
                        child.send_signal(number)
                    self.assert_none_left()
                    if number != signal.SIGKILL:
                        self.assertEqual(child.returncode, 130)
                        self.assertEqual(list(self.work.iterdir()), [])

    def test_a_reader_without_output_gives_a_result_for_every_case(self):
        self.assertEqual(self.cases("pass\n", names=["new-year", "repeat"]), 1)
        self.assertEqual(self.classes(), {"unexpected-behaviour"})

    def test_a_case_that_cannot_run_is_missing_evidence(self):
        code = self.cases("sys.exit(1)\n", "--no-isolation", names=["disk-full"])
        self.assertEqual(code, 3)
        self.assertEqual(self.classes(), {"case-not-run"})


@needs_reader
class KnownDefects(Case):
    """Reproductions, not requirements. A fixed reader makes this class fail.

    Then move the case to its group in `cases.py` and delete it from `DEFECTS`.
    """

    def test_recorded_defects_are_still_reproduced(self):
        args = (
            "matrix",
            "--reader",
            READER,
            "--output",
            self.out,
            "--group",
            "defects",
        )
        defects = (*cases.DEFECTS, INVENTED)
        with unittest.mock.patch.object(matrix, "DEFECTS", defects):
            self.assertEqual(self.call(*args), 1)
        self.assertEqual(self.classes(), {"known-defect"})
        notes = {r["type"]: r["note"] for r in self.rows()}
        wanted = {d.name for d in (*defects, *admission.DEFECTS)}
        self.assertEqual(set(notes), wanted)
        for name, note in notes.items():
            self.assertTrue(note.startswith("reproduced"), f"{name}: {note}")
        group, proposals = self.report()["tables"]
        self.assertEqual({row[0] for row in group["rows"]}, wanted)
        self.assertEqual(proposals["title"], "Proposed corrections")
        self.assertEqual({row[1] for row in proposals["rows"]}, wanted)


if __name__ == "__main__":
    unittest.main()
