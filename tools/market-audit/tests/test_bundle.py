"""B-BR-MARKET-AUDIT-10: the last good report survives every failure."""

import json
import os
import shutil
import signal
import subprocess
import sys
import textwrap
import unittest
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
from unittest.mock import patch

from support import HOME, Case, needs_namespaces, shared, snapshot

from market_audit import bundle, offline
from market_audit.report import Problem

OLD = {"report.json": b"old\n", "report.md": b"old text\n"}
NEW = {"report.json": b"new\n", "report.md": b"new text\n"}
RUN = {"run.json": b"{}\n"}

CRASH = """
import os, signal, sys
from pathlib import Path
sys.path.insert(0, sys.argv[1])
from market_audit import bundle
left = int(sys.argv[3])
def guard(call):
    def run(*args, **kwargs):
        global left
        left -= 1
        if left == 0:
            os.kill(os.getpid(), signal.SIGKILL)
        return call(*args, **kwargs)
    return run
for owner, name in ((os, "replace"), (os, "fsync"), (os, "mkdir"), (os, "open"),
                    (os, "symlink"), (os, "unlink"), (os, "rmdir"), (os, "chmod")):
    setattr(owner, name, guard(getattr(owner, name)))
bundle.publish(Path(sys.argv[2]), {"report.json": b"new\\n", "report.md": b"new text\\n"},
               {"run.json": b"{}\\n"})
"""


class Publishing(Case):
    def latest(self):
        folder = self.out / "latest"
        return {name: (folder / name).read_bytes() for name in OLD}

    def test_a_kill_at_every_step_leaves_a_complete_report(self):
        steps = 0
        for number in range(1, 200):
            shutil.rmtree(self.out, ignore_errors=True)
            bundle.publish(self.out, OLD, RUN)
            done = subprocess.run(
                [sys.executable, "-c", CRASH, HOME, self.out, str(number)],
                capture_output=True,
                check=False,
            )
            if done.returncode == 0:
                break
            self.assertEqual(done.returncode, -signal.SIGKILL, done.stderr)
            self.assertIn(self.latest(), (OLD, NEW), number)
            bundle.publish(self.out, NEW, RUN)
            self.assertEqual(self.latest(), NEW)
            self.assertEqual(list(self.out.glob(".partial-*")), [])
            steps += 1
        self.assertGreater(steps, 8)
        self.assertEqual(self.latest(), NEW)

    def test_a_full_disk_at_every_write(self):
        bundle.publish(self.out, OLD, RUN)
        before = self.latest()
        for number in range(3):
            calls = iter(range(100))
            real = bundle.write

            def limited(path, data, calls=calls, number=number, real=real):
                if next(calls) == number:
                    path.write_bytes(data[:1])
                    raise OSError(28, "No space left on device", str(path))
                real(path, data)

            with (
                patch.object(bundle, "write", limited),
                self.assertRaises(Problem) as seen,
            ):
                bundle.publish(self.out, NEW, RUN)
            self.assertEqual(seen.exception.data["class"], "no-space")
            self.assertEqual(self.latest(), before)
            self.assertEqual(list(self.out.glob(".partial-*")), [])

    def test_a_first_report_that_fails_leaves_no_folder(self):
        with (
            patch.object(bundle, "write", side_effect=OSError(28, "full")),
            self.assertRaises(Problem),
        ):
            bundle.publish(self.out, NEW, RUN)
        self.assertFalse(self.out.exists())

    @needs_namespaces
    def test_a_real_full_filesystem(self):
        """A tmpfs of 64 KiB inside a private mount namespace."""
        code = """
            import json, sys
            from pathlib import Path
            sys.path.insert(0, sys.argv[1])
            from market_audit import bundle
            from market_audit.report import Problem
            out = Path(sys.argv[2]) / "report"
            bundle.publish(out, {"report.json": b"old"}, {})
            try:
                bundle.publish(out, {"report.json": b"x" * (1 << 20)}, {})
            except Problem as exc:
                left = [p.name for p in out.glob(".partial-*")]
                print(json.dumps([exc.data["class"], left,
                    (out / "latest/report.json").read_text()]))
            """
        point = self.root / "small"
        point.mkdir()
        script = 'mount -t tmpfs -o size=64k none "$1" && exec "$2" -c "$3" "$4" "$1"'
        done = subprocess.run(
            [
                *("unshare", "-Urm", "sh", "-c", script, "sh", point),
                *(sys.executable, textwrap.dedent(code), HOME),
            ],
            capture_output=True,
            text=True,
            check=False,
        )
        self.assertEqual(json.loads(done.stdout), ["no-space", [], "old"], done.stderr)

    def test_concurrent_writers_never_mix_reports(self):
        reports = [
            {"report.json": b"%d\n" % i, "report.md": b"text %d\n" % i}
            for i in range(12)
        ]
        bundle.publish(self.out, OLD, RUN)

        def attempt(files):
            try:
                bundle.publish(self.out, files, RUN)
                return True
            except Problem as exc:
                self.assertEqual(exc.data["class"], "output-busy")
                return False

        with ThreadPoolExecutor(6) as pool:
            done = list(pool.map(attempt, reports))
        self.assertTrue(any(done))
        self.assertIn(self.latest(), [r for r, ok in zip(reports, done) if ok])
        for folder in (self.out / "runs").iterdir():
            files = {p.name: p.read_bytes() for p in folder.iterdir()}
            self.assertIn(files, [{**r, **RUN} for r in (OLD, *reports)])

    def test_a_folder_of_someone_else_is_never_used(self):
        self.out.mkdir()
        (self.out / "notes.txt").write_text("mine")
        before = snapshot(self.out)
        self.assertEqual(self.verify(shared(), sources=False), 2)
        self.assertEqual(json.loads(self.stderr)["class"], "output-not-owned")
        self.assertEqual(snapshot(self.out), before)
        target = self.root / "file"
        target.write_text("x")
        self.out = target
        self.assertEqual(self.verify(shared(), sources=False), 2)
        self.assertEqual(target.read_text(), "x")

    def test_an_output_inside_or_around_an_input_is_refused(self):
        folder = self.root / "copy"
        shutil.copytree(shared(), folder)
        before = snapshot(folder)
        link = self.root / "link"
        link.symlink_to(folder / "edition")
        for out in (folder / "edition/report", folder, link / "report"):
            self.out = out
            self.assertEqual(self.verify(folder), 2, out)
            self.assertEqual(json.loads(self.stderr)["class"], "output-overlaps-input")
        self.assertEqual(snapshot(folder), before)

    def test_a_repeat_keeps_one_report_and_updates_only_the_times(self):
        self.verify(shared(), sources=False)
        first = snapshot(self.out / "latest/")
        self.verify(shared(), sources=False)
        second = snapshot(self.out / "latest/")
        self.assertEqual(len(list((self.out / "runs").iterdir())), 1)
        for name in ("report.json", "report.md", "divergences.csv"):
            self.assertEqual(first[name], second[name])
        self.assertNotEqual(first["run.json"], second["run.json"])
        self.assertEqual((self.out / "latest/").stat().st_mode & 0o777, 0o755)

    def test_a_failed_run_keeps_the_previous_report(self):
        self.verify(shared(), sources=False)
        before = snapshot(self.out)
        self.assertEqual(self.verify(shared(), edition=self.root / "none"), 2)
        self.assertEqual(snapshot(self.out), before)

    def test_a_damaged_earlier_copy_is_set_aside_and_replaced(self):
        target = bundle.publish(self.out, OLD, RUN)
        (target / "report.md").write_bytes(b"edited by hand")
        bundle.publish(self.out, OLD, RUN)
        self.assertEqual(self.latest(), OLD)
        kept = list(self.out.glob(".damaged-*/report.md"))
        self.assertEqual([p.read_bytes() for p in kept], [b"edited by hand"])


class Interrupted(Case):
    def run_signal(self, number, code=None):
        code = code or (
            "import os, sys; sys.path.insert(0, sys.argv[1]);"
            "from market_audit import cli, workbook;"
            "sig = int(sys.argv[2]);"
            "workbook.city_sheet = lambda *a: os.kill(os.getpid(), sig);"
            "sys.argv = ['audit.py', *sys.argv[3:]];"
            "sys.exit(cli.entry())"
        )
        folder = shared()
        return subprocess.run(
            [
                *(sys.executable, "-c", code, HOME, str(int(number)), "verify"),
                *("--edition", folder / "edition", "--sources", folder / "sources"),
                *("--geography", folder / "ibge.json", "--output", self.out),
            ],
            capture_output=True,
            text=True,
            check=False,
        )

    def test_a_signal_during_the_reading_leaves_no_report_and_no_change(self):
        before = snapshot(shared())
        for number in (signal.SIGINT, signal.SIGTERM, signal.SIGHUP, signal.SIGKILL):
            with self.subTest(number):
                done = self.run_signal(number)
                self.assertNotIn(done.returncode, (0, 1, 3))
                if number == signal.SIGKILL:
                    self.assertEqual(done.returncode, -signal.SIGKILL)
                else:
                    self.assertEqual(done.returncode, 130, done.stderr)
                    self.assertEqual(json.loads(done.stderr)["class"], "interrupted")
                self.assertNotIn("Traceback", done.stderr)
                self.assertFalse(self.out.exists())
        self.assertEqual(snapshot(shared()), before)

    def test_a_signal_with_an_existing_report_keeps_it_intact(self):
        self.assertEqual(self.verify(shared()), 0)
        before = snapshot(self.out)
        for number in (signal.SIGINT, signal.SIGTERM, signal.SIGHUP, signal.SIGKILL):
            with self.subTest(number):
                done = self.run_signal(number)
                if number == signal.SIGKILL:
                    self.assertEqual(done.returncode, -signal.SIGKILL)
                else:
                    self.assertEqual(done.returncode, 130, done.stderr)
                    self.assertEqual(json.loads(done.stderr)["class"], "interrupted")
                self.assertEqual(snapshot(self.out), before)
                self.assertEqual(list(self.out.glob(".partial-*")), [])

    def test_a_signal_during_argument_parsing_exits_130_without_traceback(self):
        for number in (signal.SIGINT, signal.SIGTERM, signal.SIGHUP):
            with self.subTest(number):
                code = (
                    "import os, sys; sys.path.insert(0, sys.argv[1]);"
                    "from market_audit import cli;"
                    "sig = int(sys.argv[2]);"
                    "real = cli.Arguments.parse_args;"
                    "cli.Arguments.parse_args = lambda *a, **k: ("
                    "os.kill(os.getpid(), sig), real(*a, **k))[1];"
                    "sys.argv = ['audit.py', 'verify', '--edition', 'x',"
                    " '--edition-only', '--output', 'y'];"
                    "sys.exit(cli.entry())"
                )
                done = subprocess.run(
                    [sys.executable, "-c", code, HOME, str(int(number))],
                    capture_output=True,
                    text=True,
                    check=False,
                )
                self.assertEqual(done.returncode, 130, done.stderr)
                self.assertEqual(json.loads(done.stderr)["class"], "interrupted")
                self.assertNotIn("Traceback", done.stderr)

    def test_a_signal_inside_a_destructor_is_not_lost(self):
        """Python prints an exception of `__del__` and goes on as if nothing happened."""
        script = textwrap.dedent(
            """
            import os, sys
            sys.path.insert(0, sys.argv[1])
            from market_audit import cli, workbook
            number, real = int(sys.argv[2]), workbook.city_sheet
            class Last:
                def __del__(self):
                    os.kill(os.getpid(), number)
                    self.done = True
            def sheet(*args):
                Last()
                return real(*args)
            workbook.city_sheet = sheet
            sys.argv = ["audit.py", *sys.argv[3:]]
            sys.exit(cli.entry())
            """
        )
        self.assertEqual(self.verify(shared()), 0)
        before = snapshot(self.out)
        for number in (signal.SIGINT, signal.SIGTERM, signal.SIGHUP):
            with self.subTest(number):
                done = self.run_signal(number, script)
                self.assertEqual(done.returncode, 130, done.stderr)
                # One line, without the note of Python and its private paths.
                self.assertEqual(json.loads(done.stderr)["class"], "interrupted")
                self.assertEqual(snapshot(self.out), before)

    def test_a_signal_outside_the_work_has_no_traceback(self):
        """Before `main` starts its work, while it says why it failed and after it."""
        stop = "os.kill(os.getpid(), number)"
        for name, change, code in (
            ("before", f"cli.parser = lambda: {stop}", 130),
            ("first line", f"cli.main = lambda: {stop}", 130),
            ("failure", f"cli.say = lambda *a: {stop}", 130),
            ("after", f"import atexit; atexit.register(lambda: {stop})", 2),
        ):
            script = (
                "import os, sys; sys.path.insert(0, sys.argv[1]);"
                f"from market_audit import cli; number = int(sys.argv[2]); {change};"
                "sys.argv = ['audit.py', *sys.argv[3:]]; sys.exit(cli.entry())"
            )
            for number in (signal.SIGINT, signal.SIGTERM, signal.SIGHUP):
                with self.subTest(name, number=number):
                    done = subprocess.run(
                        [
                            *(sys.executable, "-c", script, HOME, str(int(number))),
                            *("verify", "--edition", self.root / "none"),
                            *("--edition-only", "--output", self.out),
                        ],
                        capture_output=True,
                        text=True,
                        check=False,
                    )
                    self.assertEqual(done.returncode, code, done.stderr)
                    self.assertNotIn("Traceback", done.stderr)
                    self.assertNotIn("KeyboardInterrupt", done.stderr)

    def test_a_keyboard_interrupt_in_publish_cleans_first_and_keeps_previous(self):
        with (
            patch.object(bundle, "write", side_effect=KeyboardInterrupt),
            self.assertRaises(KeyboardInterrupt),
        ):
            bundle.publish(self.out, NEW, RUN)
        self.assertFalse(self.out.exists())
        bundle.publish(self.out, OLD, RUN)
        before = snapshot(self.out)
        with (
            patch.object(bundle, "write", side_effect=KeyboardInterrupt),
            self.assertRaises(KeyboardInterrupt),
        ):
            bundle.publish(self.out, NEW, RUN)
        self.assertEqual(snapshot(self.out), before)
        self.assertEqual(list(self.out.glob(".partial-*")), [])


class Offline(unittest.TestCase):
    def test_every_socket_is_refused(self):
        code = (
            "import sys; sys.path.insert(0, sys.argv[1]);"
            "from market_audit import offline; offline.enforce();\n"
            "import socket, urllib.request\n"
            "for use in (lambda: socket.create_connection(('192.0.2.1', 9), 1),"
            " lambda: socket.getaddrinfo('example.invalid', 80),"
            " lambda: urllib.request.urlopen('http://192.0.2.1/', timeout=1)):\n"
            "    try:\n        use(); print('reached')\n"
            "    except Exception as exc: print(type(exc).__name__)\n"
        )
        done = subprocess.run(
            [sys.executable, "-c", code, HOME],
            capture_output=True,
            text=True,
            check=False,
        )
        self.assertEqual(done.stdout.split(), ["Problem"] * 3, done.stderr)

    def test_the_guard_is_on_in_every_command(self):
        self.assertTrue(callable(offline.enforce))
        text = (HOME / "market_audit/cli.py").read_text()
        self.assertLess(
            text.index("offline.enforce()"), text.index("return execute(args)")
        )
        for path in (HOME / "market_audit").glob("*.py"):
            self.assertNotRegex(
                path.read_text(), r"import (urllib\.request|http|socket)"
            )


class Text(Case):
    def test_an_official_label_cannot_become_a_formula(self):
        from market_audit.report import table

        raw = table(("a", "b"), [{"a": '=HYPERLINK("x")', "b": -4}])
        self.assertEqual(raw, b'a,b\n"\'=HYPERLINK(""x"")",-4\n')
        for payload in (" =1+1", "\r=1+1", "\n=1+1", "'=1+1", "\uff1d1+1"):
            with self.subTest(payload=payload):
                out = table(("a",), [{"a": payload}]).decode()
                self.assertTrue(
                    out.startswith("a\n'"),
                    f"unquoted formula {payload!r} -> {out!r}",
                ) if not out.startswith('a\n"') else self.assertTrue(
                    out.startswith("a\n\"'"),
                    f"quoted formula {payload!r} -> {out!r}",
                )

    def test_say_closes_devnull_fd_on_oserror(self):
        from market_audit import cli

        opened, closed = [], []

        def fake_open(path, flags):
            opened.append(99)
            return 99

        class BrokenStream:
            def write(self, _):
                raise OSError(32, "Broken pipe")

            def flush(self):
                pass

            def fileno(self):
                return 2

        with (
            patch.object(os, "open", fake_open),
            patch.object(os, "dup2"),
            patch.object(os, "close", closed.append),
        ):
            cli.say({"ok": True}, BrokenStream())
        self.assertEqual(opened, [99])
        self.assertEqual(closed, [99])

    def test_markdown_renders_non_empty_and_empty_tables(self):
        from market_audit.report import markdown

        data = {
            "command": "verify",
            "verdict": "pass",
            "exit": 0,
            "subject": {"month": "2026-10"},
            "scope": {"sources": "read again"},
            "checks": [],
            "tables": [
                {
                    "title": "Filled",
                    "note": "Has rows.",
                    "columns": ["A", "B"],
                    "rows": [["x", 1234]],
                },
                {"title": "Empty", "columns": ["A"], "rows": []},
            ],
        }
        rendered = markdown(data, []).decode()
        self.assertIn(
            "## Filled\n\nHas rows.\n\n| A | B |\n|---|---|\n| x | 1,234 |", rendered
        )
        self.assertIn("## Empty\n\nNone.", rendered)

    def test_diagnostics_have_no_private_path(self):
        secret = self.root / "private-name"
        self.assertEqual(self.verify(shared(), edition=secret), 2)
        self.assertNotIn("private-name", self.stdout + self.stderr)
        problem = json.loads(self.stderr)
        self.assertEqual(set(problem), {"class", "stage", "month", "source"})
        self.assertTrue(Path(os.sep).is_dir())


if __name__ == "__main__":
    unittest.main()
