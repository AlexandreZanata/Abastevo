package com.anpfuel.data.local.importing

import androidx.room.Room
import androidx.room.RoomDatabase
import androidx.test.ext.junit.runners.AndroidJUnit4
import com.anpfuel.data.local.AnpFuelDatabase
import com.anpfuel.data.local.AnpFuelDatabaseMigrations
import com.anpfuel.data.local.catalog.MunicipalityCatalogSeeder
import com.anpfuel.data.local.dao.MunicipalityFtsDao
import com.anpfuel.data.local.entity.SurveyWeekEntity
import com.anpfuel.data.local.fts.MunicipalityFtsIndexer
import java.util.UUID
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith

/** BUC-ANP-LOCAL-01. Exercise the generated Room DAOs on a file-backed WAL database. */
@RunWith(AndroidJUnit4::class)
class RoomImportAtomicityTest {
    private val context = ImportTestAssets.applicationContext()
    private val name = "atomic-import-${UUID.randomUUID()}.db"
    private lateinit var db: AnpFuelDatabase
    private val week = ImportTestAssets.sampleWeek
    private val summary get() = ImportTestAssets.resolveSampleFile(context, ImportTestAssets.SUMMARY_SAMPLE)
    private val stations get() = ImportTestAssets.resolveSampleFile(context, ImportTestAssets.STATION_SAMPLE)

    private fun open(): PriceTableBatchImporter {
        if (::db.isInitialized) db.close()
        db = Room.databaseBuilder(context, AnpFuelDatabase::class.java, name)
            .setJournalMode(RoomDatabase.JournalMode.WRITE_AHEAD_LOGGING)
            .addMigrations(*AnpFuelDatabaseMigrations.all())
            .build()
        return ImportTestCatalogSupport.createBatchImporter(context, db)
    }

    @After fun clean() {
        if (::db.isInitialized) db.close()
        context.deleteDatabase(name)
    }

    private suspend fun injectedFailure(block: suspend () -> Unit) {
        val failure = runCatching { block() }.exceptionOrNull()
        assertTrue(generateSequence(failure) { it.cause }.any { it.message?.contains("fixture write failed") == true })
    }

    private fun checkDatabase() {
        val sql = db.openHelper.readableDatabase
        sql.query("PRAGMA integrity_check").use {
            assertTrue(it.moveToFirst())
            assertEquals("ok", it.getString(0))
        }
        sql.query("PRAGMA foreign_key_check").use { assertEquals(0, it.count) }
    }

    @Test fun aFailedIndexRebuildDoesNotBlockTheNextCatalogSeed() = runBlocking {
        open()
        val fts = db.municipalityFtsDao()
        val interrupted = object : MunicipalityFtsDao by fts {
            override suspend fun rebuildIndex() {
                fts.rebuildIndex()
                error("fixture write failed")
            }
        }
        val seeder = MunicipalityCatalogSeeder(context, db, db.municipalityCatalogDao(), MunicipalityFtsIndexer(interrupted))
        injectedFailure { seeder.seedIfEmpty() }
        open()
        assertEquals(0, db.municipalityCatalogDao().count())
        ImportTestCatalogSupport.createCatalogSeeder(context, db).seedIfEmpty()
        assertTrue(db.municipalityCatalogDao().count() > 5_000)
        assertTrue(db.municipalityFtsDao().search("SAO*", 3).isNotEmpty())
        checkDatabase()
    }

    @Test fun summaryFailureRollsBackAcrossRestartAndTwoRetriesRemainIdempotent() = runBlocking {
        val first = open()
        val file = summary
        db.openHelper.writableDatabase.execSQL(
            """CREATE TRIGGER abort_second_batch BEFORE INSERT ON average_price
                WHEN (SELECT COUNT(*) FROM average_price) >= 1000
                BEGIN SELECT RAISE(ABORT, 'fixture write failed'); END""",
        )
        injectedFailure { first.importWeeklySummary(file, week) }

        val retry = open()
        assertEquals(0, db.surveyWeekDao().count())
        assertEquals(0, db.averagePriceDao().count())
        val sql = db.openHelper.writableDatabase
        sql.query("SELECT COUNT(*) FROM import_audit_log WHERE action = 'IMPORTED'").use {
            assertTrue(it.moveToFirst())
            assertEquals(0, it.getInt(0))
        }
        sql.execSQL("DROP TRIGGER abort_second_batch")
        val results = List(2) { async(Dispatchers.IO) { retry.importWeeklySummary(file, week) } }.awaitAll()
        assertEquals(1, results.map { it.surveyWeekId }.distinct().size)
        assertEquals(1, db.surveyWeekDao().count())
        assertEquals(2344, db.averagePriceDao().count())
        checkDatabase()
    }

    @Test fun finalAuditFailureCannotPublishStationRowsOrTheAvailabilityMarker() = runBlocking {
        val first = open()
        val weekId = first.importWeeklySummary(summary, week).surveyWeekId
        db.openHelper.writableDatabase.execSQL(
            """CREATE TRIGGER abort_station_audit BEFORE INSERT ON import_audit_log
                WHEN NEW.action = 'IMPORTED' AND NEW.detail LIKE 'STATION_DETAIL imported rows=%'
                BEGIN SELECT RAISE(ABORT, 'fixture write failed'); END""",
        )
        injectedFailure { first.importStationDetail(stations, week) }

        val retry = open()
        assertEquals(2344, db.averagePriceDao().count())
        assertEquals(0, db.stationPriceDao().count())
        assertNull(requireNotNull(db.surveyWeekDao().findById(weekId)).stationImportedAt)
        assertTrue(db.importAuditLogDao().findBySurveyWeek(weekId).any { it.action == "FAILED" })
        db.openHelper.writableDatabase.execSQL("DROP TRIGGER abort_station_audit")
        retry.importStationDetail(stations, week)
        assertEquals(19676, db.stationPriceDao().count())
        assertNotNull(requireNotNull(db.surveyWeekDao().findById(weekId)).stationImportedAt)
        checkDatabase()
    }

    /** B-BR-APP-SURVEY-04: the stations may come first, and averages that fail later must not take them away. */
    @Test fun aFailedSummaryLeavesAStationOnlyWeekAsItWas() = runBlocking {
        val weekId = open().importStationDetail(stations, week).surveyWeekId
        val stored = requireNotNull(db.surveyWeekDao().findById(weekId))
        db.openHelper.writableDatabase.execSQL(
            """CREATE TRIGGER abort_second_batch BEFORE INSERT ON average_price
                WHEN (SELECT COUNT(*) FROM average_price) >= 1000
                BEGIN SELECT RAISE(ABORT, 'fixture write failed'); END""",
        )
        injectedFailure { open().importWeeklySummary(summary, week) }

        val retry = open()
        assertEquals(stored, db.surveyWeekDao().findById(weekId))
        assertEquals(SurveyWeekEntity.NO_SUMMARY, stored.summaryImportedAt)
        assertEquals(19676, db.stationPriceDao().count())
        assertEquals(0, db.averagePriceDao().count())
        db.openHelper.writableDatabase.execSQL("DROP TRIGGER abort_second_batch")
        retry.importWeeklySummary(summary, week)
        assertEquals(2344, db.averagePriceDao().count())
        assertEquals(1, db.surveyWeekDao().count())
        checkDatabase()
    }
}
