"""B-BR-FIS-269: the lists equal the pinned workbook, and nothing else passes."""

import contextlib
import hashlib
import io
import tempfile
import unittest
from pathlib import Path

import extract

FOLDER = (
    Path(__file__).resolve().parents[2]
    / "backend/internal/modules/fiscalissuance/adapters/codes"
)
SERVICE = {
    "A": "CÓDIGO DE TRIBUTAÇÃO NACIONAL",
    "B": "ITEM",
    "C": "SUBITEM",
    "D": "DESDOBRO NACIONAL",
    "E": "DESCRIÇÃO",
}
NBS = {"A": "CÓDIGO NBS", "B": "DESCRIÇÃO"}


class CodeTests(unittest.TestCase):
    def test_committed_lists_match_their_pins(self):
        for name, (_, _, _, leaves, digest) in extract.TABLES.items():
            raw = (FOLDER / (name + ".tsv")).read_bytes()
            self.assertEqual(hashlib.sha256(raw).hexdigest(), digest)
            self.assertEqual(len(raw.splitlines()), leaves)

    def test_only_complete_rows_become_codes(self):
        group = {"B": "1", "C": "2", "D": "0", "E": "Programação."}
        leaf = {**group, "A": "10201", "D": "1"}
        self.assertEqual(
            list(extract.service(iter([SERVICE, group, leaf]))),
            [("010201", "Programação.")],
        )
        for row in (
            {**leaf, "A": "10202"},
            {**group, "A": "10200"},
            {k: v for k, v in leaf.items() if k != "A"},
            {k: v for k, v in leaf.items() if k != "E"},
            {**leaf, "C": "x"},
        ):
            with self.assertRaises(ValueError):
                list(extract.service(iter([SERVICE, row])))
        rows = [NBS, {"A": "10101", "B": "Grupo"}, {"A": "1.0101.1", "B": "Grupo"}]
        rows += [{"A": "1.0101.11.00", "B": "Folha"}, {"A": "9.9999.99.99"}]
        self.assertEqual(list(extract.nbs(iter(rows))), [("101011100", "Folha")])
        for row in ({"A": "1.0101.11.00"}, {"A": "2.0101.11.00", "B": "x"}):
            with self.assertRaises(ValueError):
                list(extract.nbs(iter([NBS, row])))
        with self.assertRaises(ValueError):
            list(extract.nbs(iter([SERVICE])))

    def test_an_unreviewed_file_is_refused(self):
        with tempfile.TemporaryDirectory() as folder:
            errors = io.StringIO()
            for size in (None, 10, extract.ARCHIVE.size):
                if size:
                    (Path(folder) / extract.ARCHIVE.filename).write_bytes(b"0" * size)
                with contextlib.redirect_stderr(errors):
                    self.assertEqual(extract.main(["--directory", folder, "nbs"]), 2)
            self.assertNotIn(folder, errors.getvalue())


if __name__ == "__main__":
    unittest.main()
