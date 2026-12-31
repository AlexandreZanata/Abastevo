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
from decimal import Decimal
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
COUNTRY = "Brasil"
STATES = {
    "AC": "Acre",
    "AL": "Alagoas",
    "AM": "Amazonas",
    "AP": "Amapá",
    "BA": "Bahia",
    "CE": "Ceará",
    "DF": "Distrito Federal",
    "ES": "Espírito Santo",
    "GO": "Goiás",
    "MA": "Maranhão",
    "MG": "Minas Gerais",
    "MS": "Mato Grosso do Sul",
    "MT": "Mato Grosso",
    "PA": "Pará",
    "PB": "Paraíba",
    "PE": "Pernambuco",
    "PI": "Piauí",
    "PR": "Paraná",
    "RJ": "Rio de Janeiro",
    "RN": "Rio Grande do Norte",
    "RO": "Rondônia",
    "RR": "Roraima",
    "RS": "Rio Grande do Sul",
    "SC": "Santa Catarina",
    "SE": "Sergipe",
    "SP": "São Paulo",
    "TO": "Tocantins",
}
UNPLACED = "MUNICIPIONAOINFORMADO"
PACKED = 4 << 20
EXPANDED = 16 << 20
REFERENCE = re.compile("([A-Z]{1,3})[0-9]{0,7}")
INDEX = re.compile("[0-9]{1,8}")
INTEGER = re.compile(r"[0-9]{1,12}")
_NON_ALNUM = re.compile(r"[^0-9A-Z]")
_COL_CACHE = {}


class Unreadable(ValueError):
    """The evidence has a layout that this audit cannot interpret."""


def fold(text):
    """Letters and digits only, without accents, in capitals."""
    text = unicodedata.normalize("NFKD", text).upper()
    return _NON_ALNUM.sub("", text)


# Every official table may name a UF or give its code, in any case.
UFS = {fold(name): uf for uf, name in STATES.items()} | {uf: uf for uf in STATES}


def state(text):
    uf = UFS.get(fold(text))
    if uf is None:
        raise Unreadable("state")
    return uf


def number(text):
    if text is None or not (text.isascii() and text.isdigit() and 1 <= len(text) <= 12):
        raise Unreadable("count")
    return int(text)


def _letters(reference):
    n = len(reference)
    i = 0
    while i < n and i < 4 and "A" <= reference[i] <= "Z":
        i += 1
    if not (1 <= i <= 3) or n - i > 7:
        raise Unreadable("cell")
    if i < n:
        tail = reference[i:]
        if not (tail.isascii() and tail.isdigit()):
            raise Unreadable("cell")
    letters = reference[:i]
    index = _COL_CACHE.get(letters)
    if index is None:
        index = 0
        for char in letters:
            index = index * 26 + ord(char) - 64
        index -= 1
        _COL_CACHE[letters] = index
    return index


def member(book, info, limit):
    """The whole content of one member that is as long as it declares."""
    if info.compress_type not in (zipfile.ZIP_STORED, zipfile.ZIP_DEFLATED):
        raise Unreadable("compression")
    if info.file_size > limit:
        raise Unreadable("size")
    with book.open(info) as handle:
        raw = handle.read(info.file_size + 1)
    if len(raw) != info.file_size:
        raise Unreadable("size")
    return raw


def _part(book, name):
    raw = member(book, book.getinfo(name), EXPANDED)
    # A wide encoding would hide the two words from a search for bytes.
    if b"\0" in raw or b"<!DOCTYPE" in raw or b"<!ENTITY" in raw:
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
            row_tag = None
            value_tag = None
            for _, node in ET.iterparse(BytesIO(_part(book, sheets[0]))):
                tag = node.tag
                if tag != row_tag:
                    if row_tag is None and (tag == "row" or tag.endswith("}row")):
                        row_tag = tag
                        value_tag = tag[:-3] + "v"
                    else:
                        continue
                line = {}
                for item in node:
                    if len(item) == 1 and item[0].tag == value_tag:
                        text = item[0].text or ""
                    else:
                        text = item.findtext(value_tag)
                    if text is None:
                        continue
                    if item.get("t") == "s":
                        if not (
                            text.isascii() and text.isdigit() and 1 <= len(text) <= 8
                        ):
                            raise Unreadable("layout")
                        text = shared[int(text)]
                    text = text.strip()
                    if text:
                        line[_letters(item.get("r", ""))] = text
                node.clear()
                if line:
                    yield line
    except (zipfile.BadZipFile, zlib.error, ET.ParseError, EOFError) as exc:
        raise Unreadable("archive") from exc
    except Unreadable:
        raise
    except (LookupError, NotImplementedError, OSError, RuntimeError, ValueError) as exc:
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
    shares: list = None  # value, half of the last written digit
    second: str = ""  # the title of the table of shares
    whole: str = ""  # the share of TOTAL, as it is written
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
        if columns is None:
            labels = {fold(v) for v in line.values()}
            if "TOTAL" in labels:
                columns = Columns(line, types, ("UF", "MUNICIPIO"))
                header, result = line, CitySheet(title, control)
            elif len(line) == 1 and control is None:
                control = number(next(iter(line.values())))
            else:
                raise Unreadable("preamble")
        elif line != header:
            uf = state(line.get(columns.geography["UF"], ""))
            name = line.get(columns.geography["MUNICIPIO"], "")
            if not name:
                raise Unreadable("geography")
            result.lines.append((uf, name, *columns.counts(line)))
    if result is None or not result.lines:
        raise Unreadable("no-table")
    return result


def share(text):
    """A share and half of its last written digit."""
    value = Decimal(text)
    if not value.is_finite():
        raise ValueError("share")
    return float(value), max(float(Decimal(5).scaleb(value.as_tuple()[2] - 1)), 1e-12)


def state_sheet(raw, types):
    """Read both tables."""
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
            result.second = " ".join(line.values())
        elif not second:
            label = fold(line.get(columns.geography[first], ""))
            counts = columns.counts(line)
            if label == "BRASIL" and result.brazil is None:
                result.brazil = counts
            elif label in REGIONS and label not in result.regions:
                result.regions[label] = counts
            elif label in UFS and UFS[label] not in result.states:
                result.states[UFS[label]] = counts
            else:
                result.repeated.append(label)
        elif share_columns is None:
            share_columns = Columns(line, types, ("BRASIL",))
        elif result.national is None:
            result.national = share_columns.counts(line)
        elif result.shares is None:
            result.whole = line.get(share_columns.total, "").replace(" ", "")
            try:
                result.shares = [share(line[i]) for i in share_columns.order]
            except (ArithmeticError, KeyError, ValueError) as exc:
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
