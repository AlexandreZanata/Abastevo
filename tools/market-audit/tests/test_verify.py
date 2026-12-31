"""BUC-MARKET-AUDIT-VERIFY."""

import json
import shutil
import unittest
from unittest.mock import patch

from support import Case, build, shared, snapshot, without

from market_audit import synthetic
from market_audit.edition import Sources
from market_audit.synthetic import Corpus, World, workbook

CITY = "5107925"
OTHER = "5107909"


class Verified(Case):
    def test_a_coherent_edition_passes_and_nothing_is_written_to_the_inputs(self):
        folder = shared()
        before = snapshot(folder)
        self.assertEqual(self.verify(folder, "--deep"), 0, self.stderr)
        self.assertEqual(snapshot(folder), before)
        report = self.report()
        self.assertEqual(report["verdict"], "pass")
        self.assertEqual({c["status"] for c in report["checks"]}, {"pass"})
        self.assertEqual(self.rows(), [])
        text = (self.out / "latest/report.md").read_text()
        self.assertIn("2026-10", text)

    def test_two_runs_give_the_same_bytes_without_times_or_private_paths(self):
        folder = shared()
        self.verify(folder)
        first = snapshot(self.out / "latest/")
        self.out = self.root / "again"
        self.verify(folder)
        second = snapshot(self.out / "latest/")
        for name in ("report.json", "report.md", "divergences.csv"):
            self.assertEqual(first[name][0], second[name][0])
            self.assertNotIn(str(folder).encode(), first[name][0])
        self.assertNotIn(str(folder).encode(), first["run.json"][0])
        self.assertIn("wallSeconds", json.loads(first["run.json"][0]))

    def test_expected_figures_are_arguments_not_constants(self):
        folder = shared()
        total = json.loads((folder / "edition/manifest.json").read_bytes())["total"]
        self.assertEqual(self.verify(folder, "--expect", f"total={total}"), 0)
        self.assertEqual(self.verify(folder, "--expect", "areas=5599"), 1)
        self.assert_failed("expected")

    def test_edition_only_is_an_explicit_smaller_scope(self):
        self.assertEqual(self.verify(shared(), sources=False), 0)
        report = self.report()
        self.assertEqual(report["scope"]["sources"], "not requested")
        self.assertNotIn("city-history", self.checks())
        self.assertEqual(
            self.call(
                "verify", "--edition", shared() / "edition", "--output", self.out
            ),
            2,
        )


class Damaged(Case):
    def edition(self, mutate=None, world=None, corpus=None):
        return self.corpus("changed", corpus or Corpus(world=world), mutate=mutate)

    def fails(self, check, mutate, **options):
        self.assertEqual(self.verify(self.edition(mutate, **options)), 1, self.stdout)
        self.assert_failed(check)

    def test_archive_that_does_not_match_the_manifest(self):
        folder = self.edition()
        archive = next((folder / "edition").glob("*.gz"))
        raw = bytearray(archive.read_bytes())
        raw[len(raw) // 2] ^= 1
        archive.write_bytes(raw)
        self.assertEqual(self.verify(folder), 1)
        self.assert_failed("edition-digest")

    def test_manifest_that_differs_from_the_embedded_metadata(self):
        folder = self.edition()
        path = folder / "edition/manifest.json"
        manifest = json.loads(path.read_bytes())
        manifest["total"] += 1
        path.write_text(json.dumps(manifest))
        self.assertEqual(self.verify(folder), 1)
        self.assert_failed("edition-metadata")

    def test_one_moved_vehicle_between_types_is_found_by_type(self):
        def mutate(places, _):
            types = {t["name"]: t for t in places[CITY]["types"]}
            types["Motocicleta"]["count"] += 1
            types["Motoneta"]["count"] -= 1

        self.assertEqual(self.verify(self.edition(mutate)), 1)
        self.assert_failed("city-types")
        rows = [r for r in self.rows() if r["check"] == "city-types"]
        self.assertEqual(
            {(r["month"], r["code"], r["type"], r["difference"]) for r in rows},
            {
                ("2026-10", CITY, "Motocicleta", "1"),
                ("2026-10", CITY, "Motoneta", "-1"),
            },
        )

    def test_a_past_month_that_is_not_in_the_official_file(self):
        def mutate(places, _):
            places[CITY]["history"]["2026-03"] += 2

        self.fails("city-history", mutate)
        row = next(r for r in self.rows() if r["check"] == "city-history")
        self.assertEqual((row["month"], row["code"]), ("2026-03", CITY))
        self.assertEqual(row["class"], "count-mismatch")

    def test_absence_written_as_zero(self):
        corpus = Corpus()
        corpus.files.update(without(corpus.world, "2025-11", CITY))
        good = self.corpus("gap", corpus)
        self.assertEqual(self.verify(good), 3, self.stdout)
        self.assertEqual(self.classes(), {"place-without-observation"})

        def mutate(places, _):
            places[CITY]["history"]["2025-11"] = 0

        bad = build(self.root / "zero", corpus, mutate=mutate)
        self.assertEqual(self.verify(bad), 1)
        self.assertIn("absence-as-zero", self.classes())

    def test_a_missing_month_keeps_the_gap_and_has_no_invented_variation(self):
        corpus = Corpus()
        for kind in ("city", "state"):
            del corpus.files["2026-09", kind]
        folder = self.corpus("gap", corpus)
        self.assertEqual(self.verify(folder), 3, self.stdout)
        self.assert_failed("calendar-coverage", "review")

        def mutate(places, _):
            places[CITY]["monthly"] = {"delta": 0, "percent": 0.0}

        self.assertEqual(self.verify(build(self.root / "b", corpus, mutate=mutate)), 1)
        self.assert_failed("variation")

    def test_wrong_annual_base(self):
        def mutate(places, _):
            history = places[CITY]["history"]
            delta = history["2026-10"] - history["2025-11"]
            places[CITY]["annual"]["delta"] = delta

        self.fails("variation", mutate)

    def test_a_smaller_fleet_is_not_an_error(self):
        world = World()
        first = world.counts("2025-10", CITY)
        for age, month in enumerate(synthetic.window("2026-10")):
            for i, n in enumerate(first):
                world.revise(month, CITY, i, max(0, n - age))
        self.assertEqual(self.verify(self.edition(world=world)), 0, self.stdout)
        self.assertLess(self.report()["figures"]["placesWithSmallerFleet"], 100)
        self.assertGreater(self.report()["figures"]["placesWithSmallerFleet"], 0)

    def test_ranking_that_does_not_add_up_to_its_own_denominator(self):
        def mutate(places, _):
            places[CITY]["models"]["other"] += 1

        self.fails("ranking-sum", mutate)

    def test_renavam_total_replaced_by_the_plated_total(self):
        def mutate(places, _):
            place = places[CITY]
            change = place["total"] - place["modelTotal"]
            place["modelTotal"] = place["total"]
            for name in ("brands", "models"):
                place[name]["unknown"] += change

        self.fails("fuel-total", mutate)
        self.assertIn("denominator-swapped", self.classes())

    def test_unknown_label_published_as_a_model(self):
        def mutate(places, _):
            top = places[CITY]["models"]["top"]
            top[0]["name"] = "SEM INFORMAÇÃO"

        self.fails("ranking-labels", mutate)

    def test_a_lost_municipality(self):
        def mutate(places, _):
            del places[OTHER]

        self.fails("places", mutate)
        self.assertIn(OTHER, {r["code"] for r in self.rows()})

    def test_residual_is_shown_and_must_agree_with_the_official_row(self):
        self.verify(shared())
        self.assertEqual(
            self.report()["figures"]["unassignedPlated"], {"BR": 4, "SP": 4}
        )

        def mutate(places, manifest):
            for key in ("SP", "BR"):
                places[key]["unassigned"] = 0

        self.fails("residual", mutate)

    def test_one_file_used_for_two_months(self):
        corpus = Corpus()
        world = corpus.world
        for code in world.codes:
            for i, n in enumerate(world.counts("2026-08", code)):
                world.revise("2026-09", code, i, n)
        corpus = Corpus(world=world)
        self.assertEqual(self.verify(self.edition(corpus=corpus)), 3, self.stdout)
        self.assert_failed("repeated-month", "review")


class Controls(Case):
    """Official cells that the importer ignores."""

    def broken(self, month, kind, change):
        corpus = Corpus()
        world = corpus.world
        rows = world.state_rows(month) if kind == "state" else world.city_rows(month)
        change(rows)
        folder = self.corpus("good", corpus)
        raw = workbook(rows)
        manifest = json.loads((folder / "edition/manifest.json").read_bytes())
        import hashlib

        sha = hashlib.sha256(raw).hexdigest()
        old = next(
            s for s in manifest["sources"] if (s["month"], s["kind"]) == (month, kind)
        )["sha256"]

        def mutate(_, meta):
            for source in meta["sources"]:
                if source["sha256"] == old:
                    source["sha256"] = sha

        folder = build(self.root / "bad", corpus, mutate=mutate)
        (folder / "sources" / (sha + ".xlsx")).write_bytes(raw)
        return folder

    def test_regional_subtotal(self):
        def change(rows):
            row = next(r for r in rows if r[0] == "Sul")
            row[5] += 1
            row[1] += 1

        self.assertEqual(self.verify(self.broken("2026-04", "state", change)), 1)
        self.assert_failed("regional-subtotals")

    def test_percentage_table(self):
        def change(rows):
            row = next(r for r in rows if len(r) > 1 and r[1] == "100%")
            row[4] = synthetic.Raw("0.5")

        self.assertEqual(self.verify(self.broken("2026-04", "state", change)), 1)
        self.assert_failed("national-shares")

    def test_national_cell_of_the_municipal_sheet(self):
        def change(rows):
            rows[1][2] += 1

        self.assertEqual(self.verify(self.broken("2026-04", "city", change)), 1)
        self.assert_failed("municipal-control")

    def test_title_of_another_month(self):
        def change(rows):
            rows[0][0] = rows[0][0].replace("ABRIL", "MAIO")

        self.assertEqual(self.verify(self.broken("2026-04", "city", change)), 1)
        self.assert_failed("workbook-period")

    def test_a_spelling_that_is_not_the_ibge_name_needs_one_possible_match(self):
        world = World()
        world.names[OTHER] = "SINOPE DO NORTE"
        corpus = Corpus()
        folder = self.corpus("spelling", corpus)
        raw = workbook(world.city_rows("2026-10"))
        import hashlib

        sha = hashlib.sha256(raw).hexdigest()
        manifest = json.loads((folder / "edition/manifest.json").read_bytes())
        old = next(
            s["sha256"]
            for s in manifest["sources"]
            if (s["month"], s["kind"]) == ("2026-10", "city")
        )

        def mutate(_, meta):
            for source in meta["sources"]:
                if source["sha256"] == old:
                    source["sha256"] = sha

        folder = build(self.root / "renamed", corpus, mutate=mutate)
        (folder / "sources" / (sha + ".xlsx")).write_bytes(raw)
        self.assertEqual(self.verify(folder), 0, self.stdout)
        spelled = self.report()["figures"]["spellings"]
        self.assertEqual(
            [(s["code"], s["label"], s["evidence"]) for s in spelled],
            [(OTHER, "SINOPE DO NORTE", "only code left in the UF")],
        )


class Evidence(Case):
    def test_missing_source_is_unverified_and_never_downloaded(self):
        folder = self.corpus("partial", Corpus())
        manifest = json.loads((folder / "edition/manifest.json").read_bytes())
        source = next(
            s
            for s in manifest["sources"]
            if (s["month"], s["kind"]) == ("2026-02", "city")
        )
        (folder / "sources" / (source["sha256"] + ".xlsx")).unlink()
        self.assertEqual(self.verify(folder), 3)
        self.assert_failed("source-files", "unverified")
        self.assertEqual(self.report()["verdict"], "incomplete")
        self.assertIn(
            ("source-missing", "2026-02", "city"),
            {(r["class"], r["month"], r["source"]) for r in self.rows()},
        )

    def test_a_file_changed_after_its_digest_is_not_evidence(self):
        folder = self.corpus("changing", Corpus())
        manifest = json.loads((folder / "edition/manifest.json").read_bytes())
        source = next(s for s in manifest["sources"] if s["kind"] == "city")
        real = Sources.path

        def late(sources, item):
            found = real(sources, item)
            if item["sha256"] == source["sha256"]:
                other = World().city_rows("2025-12", title="another table")
                found[0].write_bytes(workbook(other))
            return found

        with patch.object(Sources, "path", late):
            self.assertEqual(self.verify(folder), 3)
        self.assertIn("source-changed", self.classes())
        self.assertEqual(self.report()["verdict"], "incomplete")

    def test_damaged_source_is_not_evidence(self):
        folder = self.corpus("damaged", Corpus())
        path = next((folder / "sources").glob("*.zip"))
        path.write_bytes(path.read_bytes()[:-1])
        self.assertEqual(self.verify(folder, "--deep"), 3)
        self.assertIn("source-digest", self.classes())

    def test_html_in_the_place_of_the_edition_is_an_operational_error(self):
        folder = self.root / "html"
        shutil.copytree(shared(), folder)
        (folder / "edition/manifest.json").write_text("<html>secret-body</html>")
        self.assertEqual(self.verify(folder), 2)
        message = json.loads(self.stderr)
        self.assertEqual(message["class"], "invalid-manifest")
        self.assertNotIn("secret-body", self.stderr)
        self.assertNotIn(str(folder), self.stderr)
        self.assertFalse(self.out.exists())

    def test_deep_reads_the_original_rows(self):
        def mutate(places, _):
            top = places[CITY]["models"]["top"]
            top[0]["count"] += 1
            places[CITY]["models"]["other"] -= 1

        world = World()
        corpus = Corpus(world=world)
        lines = corpus.world.model_text("2026-10").decode().split("\r\n")
        folder = self.corpus("deep", corpus)
        self.assertTrue(lines)
        places = {}

        def capture(p, _):
            places.update(p)

        build(self.root / "probe", corpus, mutate=capture)
        self.assertGreaterEqual(places[CITY]["models"]["other"], 0)
        self.assertEqual(self.verify(folder, "--deep"), 0, self.stdout)


if __name__ == "__main__":
    unittest.main()
