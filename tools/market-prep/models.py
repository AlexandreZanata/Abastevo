"""Prepare offline, reconciled RENAVAM brand and combined-description rankings."""

import argparse
import csv
import hashlib
import heapq
import io
import json
import re
import tempfile
import time
import unicodedata
from collections import Counter
from datetime import datetime, timezone
from functools import lru_cache
from itertools import groupby
from operator import itemgetter
from pathlib import Path
from urllib.request import HTTPRedirectHandler, build_opener
from zipfile import ZipFile

import fleet

from release import encode, exclusive, replace

# Reviewed exact codes. Never infer a brand from an arbitrary leading word.
# See docs/product/market-models.md for examples and coverage.
RULES = "renavam-brands-v1"
ALIASES = {
    "AGRALE": "Agrale",
    "AUDI": "Audi",
    "BAJAJ": "Bajaj",
    "BMW": "BMW",
    "BYD": "BYD",
    "CAOACHERY": "CAOA Chery",
    "CHEV": "Chevrolet",
    "CHEVROLET": "Chevrolet",
    "CITROEN": "Citroën",
    "DAF": "DAF",
    "DAFRA": "Dafra",
    "DODGE": "Dodge",
    "FIAT": "Fiat",
    "FORD": "Ford",
    "GM": "GM",
    "GWM": "GWM",
    "HARLEY DAVIDSON": "Harley-Davidson",
    "HONDA": "Honda",
    "HYUNDAI": "Hyundai",
    "IVECO": "Iveco",
    "JAC": "JAC",
    "JEEP": "Jeep",
    "JTA-SUZUKI": "Suzuki",
    "KASINSKI": "Kasinski",
    "KAWASAKI": "Kawasaki",
    "KIA": "Kia",
    "M.BENZ": "Mercedes-Benz",
    "MBENZ": "Mercedes-Benz",
    "MERCEDES BENZ": "Mercedes-Benz",
    "MMC": "Mitsubishi",
    "MITSUBISHI": "Mitsubishi",
    "MOTTU": "Mottu",
    "NISSAN": "Nissan",
    "PEUGEOT": "Peugeot",
    "RAM": "Ram",
    "RENAULT": "Renault",
    "SCANIA": "Scania",
    "SHINERAY": "Shineray",
    "SUNDOWN": "Sundown",
    "SUZUKI": "Suzuki",
    "TOYOTA": "Toyota",
    "TRAXX": "Traxx",
    "TRIUMPH": "Triumph",
    "VOLVO": "Volvo",
    "VOLKSWAGEN": "Volkswagen",
    "VW": "Volkswagen",
    "YAMAHA": "Yamaha",
}
RESIDUAL = {"Sem Informação", "Não Identificado", "Não se Aplica"}
COLUMNS = (
    "UF",
    "Município",
    "Marca Modelo",
    "Ano Fabricação Veículo CRV",
    "Qtd. Veículos",
)
CONTROL = ("UF", "Município", "Combustível Veículo", "Qtd. Veículos")
STEM = "i_frota_por_uf_municipio_marca_e_modelo_ano_"
MAX_ARCHIVE = 256 << 20


@lru_cache(maxsize=65536)
def labels(description):
    # The source archive remains the exact audit trail. Keep punctuation,
    # internal spaces and every import/version marker in the combined label.
    raw = unicodedata.normalize("NFC", description.strip())
    if raw in RESIDUAL:
        return None, None
    if not raw or len(raw) > 100 or not raw.isprintable():
        raise ValueError("invalid RENAVAM label")
    model = raw.upper()
    code, separator, suffix = model.partition("/")
    if not separator:
        return (None, ALIASES[code]) if code in ALIASES else (model, None)
    if code in ("I", "IMP"):
        code = suffix.partition(" ")[0]
    elif code == "JTA" and suffix.startswith("SUZUKI "):
        code = "SUZUKI"
    return model, ALIASES.get(code)


def ranking(values):
    brands, descriptions = Counter(), Counter()
    for label, count in values.items():
        model, brand = labels(label)
        descriptions[model] += count
        brands[brand] += count

    def top(counts):
        ranked = heapq.nsmallest(
            10,
            ((k, v) for k, v in counts.items() if k and v),
            key=lambda pair: (-pair[1], pair[0]),
        )
        return [list(pair) for pair in ranked]

    return {
        "total": sum(values.values()),
        "brands": top(brands),
        "models": top(descriptions),
        "unknownBrands": brands[None],
        "unknownModels": descriptions[None],
    }


def period(filename):
    match = re.fullmatch(STEM + r"([a-z]+)_([0-9]{4})\.(txt|zip)", filename.lower())
    if not match or match[1].upper() not in fleet.MONTHS:
        raise ValueError(f"unexpected model resource: {filename}")
    return f"{match[2]}-{fleet.MONTHS.index(match[1].upper()) + 1:02d}"


def columns(header, expected):
    if len(header) != len(expected) or set(header) != set(expected):
        raise ValueError(f"changed RENAVAM fields {header}")
    return [header.index(key) for key in expected]


def location(state, city):
    if state in RESIDUAL and state == city:
        return None, state
    uf = fleet.state_code(state)
    code = fleet.resolve(uf, city)
    if not code:
        raise ValueError("new RENAVAM residual needs review")
    return uf, code


def read_city(rows, indices):
    model_col, year_col, quantity_col = indices
    qty = re.compile(r" *([0-9]{1,12})(?:\.0+)?").fullmatch
    seen, totals = set(), Counter()
    for row in rows:
        if len(seen) >= 500_000:
            raise ValueError("oversized RENAVAM municipality block")
        if len(row) != len(COLUMNS):
            raise ValueError("truncated or extended RENAVAM row")
        label, year = row[model_col], row[year_col]
        if not label or len(label) > 100:
            raise ValueError("invalid RENAVAM label")
        if (
            not (len(year) == 4 and year.isascii() and year.isdigit())
            and year not in RESIDUAL
        ):
            raise ValueError(f"invalid manufacture year: {year!r}")
        amount = qty(row[quantity_col])
        if not amount:
            raise ValueError("non-integer or negative quantity")
        key = label, year
        if key in seen:
            raise ValueError(f"duplicate model/year: {key!r}")
        seen.add(key)
        totals[label] += int(amount[1])
    return totals, len(seen)


def aggregate(path, month):
    with ZipFile(path) as archive:
        files = archive.infolist()
        if (
            len(files) != 1
            or files[0].file_size > 2 << 30
            or not files[0].filename.lower().endswith(".txt")
            or period(files[0].filename) != month
        ):
            raise ValueError("unexpected RENAVAM ZIP member, size or month")
        with (
            archive.open(files[0]) as raw,
            io.TextIOWrapper(raw, "utf-8-sig", newline="") as text,
        ):
            try:
                return read_stream(text)
            except (csv.Error, IndexError) as exc:
                raise ValueError("malformed RENAVAM text table") from exc


def read_stream(text):
    line = text.readline(1024)
    delimiter = csv.Sniffer().sniff(line, delimiters=";,\t|").delimiter
    state, city, *fields = columns(line.rstrip("\r\n").split(delimiter), COLUMNS)
    rows = csv.reader(text, delimiter=delimiter, strict=True)
    national = Counter()
    states = {}
    places, residuals, size = {}, {}, 0
    # The inspected file groups rows by municipality. Keep one group at a
    # time and reject a second block instead of overwriting or double counting.
    for (region, name), group in groupby(rows, itemgetter(state, city)):
        uf, key = location(region, name)
        if key in places or key in residuals:
            raise ValueError(f"duplicate municipality block {key}")
        counts, length = read_city(group, fields)
        size += length
        if uf is None:
            residuals[key] = sum(counts.values())
            continue
        places[key] = ranking(counts)
        state_counts = states.setdefault(uf, Counter())
        state_counts.update(counts)
        if len(state_counts) > 100_000:
            raise ValueError("unexpected RENAVAM state cardinality")
    for uf, counts in states.items():
        places[uf] = ranking(counts)
        national.update(counts)
    if not national:
        raise ValueError("no RENAVAM geographies")
    places["BR"] = ranking(national)
    return places, residuals, size


def crosscheck(rows, places, residuals):
    """Compare independent aggregate totals only. Never join fuel to models."""
    rows = iter(rows)
    order = columns(next(rows, []), CONTROL)
    seen, totals = set(), Counter()
    for row in rows:
        if len(row) != len(CONTROL):
            raise ValueError("incomplete control row")
        state, name, category, amount = (row[i] for i in order)
        _, key = location(state, name)
        if not category or (key, category) in seen:
            raise ValueError(f"missing or duplicate control dimension for {key}")
        seen.add((key, category))
        totals[key] += fleet.count(amount)
    expected = {k: v["total"] for k, v in places.items() if len(k) == 7} | residuals
    differences = sorted(
        k for k in totals.keys() | expected.keys() if totals.get(k) != expected.get(k)
    )
    if differences:
        raise ValueError(
            f"{len(differences)} divergent RENAVAM geographies: {differences[:5]}"
        )
    return len(seen)


PACKAGE = "12686da0-3d71-4499-b432-d270f785c907"
ROOT = "https://dados.transportes.gov.br/"
SLUG = "registro-nacional-de-veiculos-automotores-renavam"
CKAN = ROOT + "api/3/action/package_show?id=" + SLUG
PAGE = ROOT + "dataset/" + SLUG
RESOURCE = re.compile(
    re.escape(ROOT + "dataset/" + PACKAGE + "/resource/")
    + r"([0-9a-f-]{36})/download/([a-z0-9_]+\.zip)"
)


def resources(raw, html=False):
    if html:
        text = raw.decode("utf-8")
        if "Outra (Domínio Público)" not in text:
            raise ValueError("unreviewed RENAVAM license")
        entries = [{"url": url} for url in re.findall(r'href="([^"]+\.zip)"', text)]
    else:
        body = json.loads(raw)
        package = body["result"]
        if (
            not body["success"]
            or package["id"] != PACKAGE
            or package["license_id"] != "other-pd"
        ):
            raise ValueError("unreviewed RENAVAM package or license")
        entries = package["resources"]
    result = {}
    for item in entries:
        if item["url"].endswith(".rar"):  # Some legacy RAR entries say ZIP in CKAN.
            continue
        match = RESOURCE.fullmatch(item["url"])
        if not match or (not html and item.get("id") != match[1]):
            raise ValueError("unexpected RENAVAM download URL or identifier")
        month = period(match[2])
        if month in result:
            raise ValueError(f"ambiguous RENAVAM edition {month}")
        result[month] = {
            "id": match[1],
            "url": item["url"],
            "size": item.get("size"),
            "modified": item.get("last_modified"),
        }
    if not result:
        raise ValueError("no RENAVAM ZIP resources")
    return result


class NoRedirect(HTTPRedirectHandler):
    def redirect_request(self, *args):
        raise ValueError("unexpected RENAVAM redirect")


def download(url, destination, limit):
    if url not in (CKAN, PAGE) and not RESOURCE.fullmatch(url):
        raise ValueError("not a RENAVAM URL")
    for attempt in range(3):
        try:
            destination.seek(0)
            destination.truncate()
            with build_opener(NoRedirect()).open(url, timeout=90) as stream:
                while block := stream.read(1 << 20):
                    if destination.tell() + len(block) > limit:
                        raise ValueError("oversized RENAVAM download")
                    destination.write(block)
                if not destination.tell():
                    raise ValueError("empty RENAVAM download")
                return
        except OSError:
            if attempt == 2:
                raise
            time.sleep(1 + attempt)


def read_small(path):
    with path.open("rb") as source:
        raw = source.read((4 << 20) + 1)
    if len(raw) > 4 << 20:
        raise ValueError("oversized RENAVAM catalog, control or cache receipt")
    return raw


def discover(cache, offline=False):
    path = cache / "catalog"
    if offline:
        raw = read_small(path)
    else:
        data = io.BytesIO()
        try:
            download(CKAN, data, 4 << 20)
        except OSError:
            download(PAGE, data, 4 << 20)
        raw = data.getvalue()
    catalog = resources(raw, html=raw.lstrip().startswith(b"<"))
    if not offline:
        replace(path, raw)
    return catalog


def digest(path):
    with path.open("rb") as handle:
        return hashlib.file_digest(handle, "sha256").hexdigest()


def obtain(cache, month, item, *, refresh=False, offline=False, local=None):
    """Preserve all raw versions outside Git, indexed by month and source."""
    index = cache / (month + ".json")
    size = item["size"]
    if size is not None and (type(size) is not int or not 0 < size <= MAX_ARCHIVE):
        raise ValueError("invalid RENAVAM resource size")
    if not local and not refresh and index.exists():
        saved = json.loads(read_small(index))
        if item == saved["item"]:
            sha = saved["sha256"]
            if (
                not re.fullmatch("[0-9a-f]{64}", sha)
                or (cache / (sha + ".zip")).stat().st_size > MAX_ARCHIVE
                or digest(cache / (sha + ".zip")) != sha
            ):
                raise ValueError("RENAVAM cache digest differs")
            return cache / (sha + ".zip")
    if offline and not local:
        raise ValueError("no cached version of requested RENAVAM ZIP")
    with tempfile.NamedTemporaryFile(dir=cache, delete=False) as handle:
        temp = Path(handle.name)
        try:
            if local:
                if local.stat().st_size > MAX_ARCHIVE:
                    raise ValueError("oversized local archive")
                with local.open("rb") as source:
                    while block := source.read(1 << 20):
                        handle.write(block)
            else:
                download(item["url"], handle, MAX_ARCHIVE)
            handle.flush()
            if not 0 < handle.tell() <= MAX_ARCHIVE or (size and handle.tell() != size):
                raise ValueError("wrong RENAVAM archive length")
            sha = digest(temp)
            target = cache / (sha + ".zip")
            temp.replace(target)
            replace(index, encode({"item": item, "sha256": sha}))
            return target
        finally:
            temp.unlink(missing_ok=True)


def prepare(month, dataset, path, item, control, control_url, result):
    places, residuals, row_count = result
    if dataset["month"] != month or places.keys() != dataset["places"].keys():
        raise ValueError("incompatible RENAVAM period or municipalities")
    check_rows = crosscheck(fleet.sheet_rows(read_small(control)), places, residuals)
    assigned = places["BR"]["total"]
    unassigned = sum(residuals.values())
    common = {"month": month, "total": assigned + unassigned, "rejected": 0}

    def acquired(file):
        return datetime.fromtimestamp(file.stat().st_mtime, timezone.utc).isoformat()

    return {
        "month": month,
        "places": places,
        "source": common
        | {
            "kind": "models",
            "id": item["id"],
            "url": item["url"],
            "rows": row_count,
            "sha256": digest(path),
            "obtainedAt": acquired(path),
            "rules": RULES,
            "schema": 1,
            "assigned": assigned,
            "unassigned": unassigned,
            "unassignedByLabel": residuals,
            "differingPlaces": sum(
                places[k]["total"] != p["total"] for k, p in dataset["places"].items()
            ),
            "crosscheck": common
            | {
                "kind": "models-control",
                "url": control_url,
                "rows": check_rows,
                "sha256": digest(control),
                "obtainedAt": acquired(control),
            },
        },
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--cache", type=Path, required=True)
    parser.add_argument("--discover", action="store_true")
    parser.add_argument("--fleet", type=Path)
    parser.add_argument("--output", type=Path)
    parser.add_argument("--file", type=Path, help="local official ZIP")
    parser.add_argument("--control", type=Path, help="local official control XLSX")
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--offline", action="store_true")
    mode.add_argument("--refresh", action="store_true")
    args = parser.parse_args()
    cache = args.cache / "models"
    with exclusive(cache):
        catalog = discover(cache, args.offline)
        if args.discover:
            for key, resource in sorted(catalog.items()):
                print(key, resource["url"])
            return
        if not args.fleet or not args.output:
            parser.error("--fleet and --output are required to prepare rankings")
        dataset = json.loads(args.fleet.read_bytes())
        month = dataset["month"]
        if month not in catalog:
            raise SystemExit(f"No model ZIP for {month}. Last valid edition retained.")
        item = catalog[month]
        year = int(month[:4])
        annual = fleet.catalog(args.cache / "fleet", year, args.offline)
        url = annual[month]["fuel"]
        control = cache / (month + "-control.xlsx")
        if args.control:
            replace(control, read_small(args.control))
        elif not args.offline and (args.refresh or not control.exists()):
            replace(control, fleet.fetch(url))
        path = obtain(
            cache,
            month,
            item,
            refresh=args.refresh,
            offline=args.offline,
            local=args.file,
        )
        data = prepare(month, dataset, path, item, control, url, aggregate(path, month))
        args.output.parent.mkdir(parents=True, exist_ok=True)
        replace(args.output, encode(data))
        print(json.dumps(data["source"], indent=2, ensure_ascii=False))


if __name__ == "__main__":
    main()
