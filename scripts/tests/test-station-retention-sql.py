#!/usr/bin/env python3
"""BR-013: what the cleanup of old station prices deletes, and what it keeps.

Creates the tables of the newest Room schema in a real SQLite, with foreign
keys on, as on a phone. It then runs the statements of the DAOs in the order
in which StationPriceRepositoryImpl calls them. The Kotlin body is read, not
run: the test fails when its steps change.
"""
import json
import pathlib
import re
import sqlite3
import unittest

ROOT = pathlib.Path(__file__).resolve().parents[2]
LOCAL = ROOT / "data/src/main/kotlin/com/anpfuel/data/local/dao"
BODY = """
val weeksWithStationData = surveyWeekDao.findAllWithStationDataOrderedByEndDateDesc()
if (weeksWithStationData.size <= retentionWeeks) { return }
val expiredWeekIds = weeksWithStationData .drop(retentionWeeks) .map { it.id }
if (expiredWeekIds.isEmpty()) { return }
stationPriceDao.deleteBySurveyWeekIds(expiredWeekIds)
expiredWeekIds.forEach { weekId -> surveyWeekDao.clearStationImportedAt(weekId) }
"""


def statement(dao, function):
    """The SQL of one DAO function."""
    source = (LOCAL / f"{dao}.kt").read_text(encoding="utf-8")
    before = source[:source.index(f"suspend fun {function}(")]
    return re.search(r'"{1,3}(.*?)"{1,3},?\s*\)\s*$', before[before.rindex("@Query("):], re.S)[1]


class StationRetentionTest(unittest.TestCase):
    def setUp(self):
        newest = max((ROOT / "data/schemas/com.anpfuel.data.local.AnpFuelDatabase").glob("*.json"), key=lambda path: int(path.stem))
        tables = {table["tableName"]: table["createSql"].replace("${TABLE_NAME}", table["tableName"])
                  for table in json.loads(newest.read_text(encoding="utf-8"))["database"]["entities"]}
        self.db = sqlite3.connect(":memory:")
        self.addCleanup(self.db.close)
        self.db.execute("PRAGMA foreign_keys = ON")
        for name in ("survey_week", "station_price", "average_price"):
            self.db.execute(tables[name])
        # Out of order, and one week that only ever had its summary.
        for day, stations in ((14, 1), (28, 1), (7, 1), (21, 1), (35, 0)):
            week = f"week-{day:02d}"
            end = f"2026-{6 + day // 30:02d}-{day % 30 or 30:02d}"
            self.db.execute("INSERT INTO survey_week VALUES (?,?,?,1,?)", (week, end, end, 1 if stations else None))
            for fuel in ("ETHANOL", "DIESEL_S10"):
                self.db.execute("INSERT INTO average_price(id,survey_week_id,state,municipality,fuel_product,avg_price) VALUES (?,?,'MT','SORRISO',?,5.5)", (f"{week}|{fuel}", week, fuel))
                if stations:
                    self.db.execute("INSERT INTO station_price(id,survey_week_id,cnpj,address,municipality,state,fuel_product,price) VALUES (?,?,'00000000000000','Rua A','SORRISO','MT',?,5.4)", (f"{week}|{fuel}", week, fuel))

    def clean(self, retention):
        """deleteStationPricesOlderThanRetention, step by step."""
        weeks = [row[0] for row in self.db.execute(statement("SurveyWeekDao", "findAllWithStationDataOrderedByEndDateDesc"))]
        expired = weeks[retention:]
        if expired:
            delete = statement("StationPriceDao", "deleteBySurveyWeekIds").replace(":surveyWeekIds", ",".join("?" * len(expired)))
            self.db.execute(delete, expired)
            for week in expired:
                self.db.execute(statement("SurveyWeekDao", "clearStationImportedAt"), {"id": week})

    def weeks(self, table):
        return [row[0] for row in self.db.execute(f"SELECT DISTINCT survey_week_id FROM {table} ORDER BY 1")]

    def test_only_the_station_prices_of_the_older_weeks_go(self):
        averages = self.db.execute("SELECT * FROM average_price ORDER BY id").fetchall()
        kept = {4: ["week-07", "week-14", "week-21", "week-28"], 2: ["week-21", "week-28"], 1: ["week-28"]}
        for retention in (12, 4, 2, 1):
            with self.subTest(retention):
                self.clean(retention)
                self.assertEqual(kept.get(retention, kept[4]), self.weeks("station_price"))
                self.assertEqual(averages, self.db.execute("SELECT * FROM average_price ORDER BY id").fetchall())
                self.assertEqual(5, self.db.execute("SELECT count(*) FROM survey_week").fetchone()[0])
                # The app offers the detail of a week only while it is here.
                marked = self.db.execute("SELECT id FROM survey_week WHERE station_imported_at IS NOT NULL ORDER BY id").fetchall()
                self.assertEqual(self.weeks("station_price"), [row[0] for row in marked])

    def test_the_repository_takes_exactly_these_steps(self):
        source = (ROOT / "data/src/main/kotlin/com/anpfuel/data/repository/StationPriceRepositoryImpl.kt").read_text(encoding="utf-8")
        body = re.search(r"fun deleteStationPricesOlderThanRetention\(retentionWeeks: Int\) \{\n(.*?)\n    \}\n", source, re.S)[1]
        self.assertEqual(BODY.split(), body.split())

    def test_the_cleanup_starts_after_an_import(self):
        worker = (ROOT / "data/src/main/kotlin/com/anpfuel/data/worker/SyncWorker.kt").read_text(encoding="utf-8")
        self.assertEqual(1, worker.count("SyncWorkScheduler.enqueueRetentionCleanup(applicationContext)"))


if __name__ == "__main__":
    unittest.main()
