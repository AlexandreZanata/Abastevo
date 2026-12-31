"""Check a generated package against the edition without the renderer.

Reads the edition again with Python, recomputes every figure with exact
fractions and compares it with the CSV files, the HTML tables and the PDF text.
Prints the number of comparisons and exits with an error on any difference.
"""

import csv
import gzip
import hashlib
import io
import json
import re
import subprocess
import sys
from decimal import ROUND_HALF_UP, Decimal, localcontext
from fractions import Fraction
from html.parser import HTMLParser
from pathlib import Path

EDITION = (
    Path(__file__).resolve().parents[3]
    / "backend/internal/modules/market/snapshot/data"
)
MONTHS = [
    "Janeiro",
    "Fevereiro",
    "Março",
    "Abril",
    "Maio",
    "Junho",
    "Julho",
    "Agosto",
    "Setembro",
    "Outubro",
    "Novembro",
    "Dezembro",
]
SHORT = [name[:3].lower() for name in MONTHS]
SECTIONS = {
    "resumo": 2,
    "evolucao": 1,
    "tipos": 1,
    "variacao-tipos": 1,
    "marcas": 1,
    "modelos": None,
}


class Page(HTMLParser):
    """Cells of each table and the whole printed text, by section id."""

    VOID = frozenset(("br", "col", "img", "link", "meta", "wbr"))
    # Tags and classes that never reach the sheet.
    HIDDEN = frozenset(("head", "title", "skip", "jump", "files", "hint"))

    def __init__(self, source):
        super().__init__()
        self.sections, self.section, self.cell = {}, None, None
        self.open, self.flow = [], []
        self.feed(source)

    def handle_starttag(self, tag, attrs):
        attrs = dict(attrs)
        if tag not in self.VOID:
            self.open.append({tag, *(attrs.get("class") or "").split()})
        if tag == "section":
            self.section = attrs["id"]
            self.sections[self.section] = []
        elif tag == "table":
            self.sections[self.section].append([])
        elif tag == "tr":
            self.sections[self.section][-1].append([])
        elif tag in ("td", "th"):
            self.cell = []
        elif self.cell is not None and tag != "wbr":
            self.cell.append(" ")

    def handle_endtag(self, tag):
        self.open.pop()
        if tag in ("td", "th"):
            row = self.sections[self.section][-1][-1]
            row.append(" ".join("".join(self.cell).split()))
            self.cell = None

    def handle_data(self, data):
        if self.cell is not None:
            self.cell.append(data)
        names = set().union(*self.open)
        if data.strip() and not names & self.HIDDEN:
            # The white halo of a count in a chart is a first copy of its text.
            text = squeezed(data) * (2 if "end" in names else 1)
            self.flow.append((self.section, "caption" in names, text))

    def text(self, section, captions=False):
        return "".join(
            text
            for at, caption, text in self.flow
            if at == section and caption >= captions
        )


class Check:
    def __init__(self):
        self.count = 0

    def same(self, actual, expected, where):
        self.count += 1
        if actual != expected:
            raise SystemExit(f"{where}: found {actual!r}, expected {expected!r}")


def squeezed(text):
    return "".join(text.split())


def month_name(month):
    return f"{MONTHS[int(month[5:]) - 1].lower()} de {month[:4]}"


def rounded(value, digits):
    with localcontext() as context:
        context.prec = 60
        exact = Decimal(value.numerator) / Decimal(value.denominator)
        return exact.quantize(Decimal(1).scaleb(-digits), ROUND_HALF_UP)


def number(value):
    return f"{value:,}".replace(",", ".")


def signed(value):
    return ("+" if value > 0 else "−" if value < 0 else "") + number(abs(value))


def rate(part, whole, sign=False):
    if not whole:
        return "base 0"
    if not part:
        return "0%"
    if part == whole and not sign:
        return "100%"
    mark = "−" if part < 0 else "+" if sign else ""
    size = rounded(Fraction(abs(part) * 100, whole), 2)
    if not size:
        return mark + "<0,01%"
    whole_part, decimals = str(size).split(".")
    return f"{mark}{number(int(whole_part))},{decimals}%"


def plain(part, whole):
    if not whole:
        return ""
    return f"{rounded(Fraction(part * 100, whole), 6):f}".replace(".", ",")


def edition(directory=EDITION):
    manifest = json.loads((directory / "manifest.json").read_bytes())
    packed = (directory / (manifest["sha256"] + ".json.gz")).read_bytes()
    if hashlib.sha256(packed).hexdigest() != manifest["sha256"]:
        raise SystemExit("edition digest mismatch")
    return manifest, json.loads(gzip.decompress(packed))["places"]


def year_before(month):
    return f"{int(month[:4]) - 1}{month[4:]}"


def spreadsheets(package, cities, month, check):
    def rows(name):
        raw = (package / "planilhas" / name).read_bytes()
        check.same(raw[:3], b"\xef\xbb\xbf", f"{name} BOM")
        text = raw[3:].decode("utf-8")
        check.same(text.count("\n"), text.count("\r\n"), f"{name} line ends")
        return list(csv.DictReader(io.StringIO(text, newline=""), delimiter=";"))

    base_month = year_before(month)
    summary = rows("resumo.csv")
    check.same([r["codigo_ibge"] for r in summary], [c["id"] for c in cities], "codes")
    for row, city in zip(summary, cities):
        base = city["history"][base_month]
        check.same(
            [
                row[k]
                for k in (
                    "competencia",
                    "municipio",
                    "uf",
                    "frota_com_placa",
                    "mes_base",
                    "frota_base",
                    "variacao_12m",
                    "variacao_12m_pct",
                    "situacao_variacao",
                    "base_renavam",
                    "fonte_frota",
                    "fonte_renavam",
                )
            ],
            [
                month,
                city["name"],
                city["uf"],
                str(city["total"]),
                base_month,
                str(base),
                str(city["total"] - base),
                plain(city["total"] - base, base),
                "calculada",
                str(city["modelTotal"]),
                city["source"],
                city["modelSource"],
            ],
            f"resumo.csv {city['name']}",
        )
    check.same(
        [
            (r["codigo_ibge"], r["mes"], r["frota_com_placa"])
            for r in rows("evolucao.csv")
        ],
        [(c["id"], m, str(n)) for c in cities for m, n in sorted(c["history"].items())],
        "evolucao.csv",
    )
    kinds = iter(rows("tipos.csv"))
    for city in cities:
        for item in city["types"]:
            row, prior = next(kinds), item["previous"]
            delta = item["count"] - prior
            check.same(
                [
                    row[k]
                    for k in (
                        "codigo_ibge",
                        "tipo",
                        "veiculos",
                        "frota_com_placa",
                        "participacao_pct",
                        "veiculos_base",
                        "variacao_12m",
                        "variacao_12m_pct",
                        "situacao_variacao",
                    )
                ],
                [
                    city["id"],
                    item["name"],
                    str(item["count"]),
                    str(city["total"]),
                    plain(item["count"], city["total"]),
                    str(prior),
                    str(delta),
                    plain(delta, prior),
                    "calculada" if prior else "base_zero",
                ],
                f"tipos.csv {city['name']} {item['name']}",
            )
    check.same(next(kinds, None), None, "tipos.csv extra row")
    for name, field, column in (
        ("marcas.csv", "brands", "marca"),
        ("modelos.csv", "models", "modelo"),
    ):
        found = iter(rows(name))
        for city in cities:
            ranking, total = city[field], city["modelTotal"]
            expected = [("ranking", i["name"], i["count"]) for i in ranking["top"]]
            expected += [
                ("outros", "", ranking["other"]),
                ("nao_identificado", "", ranking["unknown"]),
            ]
            check.same(sum(n for _, _, n in expected), total, f"{name} denominator")
            for group, label, value in expected:
                row = next(found)
                check.same(
                    [
                        row["codigo_ibge"],
                        row["grupo"],
                        row[column],
                        row["veiculos_renavam"],
                        row["base_renavam"],
                        row["participacao_renavam_pct"],
                    ],
                    [
                        city["id"],
                        group,
                        label,
                        str(value),
                        str(total),
                        plain(value, total),
                    ],
                    f"{name} {city['name']} {label or group}",
                )
        check.same(next(found, None), None, f"{name} extra row")


def expected_tables(cities, month):
    """The same cells the tables must show, by row label."""
    base_month = year_before(month)
    tables = {section: {} for section in SECTIONS}
    for city in cities:
        base = city["history"][base_month]
        delta = city["total"] - base
        tables["resumo"][f"{city['name']} {city['uf']} · IBGE {city['id']}"] = [
            number(city["total"]),
            number(base),
            signed(delta),
            rate(delta, base, True),
        ]

        def leader(items, whole, word, other=0):
            best = max(item["count"] for item in items)
            names = [item["name"] for item in items if item["count"] == best]
            more = "Mais de " if len(names) == len(items) and other else ""
            text = names[0] if len(names) == 1 else f"{more}{len(names)} {word}"
            return text + ", " + rate(best, whole)

        tables["resumo"][f"{city['name']} ({city['uf']})"] = [
            leader(city["types"], city["total"], "empatados"),
            leader(
                city["brands"]["top"],
                city["modelTotal"],
                "empatadas",
                city["brands"]["other"],
            ),
            leader(
                city["models"]["top"],
                city["modelTotal"],
                "empatados",
                city["models"]["other"],
            ),
        ]
    for key in sorted(cities[0]["history"]):
        tables["evolucao"][month_name(key).capitalize()] = [
            number(c["history"][key]) for c in cities
        ]
    kinds = [{t["name"]: t for t in c["types"]} for c in cities]
    for name in kinds[0]:
        now, change = [], []
        for city, local in zip(cities, kinds):
            item = local[name]
            delta = item["count"] - item["previous"]
            now += [number(item["count"]), rate(item["count"], city["total"])]
            change += [signed(delta), rate(delta, item["previous"], True)]
        tables["tipos"][name], tables["variacao-tipos"][name] = now, change
    tables["tipos"]["Frota com placa"] = [
        cell for c in cities for cell in (number(c["total"]), "100%")
    ]
    tops = [{t["name"]: t["count"] for t in c["brands"]["top"]} for c in cities]
    for name in {name for top in tops for name in top}:
        cells = []
        for city, top in zip(cities, tops):
            cells += (
                [number(top[name]), rate(top[name], city["modelTotal"])]
                if name in top
                else ["fora das 10"]
            )
        tables["marcas"][name] = cells
    for label, read in (
        ("Outras marcas", lambda c: c["brands"]["other"]),
        ("Não identificadas", lambda c: c["brands"]["unknown"]),
        ("Total no RENAVAM", lambda c: c["modelTotal"]),
    ):
        tables["marcas"][label] = [
            cell
            for c in cities
            for cell in (number(read(c)), rate(read(c), c["modelTotal"]))
        ]
    return tables


def highlights(cities, month):
    base_month = year_before(month)
    base = {c["id"]: c["history"][base_month] for c in cities}

    def best(score):
        top = max(score(c) for c in cities)
        found = [f"{c['name']} ({c['uf']})" for c in cities if score(c) == top]
        return found, top

    fleet = best(lambda c: c["total"])
    change = best(lambda c: c["total"] - base[c["id"]])
    growth = best(lambda c: Fraction(c["total"] - base[c["id"]], base[c["id"]]))
    share = rate(growth[1].numerator, growth[1].denominator, True)
    return [
        (fleet[0], number(fleet[1])),
        (change[0], signed(change[1])),
        (growth[0], share),
    ]


def reasons(cities, month):
    """The notes below each highlight, for one winner that grew."""
    base_month = year_before(month)
    place = lambda c: f"{c['name']} ({c['uf']})"
    delta = lambda c: c["total"] - c["history"][base_month]
    ratio = lambda c: Fraction(delta(c), c["history"][base_month])
    first, second = sorted(cities, key=lambda c: -c["total"])[:2]
    most, fastest = max(cities, key=delta), max(cities, key=ratio)
    for score in (lambda c: c["total"], delta, ratio):
        ranked = sorted(map(score, cities))
        if ranked[-1] == ranked[-2] or ranked[-1] <= 0:
            raise SystemExit("verify.py only knows notes for one winner that grew")

    def falls(score, text):
        fell = sorted((c for c in cities if delta(c) < 0), key=score, reverse=True)
        if len(fell) > 2:
            return [
                f"Queda em {len(fell)} das {len(cities)} cidades, com valores na tabela."
            ]
        named = " e ".join(f"{place(c)}, {text(c)}" for c in fell)
        return [f"Queda em {named}."] if fell else []

    change = [f"De {number(most['history'][base_month])} para {number(most['total'])}."]
    change += falls(delta, lambda c: signed(delta(c)))
    worst = min(cities, key=delta)
    if -delta(worst) > delta(most):
        change.append(
            f"A maior mudança em número de veículos foi a queda de {place(worst)}."
        )
    return [
        [f"{number(first['total'] - second['total'])} a mais que {place(second)}."],
        change,
        [
            f"Base de {number(fastest['history'][base_month])} veículos em {month_name(base_month)}.",
            *falls(
                ratio, lambda c: rate(delta(c), c["history"][base_month], sign=True)
            ),
        ],
    ]


def charts(page, cities, check):
    """Read each drawn point back through the printed axis."""
    drawings = re.findall(r"<svg viewBox.*?</svg>", page, re.DOTALL)
    check.same(len(drawings), len(cities), "charts")
    for svg, city in zip(drawings, cities):
        axis = [
            (float(y), float(text.replace("−", "-").replace(",", ".")))
            for y, text in re.findall(
                r'd="M44 ([\d.]+)H312"/><text[^>]*>([^<]*)%</text>', svg
            )
        ]
        (y1, v1), (y2, v2) = axis[0], axis[-1]
        unit = (v2 - v1) / (y2 - y1)
        check.same(unit < 0, True, f"chart {city['name']} grows upwards")
        points = re.findall(
            r'<circle [^>]*cx="([\d.]+)" cy="([\d.]+)" [^>]*><title>(\w+)/(\d\d): ([\d.]+) ',
            svg,
        )
        months = sorted(city["history"])
        counts = [city["history"][m] for m in months]
        check.same(
            [(f"20{y}-{SHORT.index(m) + 1:02d}", n) for _, _, m, y, n in points],
            [(m, number(n)) for m, n in zip(months, counts)],
            f"chart months {city['name']}",
        )
        for (_, y, *_), count in zip(points, counts):
            drawn = v1 + (float(y) - y1) * unit
            exact = (count / counts[0] - 1) * 100
            check.same(
                abs(drawn - exact) <= 0.11 * abs(unit), True, f"chart {city['name']}"
            )
        line = re.search(r'class="line" d="([^"]*)"', svg)[1]
        check.same(
            re.findall(r"[ML]([\d.]+) ([\d.]+)", line),
            [(x, y) for x, y, *_ in points],
            f"chart line {city['name']}",
        )
        check.same(
            re.findall(r'class="end"[^>]*>([^<]*)<', svg),
            [number(counts[0]), number(counts[-1])],
            f"chart ends {city['name']}",
        )


def labels(page, source, parser, cities, check):
    """Whose numbers these are: the cities, the months and the sources."""
    month = source["month"]
    now, before = month_name(month), month_name(year_before(month))
    places = [f"{c['name']} ({c['uf']})" for c in cities]
    for section, first in (
        ("evolucao", "Mês"),
        ("tipos", "Tipo"),
        ("variacao-tipos", "Tipo"),
        ("marcas", "Marca"),
    ):
        check.same(
            parser.sections[section][0][0],
            [first, *(f"{c['name']} {c['uf']}" for c in cities)],
            f"cities of {section}",
        )
    check.same(re.findall("<figcaption>(.*?)<", page), places, "cities of the charts")
    check.same(
        parser.text("modelos", captions=True),
        squeezed("".join(places)),
        "cities of modelos",
    )
    year, number_of_month, day = source["reviewed"].split("-")
    for section, wanted in (
        ("resumo", f"{', '.join(places[:-1])} e {places[-1]}"),
        ("resumo", f"Veículos registrados com placa em {now}"),
        ("resumo", f"A variação compara {now} com {before}."),
        ("evolucao", f"Quantidade de veículos de {before} a {now}"),
        ("tipos", f"{now.capitalize()}. As barras"),
        ("variacao-tipos", f"Compara {now} com {before},"),
        ("marcas", f"{now.capitalize()}. As barras"),
        ("modelos", f"de cada cidade em {now},"),
        ("metodo", f"competência de {now}."),
        ("metodo", f"subtrai a contagem de {before} da contagem de {now}."),
        ("metodo", f"revisada em {day}/{number_of_month}/{year}."),
        ("metodo", f"Identificação da edição: {source['sha256']}"),
        *(("metodo", c[key]) for c in cities for key in ("source", "modelSource")),
    ):
        found = squeezed(wanted) in parser.text(section)
        check.same(found, True, f"text of {section}: {wanted}")


def document(package, cities, source, check):
    month = source["month"]
    page = (package / "relatorio.html").read_text(encoding="utf-8")
    parser = Page(page)
    labels(page, source, parser, cities, check)
    for section, wanted in expected_tables(cities, month).items():
        if section == "modelos":
            continue
        tables = parser.sections[section]
        check.same(len(tables), SECTIONS[section], f"{section} tables")
        body = [r for table in tables for r in table]
        # Header rows never repeat a data label, so a row is found by its label.
        found = {row[0]: row[1:] for row in body if row[0] in wanted}
        check.same(set(found), set(wanted), f"{section} rows")
        for label, cells in wanted.items():
            check.same(found[label], cells, f"{section} {label}")
    check.same(len(parser.sections["modelos"]), len(cities), "model tables")
    for city, table in zip(cities, parser.sections["modelos"]):
        total, top = city["modelTotal"], city["models"]["top"]
        counts = [item["count"] for item in top]
        check.same(
            table[1:],
            [
                [
                    str(counts.index(item["count"]) + 1),
                    item["name"],
                    number(item["count"]),
                    rate(item["count"], total),
                ]
                for item in top
            ]
            + [
                [label, number(value), rate(value, total)]
                for label, value in (
                    ("Outros modelos", city["models"]["other"]),
                    ("Não identificados", city["models"]["unknown"]),
                    ("Total no RENAVAM", total),
                )
            ],
            f"modelos {city['name']}",
        )
    cards = re.findall(
        r'<p class="city">(.*?)</p>\s*<p class="value">(.*?)<small>.*?</p>(.*?)</div>',
        page,
        re.DOTALL,
    )
    check.same(
        [
            (
                re.split(r", | e (?=[^()]*\()", names),
                value,
                re.findall(r'<p class="why">(.*?)</p>', notes),
            )
            for names, value, notes in cards
        ],
        [
            (*main, notes)
            for main, notes in zip(highlights(cities, month), reasons(cities, month))
        ],
        "highlights",
    )
    charts(page, cities, check)
    return parser


def printed(package, parser, month, check):
    """The PDF holds every text of the preview, in its order, and nothing else."""

    def read(mode):
        return subprocess.run(
            ["pdftotext", mode, package / "relatorio.pdf", "-"],
            check=True,
            capture_output=True,
            text=True,
            timeout=60,
        ).stdout

    sheets = [squeezed(sheet) for sheet in read("-raw").split("\f")[:-1]]
    header = f"Abastevo Mercado · Comparação de frotas · {month_name(month)}"
    footer = (
        f"Fonte: Senatran / Ministério dos Transportes. Dados de {month_name(month)}."
    )
    for i, sheet in enumerate(sheets):
        number_of_page = f"Página {i + 1} de {len(sheets)}"
        around = squeezed((header if i else "") + number_of_page + footer)
        check.same(sheet[: len(around)], around, f"PDF page {i + 1} margins")
        sheets[i] = sheet[len(around) :]
    # Chromium writes the captions of a page after all of its other text.
    at, captions = 0, ""
    for section, caption, text in parser.flow:
        if caption:
            captions += text
            continue
        if captions.startswith(sheets[at]) and at + 1 < len(sheets):
            captions = captions[len(sheets[at]) :]
            at += 1
        check.same(sheets[at][: len(text)], text, f"PDF page {at + 1}, {section}")
        sheets[at] = sheets[at][len(text) :]
    check.same(sheets[at:], [captions], "PDF captions and end")
    # Every row keeps its label, order and values on one printed line.
    lines = {" ".join(line.split()) for line in read("-layout").splitlines()}
    for section, tables in parser.sections.items():
        for row in (row for table in tables for row in table):
            if not re.search(r"\d", row[-1]):
                continue
            # The state and the code of a city sit below its name.
            name, below = re.fullmatch(r"(.*?)( \w\w · IBGE \d{7})?", row[0]).groups()
            for wanted in (
                " ".join([name, *row[1:]]),
                *([below.strip()] if below else ()),
            ):
                check.same(
                    any(wanted in line for line in lines),
                    True,
                    f"PDF line {section} {wanted}",
                )


def manifest(package, check):
    record = json.loads((package / "manifesto.json").read_text(encoding="utf-8"))
    files = {
        p.relative_to(package).as_posix() for p in package.rglob("*") if p.is_file()
    }
    listed = {item["caminho"]: item for item in record["arquivos"]}
    check.same(set(listed) | {"manifesto.json"}, files, "manifest coverage")
    for name, item in listed.items():
        content = (package / name).read_bytes()
        check.same(
            [item["bytes"], item["sha256"]],
            [len(content), hashlib.sha256(content).hexdigest()],
            f"manifest {name}",
        )
    return record


def verify(root):
    source, places = edition()
    check = Check()
    manifest(root, check)
    packages = sorted(p for p in root.iterdir() if p.is_dir())
    for package in packages:
        before = check.count
        record = manifest(package, check)
        cities = [places[c["codigo_ibge"]] for c in record["municipios"]]
        check.same(
            [(c["municipio"], c["uf"]) for c in record["municipios"]],
            [(c["name"], c["uf"]) for c in cities],
            "manifest cities",
        )
        check.same(record["competencia"], source["month"], "competence")
        check.same(record["edicao"]["sha256"], source["sha256"], "edition")
        spreadsheets(package, cities, source["month"], check)
        parser = document(package, cities, source, check)
        printed(package, parser, source["month"], check)
        print(f"{package.name}: {check.count - before} comparisons, no difference")
    return check.count


if __name__ == "__main__":
    if len(sys.argv) != 2:
        raise SystemExit("usage: verify.py PACKAGE_DIRECTORY")
    print(f"total: {verify(Path(sys.argv[1]).resolve())} comparisons")
