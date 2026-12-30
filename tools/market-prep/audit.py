"""Offline cross-check of official XLSX totals, a reviewed edition and its rendered pages."""

import argparse
import csv
import html
import io
import json
import re
from pathlib import Path

import fleet

import release

SUMMARY = re.compile(
    r"<dt>veículos registrados</dt>\s*<dd>([^<]+)<small>([^<]+)</small>"
)
ROWS = re.compile(
    r'<th scope="row">(?:<span class="market-rank">[0-9]+\.</span> )?([^<]*)</th>\s*'
    r'<td data-label="Veículos(?: registrados)?">([^<]+)</td>'
)


def source_totals(rows, kind):
    """Use TOTAL directly, independently of the importer's type sums and history cache."""
    rows = iter(rows)
    header = next(row for row in rows if "TOTAL" in row)
    column = header.index("TOTAL")
    result = {}
    for row in rows:
        if row == header:
            continue
        if kind == "city":
            code = fleet.resolve(
                row[header.index("UF")], row[header.index("MUNICIPIO")]
            )
            if not code:
                continue  # Residual included once in the published UF and Brazil totals.
        else:
            if any(cell.startswith("Tabela 2") for cell in row):
                break
            name = row[header.index("Grandes Regiões e\nUnidades da Federação")].strip()
            if fleet.fold(name) in fleet.REGIONS:
                continue
            code = "BR" if name == "Brasil" else fleet.state_code(name)
        release.require(code not in result, f"duplicate source key {code}")
        result[code] = int(row[column])
    return result


def month_label(key):
    month = fleet.MONTHS[int(key[5:]) - 1].lower().replace("marco", "março")
    return f"{month} de {key[:4]}"


def number(value):
    return "Sem dados" if value is None else f"{value:,}".replace(",", ".")


def compare_page(page, place):
    summary = SUMMARY.findall(page)
    release.require(
        summary == [(number(place["total"]), month_label(place["month"]))],
        f"headline differs for {place['id']}",
    )
    expected = [
        (month_label(key), number(n)) for key, n in sorted(place["history"].items())
    ]
    for rows in (place["types"], place["brands"]["top"], place["models"]["top"]):
        expected.extend((row["name"], number(row["count"])) for row in rows)
    actual = [(html.unescape(label), value) for label, value in ROWS.findall(page)]
    release.require(actual == expected, f"table differs for {place['id']}")
    return int(summary[0][0].replace(".", ""))


def audit(edition, cache, dist):
    places = edition["places"]
    metadata = edition["metadata"]
    totals = {}
    for source in metadata["sources"]:
        if source["kind"] not in ("city", "state"):
            continue
        raw = fleet.cached(cache, source["sha256"], ".xlsx")
        values = source_totals(fleet.sheet_rows(raw), source["kind"])
        period = totals.setdefault(source["month"], {})
        release.require(
            period.keys().isdisjoint(values), "duplicate month and geography"
        )
        period.update(values)

    index = json.loads((dist / "mercado/routes.json").read_bytes())
    routes = index["routes"]
    release.require(
        index["version"] == 1 and routes.keys() == places.keys(),
        "incomplete route index",
    )
    release.require(len(set(routes.values())) == len(places), "shared target")
    report = io.StringIO()
    writer = csv.writer(report)
    writer.writerow(
        ["month", "id", "name", "uf", "source", "published", "difference", "route"]
    )
    for key, place in places.items():
        route = routes[key]
        release.require(
            re.fullmatch(r"/mercado/(?:[a-z]{2}/(?:[a-z0-9-]+/)?)?", route),
            "invalid route",
        )
        for month, value in place["history"].items():
            release.require(
                value == totals.get(month, {}).get(key),
                f"history differs for {month} {key}",
            )
        page = (dist / route[1:] / "index.html").read_text(encoding="utf-8")
        observed = compare_page(page, place)
        original = totals[metadata["month"]][key]
        release.require(observed == original, f"published total differs for {key}")
        writer.writerow(
            [
                metadata["month"],
                key,
                place["name"],
                place["uf"],
                original,
                observed,
                observed - original,
                route,
            ]
        )
    return report.getvalue().encode("utf-8")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--cache", type=Path, required=True)
    parser.add_argument("--edition", type=Path, default=release.DATA)
    parser.add_argument("--dist", type=Path, default=Path("landing/dist"))
    parser.add_argument("--report", type=Path, required=True)
    args = parser.parse_args()
    edition = release.read(args.edition)
    data = audit(edition, args.cache, args.dist)
    release.replace(args.report, data)
    print(
        f"Verified {len(edition['places'])} pages against the source workbooks and edition"
    )


if __name__ == "__main__":
    main()
