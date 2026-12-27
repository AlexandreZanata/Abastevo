"""Check the reviewed road sources or build a local edition for a pull request."""

import argparse
import csv
import datetime as dt
import difflib
import hashlib
import html
import io
import json
from pathlib import Path
import re
import subprocess
import sys
import unicodedata
from urllib.parse import parse_qs, urlsplit

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))  # Also support python -I
import road_cost_sources as source
from road_cost_sources import SourceError, watched

SNAPSHOT = HERE.parents[2] / "backend/internal/modules/roadcost/snapshot"
OPERATORS = HERE.parent / "src/road/operators.json"
FREIGHT_INDEX = {
    "file": "freight_index.html",
    "url": "https://www.gov.br/antt/pt-br/assuntos/cargas/politica-nacional-de-pisos-minimos-de-frete",
    "max_bytes": 2 << 20,
}
PRICES = ("car", "moto", "axle", "car_weekend", "moto_weekend", "axle_weekend")


def read(path):
    return json.loads(path.read_bytes())


def write(path, value):
    path.write_text(json.dumps(value, ensure_ascii=False, sort_keys=True, indent=2) + "\n", encoding="utf-8")


def fingerprint(body):
    return {"bytes": len(body), "sha256": hashlib.sha256(body).hexdigest()}


def verify(directory):
    manifest = read(directory / "manifest.json")
    files = manifest["files"]
    actual = {path.name for path in directory.glob("*.json")} - {"manifest.json"}
    expected = {"tolls.json", "operators.json", "freight-floor.json", "energy.json",
                "motor-oils.json", "vehicles.json", "road-graph.bin"}
    if (manifest["format"] != "abastevo.road-costs-manifest-v1" or set(files) != actual | {"road-graph.bin"}
            or set(files) - {"energy-next.json"} != expected):
        raise SourceError("unexpected snapshot inventory")
    for name, signature in files.items():
        if fingerprint((directory / name).read_bytes()) != signature:
            raise SourceError(f"{name} failed manifest verification")
    return manifest


def decode(body):
    try:
        return body.decode("utf-8-sig")
    except UnicodeDecodeError:
        return body.decode("latin-1")


def act_text(page):
    text = " ".join(html.unescape(re.sub(r"<[^>]*>", " ", page)).split())
    return unicodedata.normalize("NFKD", text).encode("ascii", "ignore").decode().upper()


def act_references(text, day):
    months = "JANEIRO FEVEREIRO MARCO ABRIL MAIO JUNHO JULHO AGOSTO SETEMBRO OUTUBRO NOVEMBRO DEZEMBRO".split()
    matches = re.findall(
        r"\bPORTARIA SUROC (?:N[O.]? *)?(\d{1,8})(?:\s*/\s*|,? DE (\d{1,2}) DE ([A-Z]+) DE )(20\d\d)\b", text
    )
    found = []
    for number, date, month, year in matches:
        try:
            issued = dt.date(int(year), months.index(month) + 1, int(date)) if date else dt.date(int(year), 1, 1)
        except ValueError:
            raise SourceError("invalid freight act date") from None
        if issued > day or not int(number):
            raise SourceError("unexpected freight act date or number")
        found.append((int(year), int(number)))
    if not found:
        raise SourceError("no recognizable freight act")
    return found


def latest_act(page, day):
    # Never follow page-supplied URLs.
    text = act_text(page)
    if not re.search(r"PISOS? MINIMOS?.{0,50}FRETE", text):
        raise SourceError("expected ANTT freight policy page")
    year, number = max(act_references(text, day))
    return f"Portaria SUROC {number}/{year}"


def validate_act(page, expected, day):
    if act_references(act_text(page), day)[0] != act_key(expected):
        raise SourceError("the published act differs from the reviewed one")


def act_key(act):
    match = re.fullmatch(r"Portaria SUROC (\d{1,8})/(20\d\d)", act)
    if not match:
        raise SourceError("unrecognized act name")
    return int(match[2]), int(match[1])


def validate_run(run, row, day):
    year, number = act_key(run["freight_act"])
    link = urlsplit(row["url"])
    query = parse_qs(link.query)
    if (link.hostname != "anttlegis.antt.gov.br" or row["url"] != run["freight_url"]
            or query.get("numeroAto") != [f"{number:08}"] or query.get("valorAno") != [str(year)]
            or query.get("tipo") != ["POR"] or query.get("orgao") != ["SUROC/ANTT/MT"]):
        raise SourceError("review the freight act URL and run.json together")
    act_date = dt.date.fromisoformat(run["freight_act_date"])
    if act_date.year != year or not act_date <= dt.date.fromisoformat(run["freight_effective_from"]) <= day:
        raise SourceError("review the freight act dates")


def tariff_changed(old, current, day):
    date = dt.date.fromisoformat(current["date"])
    previous = max((dt.date.fromisoformat(row["price_date"]) for row in old), default=None)
    prices = list(current["by_number"].values())
    if current["uniform"]:
        prices.append(current["uniform"])
    if not any(p["car"] is not None for p in prices) or date > day or previous and date < previous:
        raise SourceError("no current car tariff")
    # A listed concession can have no matching plaza on the published graph.
    if not old:
        return False
    values = {tuple(p.get(k) for k in PRICES) for p in prices}
    return date > previous or any(tuple(row.get(k) for k in PRICES) not in values for row in old)


def flag_changed(flag, reviewed, day):
    start = day.replace(day=1)
    following = (start + dt.timedelta(days=32)).replace(day=1)
    if flag["month"] not in {start.isoformat()[:7], following.isoformat()[:7]}:
        raise SourceError("no current or next monthly flag")
    return flag not in reviewed


def guard_tolls(before, after):
    for federal in (False, True):
        def ids(rows):
            values = [r["id"] for r in rows if not federal or r["price_source"] == "ANTT"]
            if not values or len(set(values)) != len(values):
                raise SourceError("empty or duplicate toll coverage")
            return set(values)
        old, new = ids(before), ids(after)
        if 5 * len(old - new) > len(old):
            raise SourceError("more than 20% of tolls or federal prices missing")


def inspect(binary, kind, *arguments):
    try:
        result = subprocess.run([binary, "--inspect", kind, *arguments], capture_output=True,
                                timeout=30, check=True)
    except (subprocess.CalledProcessError, subprocess.TimeoutExpired):
        raise SourceError(f"{kind} rejected by the snapshot parser") from None
    return json.loads(result.stdout)


def check_flags(binary, raw, reviewed, day):
    # Use the same monthly surcharge calculation as the snapshot preparer.
    rows = csv.reader(io.StringIO(decode((raw / "aneel_flags.csv").read_bytes())), delimiter=";", strict=True)
    header = next(rows, [])
    if len(header) < 3 or header[2] != "NomBandeiraAcionada":
        raise SourceError("unexpected flag columns")
    dates = []
    for row in rows:
        if not row:
            continue
        if len(row) < 3 or not row[2]:
            raise SourceError("incomplete flag record")
        date = row[1] + "-01" if len(row[1]) == 7 else row[1]
        try:
            dates.append(dt.date.fromisoformat(date).replace(day=1))
        except ValueError:
            raise SourceError("invalid flag month") from None
    start = day.replace(day=1)
    if dates.count(start) != 1 or dates.count(max(dates)) != 1:
        raise SourceError("missing or ambiguous monthly flag")
    result = []
    changed = False
    for month in sorted({start, max(dates)}):
        flag = inspect(binary, "flag", raw, max(month, day).isoformat())
        if flag_changed(flag, reviewed, day):
            changed = True
        result.append(flag)
    return changed, result


def check_plazas(body, manifest):
    rows = list(csv.DictReader(io.StringIO(decode(body)), delimiter=";", strict=True))
    if len(rows) * 5 < 4 * manifest["counts"]["tolls"]["antt_rows"]:
        raise SourceError("more than 20% of ANTT plaza rows missing")
    if any(not row["praca_de_pedagio"] or not row["concessionaria"] or not row["situacao"] for row in rows):
        raise SourceError("missing plaza details")
    return fingerprint(body) != manifest["inputs"]["antt_plazas.csv"], len(rows)


def checked_flags(snapshot):
    flags = [read(snapshot / "energy.json")["flag"]]
    next_file = snapshot / "energy-next.json"
    if next_file.is_file():
        flags.append(read(next_file))
    return flags


def check(out, binary, day, snapshot=SNAPSHOT):
    manifest = verify(snapshot)
    tolls = read(snapshot / "tolls.json")["tolls"]
    freight = read(snapshot / "freight-floor.json")
    flags = checked_flags(snapshot)
    run = read(HERE / "road_cost_run.json")
    run["generated_on"] = day.isoformat()
    rows = {r["file"]: r for r in source.load_table()}
    aliases = {f"tariffs/{op['tariff']}.html": op["id"] for op in read(OPERATORS) if op.get("tariff")}
    if set(aliases) != {name for name in rows if name.startswith("tariffs/")}:
        raise SourceError("review the operator and tariff lists together")
    raw = out / "raw"
    (raw / "tariffs").mkdir(parents=True)
    write(raw / "run.json", run)
    report = {}

    def obtain(row):
        if source.check_day() != day:
            raise SourceError("day changed during download")
        body = source.daily(row, day, source.cache_dir())
        (raw / row["file"]).write_bytes(body)
        return body

    def record(name, operation):
        try:
            changed, value = operation()
            report[name] = {"status": "new" if changed else "same", "edition": value}
        except (SourceError, KeyError, ValueError, csv.Error) as error:
            reason = str(error) if isinstance(error, SourceError) else "invalid source fields"
            report[name] = {"status": "unavailable", "reason": reason}

    def tariff(name, operator):
        body = obtain(rows[name])
        current = inspect(binary, "tariff", raw / name)
        old = [p for p in tolls if p["operator_id"] == operator and p["price_source"] == "ANTT"]
        changed = tariff_changed(old, current, day)
        # Without a matching plaza, only a new, parseable input can prompt review.
        if not old:
            changed = fingerprint(body) != manifest["inputs"][name]
        return changed, current

    def policy():
        act = latest_act(decode(obtain(FREIGHT_INDEX)), day)
        if act_key(act) < act_key(freight["act"]):
            raise SourceError("freight index is older than the published edition")
        return act != freight["act"], act

    def floor():
        row = rows["freight_act.html"]
        validate_run(run, row, day)
        if act_key(run["freight_act"]) < act_key(freight["act"]):
            raise SourceError("older freight act")
        validate_act(decode(obtain(row)), run["freight_act"], day)
        parsed = inspect(binary, "freight", raw)
        return parsed != freight, parsed

    def electricity():
        obtain(rows["aneel_flags.csv"])
        obtain(rows["aneel_flag_values.csv"])
        return check_flags(binary, raw, flags, day)

    for name, operator in aliases.items():
        record(name, lambda: tariff(name, operator))
    record("plazas", lambda: check_plazas(obtain(rows["antt_plazas.csv"]), manifest))
    record("freight-index", policy)
    record("freight", floor)
    record("flags", electricity)
    write(out / "report.json", report)
    return report


def next_flag(previous, incoming):
    # The CSV may not yet include an already reviewed announcement.
    future = [flag for flag in previous + incoming if flag["month"] > incoming[0]["month"]]
    if not future:
        return None
    if any(flag != future[0] for flag in future):
        raise SourceError("conflicting announcements need review")
    return future[0]


def finish_candidate(snapshot, work, report):
    """Check the whole regenerated snapshot before exposing it as a candidate."""
    current = read(snapshot / "tolls.json")["tolls"]
    verify(work)
    guard_tolls(current, read(work / "tolls.json")["tolls"])
    if read(work / "freight-floor.json") != report["freight"]["edition"]:
        raise SourceError("prepared floor differs from the inspected act")
    flag = read(work / "energy.json")["flag"]
    latest = report["flags"]["edition"]
    if flag != latest[0]:
        raise SourceError("prepared flag differs from the inspected month")
    future = next_flag(checked_flags(snapshot), latest)
    if future:
        announcement = work / "energy-next.json"
        write(announcement, future)
        manifest = read(work / "manifest.json")
        manifest["files"][announcement.name] = fingerprint(announcement.read_bytes())
        write(work / "manifest.json", manifest)
    before = verify(snapshot)
    after = verify(work)
    with (work.parent / "edition.diff").open("w", encoding="utf-8") as patch:
        for name in sorted(set(before["files"]) | set(after["files"]) | {"manifest.json"}):
            if not name.endswith(".json"):
                continue  # The manifest diff includes the graph digest and byte count.
            def lines(folder):
                path = folder / name
                return path.read_text(encoding="utf-8").splitlines(True) if path.exists() else []
            patch.writelines(difflib.unified_diff(lines(snapshot), lines(work), f"current/{name}", f"candidate/{name}"))
    work.rename(work.parent / "candidate")


def stage(out, binary, day, report, previous, network, snapshot=SNAPSHOT):
    if any(entry["status"] == "unavailable" for entry in report.values()):
        raise SourceError("unavailable source, see report.json")
    if report["freight-index"]["edition"] != report["freight"]["edition"]["act"]:
        raise SourceError("review the new act, update the pinned URL and dates, and run again")
    manifest = verify(snapshot)
    raw = out / "raw"
    run = read(raw / "run.json")
    if (run["osm_snapshot"], run["osm_sha256"]) != (
        manifest["openstreetmap"]["snapshot"], manifest["openstreetmap"]["sha256"]
    ):
        raise SourceError("use the reviewed network edition")
    for name, signature in manifest["inputs"].items():
        if name == "run.json" or watched(name):
            continue
        body = (previous / name).read_bytes()
        if fingerprint(body) != signature:
            raise SourceError(f"{name} differs from the reviewed raw bundle")
        (raw / name).write_bytes(body)
    if source.check_day() != day:
        raise SourceError("day changed during preparation")
    distributors = next(r for r in source.load_table() if r["file"] == "aneel_b1.json")
    (raw / distributors["file"]).write_bytes(source.daily(distributors, day, source.cache_dir()))
    work = out / "unverified"
    with (out / "route-checks.json").open("wb") as result:
        subprocess.run([binary, raw, network, snapshot, work, "2"], stdout=result, check=True)
    finish_candidate(snapshot, work, report)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("output", type=Path, help="new local directory outside the published snapshot")
    parser.add_argument("--preparer", type=Path, default=HERE.parent / "target/release/prepare_road_costs")
    parser.add_argument("--stage", nargs=2, type=Path, metavar=("REVIEWED_RAW_DIR", "NETWORK_FILE"),
                        help="also rebuild the snapshot with reviewed auxiliary inputs")
    args = parser.parse_args()
    out = args.output.resolve()
    binary = args.preparer.resolve(strict=True)
    if out.is_relative_to(SNAPSHOT):
        raise SourceError("choose a separate work directory")
    out.mkdir()
    day = source.check_day()
    report = check(out, binary, day)
    for name, result in report.items():
        print(result["status"], name)
    if args.stage:
        stage(out, binary, day, report, *args.stage)
    if any(entry["status"] == "unavailable" for entry in report.values()):
        return 2
    return 0


if __name__ == "__main__":
    try:
        sys.exit(main())
    except (OSError, ValueError, SourceError, subprocess.SubprocessError, KeyError) as exc:
        sys.exit(f"road-cost refresh: {exc}")
