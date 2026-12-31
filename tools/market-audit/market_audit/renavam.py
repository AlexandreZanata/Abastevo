"""One streaming pass over the original RENAVAM rows, for `verify --deep`.

The rows confirm the published counts of listed descriptions, the total of each
place and that no larger description was left out. Brand groups depend on the
importer's reviewed table and are outside this check. A description without a
slash can be a bare brand, so it may be counted as unknown but never has to be.
"""

import csv
import re
import unicodedata
import zipfile
import zlib
from collections import defaultdict
from dataclasses import dataclass

from market_audit import workbook
from market_audit.places import match
from market_audit.workbook import MONTHS, Unreadable, fold

EXPANDED = 2 << 30
LINE = 4096
QUANTITY = re.compile(rb" *([0-9]{1,12})(?:\.0+)?")
HEADER = ("UF", "MUNICIPIO", "MARCAMODELO", "ANOFABRICACAOVEICULOCRV", "QTDVEICULOS")
MISSING = {"SEMINFORMACAO", "NAOIDENTIFICADO", "NAOSEAPLICA"}


@dataclass
class Rows:
    rows: int
    total: int
    unplaced: dict
    found: object  # places.Matching with the total of each municipality
    listed: dict  # code -> label -> count, for the published labels only
    unknown: dict  # code -> least and greatest possible unknown count
    omitted: dict  # code -> a larger description that was not published


def _label(raw):
    text = unicodedata.normalize("NFC", raw.decode("utf-8")).strip()
    return None if fold(text) in MISSING else text.upper()


def _amount(raw):
    found = QUANTITY.fullmatch(raw)
    if not found:
        raise Unreadable("quantity")
    return int(found[1])


def _header(line):
    text = line.decode("utf-8-sig").rstrip("\r\n")
    delimiter = next((c for c in text if c in ";,|\t"), None)
    names = [fold(v) for v in text.split(delimiter)] if delimiter else []
    if sorted(names) != sorted(HEADER):
        raise Unreadable("header")
    return delimiter, [names.index(name) for name in HEADER]


CHUNK = 262144


def _groups(stream):
    """Yield state, municipality, rows and a {description: count} of each block."""
    delimiter, order = _header(stream.readline(1025))
    state, city, model, _, quantity = order
    mark, plain = delimiter.encode(), order == [0, 1, 2, 3, 4]
    labels, amounts = {}, {}
    cur_uf, cur_name, counts, size = None, None, {}, 0
    carry = b""
    while True:
        chunk = stream.read(CHUNK)
        at_eof = not chunk
        if at_eof:
            if not carry:
                break
            if len(carry) > LINE:
                raise Unreadable("line")
            parts = [carry]
            has_quote = b'"' in carry
            carry = b""
        elif b"\n" not in chunk:
            carry += chunk
            if len(carry) > LINE:
                raise Unreadable("line")
            continue
        else:
            has_quote = b'"' in chunk or b'"' in carry
            parts = (carry + chunk).split(b"\n")
            carry = parts.pop()
        line_limit = LINE + 1 if at_eof else LINE
        for part in parts:
            if len(part) >= line_limit:
                raise Unreadable("line")
            if has_quote and b'"' in part:
                row = next(
                    csv.reader(
                        [(part + b"\n").decode("utf-8")],
                        delimiter=delimiter,
                        strict=True,
                    )
                )
                fields = [v.encode() for v in row]
            else:
                fields = part.rstrip(b"\r").split(mark)
            if len(fields) != 5:
                raise Unreadable("columns")
            if plain:
                uf, name, text, _, n = fields
            else:
                uf, name, text, n = (fields[i] for i in (state, city, model, quantity))
            if uf != cur_uf or name != cur_name:
                if cur_uf is not None:
                    yield cur_uf.decode("utf-8"), cur_name.decode("utf-8"), size, counts
                cur_uf, cur_name, counts, size = uf, name, {}, 0
            try:
                amount = amounts[n]
            except KeyError:
                amount = amounts[n] = _amount(n)
            try:
                label = labels[text]
            except KeyError:
                label = labels[text] = _label(text)
            counts[label] = counts.get(label, 0) + amount
            size += 1
    if cur_uf is not None:
        yield cur_uf.decode("utf-8"), cur_name.decode("utf-8"), size, counts


def _judge(place, counts):
    """The published labels, the unknown range and the largest one left out."""
    top = [t["name"] for t in place["models"]["top"]]
    listed = {name: counts.get(name, 0) for name in top}
    missing = counts.get(None, 0)
    bare = 0
    omitted = 0
    for k, n in counts.items():
        if k and k not in listed:
            if "/" in k:
                omitted = max(omitted, n)
            else:
                bare += n
    last = min(listed.values(), default=0) if len(top) == 10 else 0
    return listed, (missing, missing + bare), omitted if omitted > last else 0


def read(path, month, places, geography):
    result = Rows(0, 0, {}, None, {}, {}, {})
    states = defaultdict(lambda: defaultdict(int))
    lines, waiting, seen = [], {}, set()

    def settle(code, counts):
        if code in places:
            judged = _judge(places[code], counts)
            result.listed[code], result.unknown[code], result.omitted[code] = judged

    try:
        with zipfile.ZipFile(path) as book:
            members = book.infolist()
            word = MONTHS[int(month[5:]) - 1] + month[:4]
            if (
                len(members) != 1
                or members[0].file_size > EXPANDED
                or members[0].compress_type
                not in (zipfile.ZIP_STORED, zipfile.ZIP_DEFLATED)
                or not fold(members[0].filename).endswith(word + "TXT")
            ):
                raise Unreadable("member")
            with book.open(members[0]) as stream:
                for state, city, size, counts in _groups(stream):
                    total = sum(counts.values())
                    result.rows += size
                    result.total += total
                    if state == city and fold(state) in MISSING:
                        result.unplaced[state] = result.unplaced.get(state, 0) + total
                        continue
                    uf = workbook.state(state)
                    if (uf, fold(city)) in seen:
                        raise Unreadable("blocks")  # One place in two parts.
                    seen.add((uf, fold(city)))
                    lines.append((uf, city, total))
                    for label, n in counts.items():
                        states[uf][label] += n
                    exact = geography.exact.get((uf, fold(city)), ())
                    if len(exact) == 1:
                        settle(exact[0], counts)
                    else:
                        waiting[uf, city] = counts
    except (zipfile.BadZipFile, zlib.error, EOFError, NotImplementedError) as exc:
        raise Unreadable("archive") from exc
    except Unreadable:
        raise
    except (csv.Error, LookupError, OSError, RuntimeError, ValueError) as exc:
        raise Unreadable("text") from exc
    published = {k: p["modelTotal"] for k, p in places.items() if len(k) == 7}
    result.found = match(lines, geography, published, lambda n: n)
    for code, item in result.found.spellings.items():
        settle(code, waiting[item["uf"], item["label"]])
    country = defaultdict(int)
    for uf, counts in states.items():
        settle(uf, counts)
        for label, n in counts.items():
            country[label] += n
    settle("BR", country)
    return result
