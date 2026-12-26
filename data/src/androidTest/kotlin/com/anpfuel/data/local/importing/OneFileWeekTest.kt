package com.anpfuel.data.local.importing

import androidx.room.Room
import androidx.test.ext.junit.runners.AndroidJUnit4
import com.anpfuel.data.local.AnpFuelDatabase
import com.anpfuel.data.mapper.EntityDomainMapper
import com.anpfuel.domain.model.PriceSurvey
import com.anpfuel.domain.valueobject.DomainId
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith

/** B-BR-APP-SURVEY-04: ANP may publish the stations of a week before its averages, or only one of the two files. */
@RunWith(AndroidJUnit4::class)
class OneFileWeekTest {

    private val context = ImportTestAssets.applicationContext()
    private val week = ImportTestAssets.sampleWeek
    private lateinit var database: AnpFuelDatabase
    private lateinit var importer: PriceTableBatchImporter

    @Before
    fun setUp() {
        database = Room.inMemoryDatabaseBuilder(context, AnpFuelDatabase::class.java).allowMainThreadQueries().build()
        importer = ImportTestCatalogSupport.createBatchImporter(context, database)
    }

    @After
    fun tearDown() = database.close()

    @Test
    fun stationsAreStoredWithoutTheAveragesThatMayComeLater(): Unit = runBlocking {
        importer.importStationDetail(ImportTestAssets.resolveSampleFile(context, ImportTestAssets.STATION_SAMPLE), week)

        assertEquals(19676, database.stationPriceDao().count())
        assertTrue(stored().hasStationData)
        assertFalse(stored().hasSummaryData)

        importer.importWeeklySummary(ImportTestAssets.resolveSampleFile(context, ImportTestAssets.SUMMARY_SAMPLE), week)

        assertEquals(1, database.surveyWeekDao().count())
        assertTrue(stored().hasStationData)
        assertTrue(stored().hasSummaryData)
    }

    @Test
    fun theFirstImportOfTheAveragesKeepsItsTime(): Unit = runBlocking {
        val summary = ImportTestAssets.resolveSampleFile(context, ImportTestAssets.SUMMARY_SAMPLE)
        importer.importWeeklySummary(summary, week)
        val first = stored().summaryImportedAt
        importer.importWeeklySummary(summary, week)

        assertEquals(first, stored().summaryImportedAt)
        assertFalse(stored().hasStationData)
    }

    private suspend fun stored(): PriceSurvey =
        EntityDomainMapper.toPriceSurvey(checkNotNull(database.surveyWeekDao().findById(DomainId.forSurveyWeek(week).value)))
}
