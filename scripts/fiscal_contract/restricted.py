"""Read the pinned SNNFS-e 1.02 workbooks as data, never as business logic."""

import argparse
import hashlib
import io
import json
import re
import zipfile
from collections import Counter
from dataclasses import dataclass
from pathlib import Path
from xml.etree import ElementTree as ET

import sources

SML = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
REL = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
BASE = (
    "https://www.gov.br/nfse/pt-br/biblioteca/documentacao-tecnica/producao-restrita/"
)


@dataclass(frozen=True)
class Pin:
    filename: str
    size: int
    digest: str
    # Physical worksheet number, receipt table, rule table, visible markers, codes.
    sheet_numbers: tuple[int, int]
    receipt: str
    rules: str
    columns: str
    expected: int

    @property
    def url(self):
        return BASE + self.filename + "/@@download/file"


PINS = (
    Pin(
        "anexo_i-sefin_adn-dps_nfse-snnfse_prodrest-v1-02-20261210.xlsx",
        256638,
        "8cfdca673129cba16ec570a6cc87a13251b367f14947f7e6c11e6f82ca068f6a",
        (5, 7),
        "RN_RECEP_DPS",
        "RN DPS_NFS-e 1.02",
        "NOPQRS",
        495,
    ),
    Pin(
        "anexo_ii-sefin_adn-pedregevt_evt-snnfse_prodrest-v1-02-20261208.xlsx",
        209327,
        "134e0cc3a449c7b74b7148148d8a25345d81d7b419146faaf5269332a88ca37c",
        (4, 5),
        "RN_RECEP_PED.REG.EVENTO",
        "RN EVENTO_PED.REG.EVENTO",
        "KLMN",
        63,
    ),
)


def read_pinned(directory, spec):
    path = directory / spec.filename
    if path.is_symlink() or not path.is_file() or path.stat().st_size != spec.size:
        raise ValueError("missing or unexpected workbook")
    with path.open("rb") as stream:
        data = stream.read(spec.size + 1)
    if len(data) != spec.size or hashlib.sha256(data).hexdigest() != spec.digest:
        raise ValueError("unreviewed workbook")
    return data


def member(archive, name, limit=2 << 20):
    if archive.namelist().count(name) != 1:
        raise ValueError("missing or ambiguous part")
    with archive.open(name) as part:
        raw = part.read(limit + 1)
    if not 0 < len(raw) <= limit:
        raise ValueError("part length")
    return raw


def root(raw):
    if b"<!" in raw:
        raise ValueError("unsupported declaration")
    return ET.fromstring(raw)


def address_merges(sheet):
    # A merged display cell can have more than one physical stored value.
    # Only resolve the anchor of the field label, never a rule/marker/code.
    result = {}
    for node in sheet.findall(f".//{{{SML}}}mergeCell"):
        ref = node.attrib["ref"]
        match = re.fullmatch(r"([CH])([0-9]+):\1([0-9]+)", ref)
        if match:
            col, start, end = match.groups()
            if not 1 <= int(start) <= int(end) <= 1000:
                raise ValueError("unexpected merge extent")
            for i in range(int(start), int(end) + 1):
                addr = col + str(i)
                if addr in result:
                    raise ValueError("ambiguous merge")
                result[addr] = ref
    return result


def cell_value(cell, strings):
    if cell.find(f"{{{SML}}}f") is not None:
        raise ValueError("formula in indexed column")
    raw = cell.findtext(f"{{{SML}}}v", default="")
    if not raw:
        return ""
    if cell.get("t") == "s":
        if not raw.isdecimal() or int(raw) >= len(strings):
            raise ValueError("invalid string reference")
        return strings[int(raw)].strip()
    if cell.get("t", "n") != "n":
        raise ValueError("unknown cell type")
    return raw.strip()


def codes(raw, strings, markers):
    sheet = root(raw)
    merges = address_merges(sheet)
    column, required, effect = ("H", "F", "G") if markers else ("F", "D", "E")
    select = set("CFGHJ" + markers if markers else "DEF")
    entries, values = [], {}
    for row in sheet.findall(f"./{{{SML}}}sheetData/{{{SML}}}row"):
        n = int(row.attrib["r"])
        if n < (4 if markers else 2):
            continue
        for c in row.findall(f"{{{SML}}}c"):
            ref = c.attrib["r"]
            if ref.rstrip("0123456789") not in select:
                continue
            if ref in values or ref[1:] != str(n):
                raise ValueError("ambiguous cell")
            values[ref] = cell_value(c, strings)
        key = column + str(n)
        code = values.get(key, "")
        if code in ("", "-"):
            continue
        if not re.fullmatch(r"E[0-9]{4}", code):
            raise ValueError("unexpected code")
        entry = {
            "cell": key,
            "code": code,
            "application": values.get(required + str(n), ""),
            "effect": values.get(effect + str(n), ""),
        }
        if key in merges:
            entry["code_merge"] = merges[key]
        if markers:
            label = "C" + str(n)
            if label in merges and not values.get(label):
                label = merges[label].split(":")[0]
            entry.update(
                field_cell=label,
                field=values.get(label, ""),
                level=values.get("J" + str(n), ""),
                markers={k: values.get(k + str(n), "") for k in markers},
            )
            if not set(entry["markers"].values()) <= {"V", "X", "-", ""}:
                raise ValueError("unknown execution marker")
        entries.append(entry)
    for entry in entries:
        ref = entry.get("code_merge")
        if not ref:
            continue
        lo, hi = (int(addr[1:]) for addr in ref.split(":"))
        fields, code_cells = [], {}
        for n in range(lo, hi + 1):
            field = "C" + str(n)
            label = merges.get(field, field).split(":")[0]
            if values.get(label) and values[label] not in fields:
                fields.append(values[label])
            code_cell = "H" + str(n)
            if values.get(code_cell):
                code_cells[code_cell] = values[code_cell]
        entry["merged_fields"] = fields
        entry["conflicting_codes"] = len(set(code_cells.values())) > 1
    return entries


def sheet_bytes(archive, meta, links, name, expected):
    matches = [s for s in meta.findall(f".//{{{SML}}}sheet") if s.get("name") == name]
    if len(matches) != 1:
        raise ValueError("unexpected worksheet")
    sheet_id = matches[0].attrib[f"{{{REL}}}id"]
    refs = [r for r in links if r.get("Id") == sheet_id]
    if len(refs) != 1:
        raise ValueError("ambiguous worksheet relationship")
    ref = refs[0]
    path = f"worksheets/sheet{expected}.xml"
    if (
        ref.get("Type") != REL + "/worksheet"
        or ref.get("TargetMode", "Internal") != "Internal"
        or ref.get("Target") != path
    ):
        raise ValueError("unexpected worksheet target")
    return member(archive, "xl/" + path)


def workbook(data, pin):
    with zipfile.ZipFile(io.BytesIO(data)) as archive:
        meta = root(member(archive, "xl/workbook.xml"))
        links = root(member(archive, "xl/_rels/workbook.xml.rels"))
        shared = root(member(archive, "xl/sharedStrings.xml"))
        strings = [
            "".join(t.text or "" for t in si.iter(f"{{{SML}}}t"))
            for si in shared.findall(f"{{{SML}}}si")
        ]
        sheets = []
        for number, target, flags, count in (
            (pin.sheet_numbers[0], pin.receipt, "", 13),
            (pin.sheet_numbers[1], pin.rules, pin.columns, pin.expected),
        ):
            raw = sheet_bytes(archive, meta, links, target, number)
            rows = codes(raw, strings, flags)
            if len(rows) != count:
                raise ValueError("unexpected number of code cells")
            sheets.append({"name": target, "records": rows})
        return {"url": pin.url, "sha256": pin.digest, "sheets": sheets}


def build(directory):
    index = {s["url"]: s.get("sha256") for s in sources.index()["sources"]}
    if any(index.get(pin.url) != pin.digest for pin in PINS):
        raise ValueError("source catalog mismatch")
    reviewed = [read_pinned(directory, pin) for pin in PINS]
    workbooks = [workbook(raw, pin) for raw, pin in zip(reviewed, PINS)]
    counts = Counter(
        row["code"]
        for book in workbooks
        for sheet in book["sheets"]
        for row in sheet["records"]
    )
    if len(counts) != 554 or sum(counts.values()) != 584:
        raise ValueError("unexpected coverage")
    return {
        "format_version": 1,
        "environment": "restricted",
        "layout": "1.02",
        "network_authorized": False,
        "automatic_decisions": False,
        "occurrences": sum(counts.values()),
        "distinct_codes": len(counts),
        "repeated_codes": {k: v for k, v in sorted(counts.items()) if v > 1},
        "workbooks": workbooks,
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--directory", required=True, type=Path)
    args = parser.parse_args()
    try:
        result = build(args.directory)
    except (OSError, ValueError, KeyError, ET.ParseError, zipfile.BadZipFile):
        parser.error(
            "restricted rule review failed, check both published packages and pins"
        )
    print(json.dumps(result, separators=(",", ":"), ensure_ascii=False))


if __name__ == "__main__":
    main()
