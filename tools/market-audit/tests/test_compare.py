"""BUC-MARKET-AUDIT-COMPARE."""

import atexit
import csv
import json
import shutil
import unittest
from functools import cache

import support
from support import Case

from market_audit.synthetic import Corpus, World, workbook

CITY = "5107925"
OTHER = "5107909"


@cache
def september():
    folder = support.shared().parent / (support.shared().name + "-september")
    support.build(folder, Corpus("2026-09"))
    atexit.register(shutil.rmtree, folder, True)
    return folder


class Compared(Case):
    def after(self, world=None, name="after", files=(), **options):
        corpus = Corpus(world=world)
        for key, raw in files:
            corpus.files[key] = raw
        return self.corpus(name, corpus, **options)

    def movement(self):
        path = self.out / "latest/movement.csv"
        with path.open(encoding="utf-8") as handle:
            return {
                (r["code"], r["type"]): r
                for r in csv.DictReader(handle)
                if r["base"] == "plated"
            }

    def test_a_moving_window_is_not_a_revision(self):
        self.assertEqual(self.compare(september(), support.shared()), 0, self.stdout)
        self.assertEqual([r for r in self.rows() if r["status"] != "info"], [])
        figures = self.report()["figures"]
        self.assertEqual(figures["monthsDropped"], ["2025-09"])
        self.assertEqual(figures["monthsAdded"], ["2026-10"])
        self.assertEqual(len(figures["monthsCompared"]), 12)
        self.assertNotIn("2025-09", {r["month"] for r in self.rows()})

    def test_movement_uses_one_basis_and_every_type(self):
        self.compare(september(), support.shared())
        world = World()
        old, new = (world.counts(m, CITY) for m in ("2026-09", "2026-10"))
        row = self.movement()[CITY, ""]
        self.assertEqual((int(row["before"]), int(row["after"])), (sum(old), sum(new)))
        self.assertEqual(int(row["movement"]), sum(new) - sum(old))
        self.assertEqual(row["revision"], "0")
        car = self.movement()[CITY, "Automóvel"]
        self.assertEqual(int(car["movement"]), new[0] - old[0])

    def test_a_past_month_revised_in_place(self):
        world = World()
        world.revise("2026-05", CITY, 0, world.counts("2026-05", CITY)[0] + 3)
        after = self.after(world)
        self.assertEqual(self.compare(september(), after), 1)
        rows = [r for r in self.rows() if r["class"] == "count-revision"]
        self.assertEqual({r["month"] for r in rows}, {"2026-05"})
        found = {(r["code"], r["type"], r["difference"]) for r in rows}
        self.assertLessEqual({(CITY, "", "3"), ("MT", "", "3"), ("BR", "", "3")}, found)
        self.assertIn((CITY, "Automóvel", "3"), found)
        self.assertNotIn(OTHER, {r["code"] for r in rows})
        self.assertIn("silent-replacement", self.classes())

    def test_types_stay_unverified_without_the_two_files(self):
        world = World()
        counts = world.counts("2026-05", CITY)
        world.revise("2026-05", CITY, 0, counts[0] + 3)
        world.revise("2026-05", CITY, 2, counts[2] - 3)
        after = self.after(world)
        self.assertEqual(self.compare(september(), after, sources=False), 3)
        self.assertNotIn("count-revision", self.classes())
        self.assertIn("types-not-comparable", self.classes())
        self.assertEqual(self.compare(september(), after), 1)
        found = {
            (r["code"], r["type"], r["difference"])
            for r in self.rows()
            if r["class"] == "count-revision"
        }
        self.assertIn((CITY, "Automóvel", "3"), found)

    def test_other_bytes_with_the_same_numbers(self):
        rows = World().city_rows("2026-05")
        after = self.after(files=[(("2026-05", "city"), workbook(rows, tab="MAI"))])
        self.assertEqual(self.compare(september(), after), 3)
        self.assertIn("hash-only", self.classes())
        self.assertNotIn("count-revision", self.classes())

    def test_a_label_spelled_another_way_in_the_source(self):
        world = World()
        world.names[OTHER] = "SÍNOP"
        after = self.after(
            files=[(("2026-05", "city"), workbook(world.city_rows("2026-05")))]
        )
        self.assertEqual(self.compare(september(), after), 3)
        self.assertIn("hash-only", self.classes())

    def test_a_published_name_spelled_another_way(self):
        def mutate(places, _):
            places[OTHER]["name"] = "Sinope"

        self.assertEqual(self.compare(september(), self.after(mutate=mutate)), 0)
        self.assertIn("spelling-only", self.classes())

    def test_lost_and_gained_coverage(self):
        def mutate(places, _):
            places[CITY]["history"]["2025-11"] = None

        gap = self.after(mutate=mutate)
        self.assertEqual(self.compare(september(), gap), 1)
        self.assertIn(
            ("coverage-lost", CITY, "2025-11"),
            {(r["class"], r["code"], r["month"]) for r in self.rows()},
        )
        self.assertEqual(self.compare(gap, support.shared()), 3)
        self.assertIn("coverage-gained", self.classes())

    def test_a_whole_month_lost(self):
        corpus = Corpus()
        for kind in ("city", "state"):
            del corpus.files["2026-02", kind]
        self.assertEqual(self.compare(september(), self.corpus("gap", corpus)), 1)
        lost = [r for r in self.rows() if r["class"] == "month-lost"]
        self.assertEqual([r["month"] for r in lost], ["2026-02"])
        self.assertNotIn("coverage-lost", self.classes())

    def test_a_municipal_code_replaced_by_another(self):
        def mutate(places, _):
            places["5199999"] = {**places.pop(CITY), "id": "5199999"}

        self.assertEqual(self.compare(september(), self.after(mutate=mutate)), 1)
        rows = {r["class"]: r for r in self.rows()}
        self.assertEqual(rows["code-removed"]["code"], CITY)
        self.assertEqual(rows["code-added"]["code"], "5199999")
        self.assertIn(CITY, rows["code-added"]["note"])

    def test_revision_and_movement_are_two_numbers(self):
        world = World()
        world.revise("2026-09", CITY, 0, world.counts("2026-09", CITY)[0] + 10)
        self.assertEqual(self.compare(september(), self.after(world)), 1)
        row = self.movement()[CITY, ""]
        new, old = (sum(world.counts(m, CITY)) for m in ("2026-10", "2026-09"))
        self.assertEqual(int(row["movement"]), new - old)
        self.assertEqual(row["revision"], "10")
        car = self.movement()[CITY, "Automóvel"]
        self.assertEqual(car["revision"], "10")

    def test_zero_base_has_no_percentage(self):
        def mutate(places, _):
            places[CITY]["history"]["2026-09"] = 0

        before = self.corpus("before", Corpus("2026-09"), mutate=mutate)
        self.compare(before, self.after(mutate=mutate))
        row = self.movement()[CITY, ""]
        self.assertEqual((row["before"], row["relative"]), ("0", ""))
        tables = {t["title"]: t["rows"] for t in self.report()["tables"]}
        self.assertIn(CITY, {r[1] for r in tables["Movement from a base of zero"]})
        self.assertNotIn(CITY, {r[1] for r in tables["Largest relative movement"]})

    def test_a_second_edition_of_the_same_month(self):
        world = World()
        world.revise("2026-10", CITY, 0, world.counts("2026-10", CITY)[0] + 1)
        self.assertEqual(self.compare(support.shared(), self.after(world)), 1)
        self.assertIn(
            ("2026-10", CITY, "Automóvel", "1"),
            {(r["month"], r["code"], r["type"], r["difference"]) for r in self.rows()},
        )
        self.assertEqual(self.compare(support.shared(), support.shared()), 0)

    def test_the_two_national_bases_in_opposite_directions(self):
        def mutate(places, _):
            places["BR"]["modelTotal"] = 1

        self.assertEqual(self.compare(september(), self.after(mutate=mutate)), 3)
        self.assertIn("bases-in-opposite-directions", self.classes())

    def test_the_renavam_files_of_the_earlier_month_under_a_new_name(self):
        """The reader accepts it: both files agree with each other."""
        world, corpus = World(), Corpus()
        corpus.set_models(world.model_text("2026-09"))
        corpus.files["2026-10", "models-control"] = workbook(world.fuel_rows("2026-09"))
        self.assertEqual(self.compare(september(), self.corpus("again", corpus)), 3)
        self.assertIn("repeated-month", self.classes())

    def test_two_bases_that_stop_agreeing(self):
        """Seen in October 2026: 221 places with two counts became 4,342."""

        def equal(places, _):
            for place in places.values():
                place["modelTotal"] = place["total"]

        before = self.corpus("before", Corpus("2026-09"), mutate=equal)
        self.assertEqual(self.compare(before, support.shared()), 3)
        self.assertIn("bases-relation-changed", self.classes())

    def test_a_brand_that_leaves_the_national_list(self):
        world, corpus = World(), Corpus()
        text = world.model_text("2026-10").decode().replace("VW/", "VOLKS/")
        corpus.set_models(text.encode())
        self.assertEqual(self.compare(september(), self.corpus("lost", corpus)), 3)
        rows = [r for r in self.rows() if r["class"] == "national-break"]
        self.assertLessEqual({"unknownBrands", "Volkswagen"}, {r["type"] for r in rows})

    def test_the_unassigned_rows_that_disappear(self):
        def mutate(places, _):
            places["BR"]["modelUnassigned"] = 0

        before = self.corpus(
            "before",
            Corpus("2026-09"),
            mutate=lambda p, _: p["BR"].update(modelUnassigned=5000),
        )
        self.assertEqual(self.compare(before, self.after(mutate=mutate)), 3)
        self.assertIn("national-break", self.classes())

    def test_rules_of_a_denominator_changed(self):
        def mutate(_, manifest):
            for source in manifest["sources"]:
                if source["kind"] == "models":
                    source["rules"] = "another-rule"

        self.assertEqual(self.compare(september(), self.after(mutate=mutate)), 3)
        self.assertIn("denominator-changed", self.classes())

    def test_unusable_or_unordered_editions_are_operational_errors(self):
        self.assertEqual(self.compare(support.shared(), september()), 2)
        self.assertEqual(json.loads(self.stderr)["class"], "editions-out-of-order")
        after = self.after()
        archive = next((after / "edition").glob("*.gz"))
        archive.write_bytes(archive.read_bytes()[:-9])
        self.assertEqual(self.compare(september(), after), 2)
        self.assertEqual(json.loads(self.stderr)["class"], "invalid-edition")

    def test_editions_without_a_common_month_are_not_comparable(self):
        early = self.corpus("early", Corpus("2025-08"))
        self.assertEqual(self.compare(early, support.shared()), 3)
        self.assertIn("not-comparable", self.classes())

    def test_the_report_never_speaks_of_sales(self):
        self.compare(september(), support.shared())
        text = (self.out / "latest/report.md").read_text().lower()
        self.assertIn("not sales", text)


if __name__ == "__main__":
    unittest.main()
