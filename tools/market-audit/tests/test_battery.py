"""What `replay` compares, and what it says when it could not compare."""

import json
import os
import shutil
import signal
import subprocess
import sys
import time
import unittest

from support import HOME, READER, changed, needs_reader, shared
from test_checks import MONTH, move, source
from test_replay import Replay

from market_audit.synthetic import Corpus

CITY = "5107925"

# A stand-in that copies the files that the real reader wrote before.
COPY = """
import shutil
shutil.copytree({folder!r}, output)
"""
WRITE = """
output.mkdir()
for name in ("fleet.json", "models.json"):
    (output / name).write_text({text!r})
"""


class Tools(Replay):
    def inputs(self, change=lambda data: None):
        manifest = json.loads((shared() / "edition/manifest.json").read_bytes())
        data = {k: manifest[k] for k in ("month", "sources")}
        change(data)
        path = self.root / "inputs.json"
        path.write_text(json.dumps(data))
        return path

    def with_inputs(self, reader, *extra, change=lambda data: None):
        return self.call(
            *("replay", "--reader", reader, "--inputs", self.inputs(change)),
            *("--sources", shared() / "sources", "--output", self.out, *extra),
        )


class Battery(Tools):
    # Nothing may pass without a run
    def test_a_source_listed_twice_is_refused(self):
        def twice(data):
            data["sources"].append(dict(data["sources"][0]))

        self.assertEqual(self.with_inputs(self.stub(WRITE), change=twice), 2)
        self.assertIn("invalid-inputs", self.stderr)

    def test_a_missing_file_is_never_a_pass(self):
        def other(data):
            data["sources"][0]["sha256"] = "0" * 64

        self.assertEqual(self.with_inputs(self.stub(WRITE), change=other), 3)
        self.assertLessEqual({"reader-not-run"}, self.classes())
        self.assertEqual(self.report()["tables"][0]["rows"][0][1], "not run")
        checks = {c["id"]: c for c in self.report()["checks"]}
        self.assertEqual(checks["source-files"]["status"], "unverified")
        self.assertEqual(checks["source-files"]["unverified"], 1)

    def test_wrong_inputs_have_a_class(self):
        for title, change in {
            "deep": None,
            "id": lambda d: d["sources"][0].update(id=7),
            "url": lambda d: d["sources"][0].update(url=None),
        }.items():
            with self.subTest(title):
                if change:
                    code = self.with_inputs(self.stub(WRITE), change=change)
                else:
                    path = self.inputs()
                    path.write_text("[" * 60000 + "]" * 60000)
                    code = self.call(
                        *("replay", "--reader", self.stub(WRITE), "--inputs", path),
                        *("--sources", shared() / "sources", "--output", self.out),
                    )
                self.assertEqual(code, 2)
                self.assertIn("invalid-inputs", self.stderr)

    # Expected digests
    def test_an_expectation_that_nothing_answers(self):
        import hashlib

        reader = self.stub(WRITE.format(text="{}"))
        for place in ("2026-11/fleet.json", "2025-10/models.json"):
            self.setUp()
            reader = self.stub(WRITE.format(text="{}"))
            code = self.with_inputs(reader, "--expect-output", f"{place}={'0' * 64}")
            self.assertEqual(code, 3)
            self.assertEqual(self.classes(), {"not-compared"})
        self.setUp()
        reader = self.stub(WRITE.format(text="{}"))
        digest = hashlib.sha256(b"{}").hexdigest()
        code = self.with_inputs(
            reader, "--expect-output", f"2026-10/fleet.json={digest}"
        )
        self.assertEqual(code, 0, self.stderr)
        checks = {c["id"]: c for c in self.report()["checks"]}
        self.assertEqual(checks["expected-output"]["status"], "pass")
        self.assertEqual(checks["expected-output"]["examined"], 1)

    def test_two_expectations_for_one_file(self):
        reader = self.stub(WRITE.format(text="{}"))
        extra = []
        for digit in "01":
            extra += ["--expect-output", f"2026-10/fleet.json={digit * 64}"]
        self.assertEqual(self.with_inputs(reader, *extra), 2)
        self.assertIn("repeated-expectation", self.stderr)

    # Runs
    def test_one_run_proves_no_repetition(self):
        reader = self.stub(WRITE.format(text="{}"))
        code = self.with_inputs(reader, "--runs", 1, "--warmup", 0)
        self.assertEqual(code, 3)
        self.assertEqual(self.classes(), {"one-run"})
        self.assertEqual(self.report()["verdict"], "incomplete")

    def test_a_stopped_run_is_not_a_measurement(self):
        body = f"""
        count = pathlib.Path({str(self.root / "count")!r})
        number = len(count.read_text()) if count.exists() else 0
        count.write_text("x" * (number + 1))
        if number == 3:
            time.sleep(60)
        time.sleep([0, 0.2, 0.7][number])
        """
        import textwrap

        body = textwrap.dedent(body) + WRITE.format(text="{}")
        reader = self.stub(body)
        code = self.with_inputs(reader, "--runs", 3, "--timeout", 3)
        self.assertEqual(code, 3)
        self.assertEqual(self.report()["tables"][0]["rows"][0][1], "stopped")
        run = json.loads((self.out / "latest/run.json").read_bytes())
        wall = next(r for r in run["summary"] if r["measure"] == "wallSeconds")
        self.assertEqual(wall["runs"], 2)
        self.assertLess(wall["greatest"], 3)
        self.assertGreater(wall["median"], wall["least"])
        self.assertLess(wall["median"], wall["greatest"])

    def test_the_reader_runs_on_the_chosen_cpu(self):
        cpu = max(os.sched_getaffinity(0))
        text = "json.dumps(sorted(os.sched_getaffinity(0)))"
        reader = self.stub(WRITE.replace("{text!r}", text))
        before = os.sched_getaffinity(0)
        self.with_inputs(reader, "--cpu", cpu)
        import hashlib

        wanted = hashlib.sha256(json.dumps([cpu]).encode()).hexdigest()
        self.assertEqual(self.report()["tables"][0]["rows"][0][3], wanted)
        self.assertEqual(os.sched_getaffinity(0), before)

    def test_a_host_without_namespaces_is_named_in_the_report(self):
        reader = self.stub(WRITE.format(text="{}"))
        self.with_inputs(reader, "--no-isolation")
        self.assertEqual(self.report()["scope"]["network"], "not isolated")

    # A reader that breaks its own contract
    def test_a_result_that_nobody_can_use_does_not_stop_the_battery(self):
        second = self.corpus("second", Corpus("2026-09"))
        for title, body, label in (
            ("no files", "pass\n", "missing-output"),
            ("other fields", WRITE.format(text="{}"), "invalid-output"),
            ("a list", WRITE.format(text="[]"), "invalid-output"),
            ("no JSON", WRITE.format(text="x"), "invalid-output"),
            ("deep", WRITE.format(text="[" * 60000), "invalid-output"),
        ):
            with self.subTest(title):
                code = self.replay(second, shared(), reader=self.stub(body))
                self.assertEqual(code, 1, self.stderr)
                found = {r["month"] for r in self.rows() if r["class"] == label}
                self.assertEqual(found, {"2026-09", "2026-10"})

    def test_only_a_documented_refusal_is_a_finding(self):
        for body in (
            "sys.exit(1)\n",
            'sys.stderr.write("cannot load libc.so\\n")\nsys.exit(127)\n',
            (
                'print(json.dumps({"error": "output_exists"}), file=sys.stderr)\n'
                "sys.exit(1)\n"
            ),
        ):
            self.setUp()
            self.assertEqual(self.with_inputs(self.stub(body)), 3)
            self.assertEqual(self.classes(), {"reader-failed"})

    def test_a_reader_replaced_during_the_battery(self):
        path = str(self.root / "reader")
        body = WRITE.format(text="{}")
        body += f"text = open({path!r}).read()\nos.unlink({path!r})\n"
        body += f"open({path!r}, 'w').write(text + '# more')\n"
        body += f"os.chmod({path!r}, 0o755)\n"
        self.assertEqual(self.with_inputs(self.stub(body)), 1)
        self.assertEqual(self.classes(), {"reader-changed"})

    def test_a_folder_name_that_no_text_can_hold(self):
        folder = os.fsencode(self.root) + b"/caf\xe9"
        shutil.copytree(os.fsencode(shared() / "sources"), folder)
        code = self.call(
            *("replay", "--reader", self.stub(WRITE.format(text="{}"))),
            *("--inputs", self.inputs(), "--output", self.out),
            *("--sources", os.fsdecode(folder)),
        )
        self.assertEqual(code, 2)
        self.assertIn("unusable-path", self.stderr)

    def test_a_time_limit_that_no_clock_can_hold(self):
        reader = self.stub(WRITE.format(text="{}"))
        code = self.with_inputs(reader, "--timeout", 10**15)
        self.assertEqual(code, 2)
        self.assertIn("--timeout", self.stderr)

    def test_reader_validation_popen_failure_and_diagnostic_filter(self):
        import subprocess
        from unittest.mock import patch

        from market_audit import replay
        from market_audit.report import Problem

        # Non-executable reader -> missing-reader.
        bad = self.root / "not-exec"
        bad.write_text("hi")
        bad.chmod(0o644)
        with self.assertRaises(Problem) as caught:
            replay.Reader(bad, isolated=False)
        self.assertEqual(caught.exception.data["class"], "missing-reader")

        # Invalid CPU -> no-such-cpu.
        with self.assertRaises(Problem) as caught:
            replay.Reader(
                self.stub(WRITE.format(text="{}")), cpu=999999, isolated=False
            )
        self.assertEqual(caught.exception.data["class"], "no-such-cpu")

        # Popen failure exits cleanly without UnboundLocalError on child.
        reader = replay.Reader(self.stub(WRITE.format(text="{}")), isolated=False)
        with (
            patch.object(subprocess, "Popen", side_effect=OSError("boom")),
            self.assertRaises(OSError),
        ):
            reader.run(self.inputs(), self.root / "out", self.root)

        # Non-zero helper exit -> reader-not-started.
        fake_child = type(
            "P",
            (),
            {
                "stdout": type(
                    "S", (), {"read": lambda s: b"", "close": lambda s: None}
                )(),
                "stdin": type("S", (), {"close": lambda s: None})(),
                "wait": lambda s: 1,
                "returncode": 1,
            },
        )()
        with (
            patch.object(subprocess, "Popen", return_value=fake_child),
            self.assertRaises(Problem) as caught,
        ):
            reader.run(self.inputs(), self.root / "out", self.root)
        self.assertEqual(caught.exception.data["class"], "reader-not-started")

        # diagnostic() drops non-str and invalid entries.
        diag_path = self.root / "diag.err"
        diag_path.write_text(
            json.dumps({"error": "bad space!", "month": 123, "kind": "city"})
        )
        self.assertEqual(replay.diagnostic(diag_path), {"kind": "city"})

        # host() returns non-empty CPU model on Linux.
        info = replay.host()
        self.assertIn("cpu", info)
        self.assertIn("governor", info)

    def test_replay_report_fields_and_measurement_counters(self):
        reader = self.stub(WRITE.format(text="{}"))
        self.assertEqual(self.with_inputs(reader, "--runs", 2), 0, self.stderr)
        report = self.report()
        self.assertEqual(report["scope"]["network"], "separate empty namespace")
        checks = {c["id"] for c in report["checks"]}
        self.assertLessEqual(
            {"reader-unchanged", "source-files", "reader-exit", "same-output"}, checks
        )
        run = json.loads((self.out / "latest/run.json").read_bytes())
        sample = run["editions"][0]["runs"][0]
        self.assertIn("bytesFromDisk", sample)
        self.assertIn("bytesWritten", sample)

        # Documented refusal marks the edition table row as "refused".
        refusing = self.stub(
            'print(json.dumps({"error": "invalid_schema"}), file=sys.stderr)\nsys.exit(1)\n'
        )
        self.setUp()
        self.assertEqual(self.with_inputs(refusing), 1)
        self.assertEqual(self.report()["tables"][0]["rows"][0][1], "refused")
        self.assertNotIn("same-output", {c["id"] for c in self.report()["checks"]})

    def test_a_disk_error_is_not_a_finding_about_the_edition(self):
        reader = self.stub(WRITE.format(text="{}"))
        self.with_inputs(reader)
        before = os.readlink(self.out / "latest")
        reader = self.stub(
            'print(json.dumps({"error": "io"}), file=sys.stderr)\nsys.exit(1)\n'
        )
        self.assertEqual(self.with_inputs(reader), 2)
        self.assertIn("reader-io", self.stderr)
        self.assertEqual(os.readlink(self.out / "latest"), before)

    def test_every_way_to_touch_an_input_is_seen(self):
        for title, body, label in (
            ("deleted", "os.unlink(first)", "input-changed"),
            (
                "edition",
                "os.utime(first.parents[1] / 'edition/manifest.json', ns=(1, 1))",
                "input-changed",
            ),
            (
                "new file",
                "(first.parent / 'new').write_text('x')",
                "input-folder-changed",
            ),
        ):
            with self.subTest(title):
                self.setUp()
                folder = self.corpus("own", Corpus())
                reader = self.stub(
                    "first = pathlib.Path(json.load(open(inputs))['sources'][0]['path'])\n"
                    f"{body}\nsys.exit(1)\n"
                )
                code = 3 if title == "new file" else 1
                self.assertEqual(self.replay(folder, reader=reader), code, self.stderr)
                self.assertIn(label, self.classes())

    # Interruption
    def test_an_interruption_stops_the_reader_and_removes_its_folder(self):
        for number in (signal.SIGINT, signal.SIGTERM, signal.SIGHUP, signal.SIGKILL):
            with self.subTest(number):
                self.setUp()
                mark, work = self.root / "mark", self.root / "work"
                work.mkdir()
                reader = self.stub(
                    f"mark = pathlib.Path({str(mark)!r})\n"
                    "tmp = mark.with_suffix('.tmp')\n"
                    "tmp.write_text(str(os.getpid()))\n"
                    "os.replace(tmp, mark)\n"
                    "time.sleep(60)\n"
                )
                command = [sys.executable, HOME / "audit.py", "replay"]
                command += ["--reader", reader, "--inputs", self.inputs()]
                command += ["--sources", shared() / "sources", "--work", work]
                child = subprocess.Popen(
                    [str(c) for c in (*command, "--output", self.out)],
                    stdout=subprocess.DEVNULL,
                    stderr=subprocess.PIPE,
                )
                pid = self.wait(lambda m=mark: m.exists() and m.read_text())
                child.send_signal(number)
                _, err = child.communicate(timeout=30)
                self.wait(lambda p=pid: not os.path.exists(f"/proc/{p}"))
                if number != signal.SIGKILL:
                    self.assertEqual(child.returncode, 130)
                    self.assertEqual(json.loads(err)["class"], "interrupted")
                    self.assertEqual(list(work.iterdir()), [])
                self.assertFalse(self.out.exists())

    def test_an_interruption_preserves_the_last_valid_report(self):
        self.assertEqual(self.with_inputs(self.stub(WRITE.format(text="{}"))), 0)
        before = json.loads((self.out / "latest/report.json").read_bytes())
        mark, work = self.root / "mark", self.root / "work"
        work.mkdir()
        reader = self.stub(
            f"mark = pathlib.Path({str(mark)!r})\n"
            "tmp = mark.with_suffix('.tmp')\n"
            "tmp.write_text(str(os.getpid()))\n"
            "os.replace(tmp, mark)\n"
            "time.sleep(60)\n"
        )
        command = [sys.executable, HOME / "audit.py", "replay"]
        command += ["--reader", reader, "--inputs", self.inputs()]
        command += ["--sources", shared() / "sources", "--work", work]
        command += ["--output", self.out]
        child = subprocess.Popen(
            [str(c) for c in command],
            stdout=subprocess.DEVNULL,
            stderr=subprocess.PIPE,
        )
        pid = self.wait(lambda m=mark: m.exists() and m.read_text())
        child.send_signal(signal.SIGTERM)
        _, err = child.communicate(timeout=30)
        self.wait(lambda p=pid: not os.path.exists(f"/proc/{p}"))
        self.assertEqual(child.returncode, 130, err)
        self.assertEqual(json.loads(err)["class"], "interrupted")
        self.assertEqual(list(work.iterdir()), [])
        self.assertEqual(
            json.loads((self.out / "latest/report.json").read_bytes()), before
        )

    def test_an_interruption_right_after_popen_stops_the_helper(self):
        import textwrap

        mark, work = self.root / "mark", self.root / "work"
        work.mkdir()
        reader = self.stub(
            f"mark = pathlib.Path({str(mark)!r})\n"
            "tmp = mark.with_suffix('.tmp')\n"
            "tmp.write_text(str(os.getpid()))\n"
            "os.replace(tmp, mark)\n"
            "time.sleep(60)\n"
        )
        code = textwrap.dedent(
            """
            import os, signal, subprocess, sys
            sys.path.insert(0, sys.argv[1])
            from market_audit import cli
            real_set = os.sched_setaffinity
            real_popen = subprocess.Popen
            seen = []
            def popen(*a, **k):
                p = real_popen(*a, **k)
                seen.append(p.pid)
                return p
            def setaff(pid, mask):
                if seen:
                    os.kill(os.getpid(), signal.SIGTERM)
                return real_set(pid, mask)
            subprocess.Popen = popen
            os.sched_setaffinity = setaff
            sys.argv = ["audit.py", *sys.argv[2:]]
            sys.exit(cli.entry())
            """
        )
        command = [
            sys.executable,
            "-c",
            code,
            HOME,
            "replay",
            "--reader",
            reader,
            "--inputs",
            self.inputs(),
            "--sources",
            shared() / "sources",
            "--work",
            work,
            "--output",
            self.out,
        ]
        done = subprocess.run(
            [str(c) for c in command],
            capture_output=True,
            text=True,
            timeout=30,
            check=False,
        )
        self.assertEqual(done.returncode, 130, done.stderr)
        self.assertEqual(json.loads(done.stderr)["class"], "interrupted")
        self.assertEqual(list(work.iterdir()), [])
        self.assertFalse(self.out.exists())

    def wait(self, test, seconds=30):
        limit = time.monotonic() + seconds
        while time.monotonic() < limit:
            if found := test():
                return found
            time.sleep(0.02)
        self.fail("nothing happened")


# One changed value of the edition for each comparison with the reader.
def year_types(places, _):
    a, b = places[CITY]["types"][:2]
    a["previous"], b["previous"] = a["previous"] + 1, b["previous"] - 1


CHANGES = {
    "total": ("total-differs", lambda p, m: p[CITY].update(total=1)),
    "history": (
        "history-differs",
        lambda p, m: p[CITY]["history"].update({"2026-02": 1}),
    ),
    "types": ("types-differ", lambda p, m: p[CITY]["types"][0].update(count=1)),
    "annual types": ("types-differ", year_types),
    "residual": ("residual-differs", lambda p, m: p["SP"].update(unassigned=5)),
    "RENAVAM total": ("renavam-differs", lambda p, m: p[CITY].update(modelTotal=1)),
    "RENAVAM without a place": (
        "renavam-differs",
        lambda p, m: p["BR"].update(modelUnassigned=1),
    ),
    "ranking": ("ranking-differs", lambda p, m: move(p, CITY, "models")),
    "unknown part": (
        "ranking-differs",
        lambda p, m: p[CITY]["brands"].update(unknown=1),
    ),
    "name": ("name-differs", lambda p, m: p[CITY].update(name="Outra")),
    "UF": ("name-differs", lambda p, m: p[CITY].update(uf="SP")),
    "rows of a source": (
        "source-record-differs",
        lambda p, m: source(m, "city").update(rows=1),
    ),
    "rest of a ranking": (
        "ranking-differs",
        lambda p, m: p["SP"]["models"].update(other=9999),
    ),
    "total of the manifest": ("total-differs", lambda p, m: m.update(total=1)),
    "areas of the manifest": ("total-differs", lambda p, m: m.update(areas=2)),
    "a source without its rows": (
        "source-record-differs",
        lambda p, m: source(m, "city").pop("rows"),
    ),
    "a place less": ("place-missing", lambda p, m: p.pop(CITY)),
}


@needs_reader
class Agreement(Tools):
    def test_each_comparison_with_the_edition(self):
        real = self.root / "real"
        with open(self.root / "log", "w") as log:
            subprocess.run(
                [READER, "--inputs", self.full_inputs(), "--output", real],
                check=True,
                stderr=log,
            )
        body = COPY.format(folder=str(real))
        for title, (label, change) in CHANGES.items():
            with self.subTest(title):
                self.setUp()
                folder = changed(self.root / "edition", change)
                code = self.call(
                    *("replay", "--reader", self.stub(body), "--runs", 2),
                    *("--edition", folder / "edition"),
                    *("--sources", shared() / "sources", "--output", self.out),
                )
                self.assertEqual(code, 1, self.stderr)
                self.assertEqual(self.classes(), {label})
                if label in ("history-differs", "types-differ"):
                    wanted = {"history": "2026-02", "types": MONTH}
                    wanted = wanted.get(title, "2025-10")
                    self.assertEqual({r["month"] for r in self.rows()}, {wanted})

    def test_what_the_reader_has_and_the_edition_does_not(self):
        real = self.root / "real"
        subprocess.run(
            [READER, "--inputs", self.full_inputs(), "--output", real], check=True
        )
        for title, name, change, label in (
            (
                "a type more",
                "fleet.json",
                lambda d: d["places"][CITY]["types"].update({"Drone": 7}),
                "types-differ",
            ),
            (
                "an annual type more",
                "fleet.json",
                lambda d: d["places"][CITY]["annualTypes"].update({"Drone": 7}),
                "types-differ",
            ),
            (
                "a source more",
                "fleet.json",
                lambda d: d["sources"].append(dict(d["sources"][0], month="2024-01")),
                "source-record-differs",
            ),
            (
                "another month",
                "fleet.json",
                lambda d: d.update(month="2026-09"),
                "months-differ",
            ),
            (
                "another month of models",
                "models.json",
                lambda d: d.update(month="2026-09"),
                "months-differ",
            ),
        ):
            with self.subTest(title):
                self.setUp()
                folder = self.root / "output"
                shutil.copytree(real, folder)
                data = json.loads((folder / name).read_bytes())
                change(data)
                (folder / name).write_text(json.dumps(data))
                body = COPY.format(folder=str(folder))
                self.assertEqual(self.replay(shared(), reader=self.stub(body)), 1)
                self.assertEqual(self.classes(), {label})

    def full_inputs(self):
        folder = self.root / "files"
        folder.mkdir()
        path = self.root / "full.json"
        path.write_text(json.dumps(Corpus().inputs(folder)))
        return path


if __name__ == "__main__":
    unittest.main()
