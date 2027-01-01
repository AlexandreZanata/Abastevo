"""Prepare one immutable, local edition for the API and the landing."""

import argparse
import fcntl
import gzip
import hashlib
import json
import os
import re
import tempfile
from contextlib import contextmanager
from datetime import date
from pathlib import Path
from urllib.parse import urlsplit

import geography

DATA = (
    Path(__file__).resolve().parents[2]
    / "backend/internal/modules/market/snapshot/data"
)
STATES = set(geography.STATES)
MODEL_CATALOG = "https://dados.transportes.gov.br/dataset/registro-nacional-de-veiculos-automotores-renavam"
PAGE = "https://www.gov.br/transportes/pt-br/assuntos/transito/conteudo-Senatran/frota-de-veiculos-"


def require(condition, message):
    if not condition:
        raise ValueError(message)


class Coverage(ValueError):
    """The places of an edition are not those of the IBGE table."""


def covered(places):
    """Every municipality, the UFs and Brazil, for the scheduled and the manual path."""
    wanted = geography.CITIES.keys() | STATES | {"BR"}
    missing, unknown = sorted(wanted - places.keys()), sorted(places.keys() - wanted)
    if missing or unknown:
        raise Coverage(
            f"{len(missing)} places of the IBGE table are missing {missing[:5]}, "
            f"{len(unknown)} are not in it {unknown[:5]}"
        )


def calendar(month, size):
    end = date.fromisoformat(month + "-01")
    stop = end.year * 12 + end.month
    return [f"{i // 12:04d}-{i % 12 + 1:02d}" for i in range(stop - size, stop)]


def share(n, total):
    return round(n * 100 / total, 8) if total else None


def change(history, months):
    if len(history) <= months or history[-1 - months] is None:
        return None
    base = history[-1 - months]
    delta = history[-1] - base
    return {"delta": delta, "percent": share(delta, base)}


def count(n):
    return type(n) is int and 0 <= n < 2**53


def distribution(items, total):
    return [
        {"name": label, "count": n, "percent": share(n, total)} for label, n in items
    ]


def vehicle_types(items, total, previous, baseline):
    rows = distribution(items, total)
    if previous is not None:
        require(
            isinstance(previous, dict)
            and previous.keys() == {name for name, _ in items}
            and all(count(n) for n in previous.values())
            and sum(previous.values()) == baseline,
            "invalid annual type counts",
        )
        for row in rows:
            row["previous"] = previous[row["name"]]
    return rows


def ranked(rows, total, unknown):
    require(count(unknown) and len(rows) <= 10, "invalid coverage")
    require(
        all(isinstance(k, str) and k.strip() and count(n) and n for k, n in rows),
        "invalid ranking",
    )
    require(len({k for k, _ in rows}) == len(rows), "duplicate rank")
    require(
        rows == sorted(rows, key=lambda pair: (-pair[1], pair[0])),
        "invalid ranking order",
    )
    other = total - unknown - sum(n for _, n in rows)
    require(other >= 0 and (len(rows) == 10 or not other), "inconsistent ranking")
    return {"top": distribution(rows, total), "unknown": unknown, "other": other}


def assemble(fleet, models, reviewed):
    month, months = fleet["month"], fleet["months"]
    require(months == calendar(month, len(months)) and months, "non-calendar series")
    require(
        date.fromisoformat(reviewed).isoformat() == reviewed
        and reviewed >= month + "-01",
        "invalid review date",
    )
    places = fleet["places"]
    covered(places)
    require(
        models["month"] == month and places.keys() == models["places"].keys(),
        "incompatible rankings",
    )
    sums = dict.fromkeys(STATES | {"BR"}, 0)
    require(
        len({(record["month"], record["kind"]) for record in fleet["sources"]})
        == len(fleet["sources"]),
        "duplicate sources",
    )
    coverage = {
        (record["month"], record["kind"]): record for record in fleet["sources"]
    }
    for period, expected in zip(months, places["BR"]["history"]):
        for kind in ("state", "city"):
            record = coverage.get((period, kind))
            if expected is None:
                require(not record, "unexpected source in gap")
            else:
                require(
                    record and record["total"] == expected,
                    f"unconfirmed totals for {period}",
                )
    by_model = sums.copy()
    source = models["source"]
    control = source["crosscheck"]
    require(
        control["month"] == month == source["month"]
        and source["total"] == control["total"]
        and sum(source["unassignedByLabel"].values()) == source["unassigned"],
        "inconsistent RENAVAM controls",
    )
    require(
        source["assigned"] + source["unassigned"] == source["total"]
        and source["assigned"] == models["places"]["BR"]["total"],
        "bad RENAVAM coverage",
    )
    result = {}
    for key, local in places.items():
        uf, total, series = local["uf"], local["total"], local["history"]
        is_city = key not in sums
        if is_city:
            require(
                uf in STATES and geography.CITIES.get(key, {}).get("u") == uf,
                "unknown IBGE code",
            )
            sums[uf] += total
        else:
            require(key == uf, "wrong UF")
            if key != "BR":
                sums["BR"] += total
        require(
            count(total)
            and len(series) == len(months)
            and series[-1] == total
            and all(n is None or count(n) for n in series),
            f"bad history {key}",
        )
        types = sorted(local["types"].items(), key=lambda pair: (-pair[1], pair[0]))
        require(
            all(count(n) for _, n in types) and sum(n for _, n in types) == total,
            f"bad types {key}",
        )
        ranks = models["places"][key]
        denominator = ranks["total"]
        require(count(denominator), "bad model denominator")
        if key != "BR":
            by_model[uf if is_city else "BR"] += denominator
        parent = uf if is_city else "BR"
        result[key] = {
            "id": key,
            "name": local["name"],
            "uf": uf,
            "month": month,
            "total": total,
            "unassigned": local.get("unassigned", 0),
            "parentShare": share(total, places[parent]["total"])
            if key != "BR"
            else None,
            "monthly": change(series, 1),
            "annual": change(series, 12),
            "history": dict(zip(months, series)),
            "types": vehicle_types(
                types,
                total,
                local.get("annualTypes"),
                series[-13] if len(series) >= 13 else None,
            ),
            "modelTotal": denominator,
            "modelUnassigned": source["unassigned"] if key == "BR" else 0,
            "brands": ranked(ranks["brands"], denominator, ranks["unknownBrands"]),
            "models": ranked(ranks["models"], denominator, ranks["unknownModels"]),
            "source": PAGE + month[:4],
            "modelSource": MODEL_CATALOG,
        }
    for key, subtotal in sums.items():
        require(
            by_model[key] == result[key]["modelTotal"], f"bad RENAVAM subtotal {key}"
        )
        outside = result[key]["unassigned"]
        require(
            count(outside)
            and subtotal + (0 if key == "BR" else outside) == result[key]["total"],
            f"unexplained residual {key}",
        )
    require(
        sum(result[uf]["unassigned"] for uf in STATES) == result["BR"]["unassigned"],
        "bad national residual",
    )
    sources = []
    for record in [*fleet["sources"], source, source["crosscheck"]]:
        require(
            record["rejected"] == 0 and record["rows"] > 0, "unresolved source rows"
        )
        url = urlsplit(record["url"])
        require(
            url.scheme == "https"
            and url.hostname in {"www.gov.br", "dados.transportes.gov.br"}
            and re.fullmatch("[0-9a-f]{64}", record["sha256"]),
            "invalid source",
        )
        # Retrieval times and paths remain in the private import receipts.
        sources.append(
            {
                k: record[k]
                for k in (
                    "month",
                    "kind",
                    "url",
                    "sha256",
                    "id",
                    "rows",
                    "total",
                    "rejected",
                    "assigned",
                    "unassigned",
                    "unassignedByLabel",
                    "differingPlaces",
                    "rules",
                    "schema",
                )
                if k in record
            }
        )
    manifest = {
        "version": 1,
        "geographyRules": "fleet-v1",
        "month": month,
        "reviewed": reviewed,
        "areas": len(result),
        "total": result["BR"]["total"],
        "sources": sources,
    }
    return {"places": result}, manifest


def encode(data):
    return json.dumps(
        data, sort_keys=True, ensure_ascii=False, allow_nan=False, separators=(",", ":")
    ).encode()


@contextmanager
def exclusive(folder):
    folder.mkdir(parents=True, exist_ok=True)
    fd = os.open(folder, os.O_DIRECTORY)
    try:
        fcntl.flock(fd, fcntl.LOCK_EX | fcntl.LOCK_NB)
        yield
    finally:
        os.close(fd)


def replace(target, payload):
    with tempfile.NamedTemporaryFile(dir=target.parent, delete=False) as temp:
        try:
            temp.write(payload)
            temp.flush()
            os.fsync(temp.fileno())
            os.replace(temp.name, target)
        finally:
            Path(temp.name).unlink(missing_ok=True)


def content(data, metadata):
    """The bytes of an edition before compression, which is not the same everywhere."""
    return encode({**data, "metadata": metadata})


def unpack(dest, manifest):
    digest = manifest["sha256"]
    require(
        manifest["version"] == 1 and re.fullmatch("[0-9a-f]{64}", digest),
        "invalid edition",
    )
    target = dest / (digest + ".json.gz")
    require(
        target.is_file() and hashlib.sha256(target.read_bytes()).hexdigest() == digest,
        "missing or corrupt edition",
    )
    with gzip.open(target) as f:
        raw = f.read(32 << 20)
        require(len(raw) < 32 << 20, "edition too large")
    return raw


def read(dest, manifest=None):
    if manifest is None:
        manifest = json.loads((dest / "manifest.json").read_bytes())
    data = json.loads(unpack(dest, manifest))
    require(
        data["metadata"] == {k: v for k, v in manifest.items() if k != "sha256"},
        "edition metadata mismatch",
    )
    return data


def restore(dest, manifest):
    with exclusive(dest):
        read(dest, manifest)
        replace(
            dest / "manifest.json",
            (json.dumps(manifest, indent=2, sort_keys=True) + "\n").encode(),
        )


def publish(dest, data, metadata):
    with exclusive(dest):
        payload = gzip.compress(content(data, metadata), compresslevel=9, mtime=0)
        # RFC 1952 OS byte. Python 3.11-12 may inherit Unix (3) from zlib
        # while 3.13 uses 255. Pin the existing Unix archive convention.
        payload = payload[:9] + bytes([3]) + payload[10:]
        digest = hashlib.sha256(payload).hexdigest()
        manifest = dict(metadata, sha256=digest)
        target = dest / (digest + ".json.gz")
        if not target.exists():
            replace(target, payload)
        read(dest, manifest)
        replace(
            dest / "manifest.json",
            (json.dumps(manifest, indent=2, sort_keys=True) + "\n").encode(),
        )


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--dest", type=Path, default=DATA)
    commands = parser.add_subparsers(dest="action", required=True)
    prepare = commands.add_parser("prepare")
    prepare.add_argument("--fleet", type=Path, required=True)
    prepare.add_argument("--models", type=Path, required=True)
    prepare.add_argument("--reviewed", required=True)
    commands.add_parser("verify")
    commands.add_parser("restore").add_argument("manifest", type=Path)
    args = parser.parse_args()
    if args.action == "prepare":
        publish(
            args.dest,
            *assemble(
                json.loads(args.fleet.read_bytes()),
                json.loads(args.models.read_bytes()),
                args.reviewed,
            ),
        )
    elif args.action == "restore":
        restore(args.dest, json.loads(args.manifest.read_bytes()))
    data = read(args.dest)
    print(
        data["metadata"]["month"],
        len(data["places"]),
        "areas,",
        data["places"]["BR"]["total"],
        "registered vehicles",
    )


if __name__ == "__main__":
    main()
