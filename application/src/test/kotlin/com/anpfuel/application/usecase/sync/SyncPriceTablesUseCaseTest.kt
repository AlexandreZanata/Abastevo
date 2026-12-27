package com.anpfuel.application.usecase.sync

import com.anpfuel.application.error.AppError
import com.anpfuel.application.sync.SyncExecutionLock
import com.anpfuel.application.usecase.price.GetShownSurveyWeekUseCase
import com.anpfuel.application.usecase.price.ShownSurveyWeek
import com.anpfuel.application.usecase.settings.ApplyStationDetailRetentionUseCase
import com.anpfuel.domain.event.DomainEvent
import com.anpfuel.domain.event.PriceTableDiscovered
import com.anpfuel.domain.event.PriceTableDownloaded
import com.anpfuel.domain.event.PriceTableImported
import com.anpfuel.domain.event.SyncJobCompleted
import com.anpfuel.domain.event.SyncJobOutcome
import com.anpfuel.domain.event.SyncRequestSource
import com.anpfuel.domain.event.SyncRequested
import com.anpfuel.domain.exception.DomainException
import com.anpfuel.domain.model.PriceSurvey
import com.anpfuel.domain.model.PriceTable
import com.anpfuel.domain.model.SurveyWeekCatalogEntry
import com.anpfuel.domain.model.UserPreferences
import com.anpfuel.domain.repository.DomainEventPublisher
import com.anpfuel.domain.repository.PriceTableRepository
import com.anpfuel.domain.repository.PriceTableSyncGateway
import com.anpfuel.domain.repository.SyncJobRepository
import com.anpfuel.domain.repository.UserPreferencesRepository
import com.anpfuel.domain.rule.NewerSurveyWeek
import com.anpfuel.domain.state.SyncJobState
import com.anpfuel.domain.valueobject.DomainId
import com.anpfuel.domain.valueobject.PriceTableType
import com.anpfuel.domain.valueobject.SurveyWeek
import com.anpfuel.domain.valueobject.SurveyWeekSelectionMode
import io.mockk.clearMocks
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.mockk
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertInstanceOf
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test
import java.io.IOException
import java.time.Instant

class SyncPriceTablesUseCaseTest {

    private val syncJobRepository = mockk<SyncJobRepository>()
    private val priceTableRepository = mockk<PriceTableRepository>(relaxed = true)
    private val priceTableSyncGateway = mockk<PriceTableSyncGateway>()
    private val userPreferencesRepository = mockk<UserPreferencesRepository>()
    private val eventPublisher = mockk<DomainEventPublisher>()
    private val applyStationDetailRetentionUseCase = mockk<ApplyStationDetailRetentionUseCase>()

    private lateinit var useCase: SyncPriceTablesUseCase
    private lateinit var syncState: SyncJobState
    private val publishedEvents = mutableListOf<DomainEvent>()

    private val surveyWeek = SurveyWeek.fromIsoDates("2026-06-07", "2026-06-13")
    private val summaryUrl =
        "https://www.gov.br/anp/pt-br/assuntos/precos-e-defesa-da-concorrencia/precos/" +
            "arquivos-lpc/2026/resumo_semanal_lpc_2026-06-07_2026-06-13.xlsx"
    private val stationUrl =
        "https://www.gov.br/anp/pt-br/assuntos/precos-e-defesa-da-concorrencia/precos/" +
            "arquivos-lpc/2026/revendas_lpc_2026-06-07_2026-06-13.xlsx"

    @BeforeEach
    fun setUp() {
        syncState = SyncJobState.IDLE
        publishedEvents.clear()

        coEvery { syncJobRepository.getCurrentState() } answers { syncState }
        coEvery { syncJobRepository.saveState(any()) } answers {
            syncState = firstArg<SyncJobState>()
        }
        coEvery { eventPublisher.publish(any()) } answers {
            publishedEvents += firstArg<DomainEvent>()
        }
        coEvery { applyStationDetailRetentionUseCase.invoke() } returns Unit

        useCase = SyncPriceTablesUseCase(
            syncJobRepository = syncJobRepository,
            priceTableRepository = priceTableRepository,
            priceTableSyncGateway = priceTableSyncGateway,
            userPreferencesRepository = userPreferencesRepository,
            eventPublisher = eventPublisher,
            applyStationDetailRetentionUseCase = applyStationDetailRetentionUseCase,
            syncExecutionLock = SyncExecutionLock(),
        )
    }

    @Test
    fun usesPreDiscoveredWeekTablesWithoutListingDiscovery() = runTest {
        val preDiscovered = latestWeekTables()
        val downloadedSummary = preDiscovered.first().copy(checksum = "summary-sha")
        val downloadedStation = preDiscovered.last().copy(checksum = "station-sha")

        coEvery { userPreferencesRepository.getPreferences() } returns UserPreferences(syncStationDetail = true)
        coEvery { priceTableRepository.findPriceSurveyByWeek(surveyWeek) } returns null
        coEvery { priceTableRepository.findPriceTableByUrl(any()) } returns null
        coEvery { priceTableSyncGateway.downloadPriceTable(preDiscovered.first()) } returns downloadedSummary
        coEvery { priceTableSyncGateway.downloadPriceTable(preDiscovered.last()) } returns downloadedStation
        coEvery { priceTableSyncGateway.importWeeklySummary(downloadedSummary) } returns summaryImportPayload()
        coEvery { priceTableSyncGateway.importStationDetail(downloadedStation) } returns stationImportPayload()

        val result = useCase.invoke(
            source = SyncRequestSource.FIRST_LAUNCH,
            targetSurveyWeek = surveyWeek,
            preDiscoveredWeekTables = preDiscovered,
        )

        assertEquals(SyncJobOutcome.SUCCESS, result.outcome)
        coVerify(exactly = 0) { priceTableSyncGateway.discoverPriceTables() }
    }

    @Test
    fun happyPathDiscoversDownloadsParsesAndImportsLatestWeek() = runTest {
        val discovered = latestWeekTables()
        val downloadedSummary = discovered.first().copy(checksum = "summary-sha")
        val downloadedStation = discovered.last().copy(checksum = "station-sha")

        coEvery { userPreferencesRepository.getPreferences() } returns UserPreferences(syncStationDetail = true)
        coEvery { priceTableSyncGateway.discoverPriceTables() } returns discovered
        coEvery { priceTableRepository.findPriceSurveyByWeek(surveyWeek) } returns null
        coEvery { priceTableRepository.findPriceTableByUrl(any()) } returns null
        coEvery { priceTableSyncGateway.downloadPriceTable(discovered.first()) } returns downloadedSummary
        coEvery { priceTableSyncGateway.downloadPriceTable(discovered.last()) } returns downloadedStation
        coEvery { priceTableSyncGateway.importWeeklySummary(downloadedSummary) } returns summaryImportPayload()
        coEvery { priceTableSyncGateway.importStationDetail(downloadedStation) } returns stationImportPayload()

        val result = useCase.invoke(SyncRequestSource.MANUAL)

        assertEquals(SyncJobOutcome.SUCCESS, result.outcome)
        assertEquals(null, result.error)
        assertInstanceOf(SyncRequested::class.java, result.events.first())
        assertEquals(2, result.events.filterIsInstance<PriceTableDiscovered>().size)
        assertEquals(2, result.events.filterIsInstance<PriceTableDownloaded>().size)
        assertEquals(2, result.events.filterIsInstance<PriceTableImported>().size)
        assertInstanceOf(SyncJobCompleted::class.java, result.events.last())

        coVerify(exactly = 1) { priceTableSyncGateway.importWeeklySummary(downloadedSummary) }
        coVerify(exactly = 1) { priceTableSyncGateway.importStationDetail(downloadedStation) }
        coVerify(exactly = 2) { priceTableRepository.saveDiscoveredPriceTable(any()) }
        coVerify(exactly = 1) { applyStationDetailRetentionUseCase.invoke() }
    }

    @Test
    fun returnsSyncNoNewDataWhenLatestWeekAlreadyImportedWithChecksum() = runTest {
        val discovered = latestWeekTables()
        val importedSurvey = PriceSurvey.restore(
            id = DomainId.forSurveyWeek(surveyWeek),
            surveyWeek = surveyWeek,
            summaryImportedAt = Instant.parse("2026-06-14T10:00:00Z"),
            stationImportedAt = Instant.parse("2026-06-14T10:05:00Z"),
        )

        coEvery { userPreferencesRepository.getPreferences() } returns UserPreferences(syncStationDetail = true)
        coEvery { priceTableSyncGateway.discoverPriceTables() } returns discovered
        coEvery { priceTableRepository.findPriceSurveyByWeek(surveyWeek) } returns importedSurvey
        coEvery { priceTableRepository.findPriceTableByUrl(summaryUrl) } returns discovered.first()
            .copy(checksum = "summary-sha")
        coEvery { priceTableRepository.findPriceTableByUrl(stationUrl) } returns discovered.last()
            .copy(checksum = "station-sha")

        val result = useCase.invoke(SyncRequestSource.SCHEDULED)

        assertEquals(SyncJobOutcome.NO_NEW_DATA, result.outcome)
        assertEquals(AppError.SyncNoNewData, result.error)
        coVerify(exactly = 0) { priceTableSyncGateway.downloadPriceTable(any()) }
        coVerify(exactly = 0) { priceTableSyncGateway.importWeeklySummary(any()) }
        coVerify(exactly = 0) { priceTableSyncGateway.importStationDetail(any()) }
    }

    @Test
    fun networkFailurePreservesCacheAndMapsSyncNetworkError() = runTest {
        val discovered = listOf(latestWeekTables().first())

        coEvery { userPreferencesRepository.getPreferences() } returns UserPreferences(syncStationDetail = false)
        coEvery { priceTableSyncGateway.discoverPriceTables() } returns discovered
        coEvery { priceTableRepository.findPriceSurveyByWeek(surveyWeek) } returns null
        coEvery { priceTableRepository.findPriceTableByUrl(summaryUrl) } returns null
        coEvery { priceTableSyncGateway.downloadPriceTable(any()) } throws IOException("HTTP 503")

        val result = useCase.invoke(SyncRequestSource.MANUAL)

        assertEquals(SyncJobOutcome.FAILED, result.outcome)
        assertEquals(AppError.SyncNetworkError, result.error)
        coVerify(exactly = 0) { priceTableSyncGateway.importWeeklySummary(any()) }
        coVerify(exactly = 0) { priceTableSyncGateway.importStationDetail(any()) }
        coVerify(exactly = 0) { priceTableRepository.importAveragePrices(any()) }
        coVerify(exactly = 0) { priceTableRepository.importStationPrices(any()) }
    }

    @Test
    fun aWeekWithOneListedFileIsStored() = runTest {
        coEvery { userPreferencesRepository.getPreferences() } returns UserPreferences(syncStationDetail = true)
        coEvery { priceTableRepository.findPriceSurveyByWeek(surveyWeek) } returns null
        coEvery { priceTableSyncGateway.downloadPriceTable(any()) } answers { firstArg() }
        coEvery { priceTableSyncGateway.importWeeklySummary(any()) } returns summaryImportPayload()
        coEvery { priceTableSyncGateway.importStationDetail(any()) } returns stationImportPayload()

        for (only in latestWeekTables()) {
            coEvery { priceTableSyncGateway.discoverPriceTables() } returns listOf(only)
            val result = useCase.invoke(SyncRequestSource.MANUAL)

            assertEquals(SyncJobOutcome.SUCCESS, result.outcome, only.tableType.name)
            assertEquals(1, result.events.filterIsInstance<PriceTableImported>().size)
        }
    }

    @Test
    fun oneFileThatFailsDoesNotHoldTheOther() = runTest {
        val (summary, stations) = latestWeekTables()
        coEvery { userPreferencesRepository.getPreferences() } returns UserPreferences(syncStationDetail = true)
        coEvery { priceTableRepository.findPriceSurveyByWeek(surveyWeek) } returns null
        coEvery { priceTableSyncGateway.discoverPriceTables() } returns listOf(summary, stations)
        coEvery { priceTableSyncGateway.importStationDetail(any()) } returns stationImportPayload()

        // The averages cannot be read.
        coEvery { priceTableSyncGateway.downloadPriceTable(any()) } answers { firstArg() }
        coEvery { priceTableSyncGateway.importWeeklySummary(any()) } throws IllegalStateException("price-order")
        val refused = useCase.invoke(SyncRequestSource.MANUAL)
        assertEquals(SyncJobOutcome.PARTIAL, refused.outcome)
        assertEquals(AppError.SyncParseError, refused.error)

        // The averages cannot be downloaded.
        coEvery { priceTableSyncGateway.downloadPriceTable(summary) } throws IOException("HTTP 404")
        val missing = useCase.invoke(SyncRequestSource.MANUAL)
        assertEquals(SyncJobOutcome.PARTIAL, missing.outcome)
        assertEquals(AppError.SyncNetworkError, missing.error)

        coVerify(exactly = 2) { priceTableSyncGateway.importStationDetail(any()) }
        assertEquals(SyncJobState.IDLE, syncState)
    }

    @Test
    fun aFileIsRememberedOnlyWhenItWasStoredOrRefused() = runTest {
        val remembered = mutableListOf<PriceTableType>()
        coEvery { userPreferencesRepository.getPreferences() } returns UserPreferences(syncStationDetail = true)
        coEvery { priceTableRepository.findPriceSurveyByWeek(surveyWeek) } returns null
        coEvery { priceTableRepository.saveDiscoveredPriceTable(any()) } answers {
            remembered += firstArg<PriceTable>().tableType
        }
        coEvery { priceTableSyncGateway.discoverPriceTables() } returns latestWeekTables()
        coEvery { priceTableSyncGateway.downloadPriceTable(any()) } answers { firstArg<PriceTable>().copy(checksum = "sha") }

        // The phone had no space, and then the app was closed: neither file was judged.
        coEvery { priceTableSyncGateway.importWeeklySummary(any()) } throws IOException("disk full")
        coEvery { priceTableSyncGateway.importStationDetail(any()) } throws CancellationException("closed")
        val closed = runCatching { useCase.invoke(SyncRequestSource.SCHEDULED) }
        assertInstanceOf(CancellationException::class.java, closed.exceptionOrNull())
        assertEquals(emptyList<PriceTableType>(), remembered)

        coEvery { priceTableSyncGateway.importWeeklySummary(any()) } returns summaryImportPayload()
        coEvery { priceTableSyncGateway.importStationDetail(any()) } throws IllegalStateException("missing-column")
        assertEquals(SyncJobOutcome.PARTIAL, useCase.invoke(SyncRequestSource.SCHEDULED).outcome)
        assertEquals(PriceTableType.entries.toList(), remembered)
    }

    @Test
    fun theNewestAveragesAndTheNewestStationsMayBeOfTwoWeeks() = runTest {
        val older = SurveyWeek.fromIsoDates("2026-05-31", "2026-06-06")
        val olderTables = PriceTableType.entries.associateWith {
            PriceTable.create(older, it, "https://example.com/older-${it.name}.xlsx")
        }
        val (summary, stations) = latestWeekTables()
        coEvery { userPreferencesRepository.getPreferences() } returns UserPreferences(syncStationDetail = true)
        coEvery { priceTableRepository.findPriceSurveyByWeek(any()) } returns null
        coEvery { priceTableSyncGateway.downloadPriceTable(any()) } answers { firstArg() }
        coEvery { priceTableSyncGateway.importWeeklySummary(any()) } answers {
            summaryImportPayload(firstArg<PriceTable>().surveyWeek)
        }
        coEvery { priceTableSyncGateway.importStationDetail(any()) } answers {
            stationImportPayload(firstArg<PriceTable>().surveyWeek)
        }

        for (alone in listOf(summary, stations)) {
            val other = PriceTableType.entries.single { it != alone.tableType }
            coEvery { priceTableSyncGateway.discoverPriceTables() } returns olderTables.values + alone

            assertEquals(SyncJobOutcome.SUCCESS, useCase.invoke(SyncRequestSource.MANUAL).outcome, alone.tableType.name)
            coVerify(exactly = 1) { priceTableSyncGateway.downloadPriceTable(alone) }
            coVerify(exactly = 1) { priceTableSyncGateway.downloadPriceTable(olderTables.getValue(other)) }
            coVerify(exactly = 0) { priceTableSyncGateway.downloadPriceTable(olderTables.getValue(alone.tableType)) }
            clearMocks(priceTableSyncGateway, answers = false)
        }
    }

    @Test
    fun recoversOrphanedActiveSyncStateBeforeStartingSync() = runTest {
        syncState = SyncJobState.DISCOVERING
        val discovered = latestWeekTables()
        val downloadedSummary = discovered.first().copy(checksum = "summary-sha")
        val downloadedStation = discovered.last().copy(checksum = "station-sha")

        coEvery { userPreferencesRepository.getPreferences() } returns UserPreferences(syncStationDetail = true)
        coEvery { priceTableSyncGateway.discoverPriceTables() } returns discovered
        coEvery { priceTableRepository.findPriceSurveyByWeek(surveyWeek) } returns null
        coEvery { priceTableRepository.findPriceTableByUrl(any()) } returns null
        coEvery { priceTableSyncGateway.downloadPriceTable(discovered.first()) } returns downloadedSummary
        coEvery { priceTableSyncGateway.downloadPriceTable(discovered.last()) } returns downloadedStation
        coEvery { priceTableSyncGateway.importWeeklySummary(downloadedSummary) } returns summaryImportPayload()
        coEvery { priceTableSyncGateway.importStationDetail(downloadedStation) } returns stationImportPayload()

        val result = useCase.invoke(SyncRequestSource.MANUAL)

        assertEquals(SyncJobOutcome.SUCCESS, result.outcome)
        coVerify(exactly = 1) { priceTableSyncGateway.discoverPriceTables() }
    }

    @Test
    fun syncsTargetSurveyWeekWhenExplicitlyProvided() = runTest {
        val olderWeek = SurveyWeek.fromIsoDates("2026-05-31", "2026-06-06")
        val olderSummaryUrl =
            "https://www.gov.br/anp/pt-br/assuntos/precos-e-defesa-da-concorrencia/precos/" +
                "arquivos-lpc/2026/resumo_semanal_lpc_2026-05-31_2026-06-06.xlsx"
        val olderStationUrl =
            "https://www.gov.br/anp/pt-br/assuntos/precos-e-defesa-da-concorrencia/precos/" +
                "arquivos-lpc/2026/revendas_lpc_2026-05-31_2026-06-06.xlsx"
        val discovered = latestWeekTables() + listOf(
            PriceTable.create(
                surveyWeek = olderWeek,
                tableType = PriceTableType.WEEKLY_SUMMARY,
                sourceUrl = olderSummaryUrl,
            ),
            PriceTable.create(
                surveyWeek = olderWeek,
                tableType = PriceTableType.STATION_DETAIL,
                sourceUrl = olderStationUrl,
            ),
        )
        val downloadedSummary = discovered[2].copy(checksum = "older-summary-sha")
        val downloadedStation = discovered[3].copy(checksum = "older-station-sha")

        coEvery { userPreferencesRepository.getPreferences() } returns UserPreferences(syncStationDetail = true)
        coEvery { priceTableSyncGateway.discoverPriceTables() } returns discovered
        coEvery { priceTableRepository.findPriceSurveyByWeek(olderWeek) } returns null
        coEvery { priceTableRepository.findPriceTableByUrl(any()) } returns null
        coEvery { priceTableSyncGateway.downloadPriceTable(discovered[2]) } returns downloadedSummary
        coEvery { priceTableSyncGateway.downloadPriceTable(discovered[3]) } returns downloadedStation
        coEvery { priceTableSyncGateway.importWeeklySummary(downloadedSummary) } returns
            summaryImportPayload(olderWeek)
        coEvery { priceTableSyncGateway.importStationDetail(downloadedStation) } returns
            stationImportPayload(olderWeek)

        val result = useCase.invoke(SyncRequestSource.MANUAL, targetSurveyWeek = olderWeek)

        assertEquals(SyncJobOutcome.SUCCESS, result.outcome)
        assertEquals(2, result.events.filterIsInstance<PriceTableDiscovered>().size)
        coVerify(exactly = 0) { priceTableSyncGateway.downloadPriceTable(discovered.first()) }
        coVerify(exactly = 1) { priceTableSyncGateway.downloadPriceTable(discovered[2]) }
        coVerify(exactly = 1) { priceTableSyncGateway.downloadPriceTable(discovered[3]) }
    }

    @Test
    fun usesActiveSurveyWeekFromPreferencesWhenTargetNotProvided() = runTest {
        val olderWeek = SurveyWeek.fromIsoDates("2026-05-31", "2026-06-06")
        val olderSummaryUrl =
            "https://www.gov.br/anp/pt-br/assuntos/precos-e-defesa-da-concorrencia/precos/" +
                "arquivos-lpc/2026/resumo_semanal_lpc_2026-05-31_2026-06-06.xlsx"
        val olderSummary = PriceTable.create(
            surveyWeek = olderWeek,
            tableType = PriceTableType.WEEKLY_SUMMARY,
            sourceUrl = olderSummaryUrl,
        )
        val discovered = latestWeekTables() + olderSummary
        val downloadedSummary = olderSummary.copy(checksum = "older-summary-sha")

        coEvery { userPreferencesRepository.getPreferences() } returns UserPreferences(
            syncStationDetail = false,
            autoDownloadLatestWeek = false,
            activeSurveyWeek = olderWeek,
        )
        coEvery { priceTableSyncGateway.discoverPriceTables() } returns discovered
        coEvery { priceTableRepository.findPriceSurveyByWeek(olderWeek) } returns null
        coEvery { priceTableRepository.findPriceTableByUrl(olderSummaryUrl) } returns null
        coEvery { priceTableSyncGateway.downloadPriceTable(olderSummary) } returns downloadedSummary
        coEvery { priceTableSyncGateway.importWeeklySummary(downloadedSummary) } returns
            summaryImportPayload(olderWeek)

        val result = useCase.invoke(SyncRequestSource.MANUAL)

        assertEquals(SyncJobOutcome.SUCCESS, result.outcome)
        coVerify(exactly = 1) { priceTableSyncGateway.downloadPriceTable(olderSummary) }
        coVerify(exactly = 0) { priceTableSyncGateway.downloadPriceTable(discovered.first()) }
    }

    @Test
    fun throwsWhenTargetSurveyWeekMissingFromDiscovery() = runTest {
        val missingWeek = SurveyWeek.fromIsoDates("2026-01-01", "2026-01-07")

        coEvery { userPreferencesRepository.getPreferences() } returns UserPreferences()
        coEvery { priceTableSyncGateway.discoverPriceTables() } returns latestWeekTables()

        assertThrows(DomainException::class.java) {
            kotlinx.coroutines.runBlocking {
                useCase.invoke(SyncRequestSource.MANUAL, targetSurveyWeek = missingWeek)
            }
        }
        assertEquals(SyncJobState.IDLE, syncState)

        coVerify(exactly = 0) { priceTableSyncGateway.downloadPriceTable(any()) }
    }

    private val previousWeek = SurveyWeek.fromIsoDates("2026-05-31", "2026-06-06")
    private val entry = SurveyWeekCatalogEntry.create(surveyWeek, summaryUrl, stationUrl)
    private val completed = mutableListOf<Pair<SyncJobOutcome, SurveyWeek?>>()

    private fun manualPicker(withStations: Boolean = false): SelectWeekAndSyncUseCase {
        var preferences = UserPreferences(activeSurveyWeek = previousWeek, syncStationDetail = withStations)
        coEvery { userPreferencesRepository.getPreferences() } answers { preferences }
        coEvery { userPreferencesRepository.selectSurveyWeek(any()) } answers {
            preferences = preferences.copy(activeSurveyWeek = firstArg<SurveyWeek>())
            preferences
        }
        coEvery { eventPublisher.publish(any()) } answers {
            val event = firstArg<DomainEvent>()
            publishedEvents += event
            // The weekly publisher can start vehicle price comparisons at this very boundary.
            if (event is SyncJobCompleted) completed += event.payload.outcome to preferences.activeSurveyWeek
        }
        coEvery { priceTableRepository.findPriceSurveyByWeek(surveyWeek) } returns null
        coEvery { priceTableSyncGateway.downloadPriceTable(any()) } answers { firstArg<PriceTable>().copy(checksum = "sha") }
        coEvery { priceTableSyncGateway.importWeeklySummary(any()) } returns summaryImportPayload()
        return SelectWeekAndSyncUseCase(SelectSurveyWeekUseCase(userPreferencesRepository, eventPublisher), useCase)
    }

    @Test
    fun manualImportPublishesCompletionWithTheChosenWeekAlreadyActive() = runTest {
        val pick = manualPicker()
        val result = pick(entry, SurveyWeekSelectionMode.SPECIFIC)

        assertInstanceOf(SelectWeekAndSyncResult.Success::class.java, result)
        assertEquals(listOf(SyncJobOutcome.SUCCESS to surveyWeek), completed)
        coVerify(exactly = 1) { userPreferencesRepository.selectSurveyWeek(surveyWeek) }
    }

    @Test
    fun manualPartialImportExposesTheSavedSummaryToVehicleAlerts() = runTest {
        val pick = manualPicker(withStations = true)
        coEvery { priceTableSyncGateway.importStationDetail(any()) } throws IOException("Station file unavailable")

        pick(entry, SurveyWeekSelectionMode.SPECIFIC)

        assertEquals(listOf(SyncJobOutcome.PARTIAL to surveyWeek), completed)
        coVerify(exactly = 1) { userPreferencesRepository.selectSurveyWeek(surveyWeek) }
    }

    @Test
    fun manualCachedSummarySelectsWithoutAnotherImport() = runTest {
        val pick = manualPicker()
        coEvery { priceTableRepository.findPriceSurveyByWeek(surveyWeek) } returns PriceSurvey.restore(
            id = DomainId.forSurveyWeek(surveyWeek),
            surveyWeek = surveyWeek,
            summaryImportedAt = Instant.parse("2026-06-14T10:00:00Z"),
            stationImportedAt = null,
        )
        coEvery { priceTableRepository.findPriceTableByUrl(summaryUrl) } returns latestWeekTables().first().copy(checksum = "sha")

        pick(entry, SurveyWeekSelectionMode.SPECIFIC)

        assertEquals(listOf(SyncJobOutcome.NO_NEW_DATA to surveyWeek), completed)
        coVerify(exactly = 0) { priceTableSyncGateway.downloadPriceTable(any()) }
        coVerify(exactly = 0) { priceTableSyncGateway.importWeeklySummary(any()) }
        coVerify(exactly = 1) { userPreferencesRepository.selectSurveyWeek(surveyWeek) }
    }

    @Test
    fun manualFailedSummaryKeepsThePreviousWeekAtCompletion() = runTest {
        val pick = manualPicker()
        coEvery { priceTableSyncGateway.importWeeklySummary(any()) } throws IOException("Summary unavailable")

        assertInstanceOf(SelectWeekAndSyncResult.Failed::class.java, pick(entry, SurveyWeekSelectionMode.SPECIFIC))

        assertEquals(listOf(SyncJobOutcome.FAILED to previousWeek), completed)
        coVerify(exactly = 0) { userPreferencesRepository.selectSurveyWeek(any()) }
    }

    @Test
    fun manualCancelledImportCannotPublishLateSuccessOrActivateTheWeek() = runTest {
        val pick = manualPicker()
        coEvery { priceTableSyncGateway.importWeeklySummary(any()) } coAnswers {
            try {
                awaitCancellation()
            } catch (_: CancellationException) {
                summaryImportPayload()
            }
        }
        val task = launch(start = CoroutineStart.UNDISPATCHED) { pick(entry, SurveyWeekSelectionMode.SPECIFIC) }
        task.cancelAndJoin()
        assertEquals(SyncJobState.IDLE, syncState)

        coVerify(exactly = 1) { priceTableSyncGateway.importWeeklySummary(any()) }
        coVerify(exactly = 0) { userPreferencesRepository.selectSurveyWeek(any()) }
        assertTrue(completed.isEmpty())
    }

    private fun pickerWithSavedSummary(checksum: String? = "verified"): SelectWeekAndSyncUseCase {
        val pick = manualPicker(withStations = true)
        coEvery { priceTableRepository.findPriceSurveyByWeek(surveyWeek) } returns PriceSurvey.restore(
            id = DomainId.forSurveyWeek(surveyWeek),
            surveyWeek = surveyWeek,
            summaryImportedAt = Instant.parse("2026-06-14T10:00:00Z"),
            stationImportedAt = null,
        )
        coEvery { priceTableRepository.findPriceTableByUrl(summaryUrl) } returns latestWeekTables().first().copy(checksum = checksum)
        coEvery { priceTableSyncGateway.importStationDetail(any()) } returns stationImportPayload()
        return pick
    }

    @Test
    fun manualStationImportCompletesTheVerifiedWeekWithOneActivation() = runTest {
        val pick = pickerWithSavedSummary()

        val selection = pick(entry, SurveyWeekSelectionMode.SPECIFIC)

        val result = assertInstanceOf(SelectWeekAndSyncResult.Success::class.java, selection).syncResult
        assertEquals(SyncJobOutcome.SUCCESS, result.outcome)
        assertEquals(listOf(SyncJobOutcome.SUCCESS to surveyWeek), completed)
        assertEquals(listOf(stationImportPayload()), result.events.filterIsInstance<PriceTableImported>().map { it.payload })
        coVerify(exactly = 0) { priceTableSyncGateway.importWeeklySummary(any()) }
        coVerify(exactly = 1) { priceTableSyncGateway.downloadPriceTable(any()) }
        coVerify(exactly = 1) { applyStationDetailRetentionUseCase() }
        coVerify(exactly = 1) { userPreferencesRepository.selectSurveyWeek(surveyWeek) }
    }

    @Test
    fun aWeekWithSavedAveragesBecomesActiveAlthoughItsStationFileFails() = runTest {
        val failures = listOf<SyncPriceTablesUseCaseTest.() -> Unit>(
            { coEvery { priceTableSyncGateway.importStationDetail(any()) } throws IOException("Station import failed") },
            { coEvery { priceTableSyncGateway.downloadPriceTable(any()) } throws IOException("Station download failed") },
        )
        for (fail in failures) {
            completed.clear()
            val pick = pickerWithSavedSummary()
            fail()

            val selection = pick(entry, SurveyWeekSelectionMode.SPECIFIC)

            val result = assertInstanceOf(SelectWeekAndSyncResult.Success::class.java, selection).syncResult
            assertEquals(AppError.SyncNetworkError, result.error)
            assertEquals(listOf(SyncJobOutcome.PARTIAL to surveyWeek), completed)
        }
        coVerify(exactly = 0) { applyStationDetailRetentionUseCase() }
        // The stations are still asked for the next time.
        coVerify(exactly = 0) { priceTableRepository.saveDiscoveredPriceTable(match { it.tableType == PriceTableType.STATION_DETAIL && it.checksum != null }) }
        coVerify(exactly = 2) { userPreferencesRepository.selectSurveyWeek(surveyWeek) }
    }

    /** B-BR-APP-SURVEY-05 */
    @Test
    fun aNewestWeekThatTheConnectionDidNotBringIsToldWithoutChangingTheChoice() = runTest {
        val pick = manualPicker(withStations = true)
        val remembered = mutableListOf<PriceTable>()
        coEvery { priceTableSyncGateway.downloadPriceTable(any()) } throws IOException("No connection")
        coEvery { priceTableRepository.findPriceTableByUrl(any()) } answers { remembered.find { it.sourceUrl == firstArg() } }
        coEvery { priceTableRepository.saveDiscoveredPriceTable(any()) } answers { remembered += firstArg<PriceTable>() }
        coEvery { priceTableRepository.getDownloadedPriceTables() } answers { remembered.toList() }
        coEvery { priceTableRepository.getImportedPriceSurveys() } returns listOf(
            PriceSurvey.restore(DomainId.forSurveyWeek(previousWeek), previousWeek, Instant.EPOCH, Instant.EPOCH),
        )

        repeat(2) {
            assertInstanceOf(
                SelectWeekAndSyncResult.Failed::class.java,
                pick(entry, SurveyWeekSelectionMode.LATEST, SyncRequestSource.SCHEDULED),
            )
        }

        assertEquals(listOf(summaryUrl to null, stationUrl to null), remembered.map { it.sourceUrl to it.checksum })
        assertEquals(
            ShownSurveyWeek(
                week = previousWeek,
                newer = NewerSurveyWeek(surveyWeek, NewerSurveyWeek.Reason.UNREADABLE),
            ),
            GetShownSurveyWeekUseCase(userPreferencesRepository, priceTableRepository, syncJobRepository)(),
        )
        coVerify(exactly = 0) { userPreferencesRepository.selectSurveyWeek(any()) }
    }

    @Test
    fun aDownloadThatBringsNothingToASavedWeekIsStillAFailure() = runTest {
        pickerWithSavedSummary()
        coEvery { priceTableSyncGateway.downloadPriceTable(any()) } throws IOException("Station download failed")

        val result = useCase(SyncRequestSource.MANUAL, surveyWeek, latestWeekTables())

        assertEquals(SyncJobOutcome.FAILED, result.outcome)
        assertEquals(listOf(SyncJobOutcome.FAILED to previousWeek), completed)
        coVerify(exactly = 0) { userPreferencesRepository.selectSurveyWeek(any()) }
    }

    /** B-BR-APP-SURVEY-04: ANP listed only the stations of the week, and they are on the phone. */
    @Test
    fun aSavedWeekOfStationsBecomesActiveAlsoAfterTheDriverLeftTheStationsOut() = runTest {
        for (withStations in listOf(true, false)) {
            completed.clear()
            val pick = manualPicker(withStations)
            coEvery { priceTableRepository.findPriceSurveyByWeek(surveyWeek) } returns PriceSurvey.restore(
                id = DomainId.forSurveyWeek(surveyWeek),
                surveyWeek = surveyWeek,
                summaryImportedAt = null,
                stationImportedAt = Instant.parse("2026-06-14T10:00:00Z"),
            )
            coEvery { priceTableRepository.findPriceTableByUrl(stationUrl) } returns latestWeekTables().last().copy(checksum = "sha")

            val selection = pick(entry.copy(summaryUrl = null), SurveyWeekSelectionMode.SPECIFIC)

            assertInstanceOf(SelectWeekAndSyncResult.Success::class.java, selection)
            assertEquals(listOf(SyncJobOutcome.NO_NEW_DATA to surveyWeek), completed)
        }
        assertTrue(publishedEvents.filterIsInstance<SyncJobCompleted>().all { it.payload.weekImportedOrActivated })
        coVerify(exactly = 0) { priceTableSyncGateway.downloadPriceTable(any()) }
        coVerify(exactly = 2) { userPreferencesRepository.selectSurveyWeek(surveyWeek) }
    }

    @Test
    fun savedAveragesOfTheWeekBeforeDoNotActivateANewestWeekThatBroughtNothing() = runTest {
        val pick = manualPicker(withStations = true)
        val olderSummary = latestWeekTables().first().copy(surveyWeek = previousWeek, sourceUrl = "https://example.com/older.xlsx")
        val newestStations = latestWeekTables().last()
        coEvery { priceTableRepository.findPriceSurveyByWeek(previousWeek) } returns PriceSurvey.restore(
            id = DomainId.forSurveyWeek(previousWeek),
            surveyWeek = previousWeek,
            summaryImportedAt = Instant.parse("2026-06-07T10:00:00Z"),
            stationImportedAt = null,
        )
        coEvery { priceTableRepository.findPriceTableByUrl(olderSummary.sourceUrl) } returns olderSummary.copy(checksum = "sha")
        coEvery { priceTableSyncGateway.downloadPriceTable(any()) } throws IOException("Station download failed")

        val selection = pick(
            entry.copy(summaryUrl = null), SurveyWeekSelectionMode.LATEST, SyncRequestSource.SCHEDULED, listOf(olderSummary, newestStations),
        )

        assertInstanceOf(SelectWeekAndSyncResult.Failed::class.java, selection)
        assertEquals(listOf(SyncJobOutcome.FAILED to previousWeek), completed)
        coVerify(exactly = 0) { userPreferencesRepository.selectSurveyWeek(any()) }
    }

    @Test
    fun manualStationImportActivatesTheWeekWhileUnconfirmedAveragesFailAgain() = runTest {
        val pick = pickerWithSavedSummary(checksum = null)
        coEvery { priceTableSyncGateway.importWeeklySummary(any()) } throws IOException("Summary import failed")

        assertInstanceOf(SelectWeekAndSyncResult.Success::class.java, pick(entry, SurveyWeekSelectionMode.SPECIFIC))

        assertEquals(listOf(SyncJobOutcome.PARTIAL to surveyWeek), completed)
        coVerify(exactly = 1) { priceTableSyncGateway.importWeeklySummary(any()) }
        coVerify(exactly = 0) { priceTableRepository.saveDiscoveredPriceTable(match { it.sourceUrl == summaryUrl }) }
        coVerify(exactly = 1) { userPreferencesRepository.selectSurveyWeek(surveyWeek) }
    }

    @Test
    fun manualSelectionReadsTheAveragesAgainWhenOnlyTheirMetadataWasKept() = runTest {
        val pick = pickerWithSavedSummary()
        coEvery { priceTableRepository.findPriceSurveyByWeek(surveyWeek) } returns null
        coEvery { priceTableSyncGateway.importWeeklySummary(any()) } throws IOException("Missing summary")

        assertInstanceOf(SelectWeekAndSyncResult.Success::class.java, pick(entry, SurveyWeekSelectionMode.SPECIFIC))

        assertEquals(listOf(SyncJobOutcome.PARTIAL to surveyWeek), completed)
        coVerify(exactly = 1) { priceTableSyncGateway.importWeeklySummary(any()) }
        coVerify(exactly = 1) { userPreferencesRepository.selectSurveyWeek(surveyWeek) }
    }

    @Test
    fun manualImportRejectsAReceiptForAnotherSurveyWeek() = runTest {
        val pick = manualPicker(withStations = true)
        coEvery { priceTableSyncGateway.importWeeklySummary(any()) } returns summaryImportPayload(previousWeek)
        coEvery { priceTableSyncGateway.importStationDetail(any()) } returns stationImportPayload(previousWeek)

        val result = pick(entry, SurveyWeekSelectionMode.SPECIFIC)

        assertInstanceOf(SelectWeekAndSyncResult.Failed::class.java, result)
        assertEquals(listOf(SyncJobOutcome.FAILED to previousWeek), completed)
        assertTrue(publishedEvents.none { it is PriceTableImported })
        coVerify(exactly = 1) { priceTableSyncGateway.importStationDetail(any()) }
        coVerify(exactly = 0) { priceTableRepository.saveDiscoveredPriceTable(any()) }
        coVerify(exactly = 0) { userPreferencesRepository.selectSurveyWeek(any()) }
    }

    @Test
    fun manualImportRequiresTheRequestedWeekBeforeUsingADownload() = runTest {
        val pick = manualPicker()
        coEvery { priceTableSyncGateway.downloadPriceTable(any()) } answers {
            firstArg<PriceTable>().copy(surveyWeek = previousWeek, checksum = "other")
        }
        coEvery { priceTableSyncGateway.importWeeklySummary(any()) } returns summaryImportPayload(previousWeek)

        assertInstanceOf(SelectWeekAndSyncResult.Failed::class.java, pick(entry, SurveyWeekSelectionMode.SPECIFIC))

        coVerify(exactly = 0) { priceTableSyncGateway.importWeeklySummary(any()) }
        coVerify(exactly = 0) { priceTableRepository.saveDiscoveredPriceTable(any()) }
        coVerify(exactly = 0) { userPreferencesRepository.selectSurveyWeek(any()) }
    }

    @Test
    fun manualImportKeepsOnlyTheConfirmedSummaryWhenStationReceiptNamesAnotherWeek() = runTest {
        val pick = manualPicker(withStations = true)
        coEvery { priceTableSyncGateway.importStationDetail(any()) } returns stationImportPayload(previousWeek)

        pick(entry, SurveyWeekSelectionMode.SPECIFIC)

        assertEquals(listOf(SyncJobOutcome.PARTIAL to surveyWeek), completed)
        assertEquals(listOf(summaryImportPayload()), publishedEvents.filterIsInstance<PriceTableImported>().map { it.payload })
        coVerify(exactly = 1) { priceTableRepository.saveDiscoveredPriceTable(match { it.sourceUrl == summaryUrl }) }
        coVerify(exactly = 0) { priceTableRepository.saveDiscoveredPriceTable(match { it.sourceUrl == stationUrl }) }
        coVerify(exactly = 0) { applyStationDetailRetentionUseCase() }
    }

    @Test
    fun manualImportRetriesAnUnconfirmedSummaryAgainstMutableMetadata() = runTest {
        val pick = manualPicker(withStations = true)
        val stored = latestWeekTables().associateBy { it.sourceUrl }.toMutableMap()
        val survey = PriceSurvey.restore(DomainId.forSurveyWeek(surveyWeek), surveyWeek, Instant.EPOCH, Instant.EPOCH)
        coEvery { priceTableRepository.findPriceSurveyByWeek(surveyWeek) } returns survey
        coEvery { priceTableRepository.findPriceTableByUrl(any()) } answers { stored[firstArg<String>()] }
        coEvery { priceTableRepository.saveDiscoveredPriceTable(any()) } answers {
            val table = firstArg<PriceTable>()
            stored[table.sourceUrl] = table
        }
        coEvery { priceTableSyncGateway.importStationDetail(any()) } throws IOException("Stations unavailable")
        coEvery { priceTableSyncGateway.importWeeklySummary(any()) } throws IOException("Summary unavailable")

        repeat(2) {
            assertInstanceOf(SelectWeekAndSyncResult.Failed::class.java, pick(entry, SurveyWeekSelectionMode.SPECIFIC))
        }
        assertEquals(null, stored[summaryUrl]?.checksum)
        coVerify(exactly = 2) { priceTableSyncGateway.importWeeklySummary(any()) }
        coVerify(exactly = 0) { userPreferencesRepository.selectSurveyWeek(any()) }

        coEvery { priceTableSyncGateway.importWeeklySummary(any()) } returns summaryImportPayload()
        coEvery { priceTableSyncGateway.importStationDetail(any()) } returns stationImportPayload()
        pick(entry, SurveyWeekSelectionMode.SPECIFIC)
        pick(entry, SurveyWeekSelectionMode.SPECIFIC)
        assertEquals(listOf(SyncJobOutcome.FAILED to previousWeek, SyncJobOutcome.FAILED to previousWeek,
            SyncJobOutcome.SUCCESS to surveyWeek, SyncJobOutcome.NO_NEW_DATA to surveyWeek), completed)
        assertEquals("sha", stored[summaryUrl]?.checksum)
        assertEquals("sha", stored[stationUrl]?.checksum)
        coVerify(exactly = 3) { priceTableSyncGateway.importWeeklySummary(any()) }
    }

    @Test
    fun manualImportCannotReuseAnotherPeriodsChecksumAtTheSameUrl() = runTest {
        val pick = manualPicker()
        coEvery { priceTableRepository.findPriceSurveyByWeek(surveyWeek) } returns
            PriceSurvey.restore(DomainId.forSurveyWeek(surveyWeek), surveyWeek, Instant.EPOCH, null)
        coEvery { priceTableRepository.findPriceTableByUrl(summaryUrl) } returns
            latestWeekTables().first().copy(surveyWeek = previousWeek, checksum = "previous")

        pick(entry, SurveyWeekSelectionMode.SPECIFIC)

        assertEquals(listOf(SyncJobOutcome.SUCCESS to surveyWeek), completed)
        coVerify(exactly = 1) { priceTableSyncGateway.importWeeklySummary(any()) }
    }

    private fun latestWeekTables(): List<PriceTable> = listOf(
        PriceTable.create(
            surveyWeek = surveyWeek,
            tableType = PriceTableType.WEEKLY_SUMMARY,
            sourceUrl = summaryUrl,
        ),
        PriceTable.create(
            surveyWeek = surveyWeek,
            tableType = PriceTableType.STATION_DETAIL,
            sourceUrl = stationUrl,
        ),
    )

    private fun summaryImportPayload(
        surveyWeek: SurveyWeek = this.surveyWeek,
    ) = PriceTableImported.Payload(
        surveyWeekId = DomainId.forSurveyWeek(surveyWeek),
        tableType = PriceTableType.WEEKLY_SUMMARY,
        rowCount = 2344,
    )

    private fun stationImportPayload(
        surveyWeek: SurveyWeek = this.surveyWeek,
    ) = PriceTableImported.Payload(
        surveyWeekId = DomainId.forSurveyWeek(surveyWeek),
        tableType = PriceTableType.STATION_DETAIL,
        rowCount = 19676,
    )
}
