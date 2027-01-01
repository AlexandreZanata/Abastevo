"""Verify and extract the pinned MDIC Annex I NCM codes offline (B-BR-FIS-030)."""

import argparse
import hashlib
import io
import json
import os
import re
import stat
import sys
import zipfile
import zlib
from pathlib import Path
from xml.etree import ElementTree as ET

SNAPSHOT = "2026-12-10"
SIZE = 1_436_122
SHA256 = "6a5daff40d9082c6cf17cbc1b492d17303ee420fb846762a3f6fc9cb36f55ced"
CODES_SHA256 = "e1636314fd02808cdfaee8944183bd6c507ba4965a547bb48b956bc3b1eab45a"
COUNT = 10_516
ROWS = 15_562
ANCHORS = {
    2: "* Atualizado até Resolução Gecex nº 948, de 4 de agosto de 2026",
    9: "NCM",
    12: "0101.21.00",
    6657: "3824.99.83",
    11896: "8421.23.00",
    11905: "8421.31.00",
    15562: "9706.90.00",
}

MAX_XML = 3 * 1024 * 1024
SHEET = "worksheets/sheet1.xml"
NS = "{http://schemas.openxmlformats.org/spreadsheetml/2006/main}"
OFFICE = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
RELS = "{http://schemas.openxmlformats.org/package/2006/relationships}"
CODE = re.compile(r"[0-9]{4}\.[0-9]{2}\.[0-9]{2}")
LEVEL = re.compile(r"[0-9]{2}\.[0-9]{2}|[0-9]{4}\.[0-9]{1,2}(?:\.[0-9])?")


def require(condition):
    if not condition:
        raise ValueError("NCM snapshot check failed")


def read_archive(path):
    require(stat.S_ISREG(path.lstat().st_mode))
    flags = os.O_RDONLY | getattr(os, "O_NOFOLLOW", 0) | getattr(os, "O_NONBLOCK", 0)
    with os.fdopen(os.open(path, flags), "rb") as source:
        info = os.fstat(source.fileno())
        require(stat.S_ISREG(info.st_mode) and info.st_size == SIZE)
        data = source.read(SIZE + 1)
    require(len(data) == SIZE and hashlib.sha256(data).hexdigest() == SHA256)
    return data


def check_members(archive):
    entries = archive.infolist()
    require(
        len(entries) <= 64 and sum(e.file_size for e in entries) <= 12 * 1024 * 1024
    )
    names = set()
    for entry in entries:
        name = entry.filename
        require(name == entry.orig_filename and name.casefold() not in names)
        require("\\" not in name and not {"", ".", ".."}.intersection(name.split("/")))
        # Permit only the DEFLATE tuning bits. The reviewed members carry
        # no encryption, data descriptors or patched payloads.
        require(
            not entry.flag_bits & ~0x6 and not stat.S_ISLNK(entry.external_attr >> 16)
        )
        require(entry.compress_type in (zipfile.ZIP_STORED, zipfile.ZIP_DEFLATED))
        names.add(name.casefold())


def xml(archive, name, tag):
    entry = archive.getinfo("xl/" + name)
    require(0 < entry.file_size <= MAX_XML)
    with archive.open(entry) as stream:
        raw = stream.read(MAX_XML + 1)
    require(len(raw) == entry.file_size)
    text = raw.decode("utf-8").removeprefix(
        '<?xml version="1.0" encoding="UTF-8" standalone="yes"?>'
    )
    require("<!" not in text and "<?" not in text and "\x00" not in text)
    root = ET.fromstring(text)
    require(root.tag == tag)
    return root


def one(parent, name):
    (child,) = parent.findall(NS + name)
    return child


def check_sheet(archive):
    book = xml(archive, "workbook.xml", NS + "workbook")
    sheets = one(book, "sheets")
    (sheet,) = [s for s in sheets if s.get("name") == "Anexo I - TEC"]
    key = "{" + OFFICE + "}id"
    require(sheet is sheets[0] and sheet.tag == NS + "sheet")
    require(sheet.get("state", "visible") == "visible" and sheet.get("sheetId") == "10")
    require([s for s in sheets if s.get(key) == "rId1"] == [sheet])
    links = xml(archive, "_rels/workbook.xml.rels", RELS + "Relationships")
    (link,) = [r for r in links if r.get("Id") == "rId1"]
    require(
        link.tag == RELS + "Relationship" and link.get("Type") == OFFICE + "/worksheet"
    )
    require(
        link.get("Target") == SHEET and link.get("TargetMode", "Internal") == "Internal"
    )


def shared_strings(archive):
    table = xml(archive, "sharedStrings.xml", NS + "sst")
    require(len(table) <= 32_000 and table.get("uniqueCount") == str(len(table)))
    strings = []
    for entry in table:
        require(entry.tag == NS + "si" and len(entry))
        if len(entry) == 1 and entry[0].tag == NS + "t":
            strings.append(entry[0].text or "")
        else:
            require(all(run.tag == NS + "r" for run in entry))
            strings.append("".join(one(run, "t").text or "" for run in entry))
    return strings


def cells(row, number, strings):
    require(row.tag == NS + "row" and row.get("r") == str(number))
    require(row.get("hidden", "0") == "0")
    seen = set()
    values = {}
    for cell in row:
        ref = cell.get("r", "")
        require(
            cell.tag == NS + "c"
            and ref
            and ref[0] in "ABCDEFGHI"
            and ref[1:] == str(number)
        )
        col = ref[0]
        require(col not in seen)
        seen.add(col)
        if not len(cell):  # Style-only cells carry no value.
            continue
        (value,) = cell
        require(value.tag == NS + "v" and not len(value) and value.text)
        if cell.get("t") == "s":
            require(re.fullmatch("[0-9]{1,5}", value.text))
            index = int(value.text)
            require(index < len(strings))
            values[col] = strings[index]
        else:
            require(col != "A" and cell.get("t") is None)
            values[col] = value.text
    return values


def _extract(archive):
    check_members(archive)
    check_sheet(archive)
    strings = shared_strings(archive)
    sheet = xml(archive, SHEET, NS + "worksheet")
    rows = one(sheet, "sheetData")
    require(len(rows) == ROWS)
    codes = set()
    for number, row in enumerate(rows, 1):
        values = cells(row, number, strings)
        label = values["A"]
        if number in ANCHORS:
            require(label == ANCHORS[number])
        if label == "NCM":
            require(values["B"] == "DESCRIÇÃO" and values["C"] == "TEC (%)")
        elif CODE.fullmatch(label):
            require(values["B"].strip() and values["C"].strip())
            code = label.replace(".", "")
            require(code != "00000000" and code not in codes)
            codes.add(code)
        elif "B" in values or "C" in values:
            require("C" not in values and LEVEL.fullmatch(label))
        else:
            require(label.strip() and not re.fullmatch("[0-9.]+", label))
    require(len(codes) == COUNT)
    canonical = "".join(code + "\n" for code in sorted(codes)).encode("ascii")
    require(hashlib.sha256(canonical).hexdigest() == CODES_SHA256)
    return codes, canonical


def verify(path):
    data = read_archive(path)
    with zipfile.ZipFile(io.BytesIO(data)) as archive:
        return _extract(archive)


def main(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument("--archive", type=Path, required=True, help="local XLSX file")
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument(
        "--extract", action="store_true", help="write the verified list to stdout"
    )
    mode.add_argument("--code", help="check one unformatted eight-digit NCM")
    args = parser.parse_args(argv)
    if args.code is not None and (
        not re.fullmatch("[0-9]{8}", args.code) or args.code == "00000000"
    ):
        print(
            "Expected eight ASCII digits with at least one nonzero digit.",
            file=sys.stderr,
        )
        return 2
    try:
        codes, canonical = verify(args.archive)
    except (
        OSError,
        ValueError,
        KeyError,
        zipfile.BadZipFile,
        zlib.error,
        ET.ParseError,
    ):
        print(
            "NCM verification failed. Review the pinned workbook and source.",
            file=sys.stderr,
        )
        return 2
    if args.extract:
        sys.stdout.buffer.write(canonical)
        return 0
    report = {
        "snapshot": SNAPSHOT,
        "archive_sha256": SHA256,
        "codes_sha256": CODES_SHA256,
        "count": len(codes),
    }
    if args.code is not None:
        report.update(code=args.code, found=args.code in codes)
    print(json.dumps(report, sort_keys=True))
    return 0 if report.get("found", True) else 1


if __name__ == "__main__":
    sys.exit(main())
