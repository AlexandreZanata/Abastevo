"""BUC-MARKET-AUDIT-REPLAY. A stand-in reader covers what the real one cannot do."""

import json
import os
import subprocess
import sys
import textwrap
import unittest

from support import READER, Case, build, needs_reader, shared, snapshot

from market_audit import synthetic
from market_audit.edition import SUFFIX
from market_audit.synthetic import Corpus


class Replay(Case):
    def replay(self, *items, reader=None, sources=None, extra=()):
        args = ["replay", "--reader", reader or READER, "--output", self.out]
        for item in items:
            args += ["--edition", item / "edition"]
            args += ["--sources", item / "sources"]
        return self.call(*args, "--runs", 2, *extra)

    def stub(self, body):
        """An executable that receives --inputs and --output like the reader."""
        path = self.root / "reader"
        text = f"#!{sys.executable}\nimport json, os, pathlib, sys, time\n"
        text += "inputs, output = sys.argv[2], pathlib.Path(sys.argv[4])\n"
        path.write_text(text + textwrap.dedent(body))
        path.chmod(0o755)
        return path


class Stub(Replay):
    def test_documented_diagnostic_is_kept_and_private_text_is_dropped(self):
        reader = self.stub(
            """
            print(json.dumps({"error": "invalid_schema", "month": "2026-10",
                "kind": "city", "row": "PRIVATE ROW", "path": inputs}), file=sys.stderr)
            sys.exit(1)
            """
        )
        self.assertEqual(self.replay(shared(), reader=reader), 1)
        row = self.rows()[0]
        self.assertEqual(
            [row[k] for k in ("class", "month", "source", "note")],
            ["reader-refused", "2026-10", "city", "invalid_schema"],
        )
        for path in (self.out / "latest/").iterdir():
            self.assertNotIn("PRIVATE ROW", path.read_text())
            self.assertNotIn(str(self.root), path.read_text())

    def test_output_that_changes_between_equal_runs(self):
        reader = self.stub(
            """
            output.mkdir()
            for name in ("fleet.json", "models.json"):
                (output / name).write_text(str(time.monotonic_ns()))
            """
        )
        inputs = self.inputs()
        code = self.call(
            *("replay", "--reader", reader, "--inputs", inputs, "--runs", 2),
            *("--sources", shared() / "sources", "--output", self.out),
        )
        self.assertEqual(code, 1)
        self.assertIn("output-changes", self.classes())

    def inputs(self):
        path = self.root / "inputs.json"
        manifest = json.loads((shared() / "edition/manifest.json").read_bytes())
        path.write_text(json.dumps({k: manifest[k] for k in ("month", "sources")}))
        return path

    def test_slow_reader_is_stopped_and_stays_unverified(self):
        reader = self.stub("time.sleep(60)\n")
        code = self.replay(shared(), reader=reader, extra=("--timeout", 1))
        self.assertEqual(code, 3)
        self.assertIn("reader-timeout", self.classes())
        self.assert_failed("reader-exit", "unverified")
        self.assertEqual(self.report()["verdict"], "incomplete")

    def test_reader_has_no_network_and_a_minimal_environment(self):
        reader = self.stub(
            """
            import socket
            output.mkdir()
            names = [n for _, n in socket.if_nameindex()]
            try:
                socket.create_connection(("192.0.2.1", 80), 1)
                reached = True
            except OSError:
                reached = False
            for name in ("fleet.json", "models.json"):
                (output / name).write_text(json.dumps([names, reached, "SECRET" in os.environ]))
            """
        )
        os.environ["SECRET"] = "x"
        self.addCleanup(os.environ.pop, "SECRET")
        self.call(
            *("replay", "--reader", reader, "--inputs", self.inputs(), "--runs", 1),
            *("--sources", shared() / "sources", "--output", self.out),
        )
        import hashlib

        expected = hashlib.sha256(
            json.dumps([["lo"], False, False]).encode()
        ).hexdigest()
        self.assertEqual(self.report()["tables"][0]["rows"][0][3], expected)

    def test_reader_that_changes_an_input_is_reported(self):
        folder = self.corpus("own", Corpus())
        reader = self.stub(
            """
            source = json.load(open(inputs))["sources"][0]["path"]
            os.utime(source, ns=(1, 1))
            sys.exit(1)
            """
        )
        self.assertEqual(self.replay(folder, reader=reader), 1)
        self.assertIn("input-changed", self.classes())

    def test_measurement_does_not_inherit_the_size_of_the_auditor(self):
        weight = bytearray(300 << 20)
        reader = self.stub("sys.exit(1)\n")
        self.replay(shared(), reader=reader)
        run = json.loads((self.out / "latest/run.json").read_bytes())
        self.assertLess(run["editions"][0]["warmup"][0]["peakRssKiB"], 100 << 10)
        self.assertEqual(len(weight), 300 << 20)

    def test_missing_binary_and_missing_choice_are_operational(self):
        self.assertEqual(self.replay(shared(), reader=self.root / "none"), 2)
        code = self.call(
            *("replay", "--reader", self.stub(""), "--output", self.out),
            *("--sources", shared() / "sources"),
        )
        self.assertEqual(code, 2)


@needs_reader
class Real(Replay):
    def test_reader_repeats_the_edition_byte_for_byte(self):
        folder = shared()
        before = snapshot(folder)
        self.assertEqual(self.replay(folder), 0, self.stdout + self.stderr)
        self.assertEqual(snapshot(folder), before)
        for name in ("edition-agreement", "same-output", "inputs-unchanged"):
            self.assert_failed(name, "pass")
        run = json.loads((self.out / "latest/run.json").read_bytes())
        self.assertEqual(len(run["editions"][0]["runs"]), 2)
        self.assertRegex(run["reader"]["compiler"], "rustc version")
        read = {m["measure"]: m["median"] for m in run["summary"]}
        size = sum(p.stat().st_size for p in (folder / "sources").iterdir())
        self.assertGreaterEqual(read["bytesRead"], size)

    def test_one_failed_input_does_not_stop_the_next(self):
        broken = self.corpus("broken", Corpus("2026-09"))
        next((broken / "sources").glob("*.zip")).unlink()
        self.assertEqual(self.replay(broken, shared()), 3)
        rows = [r[:2] for r in self.report()["tables"][0]["rows"]]
        self.assertEqual(rows, [["2026-09", "not run"], ["2026-10", "accepted"]])

    def test_edition_that_the_reader_does_not_reproduce(self):
        def mutate(places, _):
            place = places["5107925"]
            place["history"]["2026-03"] += 1

        folder = build(self.root / "other", Corpus(), mutate=mutate)
        self.assertEqual(self.replay(folder), 1)
        row = next(r for r in self.rows() if r["class"] == "history-differs")
        self.assertEqual((row["month"], row["code"]), ("2026-03", "5107925"))

    def test_expected_output_digest(self):
        extra = ("--expect-output", f"2026-10/fleet.json={'0' * 64}")
        self.assertEqual(self.replay(shared(), extra=extra), 1)
        self.assertIn("unexpected-output", self.classes())

    def test_no_file_is_written_through_the_input_folders(self):
        """The reader runs on a read-only view of every source."""
        folder = self.corpus("frozen", Corpus())
        for path in (folder / "sources").iterdir():
            path.chmod(0o400)
        (folder / "sources").chmod(0o500)
        self.addCleanup((folder / "sources").chmod, 0o700)
        self.assertEqual(self.replay(folder), 0)


class Interface(unittest.TestCase):
    def test_help_of_every_command(self):
        from support import HOME

        for words in ((), ("verify",), ("compare",), ("replay",)):
            done = subprocess.run(
                [sys.executable, HOME / "audit.py", *words, "--help"],
                capture_output=True,
                text=True,
                check=False,
            )
            self.assertEqual(done.returncode, 0)
            self.assertIn("usage", done.stdout)

    def test_suffixes_cover_every_kind_of_the_generator(self):
        self.assertEqual({k for _, k in synthetic.Corpus().files}, set(SUFFIX))


if __name__ == "__main__":
    unittest.main()
