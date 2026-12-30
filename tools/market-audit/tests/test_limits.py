"""Hostile or damaged inputs, outputs and arguments. Each one has a class."""

import bz2
import io
import json
import lzma
import os
import resource
import shutil
import signal
import struct
import subprocess
import sys
import time
import unittest
import zipfile
from pathlib import Path

from support import HOME, Case, needs_namespaces, shared, snapshot

from market_audit import bundle, workbook
from market_audit.edition import Edition
from market_audit.report import Problem
from market_audit.synthetic import MODEL_HEADER, Corpus, World, archive, model_member
from market_audit.workbook import Unreadable

MONTH = "2026-10"


def parts(raw):
    with zipfile.ZipFile(io.BytesIO(raw)) as book:
        return {i.filename: book.read(i) for i in book.infolist()}


def lying(raw, name, size):
    """The same archive, with another declared size for one member."""
    data = bytearray(raw)
    with zipfile.ZipFile(io.BytesIO(raw)) as book:
        info = book.getinfo(name)
        at = book.start_dir
    while data[at : at + 4] == b"PK\1\2":
        length, extra, comment = struct.unpack_from("<HHH", data, at + 28)
        if data[at + 46 : at + 46 + length].decode() == name:
            struct.pack_into("<I", data, at + 24, size)
            struct.pack_into("<I", data, info.header_offset + 22, size)
        at += 46 + length + extra + comment
    return bytes(data)


class Files(unittest.TestCase):
    def rows(self, raw):
        with self.assertRaises(Unreadable) as caught:
            list(workbook.rows(raw))
        return str(caught.exception)

    def test_damaged_workbooks_are_an_unknown_layout(self):
        good = parts(Corpus().files[MONTH, "city"])
        name = "xl/worksheets/sheet1.xml"
        for title, old, new in (
            ("index", b't="s"><v>0<', b't="s"><v>abc<'),
            ("negative index", b't="s"><v>0<', b't="s"><v>-81<'),
            ("arabic index", b't="s"><v>0<', 't="s"><v>\u0660<'.encode()),
            ("grouped index", b't="s"><v>1<', b't="s"><v>0_1<'),
            ("long reference", b'r="A1"', b'r="' + b"A" * 400_000 + b'1"'),
            ("float index", b't="s"><v>0<', b't="s"><v>1e3<'),
            ("huge index", b't="s"><v>0<', b't="s"><v>' + b"9" * 5000 + b"<"),
            ("encoding", b'encoding="UTF-8"', b'encoding="x-none"'),
            ("wide encoding", b'encoding="UTF-8"', b'encoding="shift_jis"'),
        ):
            with self.subTest(title):
                changed = dict(good)
                self.assertIn(old, changed[name])
                changed[name] = changed[name].replace(old, new, 1)
                self.rows(archive(changed.items()))

    def test_a_wide_text_cannot_hide_an_entity(self):
        members = parts(Corpus().files[MONTH, "city"])
        name = "xl/worksheets/sheet1.xml"
        text = members[name].decode().partition("?>")[2]
        head = '<?xml version="1.0" encoding="UTF-16"?><!DOCTYPE w [<!ENTITY a "1">]>'
        members[name] = (head + text).encode("utf-16")
        self.assertEqual(self.rows(archive(members.items())), "xml")

    def test_other_compressions_are_refused(self):
        good = parts(Corpus().files[MONTH, "city"])
        for method in (zipfile.ZIP_BZIP2, zipfile.ZIP_LZMA):
            target = io.BytesIO()
            with zipfile.ZipFile(target, "w", method) as book:
                for name, body in good.items():
                    book.writestr(name, body)
            self.assertEqual(self.rows(target.getvalue()), "compression")
        self.assertTrue(bz2 and lzma)

    def test_a_member_longer_than_it_says_uses_little_memory(self):
        members = parts(Corpus().files[MONTH, "city"])
        name = "xl/worksheets/sheet1.xml"
        members[name] = b" " * (200 << 20)
        raw = lying(archive(members.items()), name, 1000)
        self.assertLess(len(raw), 4 << 20)
        members.clear()
        code = """
import resource, sys
sys.path.insert(0, sys.argv[1])
from market_audit import workbook
before = resource.getrusage(resource.RUSAGE_SELF).ru_maxrss
raw = sys.stdin.buffer.read()
try:
    list(workbook.rows(raw))
except workbook.Unreadable:
    print(resource.getrusage(resource.RUSAGE_SELF).ru_maxrss - before)
"""
        done = subprocess.run(
            [sys.executable, "-c", code, HOME],
            input=raw,
            capture_output=True,
            check=True,
        )
        self.assertLess(int(done.stdout), 40 << 10)


class Commands(Case):
    def deep(self, corpus):
        return self.verify(self.corpus("made", corpus), "--deep")

    def test_a_text_with_one_endless_line(self):
        corpus = Corpus()
        good = corpus.files[MONTH, "models"]
        folder = self.corpus("made", corpus)
        line = b"MATO GROSSO;SORRISO;" + b"X" * (1 << 20) + b";2010; 1.0\r\n"
        raw = archive([(model_member(MONTH), MODEL_HEADER.encode() + b"\r\n" + line)])
        self.assertNotEqual(raw, good)
        self.replace_source(folder, "models", raw)
        self.assertEqual(self.verify(folder, "--deep"), 3)
        self.assertIn("unreadable-layout", self.classes())
        self.assertIn("line", {r["note"] for r in self.rows()})

    def replace_source(self, folder, kind, raw):
        """Other bytes for one source, with the edition pointing at them."""
        import hashlib

        from support import synthetic

        edition = Edition(folder / "edition")
        manifest = {k: v for k, v in edition.manifest.items() if k != "sha256"}
        item = next(
            s
            for s in manifest["sources"]
            if (s["kind"], s["month"]) == (kind, manifest["month"])
        )
        item["sha256"] = hashlib.sha256(raw).hexdigest()
        suffix = ".zip" if kind == "models" else ".xlsx"
        (folder / "sources" / (item["sha256"] + suffix)).write_bytes(raw)
        data = {"places": edition.places}
        synthetic.importer("release").publish(folder / "edition", data, manifest)

    def test_one_damaged_file_does_not_stop_the_others(self):
        folder = self.corpus("made", Corpus())
        good = parts(Corpus().files[MONTH, "city"])
        name = "xl/worksheets/sheet1.xml"
        good[name] = good[name].replace(b't="s"><v>0<', b't="s"><v>abc<', 1)
        self.replace_source(folder, "city", archive(good.items()))
        self.assertEqual(self.verify(folder), 3)
        found = [r for r in self.rows() if r["class"] == "unreadable-layout"]
        self.assertEqual([(r["month"], r["source"]) for r in found], [(MONTH, "city")])
        self.assertEqual(self.checks()["fuel-total"]["status"], "pass")

    def test_wrong_geography_tables(self):
        good = json.loads((shared() / "ibge.json").read_bytes())
        code = next(iter(good))
        for title, text in {
            "list": "[]",
            "number": "7",
            "empty": "{}",
            "name": json.dumps(good | {code: {"u": "MT", "n": None}}),
            "uf": json.dumps(good | {code: {"u": ["MT"], "n": "X"}}),
            "other uf": json.dumps(good | {code: {"u": "XX", "n": "X"}}),
            "code": json.dumps(good | {"12": {"u": "MT", "n": "X"}}),
            "deep": "[" * 60000,
        }.items():
            with self.subTest(title):
                folder = self.root / "case"
                shutil.rmtree(folder, ignore_errors=True)
                shutil.copytree(shared(), folder)
                (folder / "ibge.json").write_text(text)
                self.assertEqual(self.verify(folder), 2)
                self.assertIn("invalid-geography", self.stderr)

    def test_a_pipe_or_a_device_never_blocks(self):
        for name, label in (
            ("manifest.json", "missing-manifest"),
            ("archive", "missing-archive"),
            ("ibge.json", "invalid-geography"),
            ("source", None),
        ):
            with self.subTest(name):
                self.setUp()
                folder = self.root / "case"
                shutil.copytree(shared(), folder)
                if name == "archive":
                    path = next((folder / "edition").glob("*.gz"))
                elif name == "source":
                    path = next((folder / "sources").glob("*.xlsx"))
                else:
                    path = folder / name
                    if not path.exists():
                        path = folder / "edition" / name
                path.unlink()
                os.mkfifo(path)
                signal.alarm(60)
                self.addCleanup(signal.alarm, 0)
                code = self.verify(folder)
                signal.alarm(0)
                self.assertEqual(code, 2 if label else 3)
                self.assertIn(label or "", self.stderr)
        self.setUp()
        args = [*("verify", "--edition", shared() / "edition"), "--edition-only"]
        code = self.call(*args, "--geography", "/dev/zero", "--output", self.out)
        self.assertEqual(code, 2)

    def test_an_edition_with_wrong_places_is_not_compared(self):
        real = shared() / "edition"
        manifest = json.loads((real / "manifest.json").read_bytes())
        from support import changed

        for title, change in {
            "brands": lambda p, m: p["5107925"].update(brands=0),
            "history": lambda p, m: p["5107925"].update(history=["x"]),
            "type name": lambda p, m: p["5107925"]["types"][0].update(name=7),
            "number": lambda p, m: p.update({"5107925": 7}),
            "country": lambda p, m: p.pop("BR"),
        }.items():
            with self.subTest(title):
                self.setUp()
                folder = changed(self.root / "after", change)
                code = self.compare(shared(), folder, sources=False)
                self.assertEqual(code, 2)
                self.assertIn("invalid-edition", self.stderr)
        self.assertEqual(manifest["month"], MONTH)

    def test_huge_numbers_are_differences_and_not_crashes(self):
        from support import changed

        def change(places, _):
            places["5107925"]["annual"]["delta"] = 10**400
            places["5107925"]["parentShare"] = 10**400

        folder = changed(self.root / "after", change)
        self.assertEqual(self.verify(folder, sources=False), 1)
        self.assertLessEqual({"variation-differs", "share-differs"}, self.classes())


class Output(Case):
    def refused(self, label, *args):
        self.assertEqual(self.call(*args, "--output", self.out), 2, self.stdout)
        self.assertEqual(json.loads(self.stderr)["class"], label)

    def test_every_command_refuses_an_output_near_an_input(self):
        folder = self.root / "copy"
        shutil.copytree(shared(), folder)
        shutil.copytree(shared(), self.root / "other")
        reader = self.root / "bin/reader"
        reader.parent.mkdir()
        reader.write_text("#!/bin/sh\nexit 1\n")
        reader.chmod(0o755)
        geography = ("--geography", self.root / "other/ibge.json")
        cases = {
            "verify": ("verify", "--edition", folder / "edition", *geography),
            "compare": (
                *("compare", "--before", folder / "edition"),
                *("--after", self.root / "other/edition", *geography),
            ),
            "replay": ("replay", "--reader", reader, "--edition", folder / "edition"),
            "matrix": ("matrix", "--reader", reader),
        }
        before = snapshot(self.root)
        near = [folder / "edition/report", folder / "sources/report", folder]
        for name, args in cases.items():
            if name != "matrix":
                args = (*args, "--sources", folder / "sources")
            places = [reader.parent] if name == "matrix" else list(near)
            if name in ("verify", "compare"):
                places.append(self.root / "other")
            if name == "replay":
                places.append(reader.parent)
            for out in places:
                with self.subTest(name, out=out.name):
                    self.out = out
                    self.refused("output-overlaps-input", *args)
        self.out = self.root / "report"
        args = (*cases["replay"], "--sources", folder / "sources")
        self.refused("output-overlaps-input", *args, "--work", folder / "sources")
        previous, tempfile_dir = sys.modules["tempfile"], folder / "sources"
        self.addCleanup(setattr, previous, "tempdir", previous.tempdir)
        previous.tempdir = str(tempfile_dir)
        self.refused("output-overlaps-input", *args)
        self.assertEqual(snapshot(self.root), before)

    def test_a_link_inside_the_output_is_refused(self):
        folder = self.root / "copy"
        shutil.copytree(shared(), folder)
        self.verify(shared(), sources=False)
        shutil.rmtree(self.out / "runs")
        (self.out / "runs").symlink_to(folder / "edition")
        before = snapshot(folder)
        self.assertEqual(self.verify(folder, sources=False), 2)
        self.assertIn("output-not-owned", self.stderr)
        self.assertEqual(snapshot(folder), before)

    def test_paths_that_the_system_cannot_write(self):
        loop = self.root / "loop"
        loop.symlink_to(loop)
        closed = self.root / "closed"
        closed.mkdir(mode=0o500)
        for out in (loop / "x", self.root / ("n" * 300), closed / "report"):
            with self.subTest(out.name[:8]):
                self.out = out
                self.assertEqual(self.verify(shared(), sources=False), 2)
                self.assertIn(
                    json.loads(self.stderr)["class"],
                    {"output-write", "output-not-a-folder"},
                )

    def test_a_link_followed_by_the_parent_folder(self):
        real = self.root / "a/b"
        real.mkdir(parents=True)
        (self.root / "link").symlink_to(real)
        self.out = self.root / "link/../report"
        self.assertEqual(self.verify(shared(), sources=False), 0, self.stderr)
        self.assertTrue((self.root / "a/report/latest/report.json").is_file())

    def test_usage_errors_do_not_repeat_the_arguments(self):
        for args, option in (
            (("replay", "--cpu", "/home/private/2"), "--cpu"),
            (("verify", "/home/private/secret"), ""),
            (("nothing", "/home/private/secret"), ""),
            (("verify", "--edition", "/home/private/secret"), "--output"),
        ):
            with self.subTest(args[0]):
                self.assertEqual(self.call(*args), 2)
                self.assertNotIn("private", self.stdout + self.stderr)
                found = json.loads(self.stderr)
                self.assertEqual(
                    (found["class"], found["stage"]), ("usage", "arguments")
                )
                self.assertIn(option, found.get("option", ""))

    def test_an_internal_error_never_looks_like_a_divergence(self):
        from unittest.mock import patch

        from market_audit import cli

        os.environ["MARKET_AUDIT_DEBUG"] = "1"
        self.addCleanup(os.environ.pop, "MARKET_AUDIT_DEBUG")
        with patch.object(cli, "verify", side_effect=IndexError("private row")):
            self.assertEqual(self.verify(shared(), sources=False), 2)
        self.assertEqual(json.loads(self.stderr)["class"], "internal")
        self.assertNotIn("private", self.stderr)

    def test_repeated_expectations_are_refused(self):
        args = ("--expect", "total=1", "--expect", "total=2")
        self.assertEqual(self.verify(shared(), *args, sources=False), 2)
        self.assertIn("repeated-expectation", self.stderr)

    def test_a_link_left_by_a_kill_is_removed(self):
        self.verify(shared(), sources=False)
        (self.out / ".latest-1").symlink_to("runs/none")
        self.verify(shared(), sources=False)
        self.assertEqual(list(self.out.glob(".latest-*")), [])

    def test_a_closed_output_keeps_the_exit_of_the_verdict(self):
        command = [sys.executable, HOME / "audit.py", "verify", "--edition-only"]
        command += ["--edition", shared() / "edition"]
        command += ["--geography", shared() / "ibge.json", "--output", self.out]
        with open("/dev/full", "w") as full:
            done = subprocess.run(
                command, stdout=full, stderr=subprocess.PIPE, check=False
            )
        self.assertEqual((done.returncode, done.stderr), (0, b""))
        self.assertTrue((self.out / "latest/report.json").is_file())

    def test_an_interruption_at_any_moment_has_no_traceback(self):
        command = [sys.executable, HOME / "audit.py", "verify", "--edition-only"]
        command += ["--edition", shared() / "edition"]
        command += ["--geography", shared() / "ibge.json", "--output", self.out]
        for number in range(12):
            child = subprocess.Popen(
                command, stdout=subprocess.DEVNULL, stderr=subprocess.PIPE
            )
            path = Path(f"/proc/{child.pid}/cmdline")
            while child.poll() is None:
                try:
                    if b"audit.py" in path.read_bytes():
                        break
                except OSError:
                    break
                time.sleep(0.001)
            time.sleep(0.05 + number * 0.03)
            if child.poll() is None:
                child.send_signal(signal.SIGINT)
            _, err = child.communicate(timeout=60)
            early = err.startswith((b"Fatal Python error", b"KeyboardInterrupt"))
            if child.returncode != -signal.SIGINT and not early:
                # Python itself had started.
                self.assertNotIn(b"Traceback", err)
                self.assertIn(child.returncode, (0, 130))

    @needs_namespaces
    def test_a_full_work_folder_is_not_a_finding(self):
        small = self.root / "small"
        small.mkdir()
        inputs = self.root / "inputs.json"
        manifest = json.loads((shared() / "edition/manifest.json").read_bytes())
        inputs.write_text(json.dumps({k: manifest[k] for k in ("month", "sources")}))
        script = (
            'mount -t tmpfs -o size=4k none "$1" && echo x >"$1/x"; shift; exec "$@"'
        )
        command = ["unshare", "-Urm", "sh", "-c", script, "sh", small]
        command += [sys.executable, HOME / "audit.py", "replay", "--work", small]
        command += ["--reader", "/bin/true", "--inputs", inputs, "--output", self.out]
        command += ["--sources", shared() / "sources", "--no-isolation"]
        done = subprocess.run(command, capture_output=True, text=True, check=False)
        self.assertEqual(done.returncode, 2, done.stdout)
        self.assertEqual(json.loads(done.stderr)["class"], "no-space")
        self.assertFalse(self.out.exists())

    def test_measurements_name_the_run_they_belong_to(self):
        aside = {"run.json": b"{}\n", "measurements.md": b"x\n"}
        bundle.publish(self.out, {"report.json": b"1\n"}, aside)
        self.assertTrue((self.out / "latest/measurements.md").is_file())
        with self.assertRaises(Problem):
            bundle.separate(self.out, [self.out / "x"])


assert World and resource

if __name__ == "__main__":
    unittest.main()
