"""The format matrix: one named synthetic change for each case.

`decision` is what an operator must do with such a file:

* supported: the reader accepts it and publishes the same numbers;
* reject: the reader must refuse it with the documented code;
* review: the reader accepts it and this audit must stop it.

Digests are computed again after each change, so the failure under test is
reached. Only the digest cases keep a wrong value.
"""

import hashlib
from dataclasses import dataclass
from functools import cache

from market_audit.synthetic import (
    MODEL_HEADER,
    UNKNOWN,
    Corpus,
    Raw,
    World,
    address,
    archive,
    model_member,
    shift,
    window,
    workbook,
)

MONTH = "2026-10"
CITY, OTHER = "5107925", "5107909"
CITY_NAME = "SORRISO"
HTML = b"<!DOCTYPE html><html><body>Service unavailable</body></html>"


@dataclass(frozen=True)
class Case:
    name: str
    decision: str
    title: str
    make: object
    reader: str = "same"  # same, accepted, or the documented error code
    kind: str = ""
    audit: str = "pass"  # verdict of verify for an accepted file
    finds: str = ""  # class that verify must report
    group: str = ""


@cache
def _files(month):
    return dict(Corpus(month).files)


def corpus(month=MONTH):
    """A coherent edition whose unchanged files are built only once."""
    fresh = Corpus.__new__(Corpus)
    fresh.month, fresh.world = month, World()
    fresh.files = dict(_files(month))
    fresh.digests, fresh.addresses = {}, {}
    return fresh


def of(world, months=(MONTH,), models=False):
    """Replace the files of some months with the numbers of another world."""
    c = corpus()
    for month in months:
        c.files[month, "city"] = workbook(world.city_rows(month))
        c.files[month, "state"] = workbook(world.state_rows(month))
    if models:
        c.set_models(world.model_text(MONTH))
        c.files[MONTH, "models-control"] = workbook(world.fuel_rows(MONTH))
    return c


def rows(kind, change, month=MONTH, tab="Plan1"):
    """Change the rows of one workbook in place, or return new ones."""

    def make():
        c = corpus()
        lines = {
            "city": c.world.city_rows,
            "state": c.world.state_rows,
            "models-control": c.world.fuel_rows,
        }[kind](month)
        c.files[month, kind] = workbook(change(lines) or lines, tab=tab)
        return c

    return make


def text(change, encoding="utf-8"):
    def make():
        c = corpus()
        c.set_models(change(c.world.model_text(MONTH).decode()).encode(encoding))
        return c

    return make


def raw_text(change):
    def make():
        c = corpus()
        c.set_models(change(c.world.model_text(MONTH)))
        return c

    return make


def replace(kind, change, month=MONTH):
    def make():
        c = corpus()
        c.files[month, kind] = change(c.files[month, kind])
        return c

    return make


def package(change):
    """Rebuild the RENAVAM ZIP from its member name and text."""

    def make():
        c = corpus()
        c.files[MONTH, "models"] = change(
            model_member(MONTH), c.world.model_text(MONTH)
        )
        return c

    return make


def digest(kind):
    def make():
        c = corpus()
        c.digests[MONTH, kind] = hashlib.sha256(b"another file").hexdigest()
        return c

    return make


# Changes of the rows of a workbook.


def header(lines):
    """The index of the first header row."""
    return next(i for i, r in enumerate(lines) if "TOTAL" in r)


def find(lines, name):
    return next(r for r in lines if len(r) > 2 and name in r[:2])


def reorder(lines):
    top = header(lines)
    order = [*range(2, len(lines[top])), 1, 0]
    for i in range(top, len(lines)):
        if len(lines[i]) == len(order):
            lines[i] = [lines[i][k] for k in order]


def each_header(change):
    def run(lines):
        top = lines[header(lines)]
        for i, row in enumerate(lines):
            if row == top:
                lines[i] = [change(v) for v in row]

    return run


def title(old, new):
    def run(lines):
        lines[0] = [lines[0][0].replace(old, new)]

    return run


def set_cell(value, column=4):
    def run(lines):
        find(lines, CITY_NAME)[column] = value

    return run


def drop_column(lines):
    top = header(lines)
    for i in range(top, len(lines)):
        lines[i] = lines[i][:5] + lines[i][6:]


def rename_place(name):
    def run(lines):
        for row in lines:
            if CITY_NAME in [str(v).upper() for v in row[:2]]:
                row[1] = name

    return run


def percent_label(value):
    def run(lines):
        for row in lines:
            if str(row[0]).startswith("Tabela 2"):
                row[0] = value(row[0])

    return run


def grand_total(extra=0, before=0):
    """The sum of the fuel table in a row of its own, as in August 2026."""

    def run(lines):
        at = len(lines) - before
        lines.insert(at, [None, None, None, sum(r[3] for r in lines[1:at]) + extra])

    return run


def without_percentages(lines):
    stop = next(i for i, r in enumerate(lines) if str(r[0]).startswith("Tabela 2"))
    return lines[:stop]


# Changes of the RENAVAM text.


def line_of(body, *, city=CITY_NAME):
    return next(v for v in body.split("\r\n") if v.upper().split(";")[1:2] == [city])


def edit_line(change):
    """Change the first row of one municipality."""

    def run(body):
        line = line_of(body)
        return body.replace(line, change(line), 1)

    return run


def field(index, value):
    def change(line):
        cells = line.split(";")
        cells[index] = value(cells[index]) if callable(value) else value
        return ";".join(cells)

    return edit_line(change)


def missing_label(value):
    """The rows of the missing description with another spelling of it."""

    def run(body):
        lines = [line.split(";") for line in body.split("\r\n")]
        for cells in lines:
            if cells[2:3] == [UNKNOWN]:
                cells[2] = value
        return "\r\n".join(";".join(cells) for cells in lines)

    return text(run)


def text_columns(body):
    order = (4, 2, 0, 3, 1)
    lines = [v.split(";") for v in body.split("\r\n") if v]
    return "\r\n".join(";".join(v[i] for i in order) for v in lines) + "\r\n"


# Whole worlds.


def missing_place(month):
    def make():
        kept = World([k for k in World().codes if k != CITY])
        kept.counts = World().counts
        return of(kept, [month])

    return make


def zero_place(before=None):
    """One month without any vehicle. `before` is the fleet of the other months."""

    def make():
        world = World()
        for month in window(MONTH) if before is not None else ():
            for i in range(21):
                world.revise(month, CITY, i, 0 if i else before)
        for i in range(21):
            world.revise("2026-06", CITY, i, 0)
        return of(world, window(MONTH), models=True)

    return make


def repeated_month(month, back=1):
    """The numbers of an earlier month in the files of this one."""

    def make():
        world = World()
        for code in world.codes:
            for i, n in enumerate(world.counts(shift(month, -back), code)):
                world.revise(month, code, i, n)
        return of(world, [month], models=True)

    return make


def smaller_fleet():
    world = World()
    for i, n in enumerate(world.counts("2026-08", CITY)):
        world.revise(MONTH, CITY, i, max(0, n - 1))
    return of(world, models=True)


def gap(month, kinds=("city", "state")):
    def make():
        c = corpus()
        for kind in kinds:
            del c.files[month, kind]
        return c

    return make


def new_year():
    return corpus("2027-01")


def wrong_address():
    c = corpus()
    c.addresses[MONTH, "models-control"] = address("models-control", "2026-09")
    return c


def last_year_in_address():
    """The page is of 2027 and the name of the file still says 2026."""
    c = new_year()
    ident, url = address("city", "2027-01")
    c.addresses["2027-01", "city"] = (
        ident.replace("2027", "2026"),
        url.replace("janeiro_2027", "janeiro_2026"),
    )
    return c


FLEET = (
    Case("baseline", "supported", "Coherent edition of 13 months", corpus),
    Case(
        "header-repeated",
        "supported",
        "Municipal header repeated three times",
        lambda: _repeat(3),
    ),
    Case(
        "header-in-the-middle",
        "reject",
        "Header repeated between municipalities",
        rows("city", lambda r: r.insert(9, list(r[header(r)]))),
        "invalid_location",
        "city",
    ),
    Case(
        "columns-reordered",
        "supported",
        "Municipal columns in another order",
        rows("city", reorder),
    ),
    Case(
        "state-columns-reordered",
        "supported",
        "UF columns in another order",
        rows("state", lambda r: reorder_state(r)),
    ),
    Case(
        "header-spaces-accents",
        "supported",
        "Spaces, no-break spaces and accents in the header",
        rows(
            "city",
            each_header(
                lambda v: (
                    " " + v.replace("AUTOMOVEL", "Automóvel ").replace(" ", "\u00a0")
                )
            ),
        ),
    ),
    Case(
        "place-accents",
        "supported",
        "Municipality in small letters with an accent",
        rows("city", rename_place(" Sorrísò ")),
    ),
    Case(
        "tab-other-month",
        "supported",
        "Tab names another month and the title is right",
        rows("city", lambda r: None, tab="MARÇO 2025"),
    ),
    Case(
        "title-other-month",
        "reject",
        "Title of another month with the right tab",
        rows("city", title("OUTUBRO", "SETEMBRO"), tab="OUTUBRO 2026"),
        "invalid_schema",
        "city",
    ),
    Case(
        "title-other-year",
        "reject",
        "Title of the same month in another year",
        rows("state", title("OUT/2026", "OUT/2025")),
        "invalid_schema",
        "state",
    ),
    Case(
        "title-state-spaces",
        "supported",
        "Spaces around the slash in the UF title, seen in August 2026",
        rows("state", title("OUT/2026", "OUT / 2026")),
    ),
    Case(
        "title-other-dash",
        "supported",
        "Another dash before the month",
        rows("city", title(" - OUTUBRO", " – OUTUBRO")),
    ),
    Case(
        "title-two-periods",
        "reject",
        "Title names two months, the right one last",
        rows("city", title("OUTUBRO/2026", "SETEMBRO/2026 e OUTUBRO/2026")),
        "unexpected_title",
        "city",
    ),
    Case(
        "title-state-two-periods",
        "reject",
        "UF title names two months, the right one last",
        rows("state", title("OUT/2026", "SET/2026 e OUT/2026")),
        "unexpected_title",
        "state",
    ),
    Case(
        "title-other-scope",
        "reject",
        "Title declares a partial table",
        rows("city", title("Municípios", "Municípios (parcial)")),
        "unexpected_title",
        "city",
    ),
    Case(
        "percentages-absent",
        "supported",
        "No percentage table after the subtotals",
        rows("state", without_percentages),
        audit="incomplete",
        finds="no-percentage-table",
    ),
    Case(
        "percentages-marker-changed",
        "reject",
        "Percentage table with another marker",
        rows("state", percent_label(lambda v: v.replace("Tabela 2 -", "Tabela 2 –"))),
        "invalid_schema",
        "state",
    ),
    Case(
        "percentages-without-marker",
        "reject",
        "Percentage table without its marker",
        rows("state", lambda r: [v for v in r if not str(v[0]).startswith("Tabela 2")]),
        "invalid_location",
        "state",
    ),
    Case(
        "column-missing",
        "reject",
        "One of the 21 types is absent",
        rows("city", drop_column),
        "invalid_schema",
        "city",
    ),
    Case(
        "column-renamed",
        "reject",
        "One type with an unknown name",
        rows("city", each_header(lambda v: "DRONE" if v == "BONDE" else v)),
        "invalid_schema",
        "city",
    ),
    Case(
        "column-repeated",
        "reject",
        "One type twice and another absent",
        rows("city", each_header(lambda v: "AUTOMOVEL" if v == "BONDE" else v)),
        "duplicate",
        "city",
    ),
    Case(
        "count-negative",
        "reject",
        "Negative count",
        rows("city", set_cell(Raw("-3"))),
        "invalid_count",
        "city",
    ),
    Case(
        "count-fraction",
        "reject",
        "Fraction of a vehicle",
        rows("city", set_cell(Raw("5.5"))),
        "invalid_count",
        "city",
    ),
    Case(
        "count-empty",
        "reject",
        "Empty count. Absence must not become zero",
        rows("city", set_cell(None)),
        "invalid_count",
        "city",
    ),
    Case(
        "row-repeated",
        "reject",
        "One municipality twice",
        rows("city", lambda r: r.append(list(find(r, CITY_NAME)))),
        "duplicate",
        "city",
    ),
    Case(
        "place-unknown",
        "reject",
        "Municipality that IBGE does not list",
        rows("city", rename_place("NOVA SORRISO")),
        "invalid_location",
        "city",
    ),
    Case(
        "place-in-one-table",
        "reject",
        "Municipality absent only from the municipal sheet",
        rows("city", lambda r: remove_place(r)),
        "mismatch",
    ),
    *(
        Case(
            f"coverage-{name}",
            "reject",
            f"Municipality absent from both workbooks of {title}",
            missing_place(month),
            "missing_place",
            "city",
        )
        for name, title, month in (
            ("previous-month", "the month before", "2026-09"),
            ("year-ago", "the same month one year before", "2025-10"),
        )
    ),
    Case(
        "coverage-other-month",
        "review",
        "Municipality absent from both workbooks of a month that no variation uses",
        missing_place("2026-04"),
        "accepted",
        audit="review",
        finds="place-without-observation",
    ),
    Case(
        "place-becomes-zero",
        "reject",
        "Municipality with 21 zeros in one month",
        zero_place(),
        "sudden_zero",
        "city",
    ),
    Case(
        "place-very-small-becomes-zero",
        "review",
        "Municipality with ten vehicles, then none",
        zero_place(before=10),
        "accepted",
        audit="review",
        finds="sudden-zero",
    ),
    Case(
        "place-stays-zero",
        "supported",
        "Municipality without vehicles in all 13 months",
        zero_place(before=0),
        "accepted",
    ),
    Case(
        "month-repeated",
        "reject",
        "September numbers with the October title",
        repeated_month(MONTH),
        "repeated_month",
        "city",
    ),
    Case(
        "month-repeated-past",
        "reject",
        "February numbers with the March title",
        repeated_month("2026-03"),
        "repeated_month",
        "city",
    ),
    Case(
        "month-repeated-older",
        "reject",
        "August numbers with the October title",
        repeated_month(MONTH, back=2),
        "repeated_month",
        "city",
    ),
    Case(
        "smaller-fleet",
        "supported",
        "A smaller fleet alone is legitimate",
        smaller_fleet,
        "accepted",
    ),
    Case(
        "month-missing",
        "review",
        "A past month without files stays absent",
        gap("2026-04"),
        "accepted",
        audit="review",
        finds="missing-month",
    ),
    Case(
        "month-half-missing",
        "reject",
        "Only one file of a past month",
        gap("2026-04", ("state",)),
        "invalid_input",
    ),
    Case(
        "month-current-missing",
        "reject",
        "No files for the month of the edition",
        gap(MONTH),
        "invalid_input",
    ),
    Case(
        "new-year",
        "supported",
        "January edition with a window over two calendar years",
        new_year,
    ),
    Case(
        "new-year-old-address",
        "review",
        "January 2027 file whose name keeps the year 2026",
        last_year_in_address,
        audit="review",
        finds="address-names-no-period",
    ),
    Case(
        "workbook-truncated",
        "reject",
        "XLSX without its last bytes",
        replace("city", lambda b: b[:-200]),
        "invalid_archive",
        "city",
    ),
    Case(
        "workbook-html",
        "reject",
        "HTML in the place of the XLSX",
        replace("city", lambda b: HTML),
        "invalid_archive",
        "city",
    ),
    Case(
        "workbook-digest",
        "reject",
        "Bytes that do not match the declared digest",
        digest("city"),
        "invalid_digest",
        "city",
    ),
)


def _repeat(times):
    c = corpus()
    c.files[MONTH, "city"] = workbook(c.world.city_rows(MONTH, repeat=times))
    return c


def reorder_state(lines):
    top = header(lines)
    stop = next(i for i, r in enumerate(lines) if str(r[0]).startswith("Tabela 2"))
    for i in range(top, stop):
        lines[i] = [*lines[i][3:], lines[i][0], *lines[i][1:3]]


def remove_place(lines):
    row = find(lines, CITY_NAME)
    lines.remove(row)
    lines[1][2] -= row[2]


RENAVAM = (
    Case(
        "text-bom",
        "supported",
        "UTF-8 with a byte order mark",
        text(lambda t: "\ufeff" + t),
    ),
    *(
        Case(
            f"text-delimiter-{name}",
            "supported",
            f"Fields separated by {name}",
            text(lambda t, m=mark: t.replace(";", m)),
        )
        for name, mark in (("comma", ","), ("pipe", "|"), ("tab", "\t"))
    ),
    Case(
        "text-delimiter-colon",
        "reject",
        "Unknown delimiter",
        text(lambda t: t.replace(";", ":")),
        "invalid_schema",
        "models",
    ),
    Case(
        "text-columns-reordered",
        "supported",
        "Five columns in another order",
        text(text_columns),
    ),
    Case(
        "text-header-spelling",
        "reject",
        "Header with a missing accent",
        text(lambda t: t.replace("Município", "Municipio", 1)),
        "invalid_schema",
        "models",
    ),
    Case(
        "text-header-repeated",
        "reject",
        "Header repeated inside the table",
        text(edit_line(lambda v: MODEL_HEADER + "\r\n" + v)),
        "invalid_schema",
        "models",
    ),
    Case(
        "text-column-missing",
        "reject",
        "A row with four fields",
        text(edit_line(lambda v: v.rpartition(";")[0])),
        "invalid_schema",
        "models",
    ),
    Case(
        "text-quoted",
        "supported",
        "Quoted description",
        text(field(2, lambda v: f'"{v}"')),
    ),
    Case(
        "missing-label-capitals",
        "supported",
        "Missing description written in capitals",
        missing_label("SEM INFORMAÇÃO"),
    ),
    Case(
        "missing-label-decomposed",
        "supported",
        "Missing description with decomposed accents",
        missing_label("Sem Informac\u0327a\u0303o"),
    ),
    Case(
        "text-invalid-utf8",
        "reject",
        "One byte that is not UTF-8",
        raw_text(lambda b: b.replace(b"HONDA/BIZ", b"HONDA/B\xcdZ", 1)),
        "invalid_archive",
        "models",
    ),
    Case(
        "text-utf16",
        "reject",
        "UTF-16 text",
        text(lambda t: t, "utf-16"),
        "invalid_archive",
        "models",
    ),
    Case(
        "text-decimal-zero",
        "supported",
        "Integer written with decimal zeros",
        text(field(4, lambda v: v + "0")),
    ),
    Case(
        "text-fraction",
        "reject",
        "Fraction of a vehicle",
        text(field(4, " 1.5")),
        "invalid_count",
        "models",
    ),
    Case(
        "text-decimal-comma",
        "reject",
        "Decimal comma",
        text(field(4, " 1,0")),
        "invalid_count",
        "models",
    ),
    Case(
        "text-negative",
        "reject",
        "Negative quantity",
        text(field(4, " -1.0")),
        "invalid_count",
        "models",
    ),
    Case(
        "text-row-repeated",
        "reject",
        "The same description and year twice",
        text(edit_line(lambda v: v + "\r\n" + v)),
        "duplicate",
        "models",
    ),
    Case(
        "text-place-unknown",
        "reject",
        "Municipality that IBGE does not list",
        text(field(1, "NOVA SORRISO")),
        "invalid_location",
        "models",
    ),
    Case(
        "text-year-blank",
        "reject",
        "Row without a manufacture year",
        text(field(3, "")),
        "invalid_schema",
        "models",
    ),
    Case(
        "text-long-line",
        "reject",
        "Line above 1,024 bytes",
        text(field(2, "VW/" + "A" * 1100)),
        "invalid_schema",
        "models",
    ),
    Case(
        "archive-truncated",
        "reject",
        "ZIP without its last bytes",
        replace("models", lambda b: b[:-40]),
        "invalid_archive",
        "models",
    ),
    Case(
        "archive-extra-member",
        "reject",
        "A second member in the ZIP",
        package(lambda n, t: archive([(n, t), ("README.TXT", b"x")])),
        "invalid_archive",
        "models",
    ),
    Case(
        "archive-other-month",
        "reject",
        "Member of September",
        package(lambda n, t: archive([(model_member("2026-09"), t)])),
        "invalid_archive",
        "models",
    ),
    Case(
        "archive-html",
        "reject",
        "HTML in the place of the ZIP",
        replace("models", lambda b: HTML),
        "invalid_archive",
        "models",
    ),
    Case(
        "archive-digest",
        "reject",
        "Bytes that do not match the declared digest",
        digest("models"),
        "invalid_digest",
        "models",
    ),
    Case(
        "control-other-month",
        "reject",
        "Fuel table of another month",
        replace("models-control", lambda b: workbook(World().fuel_rows("2026-07"))),
        "mismatch",
        "models-control",
    ),
    Case(
        "control-title",
        "reject",
        "Title row above the fuel table",
        rows("models-control", lambda r: r.insert(0, ["Frota por combustível"])),
        "invalid_schema",
        "models-control",
    ),
    Case(
        "control-row-repeated",
        "reject",
        "The same fuel twice for one municipality",
        rows("models-control", lambda r: r.append(list(r[1]))),
        "duplicate",
        "models-control",
    ),
    Case(
        "control-grand-total",
        "supported",
        "Unlabelled grand total after the last row, seen in August 2026",
        rows("models-control", grand_total()),
    ),
    Case(
        "control-grand-total-wrong",
        "reject",
        "Unlabelled last row that is not the sum of the rows above",
        rows("models-control", grand_total(extra=1)),
        "mismatch",
        "models-control",
    ),
    Case(
        "control-grand-total-inside",
        "reject",
        "Unlabelled sum with one more row below it",
        rows("models-control", grand_total(before=1)),
        "invalid_schema",
        "models-control",
    ),
    Case(
        "control-other-address",
        "review",
        "The address of the fuel table names September",
        wrong_address,
        audit="review",
        finds="address-names-no-period",
    ),
)


@dataclass(frozen=True)
class Defect:
    """A documented or required behaviour that the current reader does not have."""

    name: str
    title: str
    make: object
    now: str  # behaviour of the reader at the audited revision
    wanted: str
    rule: str
    impact: str
    priority: str
    fix: str  # the proposed correction, for the owner of that module
    kind: str = ""
    audit: str = "any"
    finds: str = ""


# The reader has none today. `admission.DEFECTS` lists those of the importer.
DEFECTS = ()
GROUPS = {"fleet": FLEET, "renavam": RENAVAM}
WINDOW = window(MONTH)
