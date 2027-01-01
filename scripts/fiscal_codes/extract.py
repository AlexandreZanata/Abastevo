"""Extract the service and NBS lists from the pinned Annex B offline (B-BR-FIS-269)."""

import argparse
import hashlib
import io
import re
import sys
import zipfile
from pathlib import Path
from types import SimpleNamespace

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "fiscal_contract"))
from restricted import SML, cell_value, member, read_pinned, root, sheet_bytes  # noqa: E402

ARCHIVE = SimpleNamespace(
    filename="anexo-b.xlsx",
    size=83_277,
    digest="a588fea05010a037826d826dd74520e32651bee926f2faa1ffd2794fba55d424",
)
# Worksheet name, physical number, stored rows, leaves and SHA-256 of the list.
TABLES = {
    "service": (
        "LISTA.SERV.NAC.",
        1,
        578,
        335,
        "0c2d5fee0392f7181242d360caeb0a5353839dafdc97777a4e9f08c3c3dd1722",
    ),
    "nbs": (
        "LISTA.NBS_v2.0",
        2,
        1211,
        917,
        "a07593a49e51f5bb7bffebd779ce839987b45190e624695e98b45480b6eea86d",
    ),
}


def require(condition):
    if not condition:
        raise ValueError("review the Annex B workbook")


def grid(raw, strings):
    rows = root(raw).findall(f"./{{{SML}}}sheetData/{{{SML}}}row")
    for number, row in enumerate(rows, 1):
        require(row.get("r") == str(number) and row.get("hidden", "0") == "0")
        values = {}
        for cell in row.findall(f"{{{SML}}}c"):
            ref = cell.get("r", "")
            require(ref[1:] == str(number) and ref[:1] not in values)
            value = cell_value(cell, strings)
            if value:
                values[ref[:1]] = " ".join(value.split())
        yield values


def service(rows):
    require(
        next(rows)
        == {
            "A": "CÓDIGO DE TRIBUTAÇÃO NACIONAL",
            "B": "ITEM",
            "C": "SUBITEM",
            "D": "DESDOBRO NACIONAL",
            "E": "DESCRIÇÃO",
        }
    )
    for v in rows:
        parts = [v.get(k, "") for k in "BCD"]
        require(all(re.fullmatch("[0-9]{1,2}", p) for p in parts) and v.get("E"))
        code = "".join(p.zfill(2) for p in parts)
        # Only a row with a national breakdown has a usable code.
        require(("A" in v) == (parts[2] != "0"))
        if "A" in v:
            require(v["A"].zfill(6) == code)
            yield code, v["E"]


def nbs(rows):
    require(next(rows) == {"A": "CÓDIGO NBS", "B": "DESCRIÇÃO"})
    for v in rows:
        if "B" not in v:
            require(v["A"] in ("99999", "9.9999.99.99"))
        elif re.fullmatch(r"1\.[0-9]{4}\.[0-9]{2}\.[0-9]{2}", v["A"]):
            yield v["A"].replace(".", ""), v["B"]
        else:
            # Chapters, positions and subpositions group the leaves.
            require(re.fullmatch(r"1[0-9]{4}|1\.[0-9]{2,4}(\.[0-9]{1,2}){0,2}", v["A"]))


def extract(directory):
    data = read_pinned(directory, ARCHIVE)
    result = {}
    with zipfile.ZipFile(io.BytesIO(data)) as archive:
        meta = root(member(archive, "xl/workbook.xml"))
        links = root(member(archive, "xl/_rels/workbook.xml.rels"))
        strings = [
            "".join(t.text or "" for t in si.iter(f"{{{SML}}}t"))
            for si in root(member(archive, "xl/sharedStrings.xml")).findall(
                f"{{{SML}}}si"
            )
        ]
        for name, (sheet, number, stored, leaves, digest) in TABLES.items():
            rows = list(grid(sheet_bytes(archive, meta, links, sheet, number), strings))
            require(len(rows) == stored)
            pairs = list((service if name == "service" else nbs)(iter(rows)))
            codes = [code for code, _ in pairs]
            require(codes == sorted(set(codes)) and len(codes) == leaves)
            text = "".join(f"{code}\t{label}\n" for code, label in pairs).encode()
            require(hashlib.sha256(text).hexdigest() == digest)
            result[name] = text
    return result


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument(
        "--directory", type=Path, required=True, help="folder with " + ARCHIVE.filename
    )
    parser.add_argument("table", choices=TABLES, help="list to write to stdout")
    args = parser.parse_args(argv)
    try:
        text = extract(args.directory)[args.table]
    except (OSError, ValueError, KeyError, StopIteration, zipfile.BadZipFile):
        print("Annex B verification failed. Review the pinned file.", file=sys.stderr)
        return 2
    sys.stdout.buffer.write(text)
    return 0


if __name__ == "__main__":
    sys.exit(main())
