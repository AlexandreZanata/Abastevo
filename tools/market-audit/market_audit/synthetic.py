"""Small invented fleets in the official layouts, for tests and the format matrix.

No figure here comes from Senatran. One or two municipalities per UF are enough
for the reader's own reconciliation. Editions are assembled by the existing
importer, so that the audit is tested on the layout that is really published.
"""

import hashlib
import io
import json
import sys
import zipfile
from functools import cache
from pathlib import Path
from unittest.mock import patch
from xml.sax.saxutils import escape

ROOT = Path(__file__).resolve().parents[3]
PREP = ROOT / "tools/market-prep"
IBGE = ROOT / "backend/internal/platform/municipalities/ibge-municipalities.json"

MONTHS = [
    "JANEIRO",
    "FEVEREIRO",
    "MARÇO",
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
    "Norte": "AC AP AM PA RO RR TO",
    "Nordeste": "AL BA CE MA PB PE PI RN SE",
    "Sudeste": "ES MG RJ SP",
    "Sul": "PR RS SC",
    "Centro-Oeste": "DF GO MT MS",
}
CITY_TYPES = [
    "AUTOMOVEL",
    "BONDE",
    "CAMINHAO",
    "CAMINHAO TRATOR",
    "CAMINHONETE",
    "CAMIONETA",
    "CHASSI PLATAF",
    "CICLOMOTOR",
    "MICRO-ONIBUS",
    "MOTOCICLETA",
    "MOTONETA",
    "ONIBUS",
    "QUADRICICLO",
    "REBOQUE",
    "SEMI-REBOQUE",
    "SIDE-CAR",
    "OUTROS",
    "TRATOR ESTEI",
    "TRATOR RODAS",
    "TRICICLO",
    "UTILITARIO",
]
STATE_TYPES = [
    "AUTOMÓVEL",
    "BONDE",
    "CAMINHÃO",
    "CAMINHÃO TRATOR",
    "CAMINHONETE",
    "CAMIONETA",
    "CHASSI PLATAFORMA",
    "CICLOMOTOR",
    "MICROÔNIBUS",
    "MOTOCICLETA",
    "MOTONETA",
    "ÔNIBUS",
    "QUADRICICLO",
    "REBOQUE",
    "SEMI-REBOQUE",
    "SIDE-CAR",
    "OUTROS",
    "TRATOR ESTEIRA",
    "TRATOR RODAS",
    "TRICICLO",
    "UTILITÁRIO",
]
MODEL_HEADER = "UF;Município;Marca Modelo;Ano Fabricação Veículo CRV;Qtd. Veículos"
UNPLACED = "MUNICIPIO NAO INFORMADO"
UNKNOWN = "Sem Informação"
GOV = "https://www.gov.br/transportes/pt-br/assuntos/transito/conteudo-Senatran/"
CKAN = (
    "https://dados.transportes.gov.br/dataset/"
    "12686da0-3d71-4499-b432-d270f785c907/resource/"
)


def importer(name):
    """The existing importer, used only to assemble fixtures and to test admission."""
    if str(PREP) not in sys.path:
        sys.path.insert(0, str(PREP))
    return __import__(name)


@cache
def catalog():
    return json.loads(IBGE.read_text(encoding="utf-8"))


def assembled(fleet, models, reviewed):
    """An edition of the importer, for a country that has only these places.

    The importer asks for the whole IBGE table and these samples are small. The
    case `manual-path-without-coverage` keeps the real table.
    """
    table = {c: catalog()[c] for c in fleet["places"] if c in catalog()}
    with patch.object(importer("geography"), "CITIES", table):
        return importer("release").assemble(fleet, models, reviewed)


@cache
def state_names():
    return json.loads((PREP / "reference.json").read_bytes())["states"]


@cache
def sample_codes():
    """The first code of each UF, then two more places of Mato Grosso."""
    first = {}
    for code, city in sorted(catalog().items()):
        first.setdefault(city["u"], code)
    return (*sorted(first.values()), "5107909", "5107925")


def shift(month, offset):
    n = int(month[:4]) * 12 + int(month[5:]) - 1 + offset
    return f"{n // 12:04d}-{n % 12 + 1:02d}"


def window(month, size=13):
    return [shift(month, i) for i in range(1 - size, 1)]


def period_name(month):
    return MONTHS[int(month[5:]) - 1]


def plain(text):
    return text.replace("Ç", "C")


class Raw(str):
    """A numeric cell written with exactly this text."""


def column_name(index):
    name = ""
    index += 1
    while index:
        index, rest = divmod(index - 1, 26)
        name = chr(65 + rest) + name
    return name


def archive(members):
    target = io.BytesIO()
    with zipfile.ZipFile(target, "w", zipfile.ZIP_DEFLATED) as book:
        for name, body in members:
            info = zipfile.ZipInfo(name, (2026, 1, 1, 0, 0, 0))
            info.compress_type = zipfile.ZIP_DEFLATED
            book.writestr(info, body)
    return target.getvalue()


def workbook(rows, tab="Plan1", *, sheet="xl/worksheets/sheet1.xml"):
    """One worksheet with shared strings, as in the official files."""
    strings, ids, lines = [], {}, []
    for number, row in enumerate(rows, 1):
        cells = []
        for index, value in enumerate(row):
            if value is None:
                continue
            where = f"{column_name(index)}{number}"
            if isinstance(value, (int, Raw)):
                cells.append(f'<c r="{where}"><v>{value}</v></c>')
            else:
                if value not in ids:
                    ids[value] = len(strings)
                    strings.append(value)
                cells.append(f'<c r="{where}" t="s"><v>{ids[value]}</v></c>')
        lines.append(f'<row r="{number}">{"".join(cells)}</row>')
    main = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
    rel = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
    package = "http://schemas.openxmlformats.org/package/2006/"
    head = '<?xml version="1.0" encoding="UTF-8" standalone="yes"?>\n'
    members = [
        (
            "[Content_Types].xml",
            (
                f'{head}<Types xmlns="{package}content-types">'
                '<Default Extension="xml" ContentType="application/xml"/></Types>'
            ),
        ),
        (
            "xl/workbook.xml",
            (
                f'{head}<workbook xmlns="{main}" xmlns:r="{rel}"><sheets>'
                f'<sheet name="{escape(tab)}" sheetId="1" r:id="rId1"/></sheets></workbook>'
            ),
        ),
        (
            "xl/_rels/workbook.xml.rels",
            (
                f'{head}<Relationships xmlns="{package}relationships">'
                f'<Relationship Id="rId1" Type="{rel}/worksheet" '
                'Target="worksheets/sheet1.xml"/></Relationships>'
            ),
        ),
        (
            sheet,
            (
                f'{head}<worksheet xmlns="{main}"><sheetData>{"".join(lines)}'
                "</sheetData></worksheet>"
            ),
        ),
        (
            "xl/sharedStrings.xml",
            f'{head}<sst xmlns="{main}">'
            + "".join(f"<si><t>{escape(s)}</t></si>" for s in strings)
            + "</sst>",
        ),
    ]
    return archive(members)


class World:
    """Counts for every sample place, 21 types each, with a steady growth."""

    def __init__(self, codes=None, residual=4):
        self.codes = tuple(codes or sample_codes())
        self.residual = residual
        self.changes = {}
        self.names = {}

    def revise(self, month, code, kind, count):
        self.changes[month, code, kind] = count

    def counts(self, month, code):
        age = int(month[:4]) * 12 + int(month[5:])
        seed = self.codes.index(code) + 3
        values = [
            0 if i == 1 else (seed * (i + 7)) % 23 + (age + i) % 50 for i in range(21)
        ]
        for i in range(21):
            values[i] = self.changes.get((month, code, i), values[i])
        return values

    def unplaced(self):
        return [self.residual] + [0] * 20

    def label(self, code):
        return self.names.get(code) or catalog()[code]["n"]

    def city_rows(self, month, *, title=None, repeat=1):
        rows = [[self.label(c), c, self.counts(month, c)] for c in self.codes]
        lines = [[catalog()[c]["u"], n, sum(v), *v] for n, c, v in rows]
        if self.residual:
            lines.append(["SP", UNPLACED, self.residual, *self.unplaced()])
        total = sum(line[2] for line in lines)
        header = ["UF", "MUNICIPIO", "TOTAL", *CITY_TYPES]
        title = title or (
            "Frota de veículos, por tipo e com placa, segundo os Municípios da "
            f"Federação - {period_name(month)}/{month[:4]}"
        )
        return [[title], [None, None, total], *([header] * (1 + repeat)), *lines]

    def state_counts(self, month):
        sums = {uf: [0] * 21 for uf in state_names()}
        for code in self.codes:
            line = sums[catalog()[code]["u"]]
            for i, n in enumerate(self.counts(month, code)):
                line[i] += n
        for i, n in enumerate(self.unplaced()):
            sums["SP"][i] += n
        return sums

    def state_rows(self, month, *, title=None):
        sums = self.state_counts(month)
        when = f"{period_name(month)[:3]}/{month[:4]}"
        title = title or (
            "Frota de veículos, por tipo e com placa, segundo as Grandes Regiões e "
            f"Unidades da Federação - {when}"
        )

        def line(name, counts):
            return [name, sum(counts), *counts]

        def total(states):
            return [sum(column) for column in zip(*(sums[uf] for uf in states))]

        brazil = total(sums)
        rows = [
            [title],
            [
                "Grandes Regiões e\nUnidades da Federação",
                "TOTAL",
                *STATE_TYPES,
            ],
            line("Brasil", brazil),
        ]
        for region, members in REGIONS.items():
            states = members.split()
            rows.append(line(region, total(states)))
            rows.extend(line(state_names()[uf], sums[uf]) for uf in states)
        whole = sum(brazil)
        rows += [
            ["Tabela 2 - Percentagem de veículos, por tipo segundo o Brasil - " + when],
            ["Brasil %", "TOTAL", *STATE_TYPES],
            [None, whole, *brazil],
            [None, "100%", *(Raw(repr(n / whole)) for n in brazil)],
            ["Fonte: tabela sintética do teste"],
        ]
        return rows

    # RENAVAM has its own universe: a few vehicles fewer than the plated fleet.
    def renavam(self, month, code):
        total = sum(self.counts(month, code)) - 5
        if total < 20:
            return [("VW/GOL 1.0", "2010", max(total, 0))]
        parts = [
            ("VW/GOL 1.0", "2010", total // 3),
            ("VW/GOL 1.0", "2011", total // 6),
            ("HONDA/BIZ 110I", "2012", total // 5),
            ("REB/ARTESANAL", "1999", 7),
            (UNKNOWN, UNKNOWN, 3),
        ]
        rest = total - sum(n for *_, n in parts)
        return [*parts, ("I/TOYOTA PRIUS 1.8", "2015", rest)]

    def model_rows(self, month):
        for code in self.codes:
            uf = state_names()[catalog()[code]["u"]].upper()
            for model, year, n in self.renavam(month, code):
                yield [uf, self.label(code), model, year, f" {n}.0"]
        yield [UNKNOWN, UNKNOWN, "VW/GOL 1.0", "2010", " 11.0"]
        yield ["Não se Aplica", "Não se Aplica", "FORD/KA", "2009", " 1.0"]

    def model_text(self, month, *, header=MODEL_HEADER):
        lines = [header, *(";".join(row) for row in self.model_rows(month))]
        return ("\r\n".join(lines) + "\r\n").encode()

    def fuel_rows(self, month):
        rows = [["UF", "Município", "Combustível Veículo", "Qtd. Veículos"]]
        for code in self.codes:
            uf = state_names()[catalog()[code]["u"]].upper()
            total = sum(n for *_, n in self.renavam(month, code))
            diesel = min(total, 9)
            rows.append([uf, self.label(code), "GASOLINA", total - diesel])
            rows.append([uf, self.label(code), "DIESEL", diesel])
        rows.append([UNKNOWN, UNKNOWN, "GASOLINA", 11])
        rows.append(["Não se Aplica", "Não se Aplica", "GASOLINA", 1])
        return rows


def model_member(month):
    return (
        "I_Frota_por_UF_Municipio_Marca_e_Modelo_Ano_"
        f"{plain(period_name(month)).title()}_{month[:4]}.TXT"
    )


def address(kind, month):
    when = f"{plain(period_name(month)).lower()}_{month[:4]}"
    if kind == "models":
        ident = f"00000000-0000-4000-8000-{int(month.replace('-', '')):012d}"
        stem = f"i_frota_por_uf_municipio_marca_e_modelo_ano_{when}.zip"
        return ident, f"{CKAN}{ident}/download/{stem}"
    stem = {
        "city": "frota_por_municipio_e_tipo_",
        "state": "frota_por_uf_e_tipo_de_veiculo_",
        "models-control": "d_frota_por_uf_municipio_combustivel_",
    }[kind] + when
    url = f"{GOV}frota-de-veiculos-{month[:4]}/{stem}.xlsx/@@download/file"
    return (None if kind == "models-control" else stem), url


class Corpus:
    """The raw files of one edition. Change any of them, then write a folder."""

    def __init__(self, month="2026-10", world=None, months=13):
        self.month = month
        self.world = world = world or World()
        self.files = {}
        for period in window(month)[13 - months :]:
            self.files[period, "city"] = workbook(world.city_rows(period))
            self.files[period, "state"] = workbook(world.state_rows(period))
        self.set_models(world.model_text(month))
        self.files[month, "models-control"] = workbook(world.fuel_rows(month))
        self.digests = {}
        self.addresses = {}

    def set_models(self, text, *, name=None, extra=()):
        name = name or model_member(self.month)
        self.files[self.month, "models"] = archive([(name, text), *extra])

    def sources(self, folder=None):
        records = []
        for (month, kind), raw in sorted(self.files.items()):
            ident, url = self.addresses.get((month, kind)) or address(kind, month)
            sha = self.digests.get((month, kind)) or hashlib.sha256(raw).hexdigest()
            item = {"kind": kind, "month": month, "url": url, "sha256": sha}
            if ident:
                item["id"] = ident
            if folder is not None:
                suffix = ".zip" if kind == "models" else ".xlsx"
                path = Path(folder).resolve() / (sha + suffix)
                path.write_bytes(raw)
                item["path"] = str(path)
            records.append(item)
        return records

    def inputs(self, folder):
        """A reader manifest and its content-addressed files."""
        return {
            "version": 1,
            "month": self.month,
            "months": window(self.month),
            "sources": self.sources(folder),
        }

    def parts(self):
        """The fleet and the rankings, from the importer's Python reference path."""
        fleet, models = importer("fleet"), importer("models")
        months = window(self.month)
        records = {(s["month"], s["kind"]): s for s in self.sources()}
        history, pairs, sources = [], {}, []
        for period in months:
            if (period, "city") not in self.files:
                history.append({})
                continue
            raw = {k: self.files[period, k] for k in ("city", "state")}
            places = pairs[period] = fleet.read_pair(raw, period)
            totals = {k: p["total"] for k, p in places.items()}
            history.append(totals)
            for kind in ("city", "state"):
                unplaced = places["BR"]["unassigned"]
                cities = sum(len(k) == 7 for k in places) + bool(unplaced)
                sources.append(
                    records[period, kind]
                    | {
                        "rows": cities if kind == "city" else 28,
                        "total": totals["BR"],
                        "unassigned": unplaced,
                        "rejected": 0,
                    }
                )
        places = pairs[self.month]
        for key, place in places.items():
            place["history"] = [h.get(key) for h in history]
            before = pairs.get(months[0], {}).get(key)
            if before:
                place["annualTypes"] = before["types"]
        with zipfile.ZipFile(io.BytesIO(self.files[self.month, "models"])) as book:
            text = book.read(book.namelist()[0]).decode("utf-8-sig")
        ranks, residuals, rows = models.read_stream(io.StringIO(text, newline=""))
        assigned = ranks["BR"]["total"]
        unassigned = sum(residuals.values())
        common = {"total": assigned + unassigned, "rejected": 0}
        control = fleet.sheet_rows(self.files[self.month, "models-control"])
        source = (
            records[self.month, "models"]
            | common
            | {
                "rows": rows,
                "assigned": assigned,
                "unassigned": unassigned,
                "unassignedByLabel": residuals,
                "differingPlaces": sum(
                    ranks[k]["total"] != p["total"] for k, p in places.items()
                ),
                "rules": models.RULES,
                "schema": 1,
                "crosscheck": records[self.month, "models-control"]
                | common
                | {"rows": models.crosscheck(control, ranks, residuals)},
            }
        )
        return (
            {
                "month": self.month,
                "months": months,
                "places": places,
                "sources": sources,
            },
            {"month": self.month, "places": ranks, "source": source},
        )

    def edition(self, folder, *, reviewed="2026-12-30", mutate=None):
        """Assemble and publish through the importer."""
        data, manifest = assembled(*self.parts(), reviewed)
        if mutate:
            mutate(data["places"], manifest)
        importer("release").publish(Path(folder), data, manifest)
        return Path(folder)


def geography(folder, codes=None):
    """An IBGE table limited to the sample places."""
    path = Path(folder) / "ibge.json"
    path.write_text(
        json.dumps({c: catalog()[c] for c in codes or sample_codes()}), encoding="utf-8"
    )
    return path
