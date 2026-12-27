package com.anpfuel.application.usecase.sync

import com.anpfuel.application.error.AppError
import com.anpfuel.domain.event.PriceTableImported
import com.anpfuel.domain.event.SyncJobOutcome
import com.anpfuel.domain.event.SyncRequestSource
import com.anpfuel.domain.model.PriceSurvey
import com.anpfuel.domain.model.PriceTable
import com.anpfuel.domain.model.SurveyWeekCatalogEntry
import com.anpfuel.domain.model.UserPreferences
import com.anpfuel.domain.repository.PriceTableRepository
import com.anpfuel.domain.repository.UserPreferencesRepository
import com.anpfuel.domain.valueobject.DomainId
import com.anpfuel.domain.valueobject.PriceTableType
import com.anpfuel.domain.valueobject.SurveyWeek
import com.anpfuel.domain.valueobject.SurveyWeekSelectionMode
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.mockk
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertInstanceOf
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test
import java.time.Instant

class AutoDownloadLatestWeekUseCaseTest {

    private val userPreferencesRepository = mockk<UserPreferencesRepository>()
    private val priceTableRepository = mockk<PriceTableRepository>()
    private val discoverSurveyWeekCatalogUseCase = mockk<DiscoverSurveyWeekCatalogUseCase>()
    private val selectWeekAndSyncUseCase = mockk<SelectWeekAndSyncUseCase>()

    private lateinit var useCase: AutoDownloadLatestWeekUseCase

    private val latestWeek = SurveyWeek.fromIsoDates("2026-06-07", "2026-06-13")
    private val latestEntry = SurveyWeekCatalogEntry.create(
        surveyWeek = latestWeek,
        summaryUrl = "https://example.com/summary.xlsx",
        stationUrl = "https://example.com/station.xlsx",
    )

    @BeforeEach
    fun setUp() {
        useCase = AutoDownloadLatestWeekUseCase(
            userPreferencesRepository = userPreferencesRepository,
            priceTableRepository = priceTableRepository,
            discoverSurveyWeekCatalogUseCase = discoverSurveyWeekCatalogUseCase,
            selectWeekAndSyncUseCase = selectWeekAndSyncUseCase,
        )
    }

    @Test
    fun returnsDisabledWhenPreferenceOff() = runTest {
        coEvery { userPreferencesRepository.getPreferences() } returns UserPreferences(
            autoDownloadLatestWeek = false,
        )

        val outcome = useCase()

        assertEquals(AutoDownloadLatestWeekOutcome.Disabled, outcome)
        coVerify(exactly = 0) { discoverSurveyWeekCatalogUseCase() }
    }

    @Test
    fun returnsUpToDateWhenLatestWeekAlreadyImported() = runTest {
        coEvery { userPreferencesRepository.getPreferences() } returns UserPreferences(
            autoDownloadLatestWeek = true,
            activeSurveyWeek = latestWeek,
        )
        coEvery { discoverSurveyWeekCatalogUseCase() } returns DiscoverSurveyWeekCatalogOutcome.Success(
            catalog = listOf(latestEntry),
        )
        coEvery { priceTableRepository.findPriceSurveyByWeek(latestWeek) } returns importedSurvey(latestWeek)

        val outcome = useCase()

        assertEquals(AutoDownloadLatestWeekOutcome.UpToDate, outcome)
        coVerify(exactly = 0) { selectWeekAndSyncUseCase(any(), any(), any()) }
    }

    @Test
    fun stationsThatAnpPublishesLaterAreDownloadedOnce() = runTest {
        coEvery { userPreferencesRepository.getPreferences() } returns UserPreferences(activeSurveyWeek = latestWeek)
        coEvery { priceTableRepository.findPriceSurveyByWeek(latestWeek) } returns importedSurvey(latestWeek, stations = false)
        coEvery { selectWeekAndSyncUseCase(any(), any(), any()) } returns SelectWeekAndSyncResult.Success(
            syncResult = SyncPriceTablesResult(outcome = SyncJobOutcome.SUCCESS),
        )
        suspend fun outcomeFor(entry: SurveyWeekCatalogEntry): AutoDownloadLatestWeekOutcome {
            coEvery { discoverSurveyWeekCatalogUseCase() } returns DiscoverSurveyWeekCatalogOutcome.Success(listOf(entry))
            return useCase()
        }

        // Only the averages are listed: there is nothing to look for.
        assertEquals(AutoDownloadLatestWeekOutcome.UpToDate, outcomeFor(latestEntry.copy(stationUrl = null)))

        val stationUrl = checkNotNull(latestEntry.stationUrl)
        coEvery { priceTableRepository.findPriceTableByUrl(stationUrl) } returns null
        assertInstanceOf(AutoDownloadLatestWeekOutcome.Success::class.java, outcomeFor(latestEntry))

        // It came down and could not be used: the same file is not asked for at every start of the app.
        coEvery { priceTableRepository.findPriceTableByUrl(stationUrl) } returns
            PriceTable.create(latestWeek, PriceTableType.STATION_DETAIL, stationUrl).copy(checksum = "refused")
        assertEquals(AutoDownloadLatestWeekOutcome.UpToDate, outcomeFor(latestEntry))
    }

    @Test
    fun aWeekThatStillHasNoAveragesDoesNotHoldTheOnesBeforeIt() = runTest {
        val stationsOnly = latestEntry.copy(summaryUrl = null)
        val older = SurveyWeekCatalogEntry.create(
            surveyWeek = SurveyWeek.fromIsoDates("2026-05-31", "2026-06-06"),
            summaryUrl = "https://example.com/older-summary.xlsx",
            stationUrl = "https://example.com/older-station.xlsx",
        )
        val newestFiles = listOf(older.summaryUrl, latestEntry.stationUrl)
        val synced = SelectWeekAndSyncResult.Success(SyncPriceTablesResult(outcome = SyncJobOutcome.SUCCESS))
        coEvery { discoverSurveyWeekCatalogUseCase() } returns
            DiscoverSurveyWeekCatalogOutcome.Success(listOf(stationsOnly, older))
        coEvery { priceTableRepository.findPriceSurveyByWeek(any()) } returns null
        coEvery { priceTableRepository.findPriceTableByUrl(any()) } returns null
        coEvery { selectWeekAndSyncUseCase(any(), any(), any(), any()) } returns synced

        coEvery { userPreferencesRepository.getPreferences() } returns UserPreferences()
        assertEquals(AutoDownloadLatestWeekOutcome.Success(synced.syncResult), useCase())
        coVerify(exactly = 1) {
            selectWeekAndSyncUseCase(
                stationsOnly, SurveyWeekSelectionMode.LATEST, any(), match { files -> files.map { it.sourceUrl } == newestFiles },
            )
        }

        // The stations are here, and the older averages are still missing.
        coEvery { userPreferencesRepository.getPreferences() } returns UserPreferences(activeSurveyWeek = latestWeek)
        coEvery { priceTableRepository.findPriceSurveyByWeek(latestWeek) } returns importedSurvey(latestWeek)
        assertEquals(AutoDownloadLatestWeekOutcome.Success(synced.syncResult), useCase())

        // Without the prices by station the newest week has nothing for this phone yet.
        coEvery { userPreferencesRepository.getPreferences() } returns UserPreferences(syncStationDetail = false)
        assertEquals(AutoDownloadLatestWeekOutcome.Success(synced.syncResult), useCase())
        coVerify(exactly = 1) { selectWeekAndSyncUseCase(older, SurveyWeekSelectionMode.LATEST, any(), null) }
    }

    @Test
    fun syncsLatestWeekWhenPreferenceEnabledAndDataMissing() = runTest {
        coEvery { userPreferencesRepository.getPreferences() } returns UserPreferences(
            autoDownloadLatestWeek = true,
            activeSurveyWeek = null,
        )
        coEvery { discoverSurveyWeekCatalogUseCase() } returns DiscoverSurveyWeekCatalogOutcome.Success(
            catalog = listOf(latestEntry),
        )
        coEvery { priceTableRepository.findPriceSurveyByWeek(latestWeek) } returns null
        coEvery {
            selectWeekAndSyncUseCase(
                catalogEntry = latestEntry,
                selectionMode = SurveyWeekSelectionMode.LATEST,
                source = SyncRequestSource.SCHEDULED,
            )
        } returns SelectWeekAndSyncResult.Success(
            syncResult = SyncPriceTablesResult(outcome = SyncJobOutcome.SUCCESS),
        )

        val outcome = useCase()

        assertInstanceOf(AutoDownloadLatestWeekOutcome.Success::class.java, outcome)
    }

    /** The week was already on the screen, so an update that brought no file has nothing to call done. */
    @Test
    fun anUpdateOfTheActiveWeekThatBringsNoFileIsFailed() = runTest {
        coEvery { discoverSurveyWeekCatalogUseCase() } returns DiscoverSurveyWeekCatalogOutcome.Success(listOf(latestEntry))
        coEvery { priceTableRepository.findPriceSurveyByWeek(latestWeek) } returns importedSurvey(latestWeek, stations = false)
        coEvery { priceTableRepository.findPriceTableByUrl(any()) } returns null
        val nothing = SyncPriceTablesResult(SyncJobOutcome.PARTIAL, AppError.SyncParseError)
        val averages = nothing.copy(
            events = listOf(
                PriceTableImported.create(
                    PriceTableImported.Payload(DomainId.forSurveyWeek(latestWeek), PriceTableType.WEEKLY_SUMMARY, rowCount = 1),
                ),
            ),
        )
        suspend fun outcomeOf(result: SyncPriceTablesResult, active: SurveyWeek?): AutoDownloadLatestWeekOutcome {
            coEvery { userPreferencesRepository.getPreferences() } returns UserPreferences(activeSurveyWeek = active)
            coEvery { selectWeekAndSyncUseCase(any(), any(), any()) } returns SelectWeekAndSyncResult.Success(result)
            return useCase()
        }

        assertEquals(AutoDownloadLatestWeekOutcome.Failed(AppError.SyncParseError), outcomeOf(nothing, active = latestWeek))
        assertEquals(AutoDownloadLatestWeekOutcome.Success(averages), outcomeOf(averages, active = latestWeek))
        // The saved week became the active one: the driver sees newer prices.
        val older = SurveyWeek.fromIsoDates("2026-05-31", "2026-06-06")
        assertEquals(AutoDownloadLatestWeekOutcome.Success(nothing), outcomeOf(nothing, active = older))
    }

    @Test
    fun returnsFailedWhenCatalogDiscoveryFails() = runTest {
        coEvery { userPreferencesRepository.getPreferences() } returns UserPreferences(
            autoDownloadLatestWeek = true,
        )
        coEvery { discoverSurveyWeekCatalogUseCase() } returns DiscoverSurveyWeekCatalogOutcome.Failure(
            error = AppError.SyncNetworkError,
        )

        val outcome = useCase() as AutoDownloadLatestWeekOutcome.Failed

        assertEquals(AppError.SyncNetworkError, outcome.error)
    }

    private fun importedSurvey(week: SurveyWeek, stations: Boolean = true): PriceSurvey {
        val survey = PriceSurvey.restore(
            id = DomainId.forSurveyWeek(week),
            surveyWeek = week,
            summaryImportedAt = Instant.parse("2026-06-14T10:00:00Z"),
            stationImportedAt = Instant.parse("2026-06-14T10:05:00Z").takeIf { stations },
        )
        return survey
    }
}
