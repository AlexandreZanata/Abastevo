"""The arithmetic that the reports quote, and the status that a class may have."""

import copy
import json
import time
import unittest
from types import SimpleNamespace
from unittest.mock import patch

from support import DOCUMENTED, HOME, judge, september, shared
from test_battery import Tools
from test_checks import CITY, MONTH
from test_gaps import OTHER, rows

from market_audit import cli, renavam, verify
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

    def test_a_new_place_is_not_a_renavam_movement(self):
        def later(a, b):
            new = a.pop(CITY)
            for code in ("MT", "BR"):
                a[code]["modelTotal"] -= new["modelTotal"]

        world = World()
        grown = sum(
            sum(n for *_, n in world.renavam(MONTH, code))
            - sum(n for *_, n in world.renavam(BEFORE, code))
            for code in world.codes
            if code != CITY
        )
        found = self.compared(later).figures["national"]
        self.assertEqual(found["renavamAssignedMovement"], grown)

    def test_a_place_with_part_of_the_same_history_is_not_the_same_place(self):
        def renamed(a, b, months):
            new = b["5199999"] = {**b.pop(CITY), "id": "5199999"}
            for month in months:
                new["history"][month] += 1

        for months, note in (
            ((), f"same history as {CITY}"),
            (("2025-11",), ""),
        ):
            with self.subTest(months):
                report = self.compared(lambda a, b, m=months: renamed(a, b, m))
                (row,) = rows(report, "code-added")
                self.assertEqual(row["note"], note)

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

    def test_the_distance_may_move_by_one_thousandth_of_the_fleet(self):
        def moved(share):
            def change(a, b):
                b["MT"]["modelTotal"] += round(b["MT"]["total"] * share)

            return rows(self.compared(change), "bases-relation-changed")

        self.assertEqual(moved(0.0008), [])
        self.assertEqual([r["code"] for r in moved(0.0013)], ["MT"])

    def test_the_tables_of_movement(self):
        def change(a, b):
            for item, count in zip(a[CITY]["types"], (0, 1)):
                item["count"] = count
            for item in b[CITY]["types"][:2]:
                item["count"] = 9
            b[CITY]["total"] = a[CITY]["total"]
            b[OTHER]["total"] = a[OTHER]["total"] - 1

        report = self.compared(change)
        tables = {t["title"]: t for t in report.tables}
        zero = tables["Movement by type from a base of zero"]["rows"]
        self.assertEqual([(r[1], r[5], r[6]) for r in zero], [(CITY, 0, 9)])
        self.assertEqual(report.figures["placesWithSmallerFleet"], 1)
        national = tables["Brazil and UFs"]
        self.assertEqual(
            [c.lower() for c in national["columns"]],
            ["code", "uf", "place", "before", "after", "movement", "%"],
        )
        self.assertEqual({len(r) for r in national["rows"]}, {7})

    def test_a_name_outside_a_list_has_the_limit_of_that_list(self):
        def change(a, b):
            for places, name, last in ((a, "Velha", 700), (b, "Nova", 600)):
                counts = {name: 90_000, "Fim": last}
                places["BR"]["brands"] |= {
                    "top": [
                        {"name": k, "count": n, "percent": 0} for k, n in counts.items()
                    ],
                    "other": 500,
                }

        found = rows(self.compared(change), "national-break")
        notes = {r["type"]: r["note"] for r in found}
        self.assertEqual(notes["Nova"], "outside the list, at most 700")
        self.assertEqual(notes["Velha"], "outside the list, at most 600")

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
    def test_the_others_are_a_part_of_the_sum(self):
        """No synthetic place has more descriptions than its list can show."""

        def shorter(places, _):
            ranks = places[CITY]["models"]
            ranks["other"] += ranks["top"].pop()["count"]

        def wrong(places, _):
            shorter(places, _)
            places[CITY]["models"]["other"] += 1

        self.assertEqual(rows(judge(shorter), "parts-differ-from-renavam"), [])
        (row,) = rows(judge(wrong), "parts-differ-from-renavam")
        self.assertEqual(row["observed"] - row["expected"], 1)

    def test_a_month_without_files_is_named_although_a_place_has_no_count(self):
        def change(places, manifest):
            places[CITY]["history"]["2026-05"] = None
            manifest["sources"] = [
                s for s in manifest["sources"] if s["month"] != "2026-05"
            ]

        found = rows(judge(change), "published-without-source")
        self.assertEqual([r["month"] for r in found], ["2026-05"])

    def test_the_smaller_fleets_and_the_gaps_of_the_window(self):
        def change(places, _):
            history = places[CITY]["history"]
            first, *_, last = history
            history[first] = history[last] + 1
            places[OTHER]["history"]["2026-05"] = None

        report = judge(change)
        self.assertEqual(report.figures["placesWithSmallerFleet"], 1)
        self.assertEqual(report.figures["placesWithoutObservation"], {"2026-05": 1})
        (months,) = (t for t in report.tables if t["title"] == "Months")
        at = months["columns"].index("Places without observation")
        gaps = {row[0]: row[at] for row in months["rows"]}
        self.assertEqual(gaps, dict.fromkeys(gaps, 0) | {"2026-05": 1})

    def test_a_description_that_the_file_does_not_have_counts_zero(self):
        def invented(places, _):
            places[CITY]["models"]["top"][0]["name"] = "VW/INEXISTENTE"

        found = rows(judge(invented, sources=True, deep=True), "count-mismatch")
        self.assertEqual([(r["code"], r["expected"]) for r in found], [(CITY, 0)])
        nobody = {"models": {"top": []}}
        self.assertEqual(renavam._judge(nobody, {}), ({}, (0, 0), 0))
        self.assertEqual(renavam._judge(nobody, {"VW/GOL": 1}), ({}, (0, 0), 1))

    def test_the_variation_that_should_be_there(self):
        def wrong(places, _):
            places[CITY]["monthly"]["delta"] += 1

        world = World()
        old, new = (sum(world.counts(month, CITY)) for month in (BEFORE, MONTH))
        (row,) = rows(judge(wrong), "variation-differs")
        self.assertEqual((row["expected"], row["observed"]), (new - old, new - old + 1))
        self.assertEqual(row["month"], BEFORE)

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

    def test_a_name_outside_a_short_list_has_no_vehicle(self):
        def forgotten(places, _):
            places["MT"]["brands"]["top"] = places["MT"]["brands"]["top"][:2]
            places[CITY]["brands"]["top"] = [
                {"name": "Outra", "count": 1, "percent": 0}
            ]

        found = rows(judge(forgotten), "larger-than-parent")
        found = [(r["expected"], r["observed"]) for r in found if r["type"] == "brands"]
        self.assertIn((0, 1), found)


class Runs(Tools):
    def test_the_effort_of_a_command_without_options(self):
        """A report of speed or of formats says nothing about a default."""
        reader = ["--reader", "r", "--output", "o"]
        args = cli.parser().parse_args(
            ["replay", *reader, "--edition", "e", "--sources", "s"]
        )
        self.assertEqual((args.warmup, args.runs, args.timeout), (1, 3, 900))
        self.assertIsNone(args.cpu)
        self.assertEqual(cli.parser().parse_args(["matrix", *reader]).timeout, 60)

    def test_the_cost_of_the_auditor(self):
        """User and system time together, and the time between two readings."""
        used = SimpleNamespace(ru_utime=2.5, ru_stime=0.25, ru_maxrss=7)
        clock = SimpleNamespace(
            time=time.time,
            monotonic=iter((100.0, 107.5)).__next__,
            strftime=time.strftime,
            gmtime=time.gmtime,
        )
        with (
            patch.object(cli.resource, "getrusage", return_value=used),
            patch.object(cli, "time", clock),
        ):
            self.assertEqual(self.verify(shared(), sources=False), 0, self.stderr)
        found = json.loads((self.out / "latest/run.json").read_bytes())
        self.assertEqual(found["auditor"], {"cpuSeconds": 2.75, "peakRssKiB": 7})
        self.assertEqual(found["wallSeconds"], 7.5)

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

    def test_the_text_counts_each_status_in_its_own_column(self):
        report = Report("verify", {})
        report.check("places", 9)
        for status, count in (("divergence", 1), ("review", 2), ("unverified", 3)):
            for number in range(count):
                report.row("places", "synthetic", status, code=str(number))
        files = report.finish()[0]
        text = files["report.md"].decode()
        self.assertIn("\n| places | divergence | 9 | 1 | 2 | 3 | — |\n", text)
        heading = "check | status | class | source | month | code | place | type"
        self.assertIn(
            f"\n| {heading} | expected | observed | difference | relative |\n", text
        )
        lines = text[text.index(f"| {heading}") :].splitlines()
        self.assertEqual(
            {line.count(" | ") for line in lines if "---" not in line}, {11}
        )
        classes = json.loads(files["report.json"])["classes"]
        self.assertEqual(classes, {"synthetic": 6})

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
