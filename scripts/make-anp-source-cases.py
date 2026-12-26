#!/usr/bin/env python3
"""Make the synthetic ANP files under contracts/testdata/anp-source/cases.

Every reader of the survey (Go, Rust, Kotlin, Swift) can use the same files.
Nothing in them is real: the stations are invented and the CNPJs are the ones
that the tests of this repository already use. Each file holds the same week,
written in another form, and cases-v1.json says what a reader must answer:
the same rows, or the code of the reason that holds the file.

The registry-*.csv files are the station registry, also one content in several
forms, and registry-cases-v1.json is their index.

Only the standard library, no compression and fixed dates inside the archives,
so the same script always writes the same bytes.

    make-anp-source-cases.py           write the files
    make-anp-source-cases.py --check   fail when the committed files differ
"""
import argparse
import datetime as dt
import io
import json
import sys
import zipfile
from pathlib import Path
from xml.sax.saxutils import escape

CASES = Path(__file__).resolve().parents[1] / "contracts/testdata/anp-source/cases"
WEEK = (dt.date(2026, 6, 7), dt.date(2026, 6, 13))
MAIN = "http://schemas.openxmlformats.org/spreadsheetml/2006/main"
RELS = "http://schemas.openxmlformats.org/officeDocument/2006/relationships"
PACKAGE = "http://schemas.openxmlformats.org/package/2006"

HEADER = ["CNPJ", "RAZÃO", "FANTASIA", "ENDEREÇO", "NÚMERO", "COMPLEMENTO", "BAIRRO", "CEP", "MUNICÍPIO",
          "ESTADO", "BANDEIRA", "PRODUTO", "UNIDADE DE MEDIDA", "PREÇO DE REVENDA", "DATA DA COLETA"]
STATIONS = {
    # The first CNPJ lost its zero, as it does in a numeric column.
    "A": ["4218406000104", "POSTO ALFA LTDA", "Posto Alfa", "RUA UM", "10", "", "CENTRO", "80000000", "CURITIBA", "PARANÁ", "BRANCA"],
    "B": ["11222333000181", "POSTO BETA LTDA", "Posto Beta", "RUA DOIS", "20", "LOJA 1", "CENTRO", "01000000", "SÃO PAULO", "SÃO PAULO", "BRANCA"],
    "C": ["12ABC34501DE35", "GÁS GAMA LTDA", "", "RUA TRÊS", "30", "", "CENTRO", "78000000", "CUIABÁ", "MATO GROSSO", ""],
}
LITRE, CUBIC, CYLINDER = "R$ / litro", "R$ / m³", "R$ / 13 kg"
# Station, label, unit, price as the workbook stores it, day of June.
ROWS = [
    ("A", "GASOLINA COMUM", LITRE, "6.19", 8),
    ("A", "ETANOL", LITRE, "4.299", 8),
    ("A", "DIESEL S500", LITRE, "5.89", 8),
    ("B", "GASOLINA ADITIVADA", LITRE, "6.49", 9),
    ("B", "DIESEL S10", LITRE, "6.05", 9),
    ("B", "GNV", CUBIC, "4.79", 9),
    ("C", "GLP", CYLINDER, "110.5", 12),
]
PRODUCTS = {"GASOLINA COMUM": "GASOLINE_REGULAR", "ETANOL": "ETHANOL", "DIESEL S500": "DIESEL_S500",
            "GASOLINA ADITIVADA": "GASOLINE_ADDITIVED", "DIESEL S10": "DIESEL_S10", "GNV": "CNG", "GLP": "LPG_P13"}
UNITS = {LITRE: "L", CUBIC: "M3", CYLINDER: "KG_13"}
CITIES = {"A": ("4106902", "PR"), "B": ("3550308", "SP"), "C": ("5103403", "MT")}


class Number(str):
    """A cell that the workbook stores as a number."""


def serial(day, epoch=dt.date(1899, 12, 30)):
    return Number((day - epoch).days)


def table(rows=ROWS, epoch=dt.date(1899, 12, 30)):
    """The data lines of the base file, one list of cells per row."""
    return [STATIONS[s] + [label, unit, Number(price), serial(dt.date(2026, 6, day), epoch)]
            for s, label, unit, price, day in rows]


def titles(week=WEEK):
    return {1: ["ARQUIVO SINTÉTICO PARA TESTES"],
            5: [f"PERÍODO: {week[0]:%d/%m/%Y} A {week[1]:%d/%m/%Y}"]}


def column(index):
    name = ""
    while index >= 0:
        name, index = chr(65 + index % 26) + name, index // 26 - 1
    return name


def cell(ref, value, strings, style):
    if isinstance(value, Number):
        return f'<c r="{ref}"><v>{value}</v></c>'
    if value == "":
        return ""
    if style == "inline":
        half = len(value) // 2  # Two runs of one text, as Excel writes a partly bold cell.
        return (f'<c r="{ref}" t="inlineStr"><is><r><t xml:space="preserve">{escape(value[:half])}</t></r>'
                f'<r><t xml:space="preserve">{escape(value[half:])}</t></r></is></c>')
    if value not in strings:
        strings.append(value)
    return f'<c r="{ref}" t="s"><v>{strings.index(value)}</v></c>'


def sheet(lines, strings, style="shared"):
    out = [f'<?xml version="1.0" encoding="UTF-8"?><worksheet xmlns="{MAIN}"><sheetData>']
    for number in sorted(lines):
        cells = "".join(cell(f"{column(i)}{number}", v, strings, style) for i, v in enumerate(lines[number]))
        out.append(f'<row r="{number}">{cells}</row>')
    return "".join(out) + "</sheetData></worksheet>"


def shared(strings, rich):
    out = [f'<?xml version="1.0" encoding="UTF-8"?><sst xmlns="{MAIN}">']
    for text in strings:
        if rich:  # Two runs, and a reading aid that is not part of the text.
            half = len(text) // 2
            out.append(f'<si><r><t xml:space="preserve">{escape(text[:half])}</t></r><r><rPr><b/></rPr>'
                       f'<t xml:space="preserve">{escape(text[half:])}</t></r>'
                       '<rPh sb="0" eb="1"><t>leitura</t></rPh></si>')
        else:
            out.append(f'<si><t xml:space="preserve">{escape(text)}</t></si>')
    return "".join(out) + "</sst>"


def archive(parts):
    out = io.BytesIO()
    with zipfile.ZipFile(out, "w", zipfile.ZIP_STORED) as z:
        for name, body in parts:
            entry = zipfile.ZipInfo(name, date_time=(1980, 1, 1, 0, 0, 0))
            entry.create_system = 0
            z.writestr(entry, body if isinstance(body, bytes) else body.encode())
    return out.getvalue()


def workbook(*sheets, style="shared", absolute=False, chart=False, date1904=False):
    """An XLSX file. Each sheet maps a row number to its cells."""
    strings, parts, names, links = [], [], [], []
    if chart:
        names.append(f'<sheet name="GRÁFICO" sheetId="99" r:id="rId99"/>')
        links.append(f'<Relationship Id="rId99" Type="{RELS}/chartsheet" Target="chartsheets/sheet1.xml"/>')
        parts.append(("xl/chartsheets/sheet1.xml", f'<?xml version="1.0"?><chartsheet xmlns="{MAIN}"/>'))
    for i, lines in enumerate(sheets, 1):
        target = f"worksheets/sheet{i}.xml"
        names.append(f'<sheet name="POSTOS {i}" sheetId="{i}" r:id="rId{i}"/>')
        links.append(f'<Relationship Id="rId{i}" Type="{RELS}/worksheet" Target="{"/xl/" if absolute else ""}{target}"/>')
        parts.append((f"xl/{target}", sheet(lines, strings, style)))
    if strings:
        links.append(f'<Relationship Id="rId100" Type="{RELS}/sharedStrings" Target="sharedStrings.xml"/>')
        parts.append(("xl/sharedStrings.xml", shared(strings, style == "rich")))
    types = "".join(f'<Override PartName="/{name}" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.'
                    f'{"sharedStrings" if "shared" in name else "chartsheet" if "chart" in name else "worksheet"}+xml"/>'
                    for name, _ in parts)
    return archive([
        ("[Content_Types].xml", f'<?xml version="1.0"?><Types xmlns="{PACKAGE}/content-types">'
         '<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>'
         '<Override PartName="/xl/workbook.xml" ContentType="application/vnd.openxmlformats-officedocument.spreadsheetml.sheet.main+xml"/>'
         f'{types}</Types>'),
        ("_rels/.rels", f'<?xml version="1.0"?><Relationships xmlns="{PACKAGE}/relationships">'
         f'<Relationship Id="rId1" Type="{RELS}/officeDocument" Target="xl/workbook.xml"/></Relationships>'),
        ("xl/workbook.xml", f'<?xml version="1.0"?><workbook xmlns="{MAIN}" xmlns:r="{RELS}">'
         f'{"<workbookPr date1904=" + chr(34) + "1" + chr(34) + "/>" if date1904 else ""}<sheets>{"".join(names)}</sheets></workbook>'),
        ("xl/_rels/workbook.xml.rels", f'<?xml version="1.0"?><Relationships xmlns="{PACKAGE}/relationships">{"".join(links)}</Relationships>'),
        *parts,
    ])


def lines(rows, header=HEADER, at=10, week=WEEK):
    return {**titles(week), at: header, **{at + 1 + i: row for i, row in enumerate(rows)}}


def moved(rows, order):
    return [[row[i] if i is not None else "" for i in order] for row in rows]


def renamed(**names):
    return [names.get(title, title) for title in HEADER]


def changed(rows, title, change):
    at = HEADER.index(title)
    return [row[:at] + [change(row[at])] + row[at + 1:] for row in rows]


def cases():
    """Yield name, bytes and the code that holds the file, or None for the same rows."""
    base = table()
    yield "original.xlsx", workbook(lines(base)), None

    # Columns.
    order = [14, 13, 12, 11, 9, 8, 0, 1, 2, 3, 4, 5, 6, 7, 10]
    yield "columns-shuffled.xlsx", workbook(lines(
        [["livre"] + row for row in moved(base, order)], ["OBSERVAÇÃO"] + [HEADER[i] for i in order])), None
    gap = [0, 1, 2, None, *range(3, 15)]
    yield "header-blank-cell.xlsx", workbook(lines(moved(base, gap), moved([HEADER], gap)[0])), None
    yield "header-row-14.xlsx", workbook(lines(base, at=14)), None
    yield "names-other.xlsx", workbook(lines(base, renamed(**{
        "CNPJ": "CNPJ da Revenda", "RAZÃO": "Razão Social", "FANTASIA": "Nome  Fantasia", "MUNICÍPIO": "Cidade", "ESTADO": "UF",
        "UNIDADE DE MEDIDA": "Unidade", "PREÇO DE REVENDA": "Valor de Venda", "DATA DA COLETA": "Data\nColeta"}))), None
    yield "price-with-discount.xlsx", workbook(lines([row + [Number("1.99")] for row in base], HEADER + ["PREÇO COM DESCONTO"])), None
    yield "price-twice.xlsx", workbook(lines([row + [Number("1.99")] for row in base], HEADER + ["PREÇO DE REVENDA"])), "ambiguous-column"
    yield "price-unknown.xlsx", workbook(lines(base, renamed(**{"PREÇO DE REVENDA": "PREÇO COM DESCONTO"}))), "missing-column"

    # Forms of the workbook.
    yield "rich-text.xlsx", workbook(lines(base), style="rich"), None
    yield "inline-strings.xlsx", workbook(lines(base), style="inline"), None
    yield "absolute-paths.xlsx", workbook(lines(base), absolute=True), None
    yield "chart-sheet.xlsx", workbook(lines(base), chart=True), None
    yield "dates-1904.xlsx", workbook(lines(table(epoch=dt.date(1904, 1, 1))), date1904=True), None
    yield "two-sheets.xlsx", workbook(lines(base[:3]), lines(base[3:])), None
    yield "two-sheets-other-header.xlsx", workbook(lines(base[:3]), lines(moved(base[3:], order), [HEADER[i] for i in order])), "sheets-differ"

    # Values.
    text = changed(base, "PREÇO DE REVENDA", lambda v: "R$ " + v.replace(".", ","))
    yield "text-values.xlsx", workbook(lines(changed(text, "DATA DA COLETA", lambda v: day_text(v, "%d/%m/%Y")))), None
    yield "dates-month-first.xlsx", workbook(lines(changed(base, "DATA DA COLETA", lambda v: day_text(v, "%m/%d/%Y")))), "date-order"
    spelling = {"GASOLINA COMUM": "Gasolina C Comum E30", "ETANOL": "ETANOL HIDRATADO", "DIESEL S500": "ÓLEO DIESEL B S500",
                "GASOLINA ADITIVADA": "GASOLINA C ADITIVADA", "DIESEL S10": "ÓLEO DIESEL B S10", "GLP": "GLP P13"}
    yield "product-spellings.xlsx", workbook(lines(changed(base, "PRODUTO", lambda v: spelling.get(v, v)))), None
    yield "product-ambiguous.xlsx", workbook(lines(changed(base, "PRODUTO", lambda v: "ÓLEO DIESEL" if v == "DIESEL S500" else v))), "ambiguous-product"
    yield "unit-kilogram.xlsx", workbook(lines(changed(base, "UNIDADE DE MEDIDA", lambda v: "R$ / kg" if v == CYLINDER else v))), "unit-mismatch"

    # Another file at the address of the week.
    before = [table([(*row[:4], row[4] - 7) for row in ROWS])]
    yield "other-week.xlsx", workbook(lines(before[0], week=(WEEK[0] - dt.timedelta(7), WEEK[1] - dt.timedelta(7)))), "other-week"
    yield "summary.xlsx", workbook({**titles(), 10: [
        "DATA INICIAL", "DATA FINAL", "ESTADO", "MUNICÍPIO", "PRODUTO", "NÚMERO DE POSTOS PESQUISADOS", "UNIDADE DE MEDIDA",
        "PREÇO MÉDIO REVENDA", "DESVIO PADRÃO REVENDA", "PREÇO MÍNIMO REVENDA", "PREÇO MÁXIMO REVENDA", "COEF DE VARIAÇÃO REVENDA"],
        11: [serial(WEEK[0]), serial(WEEK[1]), "PARANÁ", "CURITIBA", "OLEO DIESEL", Number("8"), "R$/l", Number("5.9"),
             Number("0.1"), Number("5.8"), Number("6"), Number("0.017")]}), "summary-instead-of-stations"
    yield "format-xls.bin", bytes.fromhex("d0cf11e0a1b11ae1") + bytes(504), "unreadable-format"
    yield "format-ods.bin", archive([("mimetype", "application/vnd.oasis.opendocument.spreadsheet"), ("content.xml", "<x/>")]), "unreadable-format"
    yield "format-pdf.bin", b"%PDF-1.7\n%synthetic\n", "unreadable-format"
    yield "format-html.bin", b"\n<!DOCTYPE html><html><body>Em manuten\xc3\xa7\xc3\xa3o</body></html>\n", "unreadable-format"


REGISTRY = ["CODIGOISIMP", "AUTORIZACAO", "DATAPUBLICACAO", "RAZAOSOCIAL", "CNPJ", "ENDERECO", "COMPLEMENTO", "BAIRRO", "CEP",
            "UF", "MUNICIPIO", "BANDEIRA", "DATAVINCULACAO"]
REGISTERED = [
    ["1001", "PR/0001", "01/03/2024", "POSTO ALFA LTDA", "04218406000104", "RUA UM 10", "", "CENTRO", "80000000", "PR", "CURITIBA", "BRANCA", "10/03/2024"],
    ["1002", "SP/0002", "02/03/2024", "POSTO SÃO JOÃO; FILIAL", "11222333000181", "AVENIDA DOIS, 20", "LOJA 1", "JARDIM AMÉRICA", "01000000", "SP", "SÃO PAULO", "BRANCA", "11/03/2024"],
    ["1003", "MT/0003", "03/03/2024", "POSTO TRÊS LTDA", "12ABC34501DE35", "RODOVIA 364 KM 3", "", "ZONA RURAL", "78000000", "MT", "CUIABÁ", "", "12/03/2024"],
]


def registry(rows=REGISTERED, header=REGISTRY, separator=";", encoding="utf-8"):
    """The registry as text. A cell with the separator is between quotes."""
    def text(value):
        return f'"{value}"' if separator in value else value
    return "".join(separator.join(map(text, row)) + "\n" for row in [header, *rows]).encode(encoding)


def registry_cases():
    """Yield name, bytes and the code that holds the file, or None for the same stations."""
    order = [4, 3, 10, 9, 8, 7, 6, 5, 11, 12, 2, 1, 0]
    names = {"CODIGOISIMP": "Código  Simp", "DATAPUBLICACAO": "Data de Publicação", "RAZAOSOCIAL": "Razão Social", "CNPJ": "CNPJ da Revenda",
             "ENDERECO": "Endereço", "UF": "Estado", "MUNICIPIO": "Cidade", "DATAVINCULACAO": "Data Vinculação"}
    yield "registry-original.csv", registry(), None
    yield "registry-columns-shuffled.csv", registry(moved(REGISTERED, order), moved([REGISTRY], order)[0]), None
    yield "registry-comma.csv", registry(separator=","), None
    yield "registry-tab.csv", registry(separator="\t"), None
    yield "registry-windows-1252.csv", registry(encoding="cp1252"), None
    yield "registry-byte-order-mark.csv", b"\xef\xbb\xbf" + registry(), None
    yield "registry-names-other.csv", registry(header=[names.get(title, title) for title in REGISTRY]), None
    yield "registry-columns-more.csv", registry([[*row, "livre", ""] for row in REGISTERED], [*REGISTRY, "OBSERVAÇÃO", ""]), None
    yield "registry-quotes-literal.csv", registry().replace(b"POSTO ALFA LTDA", b'"POSTO ALFA" LTDA'), None
    yield "registry-column-missing.csv", registry([row[:11] + row[12:] for row in REGISTERED], REGISTRY[:11] + REGISTRY[12:]), "missing-column"
    yield "registry-column-twice.csv", registry([[*row, "RECIFE"] for row in REGISTERED], [*REGISTRY, "CIDADE"]), "ambiguous-column"
    yield "registry-mixed-encoding.csv", registry() + registry(encoding="cp1252").split(b"\n", 1)[1], "unreadable-csv"
    yield "registry-cut.csv", registry()[:-40], "unreadable-csv"
    yield "registry-page.csv", b"<!DOCTYPE html><html><body>Em manuten\xc3\xa7\xc3\xa3o</body></html>\n", "unreadable-csv"
    yield "registry-header-alone.csv", registry([]), "empty"


def registry_index(held):
    codes = {"PR": "4106902", "SP": "3550308", "MT": "5103403"}
    value = {
        "schema_version": 1,
        "about": "Synthetic files made by scripts/make-anp-source-cases.py. A file without a hold gives exactly these stations; "
                 "the others are held with that code of sources-v1.json or reasons-v1.json.",
        "files": [{"file": name, "hold": code} if code else {"file": name} for name, code in held],
        "cities": [{"uf": row[9], "ibge": codes[row[9]], "aliases": [row[10]]} for row in REGISTERED],
        "stations": [dict(zip(REGISTRY, row)) for row in REGISTERED],
    }
    return (json.dumps(value, ensure_ascii=False, indent=2) + "\n").encode()


def day_text(number, form):
    return (dt.date(1899, 12, 30) + dt.timedelta(int(number))).strftime(form)


def index(held):
    rows = []
    for station, label, unit, price, day in ROWS:
        code, state = CITIES[station]
        whole, _, rest = price.partition(".")
        rows.append({"cnpj": STATIONS[station][0].zfill(14), "city_code": code, "state": state, "product": PRODUCTS[label],
                     "unit": UNITS[unit], "price_thousandths": int(whole + rest.ljust(3, "0")), "collected_on": f"2026-06-{day:02}"})
    def line(value):
        return "    " + json.dumps(value, ensure_ascii=False)

    text = "\n".join([
        "{",
        '  "schema_version": 1,',
        '  "about": "Synthetic files made by scripts/make-anp-source-cases.py. A file without a hold gives exactly these rows,'
        ' in this order; the others are held with that code of reasons-v1.json.",',
        f'  "week": {{ "first_day": "{WEEK[0]}", "last_day": "{WEEK[1]}" }},',
        '  "files": [',
        ",\n".join(line({"file": name, "hold": code} if code else {"file": name}) for name, code in held),
        "  ],",
        '  "rows": [',
        ",\n".join(map(line, rows)),
        "  ]",
        "}",
    ])
    return (text + "\n").encode()


def main():
    parser = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    parser.add_argument("--check", action="store_true", help="compare the committed files, and write nothing")
    check = parser.parse_args().check
    made = list(cases())
    files = {name: body for name, body, _ in made}
    files["cases-v1.json"] = index([(name, code) for name, _, code in made])
    made = list(registry_cases())
    files |= {name: body for name, body, _ in made}
    files["registry-cases-v1.json"] = registry_index([(name, code) for name, _, code in made])
    old = {path.name for path in CASES.iterdir()} if CASES.is_dir() else set()
    if check:
        wrong = sorted(old ^ files.keys() | {name for name in old & files.keys() if (CASES / name).read_bytes() != files[name]})
        for name in wrong:
            print(f"make-anp-source-cases: {name} is not what the script makes", file=sys.stderr)
        return 1 if wrong else 0
    CASES.mkdir(parents=True, exist_ok=True)
    for name in old - files.keys():
        (CASES / name).unlink()
    for name, body in files.items():
        (CASES / name).write_bytes(body)
    print(f"{len(files)} files, {sum(map(len, files.values()))} bytes")
    return 0


if __name__ == "__main__":
    sys.exit(main())
