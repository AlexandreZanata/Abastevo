"""The last value on each side of a limit, and conditions with two parts."""

import argparse
import copy
import io
import json
import unittest
import zipfile
from itertools import combinations
from types import SimpleNamespace
from unittest.mock import patch

from support import Case, build, judge, september, shared
from test_checks import CITY, MONTH
from test_gaps import OTHER, rows
from test_replay import Replay

from market_audit import cli, renavam, synthetic, workbook
from market_audit import compare as compare_module
from market_audit import edition as edition_module
from market_audit.compare import Comparison, compare
from market_audit.edition import Edition, Sources
from market_audit.places import COUNTS, Geography, Matching
from market_audit.report import SHOWN, Problem, Report
from market_audit.synthetic import Corpus, World
from market_audit.verify import Verifier, exchanged, usual
from market_audit.workbook import Unreadable

TYPES = len(edition_module.TYPES)


def fill(*counts):
    return [*counts, *[0] * (TYPES - len(counts))]


class Verified(Case):
    def view(self):
        view = Verifier(
            Edition(shared() / "edition"), None, Geography(shared() / "ibge.json")
        )
        view.types = list(edition_module.TYPES)
        return view

    def test_a_review_on_the_first_day_of_the_month(self):
        for day, wrong in (("2026-10-01", 0), ("2026-09-30", 1)):
            report = judge(lambda p, m, day=day: m.update(reviewed=day))
            self.assertEqual(len(rows(report, "review-date")), wrong, day)

    def test_the_ends_of_the_plain_characters(self):
        self.assertEqual([usual(c) for c in " ~\x1f\x7f"], [True, True, False, False])

    def test_half_as_far_is_not_less_than_half(self):
        self.assertEqual(list(exchanged([1000, 4000], [3000, 2000])), [])
        self.assertEqual(list(exchanged([1000, 4000], [3001, 2000])), [(0, 1)])
        for other, found in ((fill(2500, 1500), 0), (fill(2501, 1499), 1)):
            view = self.view()
            before = {CITY: (2000, fill(1000, 1000)), OTHER: (4000, other)}
            view.exchanged("2026-09", before)
            view.exchanged(MONTH, {CITY: (4000, fill(3000, 1000))})
            self.assertEqual(
                len(rows(view.report, "looks-like-another-place")), found, other[:2]
            )

    def test_the_nearest_of_two_other_places_is_named(self):
        view = self.view()
        moved = 4000, fill(3000, 1000)
        before = {CITY: (2000, fill(1000, 1000)), OTHER: moved}
        view.exchanged("2026-09", before | {"5100102": (4000, fill(0, 0, 4000))})
        view.exchanged(MONTH, {CITY: moved})
        (row,) = rows(view.report, "looks-like-another-place")
        self.assertEqual(row["note"], f"closer to {OTHER}")
        self.assertEqual((row["expected"], row["observed"]), (2000, 4000))
        for count, noted in ((3000, False), (3001, True)):
            view = self.view()
            view.type_series("2026-09", fill(1000, 4000))
            view.type_series(MONTH, fill(count, 4000))
            (row,) = rows(view.report, "type-break")
            self.assertEqual(bool(row["note"]), noted, count)

    def test_a_place_of_another_size_can_be_the_nearer_one(self):
        """The totals differ by almost half of the distance, which is still less."""
        view = self.view()
        before = {CITY: (2000, fill(1000, 1000)), OTHER: (3001, fill(2001, 1000))}
        view.exchanged("2026-09", before)
        view.exchanged(MONTH, {CITY: (4000, fill(3000, 1000))})
        (row,) = rows(view.report, "looks-like-another-place")
        self.assertEqual(row["note"], f"closer to {OTHER}")

    def test_one_hundred_vehicles_are_enough_to_look_again(self):
        for moved, found in ((99, 0), (100, 1)):
            view = self.view()
            place = (1000 + moved, fill(1000 + moved))
            view.exchanged("2026-09", {CITY: (1000, fill(1000)), OTHER: place})
            view.exchanged(MONTH, {CITY: place})
            self.assertEqual(
                len(rows(view.report, "looks-like-another-place")), found, moved
            )

    def test_a_list_has_ten_names_and_not_eleven(self):
        for size, wrong in ((10, 0), (11, 1)):

            def long(places, _, size=size):
                places[CITY]["brands"]["top"] = [
                    {"name": f"MARCA {i:02}", "count": 90 - i, "percent": 0.0}
                    for i in range(size)
                ]
                places[CITY]["brands"]["other"] = 5

            self.assertEqual(len(rows(judge(long), "ranking-order")), wrong, size)

    def test_names_with_one_count_follow_the_alphabet(self):
        for names, wrong in ((("ALFA", "BETA"), 0), (("BETA", "ALFA"), 1)):

            def tied(places, _, names=names):
                places[CITY]["brands"]["top"] = [
                    {"name": name, "count": 5, "percent": 0.0} for name in names
                ]
                places[CITY]["brands"]["other"] = 0

            self.assertEqual(len(rows(judge(tied), "ranking-order")), wrong, names)

    def test_an_equal_fleet_is_not_a_smaller_one(self):
        def equal(places, _):
            for place in places.values():
                place["history"]["2025-10"] = place["total"]

        self.assertEqual(judge(equal).figures["placesWithSmallerFleet"], 0)

    def test_a_capital_with_the_name_of_its_uf_is_a_place(self):
        """In RENAVAM only a repeated missing label has no place."""
        capital = "3550308"
        world = World([*synthetic.sample_codes(), capital])
        world.names[capital] = "SÃO PAULO"
        folder = build(self.root / "capital", Corpus(world=world))
        synthetic.geography(folder, world.codes)
        self.assertEqual(self.verify(folder, "--deep"), 0, self.stdout)

    def test_the_limits_of_a_number_and_of_a_file(self):
        natural = edition_module.natural
        self.assertEqual([natural(2**53 - 1), natural(2**53)], [True, False])
        path = self.root / "file"
        path.write_bytes(b"1234")
        self.assertEqual(edition_module.bounded(path, 4, "large", "edition"), b"1234")
        with self.assertRaises(Problem):
            edition_module.bounded(path, 3, "large", "edition")

    def test_every_field_of_a_place_is_needed(self):
        edition = Edition(shared() / "edition")
        months = edition.months
        for where, key, value in (
            ("place", "annual", None),
            ("place", "monthly", None),
            ("place", "parentShare", None),
            ("models", "unknown", -1),
            ("models", "other", -1),
            ("brands", "unknown", 1.5),
            ("brands", "other", "1"),
            ("top", "name", 7),
            ("top", "count", -1),
            ("top", "percent", None),
        ):
            with self.subTest(where, key=key):
                place = copy.deepcopy(edition.places[CITY])
                self.assertTrue(edition_module.sound(place, CITY, MONTH, months))
                part = {
                    "place": place,
                    "models": place["models"],
                    "brands": place["brands"],
                    "top": place["models"]["top"][-1],
                }[where]
                if value is None:
                    del part[key]
                else:
                    part[key] = value
                self.assertFalse(edition_module.sound(place, CITY, MONTH, months))

    def test_two_labels_that_fit_both_places_equally_are_not_crossed(self):
        geography = Geography(shared() / "ibge.json")
        found = Matching()
        for code, label in ((CITY, "QQ"), (OTHER, "WW")):
            found.add(code, label, 1, COUNTS, geography)
        self.assertEqual(found.crossed(), [])

    def test_every_pair_of_a_uf_can_be_crossed(self):
        names = {f"510000{n}": letter * 8 for n, letter in enumerate("ABCD")}
        geography = SimpleNamespace(name=names, uf=dict.fromkeys(names, "51"))
        for pair in combinations(names, 2):
            with self.subTest(pair):
                labels = names | dict(zip(pair, [names[c] for c in reversed(pair)]))
                found = Matching()
                for code, label in labels.items():
                    found.add(code, label, 1, COUNTS, geography)
                self.assertEqual({v["code"] for v in found.crossed()}, set(pair))


class Files(unittest.TestCase):
    """A file as large as a limit is read. One byte more is refused."""

    def limit(self, module, name, size, use):
        with patch.object(module, name, size):
            use()
        with patch.object(module, name, size - 1), self.assertRaises(Unreadable) as e:
            use()
        self.assertIn(str(e.exception), ("size", "member"))

    def test_the_size_of_a_workbook(self):
        raw = synthetic.workbook([["a", 1]])
        with zipfile.ZipFile(io.BytesIO(raw)) as book:
            parts = book.infolist()
            largest = max(parts, key=lambda i: i.file_size)
            self.limit(workbook, "PACKED", len(raw), lambda: list(workbook.rows(raw)))
            whole = sum(i.file_size for i in parts)
            self.limit(workbook, "EXPANDED", whole, lambda: list(workbook.rows(raw)))
            size = largest.file_size
            self.assertEqual(len(workbook.member(book, largest, size)), size)
            with self.assertRaises(Unreadable):
                workbook.member(book, largest, size - 1)

    def test_the_digits_of_a_count(self):
        self.assertEqual(workbook.number("9" * 12), 10**12 - 1)
        with self.assertRaises(Unreadable):
            workbook.number("9" * 13)

    def test_a_header_needs_every_column_and_eight_letters(self):
        types = ("Motocicleta", "Outros")

        def columns(*labels, geography=("UF",)):
            return workbook.Columns(dict(enumerate(labels)), types, geography)

        whole = ("UF", "TOTAL", "Motocicl", "Outros")
        self.assertEqual(columns(*whole).order, [2, 3])
        for labels in (
            ("UF", "TOTAL", "Motocic", "Outros"),
            *(whole[:i] + whole[i + 1 :] for i in range(len(whole))),
        ):
            with self.subTest(labels), self.assertRaises(Unreadable) as seen:
                columns(*labels)
            self.assertEqual(str(seen.exception), "header")

    def test_the_only_member_of_renavam_and_its_size(self):
        geography = Geography(shared() / "ibge.json")
        places = Edition(shared() / "edition").places
        corpus = Corpus()
        with zipfile.ZipFile(io.BytesIO(corpus.files[MONTH, "models"])) as book:
            size = book.infolist()[0].file_size

        def read():
            raw = io.BytesIO(corpus.files[MONTH, "models"])
            return renavam.read(raw, MONTH, places, geography)

        self.limit(renavam, "EXPANDED", size, read)
        corpus.set_models(corpus.world.model_text(MONTH), extra=[("other.txt", b"x")])
        with self.assertRaises(Unreadable) as seen:
            read()
        self.assertEqual(str(seen.exception), "member")


class Words(unittest.TestCase):
    def test_a_whole_day_is_the_longest_time_limit(self):
        self.assertEqual(cli.seconds("86400"), 86400)
        with self.assertRaises((ValueError, argparse.ArgumentTypeError)):
            cli.seconds("86401")

    def test_only_a_cut_list_says_that_it_is_cut(self):
        for size, cut in ((SHOWN, False), (SHOWN + 1, True)):
            report = Report("verify", {})
            for number in range(size):
                report.row("places", "place-missing", code=str(number))
            text = report.finish()[0]["report.md"].decode()
            self.assertEqual("the worst status first" in text, cut, size)


class Compared(unittest.TestCase):
    def compared(self, change, *folders):
        a, b = (
            copy.deepcopy(Edition(folder() / "edition"))
            for folder in (september, shared)
        )
        change(a.places, b.places)
        files = Sources(folders) if folders else None
        view = Comparison(a, b, files, Geography(shared() / "ibge.json"))
        view.run()
        return view.report

    def test_a_place_without_types_in_only_one_edition(self):
        report = self.compared(
            lambda a, b: b[CITY]["types"][0].pop("previous"), september() / "sources"
        )
        found = rows(report, "types-not-comparable")
        self.assertIn((CITY, "2025-10"), {(r.get("code"), r["month"]) for r in found})

    def test_a_base_that_stands_still_is_not_the_opposite(self):
        def still(a, b):
            for key in ("modelTotal", "modelUnassigned"):
                b["BR"][key] = a["BR"][key]

        self.assertEqual(rows(self.compared(still), "bases-in-opposite-directions"), [])

    def test_a_uf_without_vehicles_has_no_distance_between_the_bases(self):
        report = self.compared(lambda a, b: b["MT"].update(total=0))
        found = {r["code"] for r in rows(report, "bases-relation-changed")}
        self.assertNotIn("MT", found)

    def types(self, report, code):
        lines = report.lists["movement.csv"][1]
        return [
            r
            for r in lines
            if r["base"] == "plated" and r["code"] == code and r["type"]
        ]

    def test_a_type_that_was_only_corrected_keeps_its_line(self):
        def corrected(a, b):
            old, new = (
                {t["name"]: t for t in places[CITY]["types"]} for places in (a, b)
            )
            new["Automóvel"]["count"] = old["Automóvel"]["count"]
            old["Automóvel"]["count"] += 1

        report = self.compared(corrected, september() / "sources", shared() / "sources")
        found = {r["type"]: r for r in self.types(report, CITY)}["Automóvel"]
        self.assertEqual((found["movement"], found["revision"]), (0, -1))

    def test_a_uf_with_a_gap_keeps_a_line_for_each_type(self):
        report = self.compared(
            lambda a, b: b[CITY]["history"].update({"2026-09": None}),
            *(september() / "sources", shared() / "sources"),
        )
        found = self.types(report, "MT")
        self.assertEqual([r["movement"] for r in found], [None] * TYPES)

    def test_the_given_table_of_places_is_used(self):
        a, b = (Edition(folder() / "edition") for folder in (september, shared))
        places = Geography(shared() / "ibge.json")
        with patch.object(compare_module, "Geography", side_effect=AssertionError):
            self.assertEqual(compare(a, b, None, places).finish()[2], "pass")
            with self.assertRaises(AssertionError):
                compare(a, b)


class Replayed(Replay):
    def test_the_month_of_a_refusal_is_of_the_file_when_the_reader_says_it(self):
        for said, month in (({"month": "2026-03"}, "2026-03"), ({}, MONTH)):
            with self.subTest(month):
                self.setUp()
                words = json.dumps({"error": "invalid_schema", "kind": "city"} | said)
                reader = self.stub(f"print({words!r}, file=sys.stderr)\nsys.exit(1)\n")
                self.assertEqual(self.replay(shared(), reader=reader), 1)
                self.assertEqual([r["month"] for r in self.rows()], [month])

    def test_a_month_without_any_source_is_not_an_input(self):
        path = self.root / "inputs.json"
        path.write_text(json.dumps({"month": MONTH, "sources": []}))
        code = self.call(
            *("replay", "--reader", self.stub("sys.exit(0)\n"), "--inputs", path),
            *("--sources", shared() / "sources", "--output", self.out),
        )
        self.assertEqual(code, 2)
        self.assertEqual(json.loads(self.stderr)["class"], "invalid-inputs")


if __name__ == "__main__":
    unittest.main()
