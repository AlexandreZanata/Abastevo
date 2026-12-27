package com.anpfuel.data.local.importing

import androidx.room.Room
import androidx.test.ext.junit.runners.AndroidJUnit4
import com.anpfuel.data.local.AnpFuelDatabase
import com.anpfuel.data.parser.SurveyFileRefusedException
import com.anpfuel.domain.valueobject.DomainId
import com.anpfuel.domain.valueobject.SurveyWeek
import java.io.File
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Assert.assertThrows
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith

/** B-BR-APP-SURVEY-03: a refused file leaves the stored weeks as they were. */
@RunWith(AndroidJUnit4::class)
class RefusedSurveyFileTest {

    private val nextWeek = SurveyWeek.fromIsoDates("2026-06-14", "2026-06-20")
    private lateinit var database: AnpFuelDatabase
    private lateinit var importer: PriceTableBatchImporter
    private lateinit var summary: File
    private lateinit var stations: File

    @Before
    fun storeOneGoodWeek(): Unit = runBlocking {
        val context = ImportTestAssets.applicationContext()
        database = Room.inMemoryDatabaseBuilder(context, AnpFuelDatabase::class.java)
            .allowMainThreadQueries()
            .build()
        importer = ImportTestCatalogSupport.createBatchImporter(context, database)
        summary = ImportTestAssets.resolveSampleFile(context, ImportTestAssets.SUMMARY_SAMPLE)
        stations = ImportTestAssets.resolveSampleFile(context, ImportTestAssets.STATION_SAMPLE)
        importer.importWeeklySummary(summary, ImportTestAssets.sampleWeek)
        importer.importStationDetail(stations, ImportTestAssets.sampleWeek)
    }

    @After
    fun tearDown() = database.close()

    @Test
    fun filesOfAnotherWeekChangeNothing(): Unit = runBlocking {
        val stored = checkNotNull(database.surveyWeekDao().findById(DomainId.forSurveyWeek(ImportTestAssets.sampleWeek).value))

        for (import in listOf<suspend () -> Unit>(
            { importer.importWeeklySummary(summary, nextWeek) },
            { importer.importStationDetail(stations, nextWeek) },
        )) {
            val refused = assertThrows(SurveyFileRefusedException::class.java) { runBlocking { import() } }
            assertEquals("other-week", refused.reason)
        }

        assertNull(database.surveyWeekDao().findById(DomainId.forSurveyWeek(nextWeek).value))
        assertEquals(stored, database.surveyWeekDao().findById(stored.id))
        assertEquals(2344, database.averagePriceDao().count())
        assertEquals(19676, database.stationPriceDao().count())
    }

    @Test
    fun theSizeOfAWeekComesFromTheLastOneBesideIt(): Unit = runBlocking {
        val stored = DomainId.forSurveyWeek(ImportTestAssets.sampleWeek).value
        val next = DomainId.forSurveyWeek(nextWeek).value

        assertEquals(2344, database.averagePriceDao().countByFuelInLastWeekBeside(next).sumOf { it.rowCount })
        assertEquals(19676, database.stationPriceDao().countByFuelInLastWeekBeside(next).sumOf { it.rowCount })
        assertEquals(emptyList<Any>(), database.averagePriceDao().countByFuelInLastWeekBeside(stored))
    }
}
