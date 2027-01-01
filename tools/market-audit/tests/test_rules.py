"""Both sides of each limit, and one wrong figure in each official file."""

import unittest
from unittest.mock import patch

from support import Case, judge, pointed, shared
from test_checks import CITY, MONTH, World, move, top, workbook

from market_audit import renavam, synthetic
from market_audit import verify as verify_module
from market_audit.edition import Edition
from market_audit.places import COUNTS, LAST, Geography, match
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

    def test_exchanged_ignores_moves_below_jump_limit(self):
        self.assertEqual(list(verify_module.exchanged([10, 20], [20, 10])), [])

    def test_scope_reports_requested_checks(self):
        plain = judge(sources=False, deep=False)
        self.assertEqual(
            plain.scope, {"sources": "not requested", "renavamRows": "not requested"}
        )
        full = judge(sources=True, deep=True)
        self.assertEqual(
            full.scope, {"sources": "read again", "renavamRows": "read again"}
        )

    def test_full_parent_ranking_caps_unlisted_child_brands(self):
        def fill_top_ten(places, _):
            mt = places["MT"]["brands"]
            br = places["BR"]["brands"]
            mt["top"] = [
                {"name": f"B{i}", "count": 20 - i, "percent": 0.0} for i in range(10)
            ]
            mt["other"] = 100
            mt["unknown"] = 0
            places["MT"]["modelTotal"] = sum(t["count"] for t in mt["top"]) + 100
            for code, place in places.items():
                if len(code) == 7 and place["uf"] == "MT":
                    place["brands"]["top"] = (
                        [{"name": "SMALL", "count": 11, "percent": 0.0}]
                        if code == CITY
                        else []
                    )
                    place["brands"]["other"] = 0
                    place["brands"]["unknown"] = place["modelTotal"] - (
                        11 if code == CITY else 0
                    )
            br["top"] = list(mt["top"])

        report = judge(fill_top_ten)
        self.assertNotIn(
            ("MT", "brands"),
            {
                (r["code"], r["type"])
                for r in report.rows
                if r["class"] == "larger-than-parent"
            },
        )

    def test_verify_labels_ambiguous_crossed_and_unknown_range_bounds(self):
        from market_audit.places import styled

        self.assertEqual(styled("D'Oeste'", "D'OESTE'"), "")
        self.assertEqual(styled("Vila Do Sul", "VILA DO SUL"), "small")
        self.assertEqual(styled("vila do sul", "VILA DO SUL"), "capitals")
        self.assertEqual(styled("Sant'ana", "SANT'ANA"), "capitals")

        # Two equal-valued unusual spellings resolve by likeness without known map.
        geography = Geography(shared() / "ibge.json")
        lines = [("MT", "SORRISO X", (5, 1)), ("MT", "SINOP X", (5, 1))]
        found = match(lines, geography, {CITY: 5, OTHER: 5}, lambda v: v[0])
        self.assertEqual(found.rows[CITY][0], 5)
        self.assertEqual(found.rows[OTHER][0], 5)
        self.assertEqual(found.spellings[CITY]["label"], "SORRISO X")
        self.assertEqual(found.spellings[OTHER]["label"], "SINOP X")

        # Unknown count strictly below least reports expected == least.
        def low_unknown(places, _):
            places["BR"]["models"]["unknown"] = 0

        report = judge(low_unknown, sources=True, deep=True)
        row = next(r for r in report.rows if r["class"] == "unknown-out-of-range")
        self.assertGreater(row["expected"], row["observed"])

        # Ambiguous municipal labels emit ambiguous-label and avoid false count errors.
        world = World()
        world.names[CITY] = "ALFA"
        world.names[OTHER] = "BETA"
        old_city = world.counts(MONTH, CITY)
        old_other = world.counts(MONTH, OTHER)
        target = sum(old_city)
        diff = target - sum(old_other)
        if diff > 0:
            world.revise(MONTH, OTHER, 0, old_other[0] + diff)
        elif diff < 0:
            world.revise(MONTH, CITY, 0, old_city[0] - diff)
        # Ensure distinct type vectors so ambiguity cannot be auto-paired.
        import tempfile
        from pathlib import Path

        rows = world.city_rows(MONTH)
        corpus_ambig = Corpus()
        corpus_ambig.files[(MONTH, "city")] = workbook(rows)
        with tempfile.TemporaryDirectory() as tmp:
            folder = pointed(
                Path(tmp) / "ambig",
                corpus_ambig,
                Corpus(),
            )
            v_ambig = Verifier(
                Edition(folder / "edition"),
                None,
                Geography(folder / "ibge.json"),
            )
            v_ambig.types = list(verify_module.TYPES)
            v_ambig.places[CITY]["history"][MONTH] = target
            v_ambig.places[OTHER]["history"][MONTH] = target
            v_ambig.city_month(
                MONTH, verify_module.workbook.city_sheet(workbook(rows), v_ambig.types)
            )
        self.assertIn("ambiguous-label", {r["class"] for r in v_ambig.report.rows})
        self.assertNotIn(
            "invented-observation", {r["class"] for r in v_ambig.report.rows}
        )

    def test_verify_spellings_table_and_state_exchanged_types(self):
        v = self.verifier()
        v.types = ["A", "B"]
        v.states = {"MT": [1000, 10]}
        sheet = type(
            "S",
            (),
            {
                "repeated": [],
                "brazil": (1010, [10, 1000]),
                "states": {"MT": (1010, [10, 1000])},
                "regions": {},
                "national": None,
                "shares": None,
                "whole": "",
            },
        )()
        v.state_month("2026-03", sheet, None)
        self.assertIn("types-exchanged", {r["class"] for r in v.report.rows})

        v.spellings[(CITY, "SORRISOX")] = {
            "code": CITY,
            "uf": "MT",
            "label": "SORRISO X",
            "ibge": "SORRISO",
            "evidence": "only code left in the UF",
            "similarity": 0.9,
        }
        v.summary()
        titles = [t["title"] for t in v.report.tables]
        self.assertIn("Labels that are not the IBGE name", titles)

    def test_verify_raw_place_missing_and_invented_observation(self):
        from types import SimpleNamespace

        folder = shared()
        ed = Edition(folder / "edition")
        v = Verifier(ed, None, Geography(folder / "ibge.json"))
        v.types = list(verify_module.TYPES)
        target = folder / "edition/manifest.json"
        v.sources = SimpleNamespace(path=lambda s: (target, ""))
        fake_raw = verify_module.renavam.Rows(
            rows=0,
            total=0,
            unplaced={},
            found=SimpleNamespace(
                rows={},
                repeated=[],
                unresolved=[],
                ambiguous=[],
                crossed=list,
                spellings={},
            ),
            listed={},
            unknown={},
            omitted={},
        )
        with (
            patch.object(verify_module, "stamp", return_value=1),
            patch.object(verify_module.renavam, "read", return_value=fake_raw),
        ):
            v.raw(target)
        self.assertIn("place-missing", {r["class"] for r in v.report.rows})

        # Absent official city row with published 0 emits absence-as-zero;
        # with published > 0 emits invented-observation.
        v2 = Verifier(ed, None, Geography(folder / "ibge.json"))
        v2.types = list(verify_module.TYPES)
        v2.places[CITY]["history"][MONTH] = 5
        v2.places[OTHER]["history"][MONTH] = 0
        empty_sheet = SimpleNamespace(lines=[], control=0)
        v2.city_month(MONTH, empty_sheet)
        by_code = {
            r["code"]: r["class"]
            for r in v2.report.rows
            if r["check"] == "city-history"
        }
        self.assertEqual(by_code[CITY], "invented-observation")
        self.assertEqual(by_code[OTHER], "absence-as-zero")

        # Present official row with published None emits lost-observation.
        v3 = Verifier(ed, None, Geography(folder / "ibge.json"))
        v3.types = list(verify_module.TYPES)
        v3.places[CITY]["history"][MONTH] = None
        sheet_one = SimpleNamespace(lines=[("MT", "SORRISO", 21, [1] * 21)], control=21)
        v3.city_month(MONTH, sheet_one)
        self.assertIn(
            "lost-observation",
            {r["class"] for r in v3.report.rows if r["code"] == CITY},
        )

    def test_verify_labels_crossed_and_zero_residual_ignored(self):
        from types import SimpleNamespace

        folder = shared()
        v = Verifier(Edition(folder / "edition"), None, Geography(folder / "ibge.json"))
        item = {
            "code": CITY,
            "uf": "MT",
            "label": "SINOP",
            "ibge": "SORRISO",
            "evidence": "only code with these counts",
            "similarity": 0.2,
        }
        fake_found = SimpleNamespace(
            rows={},
            repeated=[],
            unresolved=[],
            ambiguous=[],
            crossed=lambda: [item],
            spellings={},
            residual={"SP": (0, [0] * 21)},
            doubtful=set(),
        )
        v.labels(fake_found, MONTH, "city")
        found = {(r["class"], r["status"]) for r in v.report.rows}
        self.assertIn(("labels-crossed", "review"), found)

        # A label of two tables keeps the evidence of the counts, in any order.
        for order in ((LAST, COUNTS), (COUNTS, LAST)):
            v.spellings = {}
            for evidence in order:
                fake_found.spellings = {CITY: item | {"evidence": evidence}}
                v.labels(fake_found, MONTH, "city")
            (entry,) = v.spellings.values()
            self.assertEqual((entry["evidence"], entry["tables"]), (COUNTS, 2))

        v.residuals[MONTH] = {}
        sheet = SimpleNamespace(lines=[], control=0)
        with patch.object(verify_module, "match", return_value=fake_found):
            v.city_month(MONTH, sheet)
        self.assertNotIn(
            "official-residual-differs", {r["class"] for r in v.report.rows}
        )


class Labels(unittest.TestCase):
    """A spelling that is not of IBGE needs one possible place."""

    def match(self, labels, candidates, **known):
        lines = [("MT", label, value) for label, value in labels]
        geography = Geography(shared() / "ibge.json")
        return match(lines, geography, candidates, lambda v: v[0], **known)

    def test_the_first_of_two_equal_labels_is_kept(self):
        labels = [("SORRISO", (5, "a")), ("SORRISO", (6, "b"))]
        found = self.match(labels, {CITY: 5})
        self.assertEqual(found.repeated, [("MT", "SORRISO")])
        self.assertEqual(found.rows, {CITY: (5, "a")})

    def test_two_places_with_one_count(self):
        labels, counts = (("A", (5, 1)), ("B", (5, 2))), {CITY: 5, OTHER: 5}
        found = self.match(labels, counts)
        self.assertEqual((found.rows, len(found.ambiguous)), ({}, 2))
        self.assertEqual(found.doubtful, {CITY, OTHER})
        known = {("MT", "A"): OTHER, ("MT", "B"): CITY}
        found = self.match(labels, counts, known=known)
        self.assertEqual(found.rows, {OTHER: (5, 1), CITY: (5, 2)})

    def test_two_labels_and_one_free_place(self):
        labels = (("A", (5, 1)), ("B", (6, 2)))
        found = self.match(labels, {CITY: 5})
        self.assertEqual(found.rows, {CITY: (5, 1)})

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
