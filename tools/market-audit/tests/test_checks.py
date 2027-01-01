"""One small wrong value for each check of `verify`. A silent check fails here."""

import copy
import gzip
import hashlib
import json
import unittest

from support import Case, judge, pointed, shared

from market_audit import synthetic
from market_audit.synthetic import Corpus, Raw, World, workbook

CITY = "5107925"
MONTH = "2026-10"


def top(places, code, kind):
    return places[code][kind]["top"]


def move(places, code, kind, amount=1):
    """One vehicle between the two largest names of a list."""
    first, second = top(places, code, kind)[:2]
    first["count"] += amount
    second["count"] -= amount
    for item in (first, second):
        item["percent"] = round(item["count"] * 100 / places[code]["modelTotal"], 8)


def unknown(places, code):
    """One vehicle moves from the first brand to the unknown part."""
    ranks = places[code]["brands"]
    ranks["unknown"] += 1
    first = ranks["top"][0]
    first["count"] -= 1
    first["percent"] = round(first["count"] * 100 / places[code]["modelTotal"], 8)


def source(manifest, kind, month=MONTH):
    return next(
        s for s in manifest["sources"] if (s["kind"], s["month"]) == (kind, month)
    )


def year_before(item):
    for key in ("id", "url"):
        item[key] = item[key].replace("2026", "2025")


def types(places, code):
    return {t["name"]: t for t in places[code]["types"]}


def rename_type(places, old, new):
    for place in places.values():
        types(places, place["id"])[old]["name"] = new


def add(target, key, n=1):
    target[key] += n


def exchange_first_two(places, _):
    names = top(places, CITY, "models")
    names[0], names[1] = names[1], names[0]


def same_name_twice(places, _):
    names = top(places, CITY, "models")
    names[1]["name"] = names[0]["name"]


def others_of_a_short_list(places, _):
    add(places[CITY]["models"], "other")
    add(places[CITY]["models"], "unknown", -1)


def eleven_names(places, _):
    """The sums stay right and the list is one name longer than its limit."""
    names, total = top(places, CITY, "models"), places[CITY]["modelTotal"]
    names[0]["count"] -= 9
    names += [{"name": f"Z/{i}", "count": 1} for i in range(9)]
    names.sort(key=lambda t: (-t["count"], t["name"]))
    for item in names:
        item["percent"] = round(item["count"] * 100 / total, 8)


def invented_base(places, _):
    """The base month is absent and the types still publish an earlier count."""
    places[CITY]["history"]["2025-10"] = None
    places[CITY]["annual"] = None


# Items that a full reading of the synthetic edition examines: 13 months, 57
# places (29 municipalities, 27 UFs, Brazil), 21 types and 28 files.
EXAMINED = {
    "edition-digest": 1,
    "edition-metadata": 1,
    "source-identity": 28,
    "calendar-coverage": 13,
    "places": 57,
    "place-shape": 57,
    "place-names": 57,
    "place-labels": 435,
    "headline": 57,
    "type-sum": 57,
    "variation": 57,
    "shares": 57,
    "hierarchy": 364,
    "residual": 57,
    "ranking-sum": 114,
    "ranking-order": 114,
    "ranking-labels": 114,
    "ranking-hierarchy": 56,
    "renavam-hierarchy": 57,
    "bases-relation": 57,
    "repeated-month": 12,
    "series-coverage": 741,
    "total-series": 57,
    "type-series": 273,
    "residual-series": 13,
    "exchanged-rows": 377,
    "source-files": 28,
    "source-figures": 26,
    "source-rows": 28,
    "workbook-period": 39,
    "workbook-scope": 52,
    "municipal-control": 13,
    "city-history": 377,
    "city-types": 1218,
    "city-state-types": 7371,
    "state-history": 364,
    "state-types": 1176,
    "regional-subtotals": 1430,
    "national-shares": 559,
    "fuel-total": 29,
    "raw-totals": 29,
    "raw-rankings": 285,
}


# check, class, change of one edition in memory.
EDITION = {
    "type sum": (
        *("type-sum", "types-differ-from-total"),
        lambda p, m: p[CITY]["types"][0].update(count=p[CITY]["types"][0]["count"] + 1),
    ),
    "one vehicle more in the annual base": (
        *("type-sum", "base-types-differ-from-total"),
        lambda p, m: add(types(p, CITY)["Automóvel"], "previous"),
    ),
    "annual base of a month without a count": (
        *("type-sum", "invented-base"),
        invented_base,
    ),
    "end of the history": (
        *("headline", "history-end"),
        lambda p, m: add(p[CITY], "total"),
    ),
    "a UF above Brazil": (
        *("hierarchy", "states-differ"),
        lambda p, m: add(p["BR"]["history"], "2026-03"),
    ),
    "places above their UF": (
        *("hierarchy", "cities-exceed-state"),
        lambda p, m: add(p[CITY]["history"], "2026-03"),
    ),
    "residual of a past month": (
        *("hierarchy", "residual-differs"),
        lambda p, m: source(m, "city", "2026-03").update(unassigned=9),
    ),
    "Brazil without a month that has a file": (
        *("hierarchy", "lost-observation"),
        lambda p, m: p["BR"]["history"].update({"2026-04": None}),
    ),
    "a UF without a month that has a file": (
        *("hierarchy", "incomplete-country"),
        lambda p, m: p["RO"]["history"].update({"2026-04": None}),
    ),
    "a place that IBGE does not have": (
        *("places", "place-unknown"),
        lambda p, m: p.update({"5199999": copy.deepcopy(p[CITY]) | {"id": "5199999"}}),
    ),
    "the UF of a place": (
        *("place-shape", "invalid-place"),
        lambda p, m: p[CITY].update(uf="SP"),
    ),
    "a negative residual": (
        *("place-shape", "invalid-place"),
        lambda p, m: p[CITY].update(unassigned=-1),
    ),
    "another month in the history": (
        *("place-shape", "invalid-place"),
        lambda p, m: p[CITY]["history"].update({"2024-01": 1}),
    ),
    "types that nobody can read": (
        *("place-shape", "invalid-place"),
        lambda p, m: p[CITY].update(types=None),
    ),
    "a negative count in one past month": (
        *("place-shape", "invalid-place"),
        lambda p, m: p[CITY]["history"].update({"2026-03": -1}),
    ),
    "annual base by type": (
        *("type-sum", "base-types-differ-from-total"),
        lambda p, m: p[CITY]["types"][0].update(previous=0),
    ),
    "total of the manifest": (
        *("headline", "manifest-total"),
        lambda p, m: m.update(total=m["total"] + 1),
    ),
    "areas of the manifest": (
        *("headline", "manifest-areas"),
        lambda p, m: m.update(areas=m["areas"] + 1),
    ),
    "monthly variation": (
        *("variation", "variation-differs"),
        lambda p, m: p[CITY]["monthly"].update(delta=1),
    ),
    "annual percent": (
        *("variation", "variation-differs"),
        lambda p, m: p[CITY]["annual"].update(percent=1.0),
    ),
    "a small error in a percent": (
        *("variation", "variation-differs"),
        lambda p, m: add(p[CITY]["monthly"], "percent", 0.001),
    ),
    "a small error in the share of the UF": (
        *("shares", "share-differs"),
        lambda p, m: add(p[CITY], "parentShare", 0.001),
    ),
    "a small error in the share of a model": (
        *("shares", "share-differs"),
        lambda p, m: add(top(p, CITY, "models")[0], "percent", 0.001),
    ),
    "share of the UF": (
        *("shares", "share-differs"),
        lambda p, m: p[CITY].update(parentShare=1.0),
    ),
    "share of a type": (
        *("shares", "share-differs"),
        lambda p, m: p[CITY]["types"][0].update(percent=1.0),
    ),
    "residual of a UF": (
        *("residual", "residual-differs"),
        lambda p, m: p["SP"].update(unassigned=5),
    ),
    "order of a list": (
        *("ranking-order", "ranking-order"),
        lambda p, m: top(p, CITY, "models").reverse(),
    ),
    "two names of a list exchanged": (
        *("ranking-order", "ranking-order"),
        exchange_first_two,
    ),
    "a name listed twice": (*("ranking-order", "ranking-order"), same_name_twice),
    "a name without vehicles": (
        *("ranking-order", "ranking-order"),
        lambda p, m: top(p, CITY, "models").append(
            {"name": "Z/0", "count": 0, "percent": 0.0}
        ),
    ),
    "others beside a short list": (
        *("ranking-order", "ranking-order"),
        others_of_a_short_list,
    ),
    "eleven names": (*("ranking-order", "ranking-order"), eleven_names),
    "a name with a decomposed accent": (
        *("ranking-labels", "label-not-composed"),
        lambda p, m: top(p, CITY, "models")[0].update(name="VW/GOLA\u0301"),
    ),
    "order of the types": (
        *("place-shape", "types-order"),
        lambda p, m: p[CITY]["types"].reverse(),
    ),
    "a type removed": (
        *("place-shape", "invalid-place"),
        lambda p, m: p[CITY]["types"].pop(),
    ),
    "a type with another name": (
        *("place-shape", "unknown-type"),
        lambda p, m: rename_type(p, "Motocicleta", "Motocicleta elétrica"),
    ),
    "a count that is not a number": (
        *("place-shape", "invalid-place"),
        lambda p, m: p[CITY].update(total=str(p[CITY]["total"])),
    ),
    "a month missing from the history": (
        *("place-shape", "invalid-place"),
        lambda p, m: p[CITY]["history"].pop("2026-02"),
    ),
    "link of the plated fleet": (
        *("place-shape", "unofficial-link"),
        lambda p, m: p[CITY].update(source="https://example.org/"),
    ),
    "link of RENAVAM": (
        *("place-shape", "unofficial-link"),
        lambda p, m: p[CITY].update(modelSource=None),
    ),
    "name of Brazil": (
        *("place-names", "other-name"),
        lambda p, m: p["BR"].update(name="Argentina"),
    ),
    "name of a UF": (
        *("place-names", "other-name"),
        lambda p, m: p["MT"].update(name="mato-grosso"),
    ),
    "RENAVAM of a UF": (
        *("renavam-hierarchy", "renavam-parts-differ"),
        lambda p, m: p["MT"].update(modelTotal=p["MT"]["modelTotal"] + 1),
    ),
    "RENAVAM without a place": (
        *("renavam-hierarchy", "local-unassigned"),
        lambda p, m: add(p[CITY], "modelUnassigned"),
    ),
    "assigned part of RENAVAM": (
        *("renavam-hierarchy", "assigned-differs"),
        lambda p, m: add(source(m, "models"), "assigned"),
    ),
    "unassigned part of RENAVAM": (
        *("renavam-hierarchy", "unassigned-differs"),
        lambda p, m: add(source(m, "models"), "unassigned"),
    ),
    "total of the fuel table": (
        *("renavam-hierarchy", "control-total"),
        lambda p, m: add(source(m, "models-control"), "total"),
    ),
    "places with two counts": (
        *("renavam-hierarchy", "differing-places"),
        lambda p, m: source(m, "models").update(differingPlaces=1),
    ),
    "unknown brands of a UF": (
        *("ranking-hierarchy", "unknown-parts-differ"),
        lambda p, m: unknown(p, "MT"),
    ),
    "a brand that the UF does not have": (
        *("ranking-hierarchy", "larger-than-parent"),
        lambda p, m: top(p, CITY, "brands")[0].update(name="Ferrari"),
    ),
    "rejected rows": (
        *("source-identity", "rejected-rows"),
        lambda p, m: source(m, "city").update(rejected=7),
    ),
    "a source without an identifier": (
        *("source-identity", "id-not-in-address"),
        lambda p, m: source(m, "models").pop("id"),
    ),
    "a source of another year": (
        *("source-identity", "source-outside-window"),
        lambda p, m: source(m, "city", "2026-05").update(month="2025-05"),
    ),
    "a RENAVAM source of an earlier month": (
        *("source-identity", "source-outside-window"),
        lambda p, m: m["sources"].append(
            dict(source(m, "models-control"), month="2026-05", sha256="1" * 64)
        ),
    ),
    "half of a month": (
        *("calendar-coverage", "incomplete-pair"),
        lambda p, m: m["sources"].remove(source(m, "state", "2026-03")),
    ),
    "no RENAVAM source": (
        *("calendar-coverage", "missing-current"),
        lambda p, m: m["sources"].remove(source(m, "models")),
    ),
    "one file for two months": (
        *("source-identity", "one-file-two-periods"),
        lambda p, m: source(m, "city", "2026-03").update(
            sha256=source(m, "city", "2026-02")["sha256"]
        ),
    ),
    "an identifier of another file": (
        *("source-identity", "id-not-in-address"),
        lambda p, m: source(m, "city").update(id="other"),
    ),
    "an address with a query": (
        *("source-identity", "unofficial-address"),
        lambda p, m: source(m, "city").update(url=source(m, "city")["url"] + "?a=1"),
    ),
    "a source listed twice": (
        *("source-identity", "repeated-source"),
        lambda p, m: m["sources"].append(dict(source(m, "city"))),
    ),
    "an address of another host": (
        *("source-identity", "unofficial-address"),
        lambda p, m: source(m, "city").update(url="https://example.org/a.xlsx"),
    ),
    "a digest with another length": (
        *("source-identity", "invalid-digest"),
        lambda p, m: source(m, "city").update(sha256="abc"),
    ),
    "a review date before the month": (
        *("edition-metadata", "review-date"),
        lambda p, m: m.update(reviewed="2026-09-30"),
    ),
    "a review date that is not a date": (
        *("edition-metadata", "review-date"),
        lambda p, m: m.update(reviewed="never"),
    ),
    "a delta that is not an integer": (
        *("variation", "variation-differs"),
        lambda p, m: p[CITY]["annual"].update(delta=float(p[CITY]["annual"]["delta"])),
    ),
    "numbers of a month without a source": (
        *("calendar-coverage", "published-without-source"),
        lambda p, m: m.update(
            sources=[s for s in m["sources"] if s["month"] != "2026-03"]
        ),
    ),
    "total of one past source": (
        *("source-figures", "total-differs"),
        lambda p, m: source(m, "state", "2026-02").update(total=1),
    ),
    "residual of one past source": (
        *("source-figures", "unassigned-differs"),
        lambda p, m: source(m, "state", "2026-02").update(unassigned=9),
    ),
}

REVIEW = {
    "unknown rules": (
        *("edition-metadata", "rules-not-known"),
        lambda p, m: source(m, "models").update(rules="renavam-brands-v9"),
    ),
    "address with the year before": (
        *("source-identity", "address-names-no-period"),
        lambda p, m: year_before(source(m, "city", "2026-05")),
    ),
    "a name in small letters": (
        *("place-names", "name-style"),
        lambda p, m: p[CITY].update(name="sorriso"),
    ),
}


class EditionOnly(Case):
    def test_a_coherent_edition_has_no_row(self):
        self.assertEqual((judge().found, judge().verdict), (set(), "pass"))
        full = judge(sources=True, deep=True)
        self.assertEqual((full.found, full.verdict), (set(), "pass"))
        examined = {name: c["examined"] for name, c in full.checks.items()}
        self.assertEqual(examined, EXAMINED)

    def test_one_wrong_value_for_each_check(self):
        for status, cases in (("divergence", EDITION), ("review", REVIEW)):
            for title, (check, label, change) in cases.items():
                with self.subTest(title):
                    report = judge(change)
                    self.assertIn((check, label, status), report.found)
                    self.assertEqual(report.verdict, status)

    def test_a_place_that_cannot_be_read_stops_the_arithmetic(self):
        report = judge(EDITION["a negative residual"][2])
        self.assertNotIn("type-sum", report.checks)

    def test_a_missing_or_invalid_country_stops_before_arithmetic(self):
        for title, change in (
            ("missing", lambda p, m: p.pop("BR")),
            ("invalid", lambda p, m: p["BR"].update(total="bad")),
        ):
            with self.subTest(title):
                report = judge(change)
                self.assertIn(("place-shape", "no-country", "divergence"), report.found)
                self.assertNotIn("type-sum", report.checks)

    def test_bytes_after_the_archive(self):
        """The API and the importer refuse such an archive."""
        real = shared() / "edition"
        manifest = json.loads((real / "manifest.json").read_bytes())
        raw = (real / (manifest["sha256"] + ".json.gz")).read_bytes()
        for more in (b"x", gzip.compress(b"{}")):
            self.setUp()
            folder = self.root / "edition"
            folder.mkdir()
            manifest["sha256"] = hashlib.sha256(raw + more).hexdigest()
            (folder / (manifest["sha256"] + ".json.gz")).write_bytes(raw + more)
            (folder / "manifest.json").write_text(json.dumps(manifest))
            self.assertEqual(self.verify(shared(), edition=folder), 2)
            self.assertIn("invalid-archive", self.stderr)

    def test_wrong_kinds_of_value_have_a_class(self):
        """Never `internal`: the operator has to know which file is bad."""

        def deep(value):
            for _ in range(5000):
                value = [value]
            return value

        for title, change in {
            "id": lambda m: source(m, "city").update(id=True),
            "label": lambda m: source(m, "models")["unassignedByLabel"].update(a=None),
            "huge": lambda m: m.update(total=10**400),
            "rows": lambda m: source(m, "city").update(rows=-1),
            "surrogate": lambda m: m.update(areas="\ud800"),
            "month": lambda m: source(m, "city").update(month=[]),
            "float": lambda m: m.update(total=float(m["total"])),
        }.items():
            with self.subTest(title):
                self.setUp()
                folder = self.root / "edition"
                folder.mkdir()
                real = shared() / "edition"
                manifest = json.loads((real / "manifest.json").read_bytes())
                name = manifest["sha256"] + ".json.gz"
                (folder / name).write_bytes((real / name).read_bytes())
                change(manifest)
                (folder / "manifest.json").write_text(json.dumps(manifest))
                self.assertEqual(self.verify(shared(), edition=folder), 2)
                self.assertIn("invalid-manifest", self.stderr)
        self.setUp()
        text = "[" * 60000 + "]" * 60000
        folder = self.root / "deep"
        folder.mkdir()
        (folder / "manifest.json").write_text(text)
        self.assertEqual(self.verify(shared(), edition=folder), 2)
        self.assertIn("invalid-manifest", self.stderr)


class Sheets(Case):
    """The edition is right. One official cell is not, or is written another way."""

    def check(self, files=(), corpus=None):
        self.setUp()
        corpus = corpus or Corpus()
        corpus.files.update(files)
        folder = pointed(self.root / "case", corpus, Corpus())
        return self.verify(folder, "--deep")

    def state_rows(self, change, month=MONTH):
        rows = World().state_rows(month)
        change(rows)
        return {(month, "state"): workbook(rows)}

    def test_one_cell_of_the_uf_table(self):
        def total(rows):
            row = next(r for r in rows if r[0] == "Mato Grosso")
            row[1] += 1

        def kinds(rows):
            row = next(r for r in rows if r[0] == "Mato Grosso")
            row[2] += 1
            row[4] -= 1

        for change, wanted in (
            (total, {"state-history"}),
            (kinds, {"state-types", "city-state-types"}),
        ):
            self.assertEqual(self.check(self.state_rows(change)), 1)
            self.assertLessEqual(wanted, {r["check"] for r in self.rows()})

    def test_a_past_uf_total(self):
        def change(rows):
            next(r for r in rows if r[0] == "Mato Grosso")[1] += 1

        self.assertEqual(self.check(self.state_rows(change, "2026-02")), 1)
        rows = [r for r in self.rows() if r["check"] == "state-history"]
        self.assertEqual([(r["code"], r["month"]) for r in rows], [("MT", "2026-02")])

    def test_regions_absent_are_missing_evidence(self):
        regions = {"Norte", "Nordeste", "Sudeste", "Sul", "Centro-Oeste"}

        def remove(names):
            return self.state_rows(
                lambda rows: rows.__setitem__(
                    slice(None), [r for r in rows if r[0] not in names]
                )
            )

        self.assertEqual(self.check(remove(regions)), 3)
        self.assertEqual(self.classes(), {"no-regional-subtotals"})
        self.assertEqual(self.check(remove({"Sul"})), 3)
        self.assertEqual(self.classes(), {"region-missing"})

    def test_shares_with_fewer_digits_or_in_percent(self):
        def rounded(form, scale=1):
            def change(rows):
                row = next(r for r in rows if len(r) > 1 and r[1] == "100%")
                whole = next(r for r in rows if r[0] == "Brasil" and len(r) > 2)
                for i in range(2, len(row)):
                    row[i] = Raw(form.format(scale * whole[i] / whole[1]))

            return self.state_rows(change)

        for form, scale in (
            ("{:.6f}", 1),
            ("{:.2f}", 1),
            ("{:.6f}", 100),
            ("{:.2f}", 100),
        ):
            with self.subTest(form, scale=scale):
                self.setUp()
                self.assertEqual(self.check(rounded(form, scale)), 0, self.stdout)

    def test_the_second_table_has_a_period_and_a_total(self):
        def other_title(rows):
            row = next(r for r in rows if str(r[0]).startswith("Tabela 2"))
            row[0] = row[0][:-8] + "Set/2025"

        def words(rows):
            row = next(r for r in rows if str(r[0]).startswith("Tabela 2"))
            row[0] = row[0].replace("Percentagem", "Quantidade")

        def total(rows):
            next(r for r in rows if len(r) > 1 and r[1] == "100%")[1] = "87%"

        for change, code, label in (
            (other_title, 1, "other-period"),
            (words, 3, "title-changed"),
            (total, 1, "share-differs"),
        ):
            with self.subTest(change.__name__):
                self.assertEqual(self.check(self.state_rows(change)), code)
                self.assertEqual(self.classes(), {label})

    def test_a_second_title_with_another_cell(self):
        """The first cell says where the second table starts."""

        def change(rows):
            next(r for r in rows if "Tabela 2" in str(r[0])).append("dados finais")

        self.assertEqual(self.check(self.state_rows(change)), 3)
        self.assertEqual(self.classes(), {"title-changed"})

    def test_a_missing_or_partial_percentage_table_is_unverified(self):
        def no_table(rows):
            cut = next(i for i, r in enumerate(rows) if "Tabela 2" in str(r[0]))
            del rows[cut:]

        def no_shares(rows):
            cut = next(i for i, r in enumerate(rows) if len(r) > 1 and r[1] == "100%")
            del rows[cut:]

        for title, change in (("no table", no_table), ("no shares", no_shares)):
            with self.subTest(title):
                self.assertEqual(self.check(self.state_rows(change)), 3)
                self.assertIn("no-percentage-table", self.classes())
                self.assertEqual(
                    self.checks()["national-shares"]["status"], "unverified"
                )

    def test_a_city_written_in_two_ways_in_the_fuel_table(self):
        rows = World().fuel_rows(MONTH)
        for row in rows:
            if row[2] == "DIESEL":
                row[1] = row[1].title()
        files = {(MONTH, "models-control"): workbook(rows)}
        self.assertEqual(self.check(files), 0, self.stdout)

    def test_the_uf_written_in_another_way(self):
        """The importer accepts names, codes and small letters in every table."""
        names = synthetic.state_names()
        world = World()
        cities = world.city_rows(MONTH)
        for form in (lambda uf: names[uf].upper(), str.lower):
            rows = [[form(r[0]), *r[1:]] if r[0] in names else r for r in cities]
            self.assertEqual(
                self.check({(MONTH, "city"): workbook(rows)}), 0, self.stdout
            )
        codes = {name: uf for uf, name in names.items()}
        rows = [[codes.get(r[0], r[0]), *r[1:]] for r in world.state_rows(MONTH)]
        self.assertEqual(self.check({(MONTH, "state"): workbook(rows)}), 0, self.stdout)

    def test_a_uf_that_nobody_knows_is_an_unknown_layout(self):
        rows = [["XX", *r[1:]] if r[0] == "MT" else r for r in World().city_rows(MONTH)]
        self.assertEqual(self.check({(MONTH, "city"): workbook(rows)}), 3)
        self.assertEqual(self.classes(), {"unreadable-layout"})

    def test_one_original_renavam_row(self):
        corpus = Corpus()
        rows = corpus.world.model_text(MONTH).decode().splitlines(keepends=True)
        for title, change, wanted in (
            ("another name", lambda t: t.replace("/", "/X ", 1), "raw-rankings"),
            ("one row less", None, "raw-totals"),
        ):
            with self.subTest(title):
                text = list(rows)
                at = next(i for i, r in enumerate(text) if "SORRISO" in r)
                if change:
                    text[at] = change(text[at])
                else:
                    del text[at]
                corpus = Corpus()
                corpus.set_models("".join(text).encode())
                self.assertEqual(self.check(corpus=corpus), 1, self.stdout)
                self.assertIn(wanted, {r["check"] for r in self.rows()})

    def test_deep_reads_the_original_rows_and_not_the_edition(self):
        def change(places, _):
            for code in (CITY, "MT", "BR"):
                move(places, code, "models")

        folder = self.corpus("moved", Corpus(), mutate=change)
        self.assertEqual(self.verify(folder), 0, self.stdout)
        self.assertEqual(self.verify(folder, "--deep"), 1)
        self.assertEqual({r["check"] for r in self.rows()}, {"raw-rankings"})

    def test_the_rows_and_the_total_that_the_manifest_declares(self):
        for kind in ("city", "state", "models", "models-control"):
            with self.subTest(kind):
                self.setUp()

                def change(_, manifest, kind=kind):
                    source(manifest, kind)["rows"] += 1

                folder = self.corpus("rows", Corpus(), mutate=change)
                self.assertEqual(self.verify(folder, "--deep"), 1)
                found = {(r["check"], r["source"]) for r in self.rows()}
                self.assertEqual(found, {("source-rows", kind)})

    def test_missing_current_month_pair_is_a_divergence(self):
        def drop_current(_, manifest):
            manifest["sources"] = [
                s
                for s in manifest["sources"]
                if not (s["month"] == MONTH and s["kind"] in ("city", "state"))
            ]

        report = judge(drop_current)
        self.assertIn(
            ("calendar-coverage", "missing-current", "divergence"), report.found
        )

    def test_missing_sources_leave_official_checks_unverified(self):
        folder = self.corpus("empty-src", Corpus())
        for path in (folder / "sources").iterdir():
            path.unlink()
        self.assertEqual(self.verify(folder, "--deep"), 3)
        checks = self.checks()
        for name in ("city-history", "state-history", "raw-totals", "raw-rankings"):
            self.assertEqual(checks[name]["status"], "unverified", name)

    def test_non_dict_and_invented_variation_are_reported(self):
        def bad_monthly(places, _):
            places[CITY]["monthly"] = "bad"
            places[CITY]["history"]["2025-10"] = None
            places[CITY]["annual"] = {"delta": 1, "percent": 0.0}

        report = judge(bad_monthly)
        monthly = next(
            r
            for r in report.rows
            if r["check"] == "variation" and r["type"] == "monthly"
        )
        annual = next(
            r
            for r in report.rows
            if r["check"] == "variation" and r["type"] == "annual"
        )
        self.assertIsNone(monthly["observed"])
        self.assertEqual(annual["class"], "invented-variation")

    def test_title_without_period_and_second_table_source(self):
        def no_period(rows):
            rows[0][0] = "Frota por Município"

        self.assertEqual(
            self.check(
                {
                    (MONTH, "city"): workbook(
                        World().city_rows(MONTH, title="Frota por Município")
                    )
                }
            ),
            3,
        )
        self.assertIn("no-period", self.classes())

        def second_other_period(rows):
            row = next(r for r in rows if str(r[0]).startswith("Tabela 2"))
            row[0] = row[0][:-8] + "Set/2025"

        self.assertEqual(self.check(self.state_rows(second_other_period)), 1)
        row = next(r for r in self.rows() if r["class"] == "other-period")
        self.assertEqual(row["source"], "state")


if __name__ == "__main__":
    unittest.main()
