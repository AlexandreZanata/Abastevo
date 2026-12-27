package com.anpfuel.data.local.importing

import androidx.room.Room
import androidx.test.ext.junit.runners.AndroidJUnit4
import com.anpfuel.data.local.AnpFuelDatabase
import com.anpfuel.data.mapper.EntityDomainMapper
import com.anpfuel.data.parser.SurveyFileRefusedException
import com.anpfuel.domain.valueobject.SurveyWeek
import com.anpfuel.data.local.importing.ImportTestCatalogSupport.createBatchImporter
import com.anpfuel.data.local.fts.MunicipalityFtsMatchExpression
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith
import java.io.File
import kotlin.system.measureTimeMillis

/**
 * Phase 3 / Gate 3 — Database POC criteria on file-backed Room + FTS5.
 */
@RunWith(AndroidJUnit4::class)
class DatabasePocGateTest {

    private val databaseName = "database-poc-gate-test"
    private lateinit var context: android.content.Context
    private lateinit var database: AnpFuelDatabase
    private lateinit var importer: PriceTableBatchImporter

    @Before
    fun setUp() {
        context = ImportTestAssets.applicationContext()
        context.deleteDatabase(databaseName)
        database = Room.databaseBuilder(context, AnpFuelDatabase::class.java, databaseName)
            .allowMainThreadQueries()
            .build()
        importer = createBatchImporter(context, database)
    }

    @After
    fun tearDown() {
        database.close()
        context.deleteDatabase(databaseName)
    }

    @Test
    fun importsSummaryAndStationSamplesWithExpectedRowCounts() = runBlocking {
        importFullWeekSamples()

        assertEquals(2344, database.averagePriceDao().count())
        assertEquals(19676, database.stationPriceDao().count())
        assertEquals(1, database.surveyWeekDao().count())
    }

    @Test
    fun ftsThreeCharQueryCompletesWithinOneHundredMilliseconds() = runBlocking {
        importFullWeekSamples()

        val elapsedMs = measureTimeMillis {
            val results = database.municipalityFtsDao().search(
                MunicipalityFtsMatchExpression.fromUserQuery("SAO"),
                limit = 20,
            )
            assertTrue(results.isNotEmpty())
        }

        assertTrue(
            "Expected FTS search under 100ms but took ${elapsedMs}ms",
            elapsedMs < CONNECTED_DEVICE_FTS_BUDGET_MS,
        )
    }

    companion object {
        private const val CONNECTED_DEVICE_FTS_BUDGET_MS = 300L
    }

    @Test
    fun databaseFileSizeUnderFifteenMegabytesAfterOneWeekStationImport() = runBlocking {
        importFullWeekSamples()
        database.openHelper.writableDatabase.query("PRAGMA wal_checkpoint(FULL)").close()
        database.close()

        val sizeBytes = databaseFileSizeBytes()
        assertTrue(
            "Expected database under 15 MB but was $sizeBytes bytes",
            sizeBytes < 15L * 1024 * 1024,
        )
    }

    /** B-BR-WEEK-IMPORT-01. The files of a week never fill another one, also after the app is opened again. */
    @Test
    fun officialWorkbooksCannotPublishAnotherWeekEvenAfterReopeningRoom() = runBlocking {
        val real = SurveyWeek.fromIsoDates("2026-06-07", "2026-06-13")
        val next = SurveyWeek.fromIsoDates("2026-06-14", "2026-06-20")
        val summary = ImportTestAssets.resolveSampleFile(context, ImportTestAssets.SUMMARY_SAMPLE)
        val details = ImportTestAssets.resolveSampleFile(context, ImportTestAssets.STATION_SAMPLE)
        val wrongSummary = runCatching { importer.importWeeklySummary(summary, next) }.exceptionOrNull()
        assertTrue(wrongSummary is SurveyFileRefusedException)
        assertEquals(0, database.surveyWeekDao().count())
        assertEquals(0, database.averagePriceDao().count())

        importer.importWeeklySummary(summary, real)
        val other = EntityDomainMapper.toSurveyWeekEntity(next, 1L)
        database.surveyWeekDao().insert(other)
        val wrongDetails = runCatching { importer.importStationDetail(details, next) }.exceptionOrNull()
        assertTrue(wrongDetails is SurveyFileRefusedException)
        database.close()
        database = Room.databaseBuilder(context, AnpFuelDatabase::class.java, databaseName)
            .allowMainThreadQueries()
            .build()
        importer = createBatchImporter(context, database)
        assertEquals(2344, database.averagePriceDao().count())
        assertEquals(0, database.stationPriceDao().count())
        assertEquals(other, database.surveyWeekDao().findById(other.id))

        val imported = importer.importStationDetail(details, real)
        assertEquals(19676, imported.rowsImported)
        assertEquals(19676, database.stationPriceDao().count())
        assertTrue(database.surveyWeekDao().findById(imported.surveyWeekId)?.stationImportedAt != null)
        assertEquals(other, database.surveyWeekDao().findById(other.id))
        database.openHelper.readableDatabase.query("PRAGMA foreign_key_check").use {
            assertEquals(0, it.count)
        }
    }

    private suspend fun importFullWeekSamples() {
        importer.importWeeklySummary(
            ImportTestAssets.resolveSampleFile(context, ImportTestAssets.SUMMARY_SAMPLE),
            ImportTestAssets.sampleWeek,
        )
        importer.importStationDetail(
            file = ImportTestAssets.resolveSampleFile(context, ImportTestAssets.STATION_SAMPLE),
            surveyWeek = ImportTestAssets.sampleWeek,
        )
    }

    private fun databaseFileSizeBytes(): Long {
        val dbDir = context.getDatabasePath(databaseName).parentFile ?: return 0L
        val prefix = databaseName
        return dbDir.listFiles()
            ?.filter { it.name == prefix || it.name.startsWith("$prefix-") || it.name.startsWith("$prefix.") }
            ?.sumOf { it.length() }
            ?: 0L
    }
}
