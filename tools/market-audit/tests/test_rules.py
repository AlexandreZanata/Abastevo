"""Both sides of each limit, and one wrong figure in each official file."""

import unittest
from unittest.mock import patch

from support import Case, judge, pointed, shared
from test_checks import CITY, MONTH, World, move, top, workbook

from market_audit import renavam, synthetic
from market_audit import verify as verify_module
from market_audit.edition import Edition
from market_audit.places import Geography, match
from market_audit.synthetic import Corpus, Raw
from market_audit.verify import Verifier

OTHER, BASE = "5107909", "2025-10"
BREAK, FAR = ("series", "total-break"), ("bases-relation", "bases-far-apart")


class Limits(unittest.TestCase):
    """The numbers of the class table in README."""

    def test_a_break_of_the_total(self):
        def breaks(code, old, new):
            history = {"2026-02": old, "2026-03": new}
            report = judge(lambda p, m: p[code]["history"].update(history))
            found = {(r["class"], r["month"], r["code"]) for r in report.rows}
            return ("total-break", "2026-03", code) in found

        for code, old, new, wanted in (
            (CITY, 1000, 799, True),
            (CITY, 1000, 801, False),
            (CITY, 1000, 1201, True),
            (CITY, 1000, 1199, False),
            (CITY, 10, 109, False),
            (CITY, 10, 110, True),
            ("BR", 1_000_000, 949_000, True),
            ("BR", 1_000_000, 951_000, False),
        ):
            with self.subTest((code, old, new)):
                self.assertEqual(breaks(code, old, new), wanted)

    def test_the_distance_between_the_two_bases(self):
        for code, plated, other, wanted in (
            (CITY, 10_000, 9_490, True),
            (CITY, 10_000, 9_510, False),
            (CITY, 1000, 901, False),
            ("BR", 20_000, 20_210, True),
            ("BR", 20_000, 20_190, False),
        ):
            with self.subTest((code, plated, other)):
                counts = {"total": plated, "modelTotal": other}
                report = judge(lambda p, m, c=code, n=counts: p[c].update(n))
                self.assertEqual((*FAR, "review") in report.found, wanted)

    def test_one_equal_place_is_not_a_repeated_month(self):
        def change(places, _):
            history = places[CITY]["history"]
            history["2026-03"] = history["2026-02"]

        self.assertNotIn("repeated-month", {c for _, c, _ in judge(change).found})

    def test_usual_letters_of_an_official_label(self):
        report = judge(
            lambda p, m: top(p, CITY, "models")[0].update(name="REB/1ª SÉRIE Nº 2")
        )
        self.assertNotIn("unusual-character", {c for _, c, _ in report.found})

    def verifier(self):
        folder = shared()
        return Verifier(
            Edition(folder / "edition"), None, Geography(folder / "ibge.json")
        )

    def test_a_place_that_looks_like_another_one(self):
        def found(before, after, other):
            v = self.verifier()
            v.exchanged("2026-02", {CITY: (before, [before]), OTHER: (other, [other])})
            v.exchanged("2026-03", {CITY: (after, [after]), OTHER: (other, [other])})
            return [r["code"] for r in v.report.rows]

        self.assertEqual(found(100, 1000, 1010), [CITY])
        self.assertEqual(found(100, 1000, 1540), [])
        self.assertEqual(found(1000, 1150, 1150), [CITY])
        self.assertEqual(found(1000, 1099, 1099), [])

    def test_a_break_of_a_national_type(self):
        for old, new, wanted in ((10, 60, 0), (1000, 760, 1), (1000, 850, 0)):
            v = self.verifier()
            v.types = ["A", "B"]
            v.type_series("2026-02", [old, 5])
            v.type_series("2026-03", [new, 5])
            self.assertEqual(len(v.report.rows), wanted, (old, new))

    def test_close_with_zero_total_accepts_only_none(self):
        self.assertTrue(verify_module.close(None, 0, 0))
        self.assertFalse(verify_module.close(0.0, 0, 0))
        self.assertFalse(verify_module.close(100.0, 1, 0))

    def test_a_place_with_zero_vehicles_has_none_shares(self):
        def zero_city(places, _):
            city = places[CITY]
            city["total"] = 0
            city["history"][MONTH] = 0
            city["modelTotal"] = 0
            city["monthly"]["delta"] = -city["history"]["2026-09"]
            city["monthly"]["percent"] = round(
                city["monthly"]["delta"] * 100 / city["history"]["2026-09"], 8
            )
            city["annual"]["delta"] = -city["history"]["2025-10"]
            city["annual"]["percent"] = round(
                city["annual"]["delta"] * 100 / city["history"]["2025-10"], 8
            )
            city["parentShare"] = 0
            for item in city["types"]:
                item["count"] = 0
                item["percent"] = None
            for kind in ("brands", "models"):
                city[kind]["top"] = []
                city[kind]["other"] = 0
                city[kind]["unknown"] = 0

        report = judge(zero_city)
        self.assertNotIn("shares", {c for c, _, _ in report.found})


class Labels(unittest.TestCase):
    """A spelling that is not of IBGE needs one possible place."""

    def match(self, labels, candidates, **known):
        lines = [("MT", label, value) for label, value in labels]
        geography = Geography(shared() / "ibge.json")
        return match(lines, geography, candidates, lambda v: v[0], **known)

    def test_two_places_with_one_count(self):
        labels, counts = (("A", (5, 1)), ("B", (5, 2))), {CITY: 5, OTHER: 5}
        found = self.match(labels, counts)
        self.assertEqual((found.rows, len(found.ambiguous)), ({}, 2))
        self.assertEqual(found.doubtful, {CITY, OTHER})
        known = {("MT", "A"): OTHER, ("MT", "B"): CITY}
        found = self.match(labels, counts, known=known)
        self.assertEqual(found.rows, {OTHER: (5, 1), CITY: (5, 2)})

    def test_one_label_and_two_free_places(self):
        counts = {CITY: 5, OTHER: 6}
        self.assertEqual(self.match((("A", (5, 1)),), counts).rows, {CITY: (5, 1)})
        found = self.match((("A", (7, 1)),), counts)
        self.assertEqual((found.rows, len(found.unresolved)), ({}, 1))


class Reading(Case):
    """One edition over official files that the importer would have refused."""

    def read(self, files, **options):
        self.setUp()
        corpus = Corpus()
        corpus.files.update(files)
        folder = pointed(self.root / "case", corpus, Corpus())
        return judge(folder=folder, sources=True, **options)

    def found(self, files, *wanted, **options):
        report = self.read(files, **options)
        self.assertLessEqual({(*w, "divergence") for w in wanted}, report.found)

    def sheet(self, kind, change, month=MONTH):
        rows = getattr(World(), {"models-control": "fuel"}.get(kind, kind) + "_rows")(
            month
        )
        change(rows)
        return {(month, kind): workbook(rows)}


class Official(Reading):
    """The published numbers are right and one official figure is not."""

    def test_the_types_of_a_uf_one_year_before(self):
        def change(rows):
            row = next(r for r in rows if r[0] == "Mato Grosso")
            row[2] += 1
            row[4] -= 1

        self.found(self.sheet("state", change, BASE), ("state-types", "count-mismatch"))

    def test_a_uf_that_is_absent(self):
        def change(rows):
            rows[:] = [r for r in rows if r[0] != "Mato Grosso"]

        self.found(self.sheet("state", change), ("state-history", "state-missing"))

    def test_an_unknown_row_in_the_uf_table(self):
        def change(rows):
            rows.insert(5, ["Guanabara", 21, *[1] * 21])

        self.found(self.sheet("state", change), ("place-labels", "unknown-label"))

    def test_the_national_row_of_the_percentage_table(self):
        def change(rows):
            first = next(i for i, r in enumerate(rows) if "Tabela 2" in str(r[0]))
            rows[first + 2][2] += 1

        self.found(
            self.sheet("state", change), ("national-shares", "second-table-differs")
        )

    def test_a_share_that_is_a_little_wrong(self):
        def change(rows):
            row = next(r for r in rows if len(r) > 1 and r[1] == "100%")
            row[2] = Raw(repr(float(row[2]) + 1e-6))

        self.found(self.sheet("state", change), ("national-shares", "share-differs"))

    def test_types_that_do_not_add_up_to_the_municipal_total(self):
        def change(rows):
            next(r for r in rows if r[1:2] == ["SORRISO"])[3] += 1

        self.found(
            self.sheet("city", change, "2026-04"),
            ("city-types", "official-types-differ"),
            ("city-state-types", "tables-disagree"),
        )

    def test_a_place_written_twice_and_one_that_ibge_does_not_have(self):
        def change(rows):
            rows.append(list(next(r for r in rows if r[1:2] == ["SORRISO"])))
            rows.append(["MT", "NOVA SORRISO", 21, *[1] * 21])

        self.found(
            self.sheet("city", change),
            ("place-labels", "repeated-row"),
            ("place-labels", "unknown-label"),
            ("source-rows", "rows-differ"),
            ("source-rows", "total-differs"),
        )

    def test_the_official_row_without_a_municipality(self):
        def change(rows):
            rows[-1][2] += 1
            rows[-1][3] += 1

        self.found(
            self.sheet("city", change), ("residual", "official-residual-differs")
        )

    def test_the_fuel_table(self):
        def unplaced(rows):
            rows[-1][3] += 1

        for label, change in (
            ("repeated-row", lambda rows: rows.append(list(rows[1]))),
            ("unplaced-differs", unplaced),
            ("grand-total-differs", lambda rows: rows.append([None, None, None, 5])),
        ):
            with self.subTest(label):
                self.found(self.sheet("models-control", change), ("fuel-total", label))

    def test_a_grand_total_that_is_right(self):
        """August 2026 has such a row. This tool reads it, unlike the importer."""

        def change(rows):
            rows.append([None, None, None, sum(r[3] for r in rows[1:])])

        report = self.read(self.sheet("models-control", change))
        self.assertEqual((report.found, report.verdict), (set(), "pass"))


class Deep(Reading):
    """--deep must be able to fail. The sums of the edition stay right."""

    def test_a_listed_count(self):
        report = judge(lambda p, m: move(p, CITY, "models"), sources=True, deep=True)
        found = ("raw-rankings", "count-mismatch", "divergence")
        self.assertIn(found, report.found)

    def test_a_listed_name_counted_as_unknown(self):
        def change(places, _):
            ranks = places[CITY]["models"]
            ranks["unknown"] += ranks["top"].pop()["count"]

        report = judge(change, sources=True, deep=True)
        for label in ("unknown-out-of-range", "larger-description-omitted"):
            self.assertIn(("raw-rankings", label, "divergence"), report.found)

    def test_a_file_that_changes_while_it_is_read(self):
        with patch.object(verify_module, "stamp", side_effect=[1, 2]):
            report = judge(sources=True, deep=True)
        self.assertEqual(report.verdict, "incomplete")
        self.assertEqual({s for _, _, s in report.found}, {"unverified"})

    def text(self, change=lambda text: text, month=MONTH):
        body = change(World().model_text(MONTH).decode()).encode()
        raw = synthetic.archive([(synthetic.model_member(month), body)])
        return {(MONTH, "models"): raw}

    def test_a_member_of_another_month(self):
        report = self.read(self.text(month="2026-09"), deep=True)
        found = ("source-files", "unreadable-layout", "unverified")
        self.assertIn(found, report.found)

    def test_the_range_of_the_unknown_count(self):
        """Bare brands and missing names may be unknown. The rest may not."""
        place = {"models": {"top": [{"name": "VW/GOL"}]}}
        counts = {"VW/GOL": 9, "KASINSKI": 4, None: 3, "FORD/KA": 2}
        self.assertEqual(renavam._judge(place, counts), ({"VW/GOL": 9}, (3, 7), 2))
        for label in ("Sem Informação", "Não Identificado", "Não se Aplica"):
            self.assertIsNone(renavam._label(label.encode()))

    def test_one_vehicle_more_in_two_rows(self):
        def change(text):
            line = next(v for v in text.split("\r\n") if ";SORRISO;" in v)
            start, _, count = line.rpartition(" ")
            text = text.replace(line, f"{start} {int(float(count)) + 1}.0", 1)
            return text.replace(" 11.0", " 12.0")

        self.found(
            self.text(change),
            ("raw-totals", "count-mismatch"),
            ("raw-totals", "unplaced-differs"),
            ("source-rows", "total-differs"),
            deep=True,
        )


if __name__ == "__main__":
    unittest.main()
