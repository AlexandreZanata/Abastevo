"""Synthetic OOXML controls for the offline NCM verifier."""

import hashlib
import io
import json
import tempfile
import unittest
import warnings
import zipfile
from contextlib import redirect_stderr, redirect_stdout
from pathlib import Path
from unittest.mock import patch

from scripts.fiscal_ncm import verify

MAIN = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
OFFICE = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
PACKAGE = "http://schemas.openxmlformats.org/package/2006/relationships"
BOOK = "xl/workbook.xml"
RELS = "xl/_rels/workbook.xml.rels"
SST = "xl/sharedStrings.xml"
SHEET = "xl/worksheets/sheet1.xml"
EXPECTED = b"01012100\n84212300\n"


def fixture():
    return {
        BOOK: f'<workbook xmlns="{MAIN}" xmlns:r="{OFFICE}"><sheets>'
        '<sheet name="Anexo I - TEC" sheetId="10" r:id="rId1"/></sheets></workbook>',
        RELS: f'<Relationships xmlns="{PACKAGE}"><Relationship Id="rId1" '
        f'Type="{OFFICE}/worksheet" Target="worksheets/sheet1.xml"/></Relationships>',
        SST: f'<sst xmlns="{MAIN}" uniqueCount="7">'
        "<si><t>NCM</t></si><si><t>DESCRIÇÃO</t></si><si><t>TEC (%)</t></si>"
        "<si><t>8421.23.00</t></si><si><r><t>Syn</t></r><r><t>thetic</t></r></si>"
        "<si><t>0101.2</t></si><si><t>0101.21.00</t></si></sst>",
        SHEET: f'<worksheet xmlns="{MAIN}"><sheetData>'
        '<row r="1"><c r="A1" t="s"><v>0</v></c><c r="B1" t="s"><v>1</v></c>'
        '<c r="C1" t="s"><v>2</v></c></row>'
        '<row r="2"><c r="A2" t="s"><v>3</v></c><c r="B2" t="s"><v>4</v></c>'
        '<c r="C2"><v>0</v></c></row>'
        '<row r="3"><c r="A3" t="s"><v>5</v></c><c r="B3" t="s"><v>4</v></c></row>'
        '<row r="4"><c r="A4" t="s"><v>6</v></c><c r="B4" t="s"><v>4</v></c>'
        '<c r="C4"><v>1</v></c></row></sheetData></worksheet>',
        "xl/worksheets/sheet2.xml": "<never-parse",
    }


def package(parts, duplicate=False):
    buffer = io.BytesIO()
    with zipfile.ZipFile(buffer, "w", zipfile.ZIP_DEFLATED) as archive:
        for name, content in parts.items():
            archive.writestr(name, content)
        if duplicate:
            with warnings.catch_warnings():
                warnings.simplefilter("ignore", UserWarning)
                archive.writestr(SHEET, parts[SHEET])
    return buffer.getvalue()


class NCMTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.path = Path(temp.name) / "sample.xlsx"

    def pinned(self, raw, **overrides):
        self.path.write_bytes(raw)
        pins = {
            "SIZE": len(raw),
            "SHA256": hashlib.sha256(raw).hexdigest(),
            "CODES_SHA256": hashlib.sha256(EXPECTED).hexdigest(),
            "COUNT": 2,
            "ROWS": 4,
            "ANCHORS": {1: "NCM", 2: "8421.23.00", 4: "0101.21.00"},
        }
        return patch.multiple(verify, **(pins | overrides))

    def run_cli(self, *flags):
        stdout = io.TextIOWrapper(io.BytesIO(), encoding="utf-8")
        self.addCleanup(stdout.close)
        with redirect_stdout(stdout), redirect_stderr(io.StringIO()) as stderr:
            status = verify.main(["--archive", str(self.path), *flags])
            stdout.flush()
            return status, stdout.buffer.getvalue(), stderr.getvalue()

    def test_sorted_ascending_and_exact_membership(self):
        with self.pinned(package(fixture())):
            self.assertEqual(self.run_cli("--extract"), (0, EXPECTED, ""))
            status, report, errors = self.run_cli()
            self.assertEqual((status, errors), (0, ""))
            self.assertEqual(json.loads(report)["count"], 2)
            for code in ("84212300", "01012100", "84212309"):
                status, report, errors = self.run_cli("--code", code)
                found = code != "84212309"
                self.assertEqual((status, errors), (0 if found else 1, ""))
                self.assertEqual(json.loads(report)["found"], found)
                self.assertEqual(json.loads(report)["code"], code)

    def test_no_coercion_or_private_paths_in_errors(self):
        status, output, error = self.run_cli("--extract")
        self.assertEqual((status, output), (2, b""))
        self.assertNotIn(str(self.path), error)
        with self.pinned(package(fixture())):
            for code in (
                "",
                "00000000",
                "8421.23.00",
                "84212300 ",
                "0101210",
                "１２３４５６７８",
            ):
                status, output, error = self.run_cli("--code", code)
                self.assertEqual((status, output), (2, b""))
                self.assertNotIn(str(self.path), error)

    def test_size_and_digest_before_zip(self):
        raw = package(fixture())
        with self.pinned(raw), patch.object(verify.zipfile, "ZipFile") as reader:
            for data in (raw[:-1], raw + b"!", b"x" * len(raw)):
                self.path.write_bytes(data)
                self.assertEqual(self.run_cli("--extract")[:2], (2, b""))
            reader.assert_not_called()

    def test_regular_files_only(self):
        with self.pinned(package(fixture())):
            alias = self.path.with_name("alias.xlsx")
            alias.symlink_to(self.path)
            for invalid in (alias, self.path.parent):
                with self.assertRaises(ValueError):
                    verify.verify(invalid)

    def test_secondary_pins_independent_of_archive_digest(self):
        raw = package(fixture())
        for changed in (
            {"CODES_SHA256": "f" * 64},
            {"COUNT": 1},
            {"ROWS": 5},
            {"ANCHORS": {2: "different"}},
        ):
            with self.pinned(raw, **changed):
                self.assertEqual(self.run_cli("--extract")[:2], (2, b""))

    def test_archive_limits_names_and_duplicates(self):
        parts = fixture()
        for raw in (
            b"not a zip",
            package(parts, duplicate=True),
            package({k: v for k, v in parts.items() if k != SST}),
            package(parts | {"../outside": "unexpected"}),
            package(parts | {f"extra{i}": "x" for i in range(65)}),
            package(parts | {SHEET: "x" * (verify.MAX_XML + 1)}),
        ):
            with self.pinned(raw):
                self.assertEqual(self.run_cli("--extract")[:2], (2, b""))

    def test_no_duplicate_code_even_if_unique_set_passes_both_pins(self):
        parts = fixture()
        parts[SHEET] = (
            parts[SHEET]
            .replace("<v>5</v>", "<v>3</v>")
            .replace(
                '<c r="B3" t="s"><v>4</v></c>',
                '<c r="B3" t="s"><v>4</v></c><c r="C3"><v>0</v></c>',
            )
        )
        with self.pinned(package(parts)):
            self.assertEqual(self.run_cli("--extract")[:2], (2, b""))

    def test_reject_unsafe_xml_and_ambiguous_cells(self):
        for name, old, new in (
            (BOOK, "Anexo I - TEC", "Anexo II"),
            (BOOK, 'sheetId="10"', 'sheetId="10" state="hidden"'),
            (RELS, "worksheets/sheet1.xml", "worksheets/sheet2.xml"),
            (RELS, 'Id="rId1"', 'Id="rId1" TargetMode="External"'),
            (SST, "<sst ", '<!DOCTYPE sst [<!ENTITY x "abc">]><sst '),
            (SST, "</sst>", ""),
            (SST, 'uniqueCount="7"', 'uniqueCount="8"'),
            (SHEET, MAIN, MAIN + "/other"),
            (SHEET, 'row r="2"', 'row r="2" hidden="1"'),
            (SHEET, 'row r="3"', 'row r="2"'),
            (SHEET, 'r="B3"', 'r="A3"'),
            (SHEET, 'r="B3"', 'r="B2"'),
            (SHEET, "<v>3</v>", "<f>3</f><v>3</v>"),
            (SHEET, "<v>3</v>", "<v>3</v><v>3</v>"),
            (SHEET, "<v>3</v>", "<v>-4</v>"),
            (SHEET, "<v>3</v>", "<v>7</v>"),
            (SHEET, '<c r="C2"><v>0</v></c>', ""),
            (SHEET, '<c r="C2"><v>0</v></c>', '<c r="C2" t="s"><v>2</v><f>0</f></c>'),
            (SST, "0101.2</t>", "01012100</t>"),
            (SST, "8421.23.00", "8421.23.０0"),
            (SST, "8421.23.00", "0101.21.00"),
        ):
            parts = fixture()
            self.assertIn(old, parts[name])
            parts[name] = parts[name].replace(old, new, 1)
            with (
                self.subTest(name=name, case=old),
                self.pinned(package(parts), ANCHORS={}),
            ):
                self.assertEqual(self.run_cli("--extract")[:2], (2, b""))


if __name__ == "__main__":
    unittest.main()
