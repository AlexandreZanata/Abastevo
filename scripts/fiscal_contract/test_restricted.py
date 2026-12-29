"""Synthetic worksheet controls. Only an opt-in run opens the official files."""

import io
import os
import tempfile
import unittest
import zipfile
from pathlib import Path
from unittest.mock import patch

import restricted


def document(cells, joins=""):
    return f"""<worksheet xmlns="{restricted.SML}">
      <sheetData>{cells}</sheetData><mergeCells>{joins}</mergeCells>
    </worksheet>""".encode()


def row_xml(number, code, extra=""):
    return f"""<row r="{number}">
       <c r="F{number}" t="s"><v>0</v></c>
       <c r="G{number}" t="s"><v>1</v></c>
       <c r="H{number}" t="s"><v>{code}</v></c>{extra}
    </row>"""


def records(xml):
    return restricted.codes(
        xml, ["Obrig.", "Rej.", "E0949", "E0954", "V", "term"], "NOPQRS"
    )


class RuleIndexTests(unittest.TestCase):
    def test_no_erasure_in_merged_range(self):
        rows = records(
            document(
                row_xml(644, 2, '<c r="N644" t="s"><v>4</v></c>') + row_xml(645, 3),
                '<mergeCell ref="H644:H645"/>',
            )
        )
        self.assertEqual([r["code"] for r in rows], ["E0949", "E0954"])
        self.assertEqual(rows[1]["cell"], "H645")
        self.assertEqual(rows[1]["code_merge"], "H644:H645")
        self.assertTrue(all(r["conflicting_codes"] for r in rows))
        self.assertEqual(rows[1]["markers"]["N"], "")
        self.assertEqual(rows[0]["markers"]["N"], "V")

    def test_duplicate_code_not_a_dictionary_key(self):
        rows = records(
            document(
                row_xml(11, 2, '<c r="C11" t="s"><v>5</v></c>') + row_xml(12, 2),
                '<mergeCell ref="C11:C12"/>',
            )
        )
        self.assertEqual(len(rows), 2)
        self.assertEqual(rows[1]["field_cell"], "C11")
        self.assertEqual(rows[1]["field"], "term")

    def test_no_formulas_or_ambiguous_cells(self):
        for bad in [
            row_xml(5, -1),
            row_xml(5, 12),
            row_xml(5, 0),
            row_xml(5, 2, '<c r="H5" t="s"><v>3</v></c>'),
            row_xml(5, 2, '<c r="N5"><f>1+1</f><v>2</v></c>'),
        ]:
            with self.assertRaises(ValueError):
                records(document(bad))

    def test_external_and_redirected_sheets_are_refused(self):
        meta = restricted.root(
            f'<workbook xmlns="{restricted.SML}" xmlns:r="{restricted.REL}">'
            '<sheet name="RN" r:id="s1"/></workbook>'.encode()
        )
        for destination, mode in [
            ("../x.xml", "Internal"),
            ("worksheets/sheet9.xml", "Internal"),
            ("worksheets/sheet1.xml", "External"),
            ("https://example.test", "External"),
        ]:
            links = restricted.root(
                f'<rels><link Id="s1" Type="{restricted.REL}/worksheet" '
                f'Target="{destination}" TargetMode="{mode}"/></rels>'.encode()
            )
            with self.assertRaises(ValueError):
                restricted.sheet_bytes(None, meta, links, "RN", 1)

    def test_drift_stops_before_any_workbook_is_parsed(self):
        with tempfile.TemporaryDirectory() as root:
            for spec in restricted.PINS:
                (Path(root) / spec.filename).write_bytes(b"x" * spec.size)
            with patch.object(restricted.zipfile, "ZipFile") as opened:
                with self.assertRaises(ValueError):
                    restricted.build(Path(root))
                opened.assert_not_called()

    def test_duplicate_zip_entries_or_unexpected_size_are_rejected(self):
        stream = io.BytesIO()
        with zipfile.ZipFile(stream, "w") as archive:
            archive.writestr("test", b"abcdef")
            with self.assertWarns(UserWarning):
                archive.writestr("test", b"abcdef")
            archive.writestr("large", b"1234")
        with zipfile.ZipFile(stream) as archive:
            for name in ("test", "large", "missing"):
                with self.assertRaises(ValueError):
                    restricted.member(archive, name, 3)


@unittest.skipUnless(
    os.getenv("NFSE_ANNEX_DIR"), "set NFSE_ANNEX_DIR for the reviewed workbooks"
)
class PublishedRuleTests(unittest.TestCase):
    def test_both_technical_annexes(self):
        result = restricted.build(Path(os.environ["NFSE_ANNEX_DIR"]))
        self.assertFalse(result["network_authorized"])
        self.assertFalse(result["automatic_decisions"])
        self.assertEqual(result["occurrences"], 584)
        self.assertEqual(result["distinct_codes"], 554)
        self.assertEqual(len(result["repeated_codes"]), 30)
        first, second = result["workbooks"]
        reception, rules = first["sheets"]
        rows = {r["cell"]: r for r in rules["records"]}
        self.assertEqual(rows["H162"]["merged_fields"], ["serie", "nDPS"])
        self.assertEqual(rows["H162"]["code"], "E0014")
        self.assertEqual(rows["H290"]["code"], rows["H562"]["code"])
        self.assertEqual(rows["H290"]["field"], "CEP")
        self.assertEqual(rows["H562"]["field"], "tpRetISSQN")
        self.assertEqual(rows["H582"]["effect"], "Obrig.")
        self.assertEqual(rows["H644"]["code"], "E0949")
        self.assertEqual(rows["H645"]["code"], "E0954")
        self.assertTrue(rows["H645"]["conflicting_codes"])
        self.assertEqual(rows["H645"]["markers"]["N"], "")
        self.assertEqual(sum(r["markers"]["N"] == "V" for r in rows.values()), 471)
        seen = {r["code"] for r in reception["records"] + rules["records"]}
        self.assertTrue(
            {
                "E0010",
                "E0015",
                "E0714",
                "E0715",
                "E0717",
                "E1228",
                "E1229",
                "E1235",
            }.issubset(seen)
        )
        events = {r["cell"]: r for r in second["sheets"][1]["records"]}
        self.assertEqual(events["H27"]["code"], events["H114"]["code"])
        self.assertEqual(events["H29"]["code"], events["H115"]["code"])
        self.assertEqual(events["H40"]["field"], "e101101")
