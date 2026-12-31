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

    def test_rows_of_another_namespace_are_read_as_the_reader_does(self):
        """The Rust reader looks only at the local name of an element."""
        members = parts(Corpus().files[MONTH, "city"])
        name = "xl/worksheets/sheet1.xml"
        whole = list(workbook.rows(archive(members.items())))
        head, mark, tail = members[name].rpartition(b"<row ")
        members[name] = head + b'<row xmlns="urn:other" ' + tail
        self.assertTrue(mark)
        self.assertEqual(list(workbook.rows(archive(members.items()))), whole)

    def test_the_reference_of_a_cell(self):
        for text, column in (
            *(("A1", 0), ("Z9", 25), ("AA10", 26), ("AZ1", 51), ("BA1", 52)),
            *(("ZZZ1234567", 18277), ("B", 1)),
        ):
            with self.subTest(text):
                self.assertEqual(workbook._letters(text), column)
        for text in (
            *("", "1", "a1", "AAAA1", "A12345678", "A1B", "A-1", "A1 ", "A1\n"),
            *("\u00c11", "A\u0661"),
        ):
            with self.subTest(text), self.assertRaises(Unreadable) as caught:
                workbook._letters(text)
            self.assertEqual(str(caught.exception), "cell")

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

    def test_workbook_size_sheet_header_and_table_errors(self):
        from unittest.mock import patch

        from market_audit.synthetic import workbook as book

        # Declared member size mismatch raises "size".
        fake_info = type(
            "I",
            (),
            {"compress_type": zipfile.ZIP_DEFLATED, "file_size": 10},
        )()
        fake_book = type(
            "B",
            (),
            {"open": lambda self, i: io.BytesIO(b"x" * 11)},
        )()
        with self.assertRaises(Unreadable) as caught:
            workbook.member(fake_book, fake_info, 100)
        self.assertEqual(str(caught.exception), "size")

        # Declared member size above limit raises "size" before opening.
        over_info = type(
            "I",
            (),
            {"compress_type": zipfile.ZIP_DEFLATED, "file_size": 101},
        )()
        never_open = type(
            "B",
            (),
            {
                "open": lambda self, i: (_ for _ in ()).throw(
                    AssertionError("must not open member over limit")
                )
            },
        )()
        with self.assertRaises(Unreadable) as caught:
            workbook.member(never_open, over_info, 100)
        self.assertEqual(str(caught.exception), "size")

        name = "xl/worksheets/sheet1.xml"

        # Packed archive > PACKED raises "size".
        with patch.object(workbook, "PACKED", 10):
            self.assertEqual(self.rows(Corpus().files[MONTH, "city"]), "size")

        # Sum of declared sizes > EXPANDED while every single member <= EXPANDED.
        padded = dict(parts(Corpus().files[MONTH, "city"]))
        padded["xl/media/pad.bin"] = b"0" * 50_000
        raw_padded = archive(padded.items())
        with zipfile.ZipFile(io.BytesIO(raw_padded)) as zf:
            max_single = max(i.file_size for i in zf.infolist())
            total_size = sum(i.file_size for i in zf.infolist())
        self.assertGreater(total_size, max_single + 1)
        with patch.object(workbook, "EXPANDED", max_single + 1):
            self.assertEqual(self.rows(raw_padded), "size")

        # Two worksheets both listed in workbook.xml still raise "worksheets".
        two = dict(parts(Corpus().files[MONTH, "city"]))
        two["xl/worksheets/sheet2.xml"] = two[name]
        two["xl/workbook.xml"] = two["xl/workbook.xml"].replace(
            b"</sheets>",
            b'<sheet name="S2" sheetId="2" r:id="rId99"/></sheets>',
            1,
        )
        two["xl/_rels/workbook.xml.rels"] = two["xl/_rels/workbook.xml.rels"].replace(
            b"</Relationships>",
            b'<Relationship Id="rId99" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/worksheet" Target="worksheets/sheet2.xml"/></Relationships>',
            1,
        )
        self.assertEqual(self.rows(archive(two.items())), "worksheets")

        # Empty <c> cell without <v> is skipped cleanly.
        with_empty = dict(parts(Corpus().files[MONTH, "city"]))
        with_empty[name] = with_empty[name].replace(
            b"</row>", b'<c r="Z1"></c></row>', 1
        )
        self.assertTrue(list(workbook.rows(archive(with_empty.items()))))

        # Non-sheet element with r:id in workbook.xml is ignored.
        wb_xml = with_empty["xl/workbook.xml"].replace(
            b"<sheets>", b'<other r:id="rId9"/><sheets>', 1
        )
        with_empty["xl/workbook.xml"] = wb_xml
        self.assertTrue(list(workbook.rows(archive(with_empty.items()))))

        # Columns: unknown header, duplicate type, missing total.
        with self.assertRaises(Unreadable) as caught:
            workbook.Columns(
                {0: "UF", 1: "MUNICIPIO", 2: "TOTAL", 3: "UNKNOWN"},
                ("A",),
                ("UF", "MUNICIPIO"),
            )
        self.assertEqual(str(caught.exception), "header")
        with self.assertRaises(Unreadable) as caught:
            workbook.Columns(
                {0: "UF", 1: "MUNICIPIO", 2: "TOTAL", 3: "A", 4: "A"},
                ("A",),
                ("UF", "MUNICIPIO"),
            )
        self.assertEqual(str(caught.exception), "header")
        with self.assertRaises(Unreadable) as caught:
            workbook.Columns(
                {0: "UF", 1: "MUNICIPIO", 2: "A"}, ("A",), ("UF", "MUNICIPIO")
            )
        self.assertEqual(str(caught.exception), "header")

        # city_sheet: preamble, empty municipality, zero data rows.
        with self.assertRaises(Unreadable) as caught:
            workbook.city_sheet(book([["T"], ["a", "b"]]), ("A",))
        self.assertEqual(str(caught.exception), "preamble")
        with self.assertRaises(Unreadable) as caught:
            workbook.city_sheet(
                book(
                    [
                        ["T"],
                        [None, None, 1],
                        ["UF", "MUNICIPIO", "TOTAL", "A"],
                        ["MT", None, 1, 1],
                    ]
                ),
                ("A",),
            )
        self.assertEqual(str(caught.exception), "geography")
        with self.assertRaises(Unreadable) as caught:
            workbook.city_sheet(
                book([["T"], [None, None, 0], ["UF", "MUNICIPIO", "TOTAL", "A"]]),
                ("A",),
            )
        self.assertEqual(str(caught.exception), "no-table")

        # share: non-finite values raise ValueError.
        for bad in ("NaN", "Infinity", "-Infinity"):
            with self.assertRaises(ValueError):
                workbook.share(bad)

        # state_sheet: bad share cell, missing Brasil row.
        rows = World().state_rows(MONTH)
        share_row = next(r for r in rows if len(r) > 1 and r[1] == "100%")
        share_row[2] = "not-a-number"
        with self.assertRaises(Unreadable) as caught:
            workbook.state_sheet(book(rows), tuple(World().state_rows(MONTH)[1][2:]))
        self.assertEqual(str(caught.exception), "shares")
        with self.assertRaises(Unreadable) as caught:
            workbook.state_sheet(
                book(
                    [
                        ["T"],
                        ["Grandes Regiões e Unidades da Federação", "TOTAL", "A"],
                        ["Acre", 1, 1],
                    ]
                ),
                ("A",),
            )
        self.assertEqual(str(caught.exception), "no-table")

        # fuel_table: wrong header, missing column in row, empty table.
        with self.assertRaises(Unreadable) as caught:
            workbook.fuel_table(book([["A", "B"]]))
        self.assertEqual(str(caught.exception), "header")
        head = ["UF", "MUNICIPIO", "COMBUSTIVEL VEICULO", "QTD. VEICULOS"]
        with self.assertRaises(Unreadable) as caught:
            workbook.fuel_table(book([head, ["MT", "SORRISO", None, 1]]))
        self.assertEqual(str(caught.exception), "empty")
        with self.assertRaises(Unreadable) as caught:
            workbook.fuel_table(book([head]))
        self.assertEqual(str(caught.exception), "no-table")

    def test_renavam_validation_and_parsing_errors(self):
        import tempfile
        from unittest.mock import patch

        from market_audit import renavam

        with self.assertRaises(Unreadable) as caught:
            renavam._amount(b"abc")
        self.assertEqual(str(caught.exception), "quantity")

        with self.assertRaises(Unreadable) as caught:
            renavam._header(b"WRONG;HEADER\r\n")
        self.assertEqual(str(caught.exception), "header")

        # Quoted field with embedded delimiter and reordered header.
        reordered = (
            b"Qtd. Veiculos;Ano Fabricacao Veiculo CRV;Marca Modelo;Municipio;UF\r\n"
        )
        row = b'2.0;2020;"VW;GOL";SORRISO;MATO GROSSO\r\n'
        groups = list(renavam._groups(io.BytesIO(reordered + row)))
        self.assertEqual(groups, [("MATO GROSSO", "SORRISO", 1, {"VW;GOL": 2})])

        # Wrong column count raises "columns".
        with self.assertRaises(Unreadable) as caught:
            list(renavam._groups(io.BytesIO(reordered + b"1;2;3\r\n")))
        self.assertEqual(str(caught.exception), "columns")

        # Line length boundaries: exact 4096 bytes at EOF without newline passes;
        # 4096 bytes + newline or 4097 bytes raises "line".
        base_row = b"SP;SAO PAULO;;2026;1"
        pad_4096 = 4096 - len(base_row)
        line_4096 = b"SP;SAO PAULO;" + (b"A" * pad_4096) + b";2026;1"
        self.assertEqual(len(line_4096), 4096)
        std_header = b"UF;MUNICIPIO;MARCAMODELO;ANOFABRICACAOVEICULOCRV;QTDVEICULOS\n"
        self.assertEqual(
            len(list(renavam._groups(io.BytesIO(std_header + line_4096)))), 1
        )
        with self.assertRaises(Unreadable) as caught:
            list(renavam._groups(io.BytesIO(std_header + line_4096 + b"\n")))
        self.assertEqual(str(caught.exception), "line")
        with self.assertRaises(Unreadable) as caught:
            list(renavam._groups(io.BytesIO(std_header + line_4096 + b"X")))
        self.assertEqual(str(caught.exception), "line")

        # Chunk boundary splitting inside a line and inside a quoted field.
        multi = (
            std_header
            + b'SP;SAO PAULO;"VW;GOL";2026;1\r\n'
            + b"SP;SAO PAULO;FIAT/UNO;2026;2\n"
        )
        with patch.object(renavam, "CHUNK", 17):
            groups = list(renavam._groups(io.BytesIO(multi)))
        self.assertEqual(groups, [("SP", "SAO PAULO", 2, {"VW;GOL": 1, "FIAT/UNO": 2})])

        # _judge: with 10 listed items vs <10 listed items.
        ten = {"models": {"top": [{"name": f"M/{i}"} for i in range(10)]}}
        counts = {f"M/{i}": 10 - i for i in range(10)} | {"Z/EXTRA": 5}
        self.assertEqual(renavam._judge(ten, counts)[2], 5)
        self.assertEqual(renavam._judge(ten, counts | {"Z/EXTRA": 1})[2], 0)

        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            # Split municipality blocks raise "blocks".
            member = model_member(MONTH)
            split_text = (
                MODEL_HEADER
                + "\r\nMATO GROSSO;SORRISO;VW/GOL;2020;1.0\r\n"
                + "MATO GROSSO;SINOP;VW/GOL;2020;1.0\r\n"
                + "MATO GROSSO;SORRISO;VW/UP;2020;1.0\r\n"
            ).encode()
            split_zip = root / "split.zip"
            split_zip.write_bytes(archive([(member, split_text)]))
            ed = Edition(shared() / "edition")
            from market_audit.places import Geography

            geo = Geography(shared() / "ibge.json")
            with self.assertRaises(Unreadable) as caught:
                renavam.read(split_zip, MONTH, ed.places, geo)
            self.assertEqual(str(caught.exception), "blocks")

            # Corrupt ZIP raises "archive".
            bad_zip = root / "bad.zip"
            bad_zip.write_bytes(b"not a zip")
            with self.assertRaises(Unreadable) as caught:
                renavam.read(bad_zip, MONTH, ed.places, geo)
            self.assertEqual(str(caught.exception), "archive")

            # Invalid UTF-8 inside member raises "text".
            bad_utf8 = root / "utf8.zip"
            bad_utf8.write_bytes(
                archive([(member, MODEL_HEADER.encode() + b"\r\n\xff;a;b;2020;1\r\n")])
            )
            with self.assertRaises(Unreadable) as caught:
                renavam.read(bad_utf8, MONTH, ed.places, geo)
            self.assertEqual(str(caught.exception), "text")

    def test_edition_helpers_and_sources_validation(self):
        import errno
        import gzip
        import hashlib
        import tempfile

        from market_audit import edition

        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            fifo = root / "pipe"
            os.mkfifo(fifo)
            with self.assertRaises(OSError) as caught:
                edition.regular(fifo)
            self.assertEqual(caught.exception.errno, errno.EINVAL)

            with self.assertRaises(ValueError):
                edition.parse(b'{"a": NaN}')
            with self.assertRaises((ValueError, UnicodeEncodeError)):
                edition.parse(b'"\\ud800"')

            self.assertTrue(
                edition.names_period(
                    "https://www.gov.br/x/frota_maro_2026.xlsx", "2026-03"
                )
            )
            self.assertFalse(
                edition.names_period(
                    "https://www.gov.br/x/frota_abril_2026.xlsx", "2026-03"
                )
            )

            # Valid gzip archive with empty places dict raises invalid-archive.
            folder = root / "empty-places"
            folder.mkdir()
            manifest = json.loads((shared() / "edition/manifest.json").read_bytes())
            raw = gzip.compress(json.dumps({"places": {}, "metadata": {}}).encode())
            manifest["sha256"] = hashlib.sha256(raw).hexdigest()
            (folder / (manifest["sha256"] + ".json.gz")).write_bytes(raw)
            (folder / "manifest.json").write_text(json.dumps(manifest))
            with self.assertRaises(Problem) as caught:
                edition.Edition(folder)
            self.assertEqual(caught.exception.data["class"], "invalid-archive")

            with self.assertRaises(Problem) as caught:
                edition.Sources([root / "missing-sources"])
            self.assertEqual(caught.exception.data["class"], "missing-folder")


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
            # Before this line the interpreter answers, and README.md says how.
            while child.poll() is None and not self.listens(child.pid):
                time.sleep(0.001)
            time.sleep(number * 0.03)
            child.send_signal(signal.SIGINT)
            _, err = child.communicate(timeout=60)
            self.assertNotIn(b"Traceback", err)
            self.assertIn(child.returncode, (0, 130), err)

    @staticmethod
    def listens(pid):
        """SIGHUP is the last signal that audit.py takes and Python takes none."""
        try:
            text = Path(f"/proc/{pid}/status").read_text()
        except OSError:
            return False
        caught = int(text.partition("SigCgt:")[2].split()[0], 16)
        return bool(caught >> (signal.SIGHUP - 1) & 1)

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
