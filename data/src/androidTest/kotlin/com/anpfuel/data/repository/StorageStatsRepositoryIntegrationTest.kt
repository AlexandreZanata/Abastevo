package com.anpfuel.data.repository

import androidx.room.Room
import androidx.test.ext.junit.runners.AndroidJUnit4
import com.anpfuel.data.local.AnpFuelDatabase
import com.anpfuel.data.local.importing.ImportAuditLogger
import com.anpfuel.data.local.importing.ImportTestAssets
import com.anpfuel.data.local.importing.PriceTableBatchImporter
import com.anpfuel.data.local.importing.ImportTestCatalogSupport.createBatchImporter
import com.anpfuel.data.local.fts.MunicipalityFtsIndexer
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Before
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class StorageStatsRepositoryIntegrationTest {

    private lateinit var database: AnpFuelDatabase
    private lateinit var repository: StorageStatsRepositoryImpl

    @Before
    fun setUp() {
        val context = ImportTestAssets.applicationContext()
        database = Room.inMemoryDatabaseBuilder(context, AnpFuelDatabase::class.java)
            .allowMainThreadQueries()
            .build()

        val batchImporter = createBatchImporter(context, database)

        runBlocking {
            val context = ImportTestAssets.applicationContext()
            batchImporter.importWeeklySummary(
                ImportTestAssets.resolveSampleFile(context, ImportTestAssets.SUMMARY_SAMPLE),
                ImportTestAssets.sampleWeek,
            )
            batchImporter.importStationDetail(
                file = ImportTestAssets.resolveSampleFile(context, ImportTestAssets.STATION_SAMPLE),
                surveyWeek = ImportTestAssets.sampleWeek,
            )
        }

        repository = StorageStatsRepositoryImpl(
            averagePriceDao = database.averagePriceDao(),
            stationPriceDao = database.stationPriceDao(),
            surveyWeekDao = database.surveyWeekDao(),
            serverStationCacheDao = database.serverStationCacheDao(),
        )
    }

    @After
    fun tearDown() {
        database.close()
    }

    @Test
    fun getStorageUsageReflectsImportedSampleCounts() = runBlocking {
        val usage = repository.getStorageUsage()

        assertEquals(2344, usage.summaryRowCount)
        assertEquals(19676, usage.stationRowCount)
        assertEquals(1, usage.importedWeekCount)
    }
}
