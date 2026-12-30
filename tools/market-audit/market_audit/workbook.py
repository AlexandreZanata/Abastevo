"""Second reading of the official workbooks, including the controls the importer skips.

This module shares no code, table or spelling list with the importer. Columns
are found by their labels. The abbreviations of the municipal header are
accepted only as the start of exactly one of the 21 published type names.
"""

import posixpath
import re
import unicodedata
import xml.etree.ElementTree as ET
import zipfile
import zlib
from dataclasses import dataclass, field
from io import BytesIO

MONTHS = [
    "JANEIRO",
    "FEVEREIRO",
    "MARCO",
    "ABRIL",
    "MAIO",
    "JUNHO",
    "JULHO",
    "AGOSTO",
    "SETEMBRO",
    "OUTUBRO",
    "NOVEMBRO",
    "DEZEMBRO",
]
REGIONS = {
    "NORTE": "AC AP AM PA RO RR TO",
    "NORDESTE": "AL BA CE MA PB PE PI RN SE",
    "SUDESTE": "ES MG RJ SP",
    "SUL": "PR RS SC",
    "CENTROOESTE": "DF GO MT MS",
}
UNPLACED = "MUNICIPIONAOINFORMADO"
PACKED = 4 << 20
EXPANDED = 16 << 20
INTEGER = re.compile(r"[0-9]{1,12}")


class Unreadable(ValueError):
    """The evidence has a layout that this audit cannot interpret."""


def fold(text):
    """Letters and digits only, without accents, in capitals."""
    text = unicodedata.normalize("NFKD", text).upper()
    return re.sub(r"[^0-9A-Z]", "", text)


def number(text):
    if text is None or not INTEGER.fullmatch(text):
        raise Unreadable("count")
    return int(text)


def _letters(reference):
    index = 0
    for char in reference:
        if not "A" <= char <= "Z":
            break
        index = index * 26 + ord(char) - 64
    if not index:
        raise Unreadable("cell")
    return index - 1


def _part(book, name):
    raw = book.read(name)
    if b"<!DOCTYPE" in raw or b"<!ENTITY" in raw:
        raise Unreadable("xml")
    return raw


def _listed(book):
    """The parts that a person sees as sheets when the workbook is open."""
    ids = [
        value
        for node in ET.fromstring(_part(book, "xl/workbook.xml")).iter()
        if node.tag.rpartition("}")[2] == "sheet"
        for name, value in node.items()
        if name.endswith("}id")
    ]
    links = ET.fromstring(_part(book, "xl/_rels/workbook.xml.rels"))
    targets = {n.get("Id"): n.get("Target", "") for n in links}
    return [posixpath.normpath(posixpath.join("/xl", targets[i]))[1:] for i in ids]


def rows(raw):
    """Yield each non-empty row as {column: text}. An absent cell has no key."""
    if len(raw) > PACKED:
        raise Unreadable("size")
    try:
        with zipfile.ZipFile(BytesIO(raw)) as book:
            if sum(i.file_size for i in book.infolist()) > EXPANDED:
                raise Unreadable("size")
            names = book.namelist()
            sheets = [n for n in names if re.fullmatch(r"xl/worksheets/[^/]+\.xml", n)]
            if len(sheets) != 1:
                raise Unreadable("worksheets")
            if _listed(book) != sheets:
                raise Unreadable("worksheets")
            shared = []
            if "xl/sharedStrings.xml" in names:
                root = ET.fromstring(_part(book, "xl/sharedStrings.xml"))
                shared = ["".join(item.itertext()) for item in root]
            for _, node in ET.iterparse(BytesIO(_part(book, sheets[0]))):
                if node.tag.rpartition("}")[2] != "row":
                    continue
                value_tag = node.tag[:-3] + "v"
                line = {}
                for item in node:
                    text = item.findtext(value_tag)
                    if text is None:
                        continue
                    if item.get("t") == "s":
                        text = shared[int(text)]
                    text = text.strip()
                    if text:
                        line[_letters(item.get("r", ""))] = text
                node.clear()
                if line:
                    yield line
    except (zipfile.BadZipFile, zlib.error, ET.ParseError, EOFError) as exc:
        raise Unreadable("archive") from exc
    except (KeyError, IndexError, NotImplementedError, RuntimeError) as exc:
        raise Unreadable("layout") from exc


class Columns:
    """Positions of TOTAL, of the geography and of every published type."""

    def __init__(self, header, types, geography):
        wanted = {fold(name): name for name in types}
        self.types, self.geography, self.total = {}, {}, None
        for index, label in header.items():
            key = fold(label)
            if key == "TOTAL" and self.total is None:
                self.total = index
            elif key in geography and key not in self.geography:
                self.geography[key] = index
            else:
                name = wanted.get(key)
                if name is None and len(key) >= 8:
                    near = [n for k, n in wanted.items() if k.startswith(key)]
                    name = near[0] if len(near) == 1 else None
                if name is None or name in self.types:
                    raise Unreadable("header")
                self.types[name] = index
        if (
            self.total is None
            or self.types.keys() != set(types)
            or self.geography.keys() != set(geography)
        ):
            raise Unreadable("header")
        self.order = [self.types[name] for name in types]

    def counts(self, line):
        return number(line.get(self.total)), [number(line.get(i)) for i in self.order]


@dataclass
class CitySheet:
    title: str
    control: int
    lines: list = field(default_factory=list)  # uf, label, total, counts by type


@dataclass
class StateSheet:
    title: str
    brazil: tuple = None
    regions: dict = field(default_factory=dict)
    states: dict = field(default_factory=dict)
    repeated: list = field(default_factory=list)
    national: tuple = None
    shares: list = None
    notes: str = ""  # everything below the two tables, folded


def periods(title, short=False):
    """Every month and year named in a title, and the title without them."""
    names = [m[:3] if short else m for m in MONTHS]
    pattern = f"({'|'.join(names)})(?:DE)?(20[0-9]{{2}})"
    text = fold(title)
    found = {
        f"{year}-{names.index(name) + 1:02d}"
        for name, year in re.findall(pattern, text)
    }
    return found, re.sub(pattern, "", text)


def city_sheet(raw, types):
    lines = rows(raw)
    title = " ".join(next(lines, {}).values())
    control, columns, header, result = None, None, None, None
    for line in lines:
        labels = {fold(v) for v in line.values()}
        if columns is None:
            if "TOTAL" in labels:
                columns = Columns(line, types, ("UF", "MUNICIPIO"))
                header, result = line, CitySheet(title, control)
            elif len(line) == 1 and control is None:
                control = number(next(iter(line.values())))
            else:
                raise Unreadable("preamble")
        elif line != header:
            uf = line.get(columns.geography["UF"], "")
            name = line.get(columns.geography["MUNICIPIO"], "")
            if not uf or not name:
                raise Unreadable("geography")
            result.lines.append((uf, name, *columns.counts(line)))
    if result is None or not result.lines:
        raise Unreadable("no-table")
    return result


def state_sheet(raw, types, names):
    """Read both tables. `names` maps a folded state name to its UF."""
    lines = rows(raw)
    result = StateSheet(" ".join(next(lines, {}).values()))
    first = "GRANDESREGIOESEUNIDADESDAFEDERACAO"
    columns, second, share_columns = None, False, None
    for line in lines:
        head = fold(line.get(min(line), ""))
        if columns is None:
            columns = Columns(line, types, (first,))
        elif not second and head.startswith("TABELA2"):
            second = True
        elif not second:
            label = fold(line.get(columns.geography[first], ""))
            counts = columns.counts(line)
            if label == "BRASIL" and result.brazil is None:
                result.brazil = counts
            elif label in REGIONS and label not in result.regions:
                result.regions[label] = counts
            elif label in names and names[label] not in result.states:
                result.states[names[label]] = counts
            else:
                result.repeated.append(label)
        elif share_columns is None:
            share_columns = Columns(line, types, ("BRASIL",))
        elif result.national is None:
            result.national = share_columns.counts(line)
        elif result.shares is None:
            try:
                result.shares = [float(line[i]) for i in share_columns.order]
            except (KeyError, ValueError) as exc:
                raise Unreadable("shares") from exc
        else:
            result.notes += periods(" ".join(line.values()))[1] + "\n"
    if result.brazil is None:
        raise Unreadable("no-table")
    return result


@dataclass
class FuelTable:
    lines: list = field(default_factory=list)  # state, municipality, fuel, count
    total: int = None  # an unlabelled last line, seen in August 2026


def fuel_table(raw):
    """The RENAVAM control. Its last line can be a grand total without a label."""
    lines = rows(raw)
    wanted = ("UF", "MUNICIPIO", "COMBUSTIVELVEICULO", "QTDVEICULOS")
    header = {fold(v): i for i, v in next(lines, {}).items()}
    if header.keys() != set(wanted):
        raise Unreadable("header")
    state, city, fuel, count = (header[name] for name in wanted)
    result = FuelTable()
    for line in lines:
        if result.total is not None:
            raise Unreadable("after-total")
        if line.keys() == {count}:
            result.total = number(line[count])
            continue
        try:
            result.lines.append(
                (line[state], line[city], line[fuel], number(line[count]))
            )
        except KeyError as exc:
            raise Unreadable("empty") from exc
    if not result.lines:
        raise Unreadable("no-table")
    return result
