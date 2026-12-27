package com.anpfuel.app.support

import android.content.Context
import androidx.work.WorkManager
import com.anpfuel.app.debug.InstrumentedDbEntryPoint
import com.anpfuel.data.local.AnpFuelDatabase
import com.anpfuel.data.local.catalog.MunicipalityCatalogSeeder
import com.anpfuel.data.local.entity.AveragePriceEntity
import com.anpfuel.data.local.entity.StationPriceEntity
import com.anpfuel.data.local.entity.SurveyWeekEntity
import com.anpfuel.data.local.fts.MunicipalityFtsIndexer
import com.anpfuel.data.mapper.VehicleMapper
import com.anpfuel.data.local.preferences.SyncStateDataStore
import com.anpfuel.data.local.preferences.UserPreferencesDataStore
import com.anpfuel.domain.model.UserPreferences
import com.anpfuel.domain.model.Vehicle
import com.anpfuel.domain.state.SyncJobState
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.DomainId
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.SurveyWeek
import com.anpfuel.domain.valueobject.TankCapacity
import com.anpfuel.domain.valueobject.VehiclePriceSource
import dagger.hilt.android.EntryPointAccessors
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.runBlocking

/**
 * Seeds on-device preferences and Room data for instrumented app flows.
 *
 * Background workers can open Room before an instrumentation method starts.
 * Reset and seed the same live database as the UI. Deleting its file would leave
 * open readers on the unlinked database while the test fills another one.
 */
object InstrumentedAppDataSeeder {

    private fun appDatabase(context: Context): AnpFuelDatabase =
        EntryPointAccessors.fromApplication(context, InstrumentedDbEntryPoint::class.java).database()

    suspend fun seedReturningUserHomeState(context: Context) {
        clearAppStorage(context)
        seedPostSyncState(
            context = context,
            municipality = "Curitiba",
            state = BrazilianState.PARANA,
            surveyWeek = SurveyWeek.fromIsoDates("2026-06-07", "2026-06-13"),
        )
    }

    suspend fun seedReturningUserHomeStateWithVehicle(context: Context) {
        seedReturningUserHomeState(context)
        seedSampleVehicle(context)
    }

    /** The home of [seedReturningUserHomeState] with one surveyed station of the same city and week. */
    suspend fun seedReturningUserWithStation(context: Context, stationName: String) {
        seedReturningUserHomeState(context)
        val surveyWeekId = DomainId.forSurveyWeek(SurveyWeek.fromIsoDates("2026-06-07", "2026-06-13")).value
        val database = appDatabase(context)
        database.surveyWeekDao().updateStationImportedAt(surveyWeekId, 1_718_284_800_000L)
        database.stationPriceDao().insertAll(
            listOf("ETHANOL" to 3.39, "GASOLINE_REGULAR" to 5.79).map { (fuel, price) ->
                StationPriceEntity(
                    id = "station-$fuel",
                    surveyWeekId = surveyWeekId,
                    cnpj = "11222333000181",
                    legalName = stationName,
                    tradeName = stationName,
                    address = "RUA MODELO, 100",
                    municipality = "CURITIBA",
                    state = BrazilianState.PARANA.abbreviation,
                    brand = "BRANCA",
                    fuelProduct = fuel,
                    price = price,
                    collectedAt = "2026-06-09",
                )
            },
        )
    }

    suspend fun seedAppendixA2PostSyncState(context: Context) {
        seedReturningUserWithStation(context, "POSTO MODELO")
        // R3.1.5 needs a city with import history but no current-week
        // data, so its row carries the no-data badge (NEVER_IN_ANP
        // rows show no subtitle by design).
        seedHistoricalAverage(
            context = context,
            surveyWeek = SurveyWeek.fromIsoDates("2026-05-31", "2026-06-06"),
            state = BrazilianState.BAHIA,
            municipality = "BOM JESUS DA LAPA",
        )
        // Warm the FTS catalog once here: first search would pay the
        // 5571-row seed + rebuild inside UI waits, which flakes past
        // timeouts on low-end devices. Searches below then hit warm
        // tables deterministically.
        warmMunicipalityCatalog(context)
    }

    private suspend fun warmMunicipalityCatalog(context: Context) {
        val database = appDatabase(context)
        MunicipalityCatalogSeeder(
            context = context,
            database = database,
            municipalityCatalogDao = database.municipalityCatalogDao(),
            ftsIndexer = MunicipalityFtsIndexer(database.municipalityFtsDao()),
        ).seedIfEmpty()
    }

    private suspend fun seedPostSyncState(
        context: Context,
        municipality: String,
        state: BrazilianState,
        surveyWeek: SurveyWeek,
    ) {
        val surveyWeekId = DomainId.forSurveyWeek(surveyWeek).value

        val database = appDatabase(context)
        database.surveyWeekDao().insert(
            SurveyWeekEntity(
                id = surveyWeekId,
                startDate = surveyWeek.startDate.toString(),
                endDate = surveyWeek.endDate.toString(),
                summaryImportedAt = 1_718_284_800_000L,
                stationImportedAt = null,
            ),
        )
        database.averagePriceDao().insertAll(
            listOf(
                AveragePriceEntity(
                    id = "avg-$municipality-ethanol",
                    surveyWeekId = surveyWeekId,
                    state = state.abbreviation,
                    municipality = municipality.uppercase(),
                    fuelProduct = "ETHANOL",
                    stationCount = 42,
                    unit = "R$/l",
                    avgPrice = 3.42,
                    minPrice = 3.10,
                    maxPrice = 3.80,
                    stdDev = 0.12,
                ),
                AveragePriceEntity(
                    id = "avg-$municipality-gasoline",
                    surveyWeekId = surveyWeekId,
                    state = state.abbreviation,
                    municipality = municipality.uppercase(),
                    fuelProduct = "GASOLINE_REGULAR",
                    stationCount = 38,
                    unit = "R$/l",
                    avgPrice = 5.89,
                    minPrice = 5.50,
                    maxPrice = 6.20,
                    stdDev = 0.15,
                ),
            ),
        )

        SyncStateDataStore(context).writeState(SyncJobState.COMPLETED)
        // Publish the startup preference only after the summary is readable from Hilt.
        check(database.surveyWeekDao().findById(surveyWeekId) != null)
        UserPreferencesDataStore(context).write(
            UserPreferences(
                onboardingCompleted = true,
                activeSurveyWeek = surveyWeek,
                preferredMunicipality = municipality,
                preferredState = state,
                // Deterministic fixture: no background auto-download races
                // with the asserted flows (the auto-download journey is
                // covered by the fresh-install test on real defaults).
                autoDownloadLatestWeek = false,
            ),
        )
        check(UserPreferencesDataStore(context).read().activeSurveyWeek == surveyWeek)
    }

    private suspend fun seedHistoricalAverage(
        context: Context,
        surveyWeek: SurveyWeek,
        state: BrazilianState,
        municipality: String,
    ) {
        val surveyWeekId = DomainId.forSurveyWeek(surveyWeek).value
        val database = appDatabase(context)
        database.surveyWeekDao().insert(
            SurveyWeekEntity(
                id = surveyWeekId,
                startDate = surveyWeek.startDate.toString(),
                endDate = surveyWeek.endDate.toString(),
                summaryImportedAt = 1_718_197_200_000L,
                stationImportedAt = null,
            ),
        )
        val historical = AveragePriceEntity(
            id = "historical-$municipality-ethanol",
            surveyWeekId = surveyWeekId,
            state = state.abbreviation,
            municipality = municipality.uppercase(),
            fuelProduct = "ETHANOL",
            stationCount = 12,
            unit = "R$/l",
            avgPrice = 3.61,
            minPrice = 3.40,
            maxPrice = 3.85,
            stdDev = 0.09,
        )
        database.averagePriceDao().insertAll(
            listOf(
                historical,
                historical.copy(
                    id = "historical-curitiba-ethanol",
                    state = BrazilianState.PARANA.abbreviation,
                    municipality = "CURITIBA",
                ),
            ),
        )
        database.surveyWeekDao().updateStationImportedAt(surveyWeekId, 1_718_197_200_000L)
        database.stationPriceDao().insertAll(
            listOf(
                StationPriceEntity(
                    id = "historical-station-ethanol",
                    surveyWeekId = surveyWeekId,
                    cnpj = "11222333000181",
                    legalName = "POSTO HISTORICO",
                    tradeName = "POSTO HISTORICO",
                    address = "RUA MODELO, 100",
                    municipality = "CURITIBA",
                    state = BrazilianState.PARANA.abbreviation,
                    brand = "BRANCA",
                    fuelProduct = "ETHANOL",
                    price = 3.55,
                    collectedAt = "2026-06-02",
                ),
            ),
        )
    }

    private suspend fun seedSampleVehicle(context: Context) {
        val vehicle = Vehicle.create(
            displayName = "Gol",
            tankCapacity = TankCapacity.of(50.0),
            fuelProduct = FuelProduct.GASOLINE_REGULAR,
            priceSource = VehiclePriceSource.cheapest(),
            sortOrder = 0,
        )
        val database = appDatabase(context)
        database.vehicleDao().upsert(VehicleMapper.toEntity(vehicle))
    }

    fun clearAppStorage(context: Context) {
        runBlocking(Dispatchers.IO) {
            WorkManager.getInstance(context).cancelAllWork().result.get(30, TimeUnit.SECONDS)
            appDatabase(context).clearAllTables()
            UserPreferencesDataStore(context).write(UserPreferences())
            SyncStateDataStore(context).resetToIdle()
        }
    }
}
