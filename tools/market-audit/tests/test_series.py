"""Accepted inputs that give a wrong or doubtful series. The importer passes them all."""

import shutil
import unittest

from support import Case, without

from market_audit import synthetic
from market_audit.places import Geography, match
from market_audit.synthetic import Corpus, World, workbook

CITY = "5107925"
OTHER = "5107909"


class Series(Case):
    def check(self, files=(), world=None, mutate=None):
        corpus = Corpus(world=world)
        corpus.files.update(files)
        return self.verify(self.corpus("series", corpus, mutate=mutate))

    def doubtful(self, check, label, **options):
        self.assertEqual(self.check(**options), 3, self.stdout)
        self.assert_failed(check, "review")
        self.assertIn(label, self.classes())
        return [r for r in self.rows() if r["class"] == label]

    def test_a_place_missing_from_both_files_of_the_comparison_month(self):
        for month, name in (("2026-09", "monthly"), ("2025-10", "annual")):
            with self.subTest(month):
                self.out = self.root / month / "report"
                self.root = self.root / month
                self.root.mkdir()
                rows = self.doubtful(
                    "series-coverage",
                    "variation-with-another-coverage",
                    files=without(World(), month, CITY),
                )
                found = {(r["code"], r["type"], r["month"]) for r in rows}
                self.assertEqual(found, {("MT", name, month), ("BR", name, month)})
                self.root = self.root.parent

    def test_a_place_missing_from_both_files_of_another_month(self):
        rows = self.doubtful(
            "series-coverage",
            "place-without-observation",
            files=without(World(), "2026-03", CITY),
        )
        self.assertEqual([(r["code"], r["month"]) for r in rows], [(CITY, "2026-03")])
        self.assertNotIn("variation-with-another-coverage", self.classes())

    def test_a_fleet_that_becomes_zero(self):
        world = World()
        for i in range(21):
            world.revise("2026-04", CITY, i, 0)
        rows = self.doubtful("series-coverage", "sudden-zero", world=world)
        self.assertEqual([(r["code"], r["month"]) for r in rows], [(CITY, "2026-04")])

    def test_a_whole_uf_that_becomes_zero(self):
        """The Rust reader accepts it. The Python reference does not build it."""
        code = World().codes[0]

        def mutate(places, _):
            place = places[code]
            lost, place["history"]["2026-04"] = place["history"]["2026-04"], None
            places["RO"]["history"]["2026-04"] = 0
            places["BR"]["history"]["2026-04"] -= lost

        folder = self.corpus("series", Corpus(), mutate=mutate)
        self.assertEqual(self.verify(folder, sources=False), 3)
        rows = {(r["class"], r["code"], r["month"]) for r in self.rows()}
        self.assertIn(("sudden-zero", "RO", "2026-04"), rows)
        self.assertIn(("place-without-observation", code, "2026-04"), rows)

    def test_two_places_with_each_other_s_numbers(self):
        world = World()
        for month in synthetic.window("2026-10"):
            world.revise(month, OTHER, 0, 600)
        a, b = (world.counts("2026-10", c) for c in (CITY, OTHER))
        for i in range(21):
            world.revise("2026-10", CITY, i, b[i])
            world.revise("2026-10", OTHER, i, a[i])
        rows = self.doubtful("exchanged-rows", "looks-like-another-place", world=world)
        self.assertEqual({r["code"] for r in rows}, {CITY, OTHER})

    def test_two_types_with_each_other_s_numbers(self):
        world = World()
        for code in world.codes:
            counts = world.counts("2026-10", code)
            world.revise("2026-10", code, 0, counts[5])
            world.revise("2026-10", code, 5, counts[0])
        for month in synthetic.window("2026-10")[:-1]:
            for code in world.codes:
                world.revise(month, code, 0, 200 + world.codes.index(code))
        for code in world.codes:
            world.revise("2026-10", code, 5, 201 + world.codes.index(code))
        rows = self.doubtful("type-series", "type-break", world=world)
        found = {r["type"]: r["note"] for r in rows}
        self.assertEqual(found["Camioneta"], "closer to Automóvel")

    def test_a_title_with_two_periods(self):
        world = World()
        title = world.city_rows("2026-10")[0][0].replace(
            "OUTUBRO/2026", "SETEMBRO/2026 e OUTUBRO/2026"
        )
        rows = world.city_rows("2026-10", title=title)
        code = self.check(files={("2026-10", "city"): workbook(rows)})
        self.assertEqual(code, 1)
        self.assert_failed("workbook-period")

    def test_a_title_with_another_scope(self):
        world = World()
        title = world.city_rows("2026-10")[0][0].replace(
            "Municípios", "Municípios (parcial)"
        )
        rows = world.city_rows("2026-10", title=title)
        self.doubtful(
            "workbook-scope",
            "title-changed",
            files={("2026-10", "city"): workbook(rows)},
        )

    def test_a_month_with_every_count_doubled(self):
        world = World()
        for code in world.codes:
            for i, n in enumerate(world.counts("2026-05", code)):
                world.revise("2026-05", code, i, 2 * n)
        rows = self.doubtful("total-series", "total-break", world=world)
        found = {(r["code"], r["month"]) for r in rows}
        self.assertLessEqual(
            {("BR", "2026-05"), ("BR", "2026-06"), (CITY, "2026-05")}, found
        )

    def test_a_second_sheet_listed_by_the_workbook(self):
        """The importer opens the only part in the usual folder, whatever it is."""
        world = World()
        raw = workbook(world.city_rows("2026-10"), sheet="xl/worksheets/old.xml")
        self.assertEqual(self.check(files={("2026-10", "city"): raw}), 3)
        self.assert_failed("source-files", "unverified")
        self.assertIn("worksheets", {r["note"] for r in self.rows()})

    def test_a_note_that_appears_below_the_tables(self):
        rows = [
            *World().state_rows("2026-10"),
            ["Dados preliminares, sujeitos a revisão"],
        ]
        self.doubtful(
            "workbook-scope",
            "note-changed",
            files={("2026-10", "state"): workbook(rows)},
        )

    def test_a_renavam_base_far_from_the_plated_fleet(self):
        class Tenfold(World):
            def renavam(self, month, code):
                return [(m, y, 10 * n) for m, y, n in super().renavam(month, code)]

        rows = self.doubtful("bases-relation", "bases-far-apart", world=Tenfold())
        self.assertIn("BR", {r["code"] for r in rows})

    def test_two_sources_with_one_address(self):
        def mutate(_, manifest):
            urls = {s["kind"]: s["url"] for s in manifest["sources"]}
            for source in manifest["sources"]:
                if source["kind"] == "models-control":
                    source["url"] = urls["city"]

        self.assertEqual(self.check(mutate=mutate), 1)
        self.assertIn("one-address-two-files", self.classes())

    def test_a_published_name_that_is_not_the_ibge_name(self):
        def mutate(places, _):
            places[CITY]["name"] = "Sinop"

        self.assertEqual(self.check(mutate=mutate), 1)
        self.assertIn("other-name", self.classes())

    def test_a_roman_number_in_small_letters_is_only_noted(self):
        def mutate(places, _):
            places[CITY]["name"] = "Sorriso Xii"

        geography = Geography()
        geography.name = {**geography.name, CITY: "SORRISO XII"}
        from market_audit.edition import Edition
        from market_audit.verify import verify

        folder = self.corpus("roman", Corpus(), mutate=mutate)
        report = verify(Edition(folder / "edition"), None, geography)
        rows = [r for r in report.rows if r["check"] == "place-names"]
        self.assertEqual(
            [(r["class"], r["status"]) for r in rows], [("name-style", "info")]
        )

    def test_a_residual_that_changes(self):
        world = World()
        plain = world.unplaced
        files = {}
        world.residual, world.unplaced = 90, lambda: [90] + [0] * 20
        for kind, rows in (
            ("city", world.city_rows("2026-07")),
            ("state", world.state_rows("2026-07")),
        ):
            files["2026-07", kind] = workbook(rows)
        world.residual, world.unplaced = 4, plain
        rows = self.doubtful("residual-series", "residual-changed", files=files)
        self.assertEqual({r["month"] for r in rows}, {"2026-07", "2026-08"})

    def test_a_label_with_a_hidden_character(self):
        def mutate(places, _):
            top = places[CITY]["models"]["top"]
            top[0]["name"] = top[0]["name"] + hidden

        for number, hidden in enumerate(("\u200b", "\ufe0f", "\u3164", "\u041d")):
            with self.subTest(number):
                self.doubtful("ranking-labels", "unusual-character", mutate=mutate)
                shutil.rmtree(self.root / "series")

    def test_two_unusual_spellings_exchanged_in_the_edition(self):
        world = World()
        world.names |= {CITY: "SORISO", OTHER: "SINOPE"}

        def mutate(places, _):
            places[CITY], places[OTHER] = (
                {**places[OTHER], "id": CITY, "name": places[CITY]["name"]},
                {**places[CITY], "id": OTHER, "name": places[OTHER]["name"]},
            )

        corpus = Corpus()
        folder = self.corpus("exchanged", corpus, mutate=mutate)
        self.assertEqual(self.verify(folder), 1)
        self.assertIn("count-mismatch", self.classes())

        labels = [("MT", "SORISO", 1), ("MT", "SINOPE", 2)]
        geography = Geography(folder / "ibge.json")
        right = match(labels, geography, {CITY: 1, OTHER: 2}, lambda n: n)
        self.assertEqual(right.crossed(), [])
        wrong = match(labels, geography, {CITY: 2, OTHER: 1}, lambda n: n)
        self.assertEqual({v["code"] for v in wrong.crossed()}, {CITY, OTHER})


if __name__ == "__main__":
    unittest.main()
