"""Accepted inputs that give a wrong or doubtful series. The importer passes them all."""

import shutil
import unittest

import support
from support import Case, without

from market_audit import synthetic
from market_audit.places import Geography, match
from market_audit.synthetic import Corpus, World, workbook
from market_audit.verify import jumps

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
        before = str(sum(world.counts("2026-03", CITY)))
        self.assertEqual(
            [(r["expected"], r["observed"]) for r in rows], [(before, "0")]
        )

    def test_a_whole_uf_that_becomes_zero(self):
        """The Rust reader accepts it. The Python reference does not build it."""
        code = World().codes[0]

        def mutate(places, manifest):
            place = places[code]
            lost, place["history"]["2026-04"] = place["history"]["2026-04"], None
            places["RO"]["history"]["2026-04"] = 0
            places["BR"]["history"]["2026-04"] -= lost
            for source in manifest["sources"]:
                if source["month"] == "2026-04":
                    source["total"] -= lost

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
        """A month without the row has zero vehicles without a municipality."""
        for usual, count in ((4, 90), (4, 0), (0, 1)):
            with self.subTest(count):
                world = World()
                plain = world.unplaced
                world.residual = count
                world.unplaced = lambda n=count: [n] + [0] * 20
                files = {
                    ("2026-07", "city"): workbook(world.city_rows("2026-07")),
                    ("2026-07", "state"): workbook(world.state_rows("2026-07")),
                }
                world.residual, world.unplaced = usual, plain
                rows = self.doubtful(
                    "residual-series", "residual-changed", files=files, world=world
                )
                found = [(r["month"], r["expected"], r["observed"]) for r in rows]
                a, b = str(usual), str(count)
                self.assertEqual(found, [("2026-07", a, b), ("2026-08", b, a)])
                shutil.rmtree(self.root / "series")

    def test_a_label_with_a_hidden_character(self):
        def mutate(places, _):
            name = places[CITY]["models"]["top"][0]["name"]
            for place in places.values():
                for item in place["models"]["top"]:
                    item["name"] = item["name"].replace(name, name + hidden)

        for number, hidden in enumerate(("\u200b", "\ufe0f", "\u3164", "\u041d")):
            with self.subTest(number):
                self.doubtful("ranking-labels", "unusual-character", mutate=mutate)
                shutil.rmtree(self.root / "series")

    def similar(self, a=(100_000, 90_000)):
        """Two places of one UF with counts of a similar size."""
        world = World()
        for month in synthetic.window("2026-10"):
            for code, size in zip((CITY, OTHER), a):
                for i, n in enumerate(world.counts(month, code)):
                    world.revise(month, code, i, n + size // 21)
        return world

    def test_two_places_of_similar_size_exchanged_in_one_month(self):
        world = self.similar()
        self.assertEqual(self.verify(self.corpus("right", Corpus(world=world))), 0)
        a, b = (world.counts("2026-10", c) for c in (CITY, OTHER))
        for i in range(21):
            world.revise("2026-10", CITY, i, b[i])
            world.revise("2026-10", OTHER, i, a[i])
        self.assertEqual(self.verify(self.corpus("wrong", Corpus(world=world))), 3)
        rows = [r for r in self.rows() if r["class"] == "looks-like-another-place"]
        self.assertEqual({r["code"] for r in rows}, {CITY, OTHER})

    def test_the_renavam_counts_of_two_places_exchanged(self):
        world = self.similar()
        corpus = Corpus(world=world)
        labels = {c: world.label(c) for c in (CITY, OTHER)}
        world.names = {CITY: labels[OTHER], OTHER: labels[CITY]}
        corpus.set_models(world.model_text("2026-10"))
        corpus.files["2026-10", "models-control"] = workbook(world.fuel_rows("2026-10"))
        world.names = {}
        self.assertEqual(self.verify(self.corpus("wrong", corpus), "--deep"), 3)
        rows = [r for r in self.rows() if r["class"] == "bases-far-apart"]
        self.assertEqual({r["code"] for r in rows}, {CITY, OTHER})

    def test_a_repeated_month_with_one_absent_place(self):
        world = World()
        corpus = Corpus(world=world)
        for code in world.codes:
            for i, n in enumerate(world.counts("2026-02", code)):
                world.revise("2026-03", code, i, n)
        for month in ("2026-02", "2026-03"):
            corpus.files.update(without(world, month, CITY))
        self.assertEqual(self.verify(self.corpus("gap", corpus)), 3)
        self.assertIn("repeated-month", self.classes())

    def test_the_limits_of_each_series(self):
        """The earlier count is the base of every limit. One vehicle decides."""
        for old, new, part, wanted in (
            (1000, 1200, 5, False),
            (1000, 1201, 5, True),
            (1000, 800, 5, False),
            (1000, 799, 5, True),
            (100, 199, 5, False),
            (100, 200, 5, True),
            (0, 99, 5, False),
            (0, 100, 5, True),
            (10_000, 10_500, 20, False),
            (10_000, 10_501, 20, True),
        ):
            self.assertEqual(jumps(old, new, part), wanted, (old, new, part))

    def test_two_types_exchanged_in_one_place(self):
        world = World()
        for month in synthetic.window("2026-10"):
            world.revise(month, CITY, 0, 3000)
            world.revise(month, CITY, 2, 900)
        world.revise("2026-10", CITY, 0, 905)
        world.revise("2026-10", CITY, 2, 3010)
        self.assertEqual(self.verify(self.corpus("wrong", Corpus(world=world))), 3)
        rows = [r for r in self.rows() if r["class"] == "types-exchanged"]
        self.assertIn(CITY, {r["code"] for r in rows})

    def test_two_labels_with_one_count(self):
        """Another month tells them apart. Without it nothing is proven."""
        labels = [("MT", "SORISO", (5, "a")), ("MT", "SINOPE", (5, "b"))]
        geography = Geography(support.shared() / "ibge.json")
        counts = {CITY: 5, OTHER: 5}
        alone = match(labels, geography, counts, lambda v: v[0])
        self.assertEqual((alone.rows, alone.doubtful), ({}, {CITY, OTHER}))
        self.assertEqual(len(alone.ambiguous), 2)
        known = {("MT", "SORISO"): CITY, ("MT", "SINOPE"): OTHER}
        told = match(labels, geography, counts, lambda v: v[0], known)
        self.assertEqual(told.rows, {CITY: (5, "a"), OTHER: (5, "b")})
        self.assertEqual(told.ambiguous, [])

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
