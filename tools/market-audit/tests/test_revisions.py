"""Corrections, ordered lists and limits of `compare`, one difference at a time."""

import unittest

from support import Case, changed, pointed, september, shared
from test_checks import move, source

from market_audit.synthetic import Corpus, World, workbook

CITY = "5107925"
OTHER = "5107909"
MONTH = "2026-10"


def fallen():
    """A world where one fleet became smaller in October."""
    world = World()
    world.revise(MONTH, CITY, 0, 0)
    return world


def totals(world):
    for code in world.codes:
        yield code, *(sum(world.counts(m, code)) for m in ("2026-09", MONTH))


class Revised(Case):
    def after(self, world=None, month=MONTH, files=(), **options):
        corpus = Corpus(month, world)
        corpus.files.update(files)
        return self.corpus("after", corpus, **options)

    def found(self, label):
        return {(r["code"], r["type"]) for r in self.rows() if r["class"] == label}

    def lines(self, base="plated"):
        import csv

        with (self.out / "latest/movement.csv").open(encoding="utf-8") as handle:
            rows = [r for r in csv.DictReader(handle) if r["base"] == base]
        return {(r["code"], r["type"]): r for r in rows}

    def table(self, title):
        return next(t for t in self.report()["tables"] if t["title"] == title)["rows"]

    # Two editions of one month
    def moved_models(self, amount=2):
        """Vehicles of one city move to another. The national total is equal."""
        text = World().model_text(MONTH).decode()
        lines = text.splitlines(keepends=True)
        for name, step in (("SORRISO", amount), ("SINOP", -amount)):
            at = next(i for i, r in enumerate(lines) if f";{name};VW" in r)
            head, _, n = lines[at].strip().rpartition(";")
            lines[at] = f"{head}; {float(n) + step}\r\n"
        corpus = Corpus()
        corpus.set_models("".join(lines).encode())
        rows = World().fuel_rows(MONTH)
        for row in rows:
            if row[2] == "GASOLINA" and row[1] in ("SORRISO", "SINOP"):
                row[3] += amount if row[1] == "SORRISO" else -amount
        corpus.files[MONTH, "models-control"] = workbook(rows)
        return self.corpus("after", corpus)

    def test_a_renavam_file_replaced_in_the_same_month(self):
        self.assertEqual(self.compare(shared(), self.moved_models()), 1)
        places = {code for code, _ in self.found("count-revision")}
        self.assertEqual(places, {CITY, OTHER})
        self.assertEqual(
            {r["source"] for r in self.rows() if r["class"] == "silent-replacement"},
            {"models", "models-control"},
        )
        row = self.lines("renavam")[CITY, ""]
        self.assertEqual((row["movement"], row["revision"]), ("0", "2"))
        self.assertEqual(self.table("Largest RENAVAM movement"), [])

    def test_other_renavam_bytes_with_the_same_counts(self):
        rows = World().fuel_rows(MONTH)
        files = {(MONTH, "models-control"): workbook(rows, tab="OUTRA")}
        self.assertEqual(self.compare(shared(), self.after(files=files)), 3)
        self.assertEqual(self.classes(), {"silent-replacement", "hash-only"})

    def test_a_ranking_corrected_in_the_same_month(self):
        def mutate(places, _):
            for code in (CITY, "MT", "BR"):
                move(places, code, "models")

        self.assertEqual(self.compare(shared(), self.after(mutate=mutate)), 1)
        found = self.found("count-revision")
        self.assertEqual({code for code, _ in found}, {CITY, "MT", "BR"})
        self.assertEqual(len(found), 6)

    def test_equal_editions(self):
        self.assertEqual(self.compare(shared(), self.after()), 0)
        self.assertEqual(self.rows(), [])

    # The later edition states the earlier month
    def test_published_types_are_compared_even_with_equal_files(self):
        def mutate(places, _):
            for code in (CITY, "MT", "BR"):
                items = {t["name"]: t for t in places[code]["types"]}
                items["Reboque"]["previous"] += 9
                items["Automóvel"]["previous"] -= 9

        self.assertEqual(self.compare(shared(), self.after(mutate=mutate)), 1)
        found = self.found("count-revision")
        self.assertIn((CITY, "Reboque"), found)
        self.assertEqual({k for _, k in found}, {"Reboque", "Automóvel"})
        rows = [r for r in self.rows() if r["class"] == "count-revision"]
        self.assertEqual({r["month"] for r in rows}, {"2025-10"})

    def test_the_base_of_a_year_comes_from_the_later_edition(self):
        old = self.corpus("old", Corpus("2025-10"))

        def mutate(places, _):
            for code in (CITY, "MT", "BR"):
                items = {t["name"]: t for t in places[code]["types"]}
                items["Reboque"]["previous"] += 9
                items["Automóvel"]["previous"] -= 9

        self.assertEqual(self.compare(old, self.after(mutate=mutate)), 1)
        row = self.lines()[CITY, "Reboque"]
        self.assertEqual(row["revision"], "9")
        self.assertEqual(int(row["movement"]), int(row["after"]) - int(row["before"]))

    def test_a_correction_of_types_is_not_a_movement_with_equal_files(self):
        """The usual month after month case. Only the earlier edition is wrong."""

        def mutate(places, _):
            for code in (CITY, "MT", "BR"):
                items = {t["name"]: t for t in places[code]["types"]}
                items["Automóvel"]["count"] += 9
                items["Reboque"]["count"] -= 9

        before = changed(self.root / "before", mutate, september())
        args = ["compare", "--before", before / "edition", "--output", self.out]
        args += ["--after", shared() / "edition"]
        args += ["--geography", shared() / "ibge.json"]
        for folder in (september(), shared()):
            args += ["--sources", folder / "sources"]
        self.assertEqual(self.call(*args), 1)
        world = World()
        old, new = (world.counts(m, CITY)[0] for m in ("2026-09", MONTH))
        row = self.lines()[CITY, "Automóvel"]
        self.assertEqual((row["movement"], row["revision"]), (str(new - old), "-9"))
        self.assertIn((CITY, "Reboque"), self.found("count-revision"))

    def test_growth_over_two_sets_of_places_is_not_shown(self):
        def mutate(places, _):
            places[CITY]["history"]["2026-09"] = None
            for code in ("MT", "BR"):
                places[code]["history"]["2026-09"] -= 60

        self.compare(september(), self.after(mutate=mutate))
        self.assertEqual(
            {code for code, _ in self.found("variation-with-another-coverage")},
            {"MT", "BR"},
        )
        for code in ("MT", "BR"):
            row = self.lines()[code, ""]
            self.assertEqual((row["movement"], row["relative"]), ("", ""))
        figures = self.report()["figures"]
        self.assertIsNone(figures["national"]["platedMovement"])
        self.assertEqual(figures["placesWithoutMovement"], [CITY, "BR", "MT"])

    def test_a_brand_outside_the_list_has_no_count(self):
        def brands(count):
            def mutate(places, _):
                ranks = places["BR"]["brands"]
                ranks["top"] = [
                    {"name": f"Marca {i}", "count": 1000 - i, "percent": 0}
                    for i in range(9)
                ]
                ranks["top"].append({"name": "Fim", "count": 700, "percent": 0})
                ranks["other"] = 500
                if count:
                    ranks["top"].insert(
                        0, {"name": "Lider", "count": count, "percent": 0}
                    )
                    ranks["top"].pop()

            return mutate

        before = changed(self.root / "before", brands(5400), september())
        after = changed(self.root / "after", brands(0))
        self.compare(before, after, sources=False)
        row = next(r for r in self.rows() if r["type"] == "Lider")
        self.assertEqual((row["expected"], row["observed"]), ("5400", ""))
        self.assertIn("at most 700", row["note"])

    def test_a_distance_between_two_bases_has_no_percentage(self):
        from market_audit.report import relative

        self.assertIsNone(relative(-4, -43931))
        self.assertIsNone(relative(0, 5))
        self.assertEqual(relative(200, 100), -50)

        def mutate(places, _):
            places["BR"]["modelTotal"] += 4000

        self.compare(september(), self.after(mutate=mutate))
        row = next(r for r in self.rows() if r["class"] == "bases-relation-changed")
        self.assertEqual(row["relative"], "")
        self.assertNotEqual(row["difference"], "")

    def test_the_worst_rows_come_first_in_the_text(self):
        def mutate(places, _):
            places["SP"]["history"]["2026-05"] += 1
            for uf in ("AC", "AL", "AM", "AP", "BA", "CE", "DF", "ES", "GO", "MA"):
                places[uf]["modelTotal"] += 4000
            for uf in ("MG", "MS", "MT", "PA", "PB", "PE", "PI", "PR", "RJ", "RN"):
                places[uf]["modelTotal"] += 4000
            places["RO"]["modelTotal"] += 4000

        self.assertEqual(self.compare(september(), self.after(mutate=mutate)), 1)
        text = (self.out / "latest/report.md").read_text()
        self.assertIn("count-revision", text.partition("## Differences")[2])

    def test_a_place_without_the_base_month_has_no_movement_by_type(self):
        def mutate(places, _):
            places[CITY]["history"]["2026-09"] = None

        self.compare(september(), self.after(mutate=mutate))
        self.assertFalse([k for k in self.lines() if k[0] == CITY and k[1]])
        self.assertIn(CITY, self.report()["figures"]["placesWithoutMovement"])

    def test_labels_that_nobody_can_identify_are_not_equal(self):
        """Two unusual names with one total. Their types changed in May."""
        world = World()
        for i, n in enumerate(world.counts("2026-05", CITY)):
            world.revise("2026-05", OTHER, i, n)
        folders = []
        for month, more in (("2026-09", 1), (MONTH, 4)):
            for i, step in ((0, more), (2, -more)):
                n = world.counts("2026-05", CITY)[i]
                world.revise("2026-05", CITY, i, n + step)
            world.names = {}
            truth, corpus = Corpus(month, world), Corpus(month, world)
            world.names = {CITY: "SORISO", OTHER: "SINOPE"}
            corpus.files["2026-05", "city"] = workbook(world.city_rows("2026-05"))
            folders.append(pointed(self.root / month, corpus, truth))
        self.assertEqual(self.compare(*folders), 1)
        self.assertLessEqual(
            {(CITY, ""), (OTHER, "")}, self.found("types-not-comparable")
        )
        self.assertNotIn("hash-only", self.classes())

    def test_a_source_label_with_another_spelling_is_shown(self):
        world = World()
        world.names[OTHER] = "SÍNOP"
        for month, exact in (("2026-05", 3), (MONTH, 3)):
            with self.subTest(month):
                self.setUp()
                before = shared() if month == MONTH else september()
                files = {(month, "city"): workbook(world.city_rows(month))}
                self.assertEqual(self.compare(before, self.after(files=files)), exact)
                row = next(r for r in self.rows() if r["class"] == "spelling-only")
                self.assertEqual((row["code"], row["month"]), (OTHER, month))
                self.assertEqual((row["place"], row["note"]), ("SÍNOP", "was SINOP"))
                self.assertIn("hash-only", self.classes())

    # Limits
    def test_the_limit_of_a_national_break_uses_the_earlier_count(self):
        for new, broken in ((1199, False), (1201, True), (801, False), (799, True)):
            with self.subTest(new):
                self.setUp()

                def set_unknown(value):
                    def mutate(places, _):
                        for code in (CITY, "MT", "BR"):
                            place = places[code]
                            place["models"]["unknown"] = value

                    return mutate

                old = self.corpus("old", Corpus("2026-09"), mutate=set_unknown(1000))
                self.compare(old, self.after(mutate=set_unknown(new)))
                self.assertEqual("national-break" in self.classes(), broken)

    def test_an_edition_with_a_broken_identity_is_refused(self):
        def twice(_, manifest):
            item = dict(source(manifest, "city", "2026-05"), sha256="0" * 64)
            manifest["sources"].append(item)

        def away(_, manifest):
            source(manifest, "city", "2026-05")["url"] = "https://example.org/a.xlsx"

        for change in (twice, away):
            with self.subTest(change.__name__):
                self.setUp()
                code = self.compare(september(), self.after(mutate=change))
                self.assertEqual(code, 2)
                self.assertIn("invalid-edition", self.stderr)

    def test_a_month_that_no_edition_has(self):
        def gap(month):
            corpus = Corpus(month)
            for kind in ("city", "state"):
                del corpus.files["2026-02", kind]
            return self.corpus(month, corpus)

        self.assertEqual(self.compare(gap("2026-09"), gap(MONTH)), 0)
        row = next(r for r in self.table("Periods") if r[0] == "2026-02")
        self.assertEqual(row, ["2026-02", "absent from both", None, None, None, 0])
        places = len(World().codes) + 28
        self.assertEqual(self.checks()["history"]["examined"], 11 * places)

    def test_a_city_that_only_exchanged_types_is_a_revised_city(self):
        world = World()
        counts = world.counts("2026-05", CITY)
        world.revise("2026-05", CITY, 0, counts[0] + 3)
        world.revise("2026-05", CITY, 2, counts[2] - 3)
        self.assertEqual(self.compare(september(), self.after(world)), 1)
        row = next(r for r in self.table("Periods") if r[0] == "2026-05")
        self.assertEqual(row[-1], 1)

    def test_a_removed_place_is_not_a_renavam_movement(self):
        def mutate(places, _):
            lost = places.pop(CITY)
            for code in ("MT", "BR"):
                for month, n in lost["history"].items():
                    places[code]["history"][month] -= n
                places[code]["total"] -= lost["total"]
                places[code]["modelTotal"] -= lost["modelTotal"]

        self.compare(september(), self.after(mutate=mutate))
        national = self.report()["figures"]["national"]
        world = World()
        grown = sum(
            sum(world.counts(MONTH, c)) - sum(world.counts("2026-09", c))
            for c in world.codes
            if c != CITY
        )
        self.assertEqual(national["renavamMovement"], grown)
        self.assertNotIn("bases-in-opposite-directions", self.classes())

    # Ordered lists, against totals computed here from the two worlds
    def test_the_order_of_the_movement_lists(self):
        world = fallen()
        self.compare(september(), self.after(world))
        moved = [r for r in totals(world) if r[1] != r[2]]
        absolute = sorted(moved, key=lambda r: (-abs(r[2] - r[1]), r[0]))
        relative = sorted(
            moved, key=lambda r: (-abs(round((r[2] - r[1]) * 100 / r[1], 6)), r[0])
        )
        for title, wanted in (
            ("Largest absolute movement", absolute),
            ("Largest relative movement", relative),
        ):
            rows = self.table(title)
            self.assertEqual(
                [(r[1], r[5], r[6], r[7]) for r in rows],
                [(c, a, b, b - a) for c, a, b in wanted[:15]],
            )
            self.assertEqual([r[0] for r in rows], list(range(1, len(rows) + 1)))
        self.assertEqual(self.report()["figures"]["placesWithSmallerFleet"], 1)
        kinds = []
        for code in world.codes:
            old, new = (world.counts(m, code) for m in ("2026-09", MONTH))
            kinds += [(x, y) for x, y in zip(old, new) if x != y]
        for title, column, wanted in (
            ("Largest movement by type", 7, [abs(y - x) for x, y in kinds]),
            (
                "Largest relative movement by type",
                8,
                [abs(round((y - x) * 100 / x, 6)) for x, y in kinds if x],
            ),
            ("Movement by type from a base of zero", 7, [y for x, y in kinds if not x]),
        ):
            rows = [abs(r[column]) for r in self.table(title)]
            self.assertEqual(rows, sorted(wanted, reverse=True)[:15], title)
        known = {code: (a, b) for code, a, b in totals(world)}
        rows = self.table("Largest RENAVAM movement")
        self.assertTrue(rows)
        for row in rows:
            a, b = known[row[1]]
            self.assertEqual(row[5:8], [a - 5, b - 5, b - a])

    def test_the_order_of_the_revisions(self):
        world = World()
        small, zero = world.codes[0], World().counts("2026-05", CITY)[1]
        self.assertEqual(zero, 0)
        for code, kind, step in ((CITY, 0, -40), (OTHER, 0, 30), (small, 1, 8)):
            n = world.counts("2026-05", code)[kind]
            world.revise("2026-05", code, kind, max(n + step, 0))
        self.assertEqual(self.compare(september(), self.after(world)), 1)
        old = World()
        wanted = []
        for code in (CITY, OTHER, small):
            a, b = (sum(w.counts("2026-05", code)) for w in (old, world))
            wanted.append((code, a, b, b - a))
        wanted.sort(key=lambda r: -abs(r[3]))
        rows = self.table("Largest revisions")
        totals = [(r[1], r[6], r[7], r[8]) for r in rows if not r[5]]
        self.assertEqual(totals, wanted)
        self.assertEqual({r[4] for r in rows}, {"2026-05"})
        zeros = self.table("Revisions from a base of zero")
        self.assertEqual(
            [(r[1], r[6], r[7], r[9]) for r in zeros], [(small, 0, 8, None)]
        )
        shares = [abs(r[9]) for r in self.table("Largest relative revisions")]
        self.assertEqual(shares, sorted(shares, reverse=True))
        self.assertNotIn(None, shares)

    def test_details_of_sources_and_rules(self):
        def moved(_, manifest):
            item = source(manifest, "city", "2026-05")
            item["url"] = item["url"].replace("frota-de-veiculos-2026", "frota-2026")

        self.assertEqual(self.compare(september(), self.after(mutate=moved)), 0)
        self.assertEqual(self.classes(), {"address-moved"})

        def renamed(_, manifest):
            item = source(manifest, "city", "2026-05")
            item["sha256"] = "0" * 64
            item["url"] = item["url"].replace("frota-de-veiculos-2026", "frota-2026")

        self.setUp()
        self.compare(september(), self.after(mutate=renamed))
        self.assertIn("republished", self.classes())
        self.assertNotIn("silent-replacement", self.classes())

        self.setUp()
        after = self.after(mutate=lambda _, m: m.update(geographyRules="fleet-v2"))
        self.assertEqual(self.compare(september(), after), 3)
        self.assertEqual(self.found("rules-changed"), {("", "geographyRules")})

    def test_a_uf_and_a_country_corrected_by_type(self):
        """The city sheet is equal. Only the table by UF has other types."""
        rows = World().state_rows("2026-05")
        names = {"Mato Grosso", "Centro-Oeste", "Brasil"}
        for row in rows:
            if row[0] in names and len(row) > 3:
                row[2], row[4] = row[2] + 3, row[4] - 3
        corpus = Corpus()
        corpus.files["2026-05", "state"] = workbook(rows)
        after = pointed(self.root / "after", corpus, Corpus())
        self.assertEqual(self.compare(september(), after), 1)
        found = self.found("count-revision")
        self.assertEqual({code for code, _ in found}, {"MT", "BR"})
        self.assertEqual(len(found), 4)

    def test_renavam_coverage_lost_in_one_place(self):
        def mutate(places, _):
            places[CITY]["modelTotal"] = 0

        self.compare(september(), self.after(mutate=mutate))
        self.assertEqual(self.found("coverage-lost"), {(CITY, "")})


if __name__ == "__main__":
    unittest.main()
