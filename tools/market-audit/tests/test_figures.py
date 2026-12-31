"""The arithmetic that the reports quote, and the status that a class may have."""

import copy
import unittest

from support import DOCUMENTED, HOME, judge, september, shared
from test_battery import Tools
from test_checks import CITY, MONTH
from test_gaps import OTHER, rows

from market_audit import verify
from market_audit.compare import Comparison
from market_audit.edition import Edition
from market_audit.places import Geography
from market_audit.report import Report
from market_audit.synthetic import World

BEFORE = "2026-09"


class National(unittest.TestCase):
    """September and October. The wanted numbers are counted without `compare`."""

    def compared(self, change=lambda a, b: None):
        a, b = (
            copy.deepcopy(Edition(folder() / "edition"))
            for folder in (september, shared)
        )
        change(a.places, b.places)
        view = Comparison(a, b, None, Geography(shared() / "ibge.json"))
        view.run()
        return view.report

    def test_the_movement_of_brazil(self):
        def change(a, b):
            b["BR"]["modelUnassigned"] += 7
            b[CITY]["modelTotal"] = b[CITY]["total"]

        world = World()
        plated, assigned = (
            sum(count(MONTH, code) - count(BEFORE, code) for code in world.codes)
            for count in (
                lambda month, code: sum(world.counts(month, code)),
                lambda month, code: sum(n for *_, n in world.renavam(month, code)),
            )
        )
        self.assertGreater(plated, 0)
        found = self.compared(change).figures["national"]
        self.assertEqual(found["platedMovement"], plated)
        self.assertEqual(found["renavamAssignedMovement"], assigned)
        self.assertEqual(found["renavamMovement"], assigned + 7)
        areas = len(world.codes) + 27 + 1
        self.assertEqual(found["placesWithTwoCounts"], [areas, areas - 1])

    def test_a_fleet_that_falls_while_the_other_base_grows(self):
        def fall(a, b):
            b["BR"]["history"][BEFORE] = b["BR"]["total"] + 500

        report = self.compared(fall)
        self.assertEqual(report.figures["national"]["platedMovement"], -500)
        (row,) = rows(report, "bases-in-opposite-directions")
        models = [
            sum(float(row[-1]) for row in World().model_rows(month))
            for month in (BEFORE, MONTH)
        ]
        self.assertEqual([row["expected"], row["observed"]], models)
        self.assertEqual(row["note"], "plated fleet changed by -500")

    def test_the_distance_between_the_two_bases(self):
        """In the synthetic world RENAVAM has five vehicles fewer in each city."""
        self.assertEqual(rows(self.compared(), "bases-relation-changed"), [])
        report = self.compared(lambda a, b: add(b["MT"], 100_000))
        (row,) = rows(report, "bases-relation-changed")
        cities = sum(code[:2] == "51" for code in World().codes)
        self.assertEqual(row["code"], "MT")
        self.assertEqual(row["expected"], -5 * cities)
        self.assertEqual(row["observed"], 100_000 - 5 * cities)

    def test_a_renavam_month_is_repeated_only_when_every_place_is_equal(self):
        def keep(chosen):
            def change(a, b):
                for code in filter(chosen, b):
                    b[code]["modelTotal"] = a[code]["modelTotal"]

            return change

        for title, chosen, found in (
            ("one place", lambda code: code == CITY, 0),
            ("all places but one", lambda code: code != CITY, 0),
            ("every place", lambda code: True, 1),
        ):
            with self.subTest(title):
                report = self.compared(keep(chosen))
                self.assertEqual(len(rows(report, "repeated-month")), found)


def add(place, count):
    place["modelTotal"] += count


class Lists(unittest.TestCase):
    def test_a_name_outside_a_full_list_has_at_most_the_last_count(self):
        """The counts of the list go from 100 to 91, so 92 vehicles belong in it."""

        def full(count):
            def change(places, _):
                places["MT"]["brands"]["top"] = [
                    {"name": f"Marca {n}", "count": 100 - n, "percent": 0}
                    for n in range(verify.LISTED)
                ]
                places[CITY]["brands"]["top"] = [
                    {"name": "Outra", "count": count - 40, "percent": 0}
                ]
                places[OTHER]["brands"]["top"] = [
                    {"name": "Outra", "count": 40, "percent": 0}
                ]
                places["5100102"]["brands"]["top"] = []

            return change

        for count, wanted in ((91, []), (92, [(91, 92)]), (100, [(91, 100)])):
            with self.subTest(count):
                found = [
                    (r["expected"], r["observed"])
                    for r in rows(judge(full(count)), "larger-than-parent")
                    if (r["code"], r["type"]) == ("MT", "brands")
                ]
                self.assertEqual(found, wanted)


class Runs(Tools):
    def test_one_other_output_among_four_runs(self):
        """Two outputs are already one too many, whichever run wrote the other."""
        for other in range(4):
            with self.subTest(other):
                self.setUp()
                reader = self.stub(
                    f"""
                    seen = pathlib.Path({str(self.root / "seen")!r})
                    number = seen.stat().st_size if seen.exists() else 0
                    seen.write_text("x" * (number + 1))
                    output.mkdir()
                    (output / "fleet.json").write_text(str(number == {other}))
                    (output / "models.json").write_text("{{}}")
                    """
                )
                code = self.with_inputs(reader, "--warmup", 1, "--runs", 3)
                self.assertEqual(code, 1)
                self.assertEqual(
                    [(r["class"], r["type"]) for r in self.rows()],
                    [("output-changes", "fleet.json")],
                )


class Statuses(unittest.TestCase):
    """`support` compares every row of every test with the tables of README.md."""

    def test_the_tables_name_classes_that_exist(self):
        code = "".join(
            path.read_text(encoding="utf-8")
            for path in sorted((HOME / "market_audit").glob("*.py"))
        )
        self.assertEqual([c for c in DOCUMENTED if f'"{c}"' not in code], [])
        for status in ("review", "unverified"):
            self.assertGreater(sum(v == {status} for v in DOCUMENTED.values()), 10)

    def test_another_status_than_the_documented_one_fails(self):
        for label, status in (
            ("labels-crossed", "divergence"),
            ("one-run", "review"),
            ("reader-killed", "divergence"),
        ):
            with self.subTest(label), self.assertRaises(AssertionError):
                Report("verify", {}).row("check", label, status)


if __name__ == "__main__":
    unittest.main()
