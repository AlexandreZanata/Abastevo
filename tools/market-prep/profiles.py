"""Build public model statistics from the same pinned archive as the fleet ranking."""
import argparse
import csv
import io
from collections import Counter, defaultdict
from itertools import groupby
from operator import itemgetter
from pathlib import Path
from zipfile import ZipFile

from models import COLUMNS, digest, labels, location, period, read_city
from release import DATA, encode, read, replace, require


def aggregate(rows, places, meta):
    target = {x["name"] for p in places.values() for x in p["models"]["top"]}
    national = Counter()
    states = defaultdict(Counter)
    cities = defaultdict(Counter)
    years = defaultdict(Counter)
    assigned = Counter()
    residuals = {}
    seen = set()
    count = 0
    end = int(meta["month"][:4]) + 1

    for (state, name), lines in groupby(rows, itemgetter(0, 1)):
        uf, code = location(state, name)
        require(code not in seen, "repeated municipality")
        seen.add(code)

        def observed():
            for row in lines:
                yield row
                # read_city validates year, amount and uniqueness before continuing.
                if uf:
                    model, _ = labels(row[2])
                    if model in target:
                        year = row[3]
                        if not year.isdigit() or not 1886 <= int(year) <= end:
                            year = "?"
                        years[model][year] += int(row[4].partition(".")[0])

        values, size = read_city(observed(), (2, 3, 4))
        count += size
        total = sum(values.values())
        if not uf:
            residuals[code] = total
            continue
        require(places[code]["modelTotal"] == total, "city total")
        assigned[uf] += total
        local = Counter()
        for label, value in values.items():
            key, _ = labels(label)
            if key and value:
                local[key] += value
        national.update(local)
        for key, value in local.items():
            if key in target:
                states[key][uf] += value
                cities[key][code] = value
        for entry in places[code]["models"]["top"]:
            require(local[entry["name"]] == entry["count"], "city ranking")

    require(count == meta["rows"] and residuals == meta["unassignedByLabel"], "source coverage")
    require(sum(assigned.values()) == meta["assigned"] == places["BR"]["modelTotal"], "national total")
    for uf, total in assigned.items():
        require(total == places[uf]["modelTotal"], "state total")
        for entry in places[uf]["models"]["top"]:
            require(states[entry["name"]][uf] == entry["count"], "state ranking")
    for entry in places["BR"]["models"]["top"]:
        require(national[entry["name"]] == entry["count"], "national ranking")
    profiles = {}
    for rank, key in enumerate(sorted(national, key=lambda k: (-national[k], k)), 1):
        if key not in target:
            continue
        require(national[key] == sum(states[key].values()) == sum(cities[key].values())
                == sum(years[key].values()), "profile totals")
        profiles[key] = {
            "rank": rank,
            "brand": labels(key)[1],
            "total": national[key],
            "years": years[key],
            "states": states[key],
            "cities": [list(item) for item in sorted(cities[key].items(), key=lambda p: (-p[1], p[0]))[:10]],
        }
    require(profiles.keys() == target, "incomplete profiles")
    return profiles


def prepare(path, data, meta):
    source, = [item for item in meta["sources"] if item["kind"] == "models"]
    require(digest(path) == source["sha256"] and source["month"] == meta["month"], "different edition")
    with ZipFile(path) as archive:
        member, = archive.infolist()
        require(period(member.filename) == source["month"] and member.file_size <= 3 << 30, "unexpected archive")
        with archive.open(member) as raw, io.TextIOWrapper(raw, encoding="utf-8-sig", newline="") as stream:
            reader = csv.reader(stream, delimiter=";", strict=True)
            require(tuple(next(reader)) == COLUMNS, "RENAVAM fields")
            results = aggregate(reader, data["places"], source)
    return encode({"version": 1, "month": meta["month"], "source": source["sha256"], "profiles": results})


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("archive", type=Path)
    parser.add_argument("--edition", type=Path, default=DATA)
    parser.add_argument("--output", type=Path, required=True)
    args = parser.parse_args()
    current = read(args.edition)
    replace(args.output, prepare(args.archive, current, current["metadata"]))
