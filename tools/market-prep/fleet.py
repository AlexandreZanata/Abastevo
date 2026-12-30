"""Prepare Senatran municipal fleet totals offline. See docs/product/market-import.md."""

import argparse
import hashlib
import json
import re
import time
import unicodedata
import xml.etree.ElementTree as ET
from collections import Counter
from datetime import date, datetime, timezone
from functools import lru_cache
from html.parser import HTMLParser
from io import BytesIO
from pathlib import Path
from urllib.parse import urljoin, urlsplit
from urllib.request import HTTPRedirectHandler, build_opener
from zipfile import ZipFile

from geography import CATALOG, CITIES, STATES

from release import calendar, encode, exclusive, replace

# Exact spellings in the Oct 2025–Oct 2026 series, keyed by the repository's
# IBGE identifier. No prefix matching, edit distance or cross-state fallback.
ALIASES = {
    "1400605": "SAO LUIZ",
    "1502954": "ELDORADO DOS CARAJAS",
    "1506500": "SANTA ISABEL DO PARA",
    "1706001": "COUTO DE MAGALHAES",
    "1708254": "FORTALEZA DO TABOCAO",
    "1720499": "SAO VALERIO DA NATIVIDADE",
    "2209658": "SAO FRANCISCO DE ASSIS DO PIAU",
    "2401206": "ARES",
    "2405306": "BOA SAUDE",
    "2513653": "SANTAREM",
    "2513968": "SAO DOMINGOS DE POMBAL",
    "2601607": "BELEM DE SAO FRANCISCO",
    "2606903": "IGUARACI",
    "2608503": "LAGOA DO ITAENGA",
    "2800100": "AMPARO DE SAO FRANCISCO",
    "2919058": "LAGEDO DO TABOCAL",
    "2928505": "SANTA TERESINHA",
    "3102506": "AMPARO DA SERRA",
    "3105509": "BARAO D0 MONTE ALTO",
    "3153806": "QUELUZITA",
    "3303807": "PARATI",
    "3305901": "TRAJANO DE MORAIS",
    "4102752": "BELA VISTA DO CAROBA",
    "4116307": "MUNHOZ DE MELLO",
    "4119251": "PINHAL DO SAO BENTO",
    "4123303": "SANTA CRUZ DO MONTE CASTELO",
    "4209458": "LAGEADO GRANDE",
    "4212809": "BALNEARIO DE PICARRAS",
    "4213906": "PRESIDENTE CASTELO BRANCO",
    "4216909": "SAO LOURENCO D'OESTE",
    "4217204": "SAO MIGUEL D'OESTE",
    "5105507": "VILA BELA DA SANTISSIMA TRINDA",
    "5107800": "SANTO ANTONIO DO LEVERGER",
    "5203500": "BOM JESUS",
}


def fold(value):
    text = unicodedata.normalize("NFD", value.upper())
    return re.sub(r"[\s'’`\-\u0300-\u036f]", "", text)


def index_cities(cities, aliases=None):
    result = {}
    for code, city in cities.items():
        for name in (city["n"], (aliases or {}).get(code)):
            if name:
                key = city["u"], fold(name)
                if result.setdefault(key, code) != code:
                    raise ValueError(f"ambiguous municipality {key}")
    return result


BY_NAME = index_cities(CITIES, ALIASES)
BY_STATE = {fold(name): uf for uf, name in STATES.items()} | {uf: uf for uf in STATES}


@lru_cache(maxsize=64)
def state_code(name):
    code = BY_STATE.get(fold(name))
    if not code:
        raise ValueError(f"unknown state {name!r}")
    return code


@lru_cache(maxsize=8192)
def resolve(uf, name):
    key = state_code(uf), fold(name)
    if key == ("SP", "MUNICIPIONAOINFORMADO"):
        return None
    if key not in BY_NAME:
        raise ValueError(f"unresolved municipality {uf}/{name}")
    return BY_NAME[key]


def city_name(code):
    def display(word):
        if word in ("DA", "DE", "DO", "DAS", "DOS", "E"):
            return word.lower()
        if word in ("II", "III", "IV", "V", "VI", "VII", "VIII", "IX", "X"):
            return word
        return (
            word.title().replace("D'", "d'") if word.startswith("D'") else word.title()
        )

    return " ".join(map(display, CITIES[code]["n"].split()))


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
TYPES = (
    "Automóvel",
    "Bonde",
    "Caminhão",
    "Caminhão-trator",
    "Caminhonete",
    "Camioneta",
    "Chassi plataforma",
    "Ciclomotor",
    "Micro-ônibus",
    "Motocicleta",
    "Motoneta",
    "Ônibus",
    "Quadriciclo",
    "Reboque",
    "Semi-reboque",
    "Side-car",
    "Outros",
    "Trator esteira",
    "Trator rodas",
    "Triciclo",
    "Utilitário",
)
TYPE_LABELS = {fold(t): t for t in TYPES} | {
    "CHASSIPLATAF": "Chassi plataforma",
    "TRATORESTEI": "Trator esteira",
}
REGIONS = {"NORTE", "NORDESTE", "CENTROOESTE", "SUDESTE", "SUL"}
STATE_HEADER = "GRANDESREGIOESEUNIDADESDAFEDERACAO"


def sheet_rows(raw):
    """Read only stored cell values. Never open external links or run formulas."""
    with ZipFile(BytesIO(raw)) as book:
        files = book.infolist()
        sheets = [
            name
            for name in book.namelist()
            if re.fullmatch(r"xl/worksheets/[^/]+\.xml", name)
        ]
        if (
            len(files) > 128
            or len(set(book.namelist())) != len(files)
            or sum(i.file_size for i in files) > 16 << 20
            or len(sheets) != 1
        ):
            raise ValueError("unexpected workbook layout or size")

        def xml(name):
            body = book.read(name)
            if b"<!DOCTYPE" in body or b"\0" in body:
                raise ValueError("unsupported XML declaration or encoding")
            return body

        strings = [
            "".join(item.itertext())
            for item in ET.fromstring(xml("xl/sharedStrings.xml"))
        ]
        # One bounded worksheet; discard each row after its cells have been read.
        for _, row in ET.iterparse(BytesIO(xml(sheets[0]))):
            if row.tag.rsplit("}", 1)[-1] != "row":
                continue
            value_tag = row.tag[:-3] + "v"
            values = []
            for cell in row:
                ref = cell.get("r", "")
                if not re.fullmatch("[A-Z][0-9]+", ref):
                    raise ValueError("unexpected column")
                column = ord(ref[0]) - ord("A")
                if column < len(values):
                    raise ValueError("overlapping cells")
                values.extend([""] * (column - len(values)))
                value = cell.findtext(value_tag, default="")
                if cell.get("t") == "s":
                    value = strings[count(value)]
                elif cell.get("t", "n") != "n":
                    raise ValueError("unexpected cell type")
                values.append(value.strip())
            row.clear()
            if any(values):
                yield values


def count(value):
    if not re.fullmatch(r"[0-9]{1,12}", value):
        raise ValueError(f"invalid count: {value!r}")
    return int(value)


def parse_sheet(rows, kind, month):
    """Read a dated table by column labels, including the city's duplicate header."""
    rows = iter(rows)
    title = fold(" ".join(next(rows, [])))
    year, number = month.split("-")
    period = MONTHS[int(number) - 1]
    if kind == "state":
        period = period[:3]
    if not title.startswith("FROTADEVEICULOS,PORTIPOECOMPLACA") or not title.endswith(
        period + "/" + year
    ):
        raise ValueError(f"wrong scope or reference month: {month}")
    grand_total = None
    if kind == "city":
        cells = [v for v in next(rows, []) if v]
        if len(cells) != 1:
            raise ValueError("missing municipal control total")
        grand_total = count(cells[0])

    headers = next(rows, [])
    fields = {i: TYPE_LABELS.get(fold(h), fold(h)) for i, h in enumerate(headers) if h}
    geography = {"UF", "MUNICIPIO"} if kind == "city" else {STATE_HEADER}
    if set(fields.values()) != geography | set(TYPES) | {"TOTAL"} or len(fields) != len(
        set(fields.values())
    ):
        raise ValueError(f"changed {kind} workbook header: {headers}")
    results = {}
    for row in rows:
        if row == headers and not results:
            continue
        if kind == "state" and any(
            text.startswith("Tabela 2 - Percentagem") for text in row
        ):
            break
        if len(row) <= max(fields) or any(
            v and i not in fields for i, v in enumerate(row)
        ):
            raise ValueError(f"truncated or extended {kind} row")
        record = {label: row[i] for i, label in fields.items()}
        if kind == "city":
            uf = state_code(record["UF"])
            key = resolve(uf, record["MUNICIPIO"]) or f"unknown-{uf}"
        else:
            label = fold(record[STATE_HEADER])
            if label in REGIONS:
                continue
            key = "BR" if label == "BRASIL" else state_code(label)
        if key in results:
            raise ValueError(f"duplicate municipality or state: {key}")
        by_type = {t: count(record[t]) for t in TYPES}
        if sum(by_type.values()) != count(record["TOTAL"]):
            raise ValueError(f"{month} type sum differs from TOTAL in {key}")
        results[key] = by_type
    return results, grand_total


def reconcile(cities, states, total, expected_ufs=STATES):
    if set(states) != set(expected_ufs) | {"BR"}:
        raise ValueError("missing or unexpected state")
    places = {}
    unassigned = Counter()
    sums = {uf: Counter() for uf in states}

    def place(name, uf, types, residual=0):
        return {
            "name": name,
            "uf": uf,
            "types": types,
            "total": sum(types.values()),
            "unassigned": residual,
        }

    for code, types in cities.items():
        if code.startswith("unknown-"):
            uf = code.removeprefix("unknown-")
            unassigned[uf] = sum(types.values())
            unassigned["BR"] += unassigned[uf]
        else:
            uf = CITIES[code]["u"]
            places[code] = place(city_name(code), uf, types)
        sums[uf].update(types)
        sums["BR"].update(types)
    for uf, types in states.items():
        if dict(sums[uf]) != types:
            raise ValueError(f"city and state distributions disagree in {uf}")
        places[uf] = place(
            "Brasil" if uf == "BR" else STATES[uf], uf, types, unassigned[uf]
        )
    if places["BR"]["total"] != total:
        raise ValueError("national totals differ")
    return places


BASE_URL = "https://www.gov.br/transportes/pt-br/assuntos/transito/conteudo-Senatran/"
LINKS = {
    fold("Frota por UF e Tipo de Veículo"): "state",
    fold("Frota por Município e Tipo"): "city",
    fold("Quantidade de Veículos por UF Município e Combustível"): "fuel",
}


def official(url):
    parts = urlsplit(url)
    if (
        parts.scheme != "https"
        or parts.netloc != "www.gov.br"
        or not parts.path.startswith("/transportes/")
        or ".." in parts.path
    ):
        raise ValueError("expected an official Senatran URL")
    return url


class AnnualCatalog(HTMLParser):
    def __init__(self):
        super().__init__()
        self.resources = {}
        self.month = None
        self.text = []
        self.href = None

    def handle_starttag(self, tag, attrs):
        if tag in ("p", "a"):
            self.text = []
            self.href = dict(attrs).get("href")

    def handle_data(self, data):
        self.text.append(data)

    def handle_endtag(self, tag):
        if tag not in ("a", "p"):
            return
        label = fold("".join(self.text))
        heading = re.fullmatch(
            r"(?:FROTANACIONAL|QUANTIDADEDEVEICULOSPORMUNICIPIO)\(([A-Z]+)DE(20\d\d)\)",
            label,
        )
        if heading:
            self.month = f"{heading[2]}-{MONTHS.index(heading[1]) + 1:02d}"
        if tag == "a" and self.month and label in LINKS:
            target = self.resources.setdefault(self.month, {})
            key = LINKS[label]
            if key in target or not self.href or ".xlsx" not in self.href.lower():
                raise ValueError(f"duplicate or invalid {key} for {self.month}")
            target[key] = official(urljoin(BASE_URL, self.href))
        self.text = []


def discover(html):
    parser = AnnualCatalog()
    parser.feed(html)
    parser.close()
    if not parser.resources:
        raise ValueError("no Senatran fleet links found")
    return parser.resources


class OfficialRedirect(HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        return super().redirect_request(req, fp, code, msg, headers, official(newurl))


def fetch(url, limit=4 << 20):
    client = build_opener(OfficialRedirect())
    for attempt in range(3):
        try:
            with client.open(official(url), timeout=30) as source:
                raw = source.read(limit + 1)
                if len(raw) > limit or not raw:
                    raise ValueError("unexpected download size")
                return raw
        except OSError:
            if attempt == 2:
                raise
            time.sleep(1 + attempt)


def catalog(cache, year, offline=False):
    path = cache / f"{year}.html"
    if offline and path.stat().st_size > 4 << 20:
        raise ValueError("oversized local catalog")
    raw = (
        path.read_bytes() if offline else fetch(BASE_URL + f"frota-de-veiculos-{year}")
    )
    links = discover(raw.decode("utf-8"))
    if any(not m.startswith(f"{year}-") for m in links):
        raise ValueError("wrong Senatran year")
    if not offline:
        cache.mkdir(parents=True, exist_ok=True)
        replace(path, raw)
    return links


def month_range(month, length):
    end = date.fromisoformat(month + "-01")
    if end.strftime("%Y-%m") != month or length < 1:
        raise ValueError("expected YYYY-MM and a positive history length")
    return calendar(month, length)


def read_pair(raw, period):
    cities, grand_total = parse_sheet(sheet_rows(raw["city"]), "city", period)
    states, _ = parse_sheet(sheet_rows(raw["state"]), "state", period)
    return reconcile(cities, states, grand_total)


def digest(raw):
    return hashlib.sha256(raw).hexdigest()


def cached(cache, checksum, suffix):
    if not re.fullmatch("[0-9a-f]{64}", checksum):
        raise ValueError("invalid cache reference")
    path = cache / (checksum + suffix)
    if path.stat().st_size > 4 << 20:
        raise ValueError("oversized cached input")
    raw = path.read_bytes()
    if digest(raw) != checksum:
        raise ValueError(f"cache digest mismatch: {checksum}")
    return raw


def acquire(cache, period, urls, before, offline, refresh, local):
    raw, receipts = {}, {}
    for kind in ("city", "state"):
        previous = before.get(kind, {})
        url = urls[kind]
        if local:
            path = local / f"{period}-{kind}.xlsx"
            if path.stat().st_size > 4 << 20:
                raise ValueError("oversized local workbook")
            raw[kind] = path.read_bytes()
        elif period not in refresh and previous.get("url") == url:
            raw[kind] = cached(cache, previous["sha256"], ".xlsx")
            receipts[kind] = previous
            continue
        elif offline:
            raise ValueError(f"{period} {kind} unavailable in offline cache")
        else:
            raw[kind] = fetch(url)

        checksum = digest(raw[kind])
        replace(cache / (checksum + ".xlsx"), raw[kind])
        receipts[kind] = {
            "sha256": checksum,
            "url": url,
            "obtained": datetime.now(timezone.utc).isoformat(),
        }
    return raw, receipts


def prepare(month, length, cache, output, *, offline=False, refresh=(), local=None):
    months = month_range(month, length)
    if set(refresh) - set(months) or (refresh and (local or offline)):
        raise ValueError("refresh needs a network month within the selected history")
    with exclusive(cache):
        links = {}
        for year in sorted({int(m[:4]) for m in months}):
            links.update(catalog(local or cache, year, offline or bool(local)))
            if local:
                replace(cache / f"{year}.html", (local / f"{year}.html").read_bytes())

        index = cache / "receipts.json"
        receipts = json.loads(index.read_bytes()) if index.exists() else {}
        sources, history = [], {}
        rules = "fleet-v1:" + digest(CATALOG.read_bytes())
        for period in months:
            # Only an absent historical period may be a gap. A partial download,
            # a removed edition or a missing current month blocks the preparation.
            if (
                period not in links
                and period != month
                and period not in receipts
                and period not in refresh
            ):
                history[period] = {}
                continue
            if not {"state", "city"} <= links.get(period, {}).keys():
                raise ValueError(
                    f"Senatran unavailable for {period}, previous edition preserved"
                )
            previous = receipts.get(period, {})
            raw, records = acquire(
                cache, period, links[period], previous, offline, refresh, local
            )
            # Reuse previous totals only for an unchanged pair and parser/geography.
            if (
                period != month
                and previous.get("rules") == rules
                and all(previous.get(k) == v for k, v in records.items())
            ):
                summary = json.loads(cached(cache, previous["history"], ".json"))
            else:
                places = read_pair(raw, period)
                summary = {
                    "totals": {key: place["total"] for key, place in places.items()},
                    "residuals": {
                        key: place["unassigned"]
                        for key, place in places.items()
                        if len(key) == 2 and key != "BR" and place["unassigned"]
                    },
                }
            data = encode(summary)
            replace(cache / (digest(data) + ".json"), data)
            receipts[period] = {**records, "rules": rules, "history": digest(data)}
            totals = history[period] = summary["totals"]
            residual = sum(summary["residuals"].values())
            states = sum(len(k) == 2 for k in totals)
            for kind, receipt in records.items():
                rows = (
                    states
                    if kind == "state"
                    else len(totals) - states + len(summary["residuals"])
                )
                sources.append(
                    {
                        "month": period,
                        "kind": kind,
                        "id": urlsplit(receipt["url"])
                        .path.split(".xlsx")[0]
                        .split("/")[-1],
                        "url": receipt["url"],
                        "sha256": receipt["sha256"],
                        "rows": rows,
                        "total": totals["BR"],
                        "unassigned": residual,
                        "rejected": 0,
                    }
                )

        for key, place in places.items():
            place["history"] = [history[m].get(key) for m in months]
        result = {
            "month": month,
            "months": months,
            "places": places,
            "sources": sources,
        }
        output.parent.mkdir(parents=True, exist_ok=True)
        replace(index, encode(receipts))
        replace(output, encode(result))
        return result


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    sub = parser.add_subparsers(dest="command", required=True)
    lookup = sub.add_parser("discover")
    lookup.add_argument("--year", type=int, default=datetime.now(timezone.utc).year)
    run = sub.add_parser("prepare")
    run.add_argument("--month", required=True)
    run.add_argument("--months", type=int, default=13)
    run.add_argument("--refresh", nargs="+", default=[])
    run.add_argument("--local", type=Path)
    run.add_argument("--output", type=Path, required=True)
    for command in (run, lookup):
        command.add_argument(
            "--cache", type=Path, default=Path.home() / ".cache/abastevo/fleet"
        )
        command.add_argument("--offline", action="store_true")
    args = parser.parse_args()
    if args.command == "discover":
        print(
            json.dumps(
                catalog(args.cache, args.year, args.offline), indent=2, sort_keys=True
            )
        )
    else:
        fleet = prepare(
            args.month,
            args.months,
            args.cache,
            args.output,
            offline=args.offline,
            refresh=args.refresh,
            local=args.local,
        )
        print(
            args.month,
            len(fleet["places"]),
            "areas,",
            fleet["places"]["BR"]["total"],
            "vehicles",
        )


if __name__ == "__main__":
    main()
