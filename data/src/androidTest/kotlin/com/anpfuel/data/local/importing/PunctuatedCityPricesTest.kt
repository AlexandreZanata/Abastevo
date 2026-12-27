package com.anpfuel.data.local.importing

import androidx.room.Room
import androidx.test.ext.junit.runners.AndroidJUnit4
import com.anpfuel.data.local.AnpFuelDatabase
import com.anpfuel.data.repository.AveragePriceRepositoryImpl
import com.anpfuel.data.repository.StationPriceRepositoryImpl
import com.anpfuel.domain.discovery.DiscoverySort
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.SurveyWeek
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith

/** BR-016 on the real ANP layout, whose rows keep the hyphen the search key drops. */
@RunWith(AndroidJUnit4::class)
class PunctuatedCityPricesTest {

    private lateinit var database: AnpFuelDatabase
    private val week = SurveyWeek.fromIsoDates("2026-06-07", "2026-06-13")

    @Before
    fun importSamples(): Unit = runBlocking {
        val context = ImportTestAssets.applicationContext()
        database = Room.inMemoryDatabaseBuilder(context, AnpFuelDatabase::class.java).build()
        val importer = ImportTestCatalogSupport.createBatchImporter(context, database)
        importer.importWeeklySummary(
            ImportTestAssets.resolveSampleFile(context, ImportTestAssets.SUMMARY_SAMPLE),
            ImportTestAssets.sampleWeek,
        )
        importer.importStationDetail(
            file = ImportTestAssets.resolveSampleFile(context, ImportTestAssets.STATION_SAMPLE),
            surveyWeek = ImportTestAssets.sampleWeek,
        )
    }

    @After
    fun close() = database.close()

    @Test
    fun catalogNameFindsEveryImportedAverageAndItsHistory() = runBlocking {
        val averages = AveragePriceRepositoryImpl(database.averagePriceDao(), database.surveyWeekDao())

        assertEquals(6, averages.getPricesByMunicipality(BrazilianState.RONDONIA, CITY, week).size)
        assertEquals(1, averages.getPriceHistory(BrazilianState.RONDONIA, CITY, FuelProduct.GASOLINE_REGULAR).size)
        assertTrue(averages.getPricesByMunicipality(BrazilianState.SAO_PAULO, CITY, week).isEmpty())
    }

    @Test
    fun catalogNameFindsImportedStationsInEveryRead() = runBlocking {
        val stations = StationPriceRepositoryImpl(database.stationPriceDao(), database.surveyWeekDao())
        val state = BrazilianState.RONDONIA
        val fuel = FuelProduct.GASOLINE_REGULAR

        assertTrue(stations.hasStationData(week, state, CITY))
        assertEquals(41, FuelProduct.entries.sumOf { stations.getStationPrices(state, CITY, it, week).size })

        val all = stations.getStationPrices(state, CITY, fuel, week)
        for (sort in DiscoverySort.entries) {
            val page = stations.getStationPricesPage(state, CITY, fuel, week, null, sort, 0, 100)
            assertEquals(all.map { it.id }.toSet(), page.items.map { it.id }.toSet())
            assertEquals(all.size, page.totalCount)
        }
        val cheapest = stations.getStationPricesPage(state, CITY, fuel, week, null, DiscoverySort.PRICE_ASC, 0, 1)
        assertEquals(all.minOf { it.price.value }, cheapest.items.single().price.value)
        assertNotNull(stations.findStationPrice(state, CITY, fuel, week, all.first().station.cnpj.digits))
    }

    private companion object {
        /** Spelling saved as the preferred city when it is chosen from the IBGE catalog. */
        const val CITY = "JI-PARANÁ"
    }
}
