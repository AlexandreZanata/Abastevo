package com.anpfuel.application.usecase.sync

import com.anpfuel.application.error.AppError
import com.anpfuel.application.sync.SyncExecutionLock
import com.anpfuel.domain.event.PreferencesUpdated
import com.anpfuel.domain.event.SyncJobOutcome
import com.anpfuel.domain.event.SyncRequestSource
import com.anpfuel.domain.event.SurveyWeekSelected
import com.anpfuel.domain.model.PriceSurvey
import com.anpfuel.domain.model.PriceTable
import com.anpfuel.domain.model.SurveyWeekCatalogEntry
import com.anpfuel.domain.model.UserPreferences
import com.anpfuel.domain.repository.PriceTableRepository
import com.anpfuel.domain.repository.SyncJobRepository
import com.anpfuel.domain.repository.UserPreferencesRepository
import com.anpfuel.domain.state.SyncJobState
import com.anpfuel.domain.valueobject.DomainId
import com.anpfuel.domain.valueobject.PriceTableType
import com.anpfuel.domain.valueobject.SurveyWeek
import com.anpfuel.domain.valueobject.SurveyWeekSelectionMode
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.mockk
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertInstanceOf
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test
import java.time.Instant

class SelectWeekAndSyncUseCaseTest {

    private val selectSurveyWeekUseCase = mockk<SelectSurveyWeekUseCase>()
    private val syncPriceTablesUseCase = mockk<SyncPriceTablesUseCase>()

    private lateinit var useCase: SelectWeekAndSyncUseCase

    private val latestWeek = SurveyWeek.fromIsoDates("2026-06-07", "2026-06-13")
    private val latestEntry = SurveyWeekCatalogEntry.create(
        surveyWeek = latestWeek,
        summaryUrl = "https://example.com/summary.xlsx",
        stationUrl = "https://example.com/station.xlsx",
    )

    @BeforeEach
    fun setUp() {
        useCase = SelectWeekAndSyncUseCase(
            selectSurveyWeekUseCase = selectSurveyWeekUseCase,
            syncPriceTablesUseCase = syncPriceTablesUseCase,
        )
    }

    @Test
    fun useLatestWeekPersistsAndSyncsUsingCatalogUrls() = runTest {
        stubSelectWeek(latestWeek, SurveyWeekSelectionMode.LATEST)
        val syncResult = SyncPriceTablesResult(outcome = SyncJobOutcome.SUCCESS)
        coEvery {
            syncPriceTablesUseCase(
                source = SyncRequestSource.MANUAL,
                targetSurveyWeek = latestWeek,
                preDiscoveredWeekTables = any(),
                onSummaryReady = any(),
            )
        } coAnswers {
            arg<SurveyWeekActivation>(3).commit()
            syncResult
        }

        val result = useCase.invoke(
            catalogEntry = latestEntry,
            selectionMode = SurveyWeekSelectionMode.LATEST,
        )

        val success = assertInstanceOf(SelectWeekAndSyncResult.Success::class.java, result)
        assertEquals(syncResult, success.syncResult)
        coVerify(exactly = 1) {
            selectSurveyWeekUseCase(latestWeek, SurveyWeekSelectionMode.LATEST)
        }
    }

    @Test
    fun filesOfTwoWeeksAreBroughtWhileTheChosenWeekIsTheNewest() = runTest {
        val older = SurveyWeek.fromIsoDates("2026-05-31", "2026-06-06")
        val files = listOf(
            PriceTable.create(older, PriceTableType.WEEKLY_SUMMARY, "https://example.com/older-summary.xlsx"),
            PriceTable.create(latestWeek, PriceTableType.STATION_DETAIL, "https://example.com/station.xlsx"),
        )
        stubSelectWeek(latestWeek, SurveyWeekSelectionMode.LATEST)
        val syncResult = SyncPriceTablesResult(outcome = SyncJobOutcome.SUCCESS)
        coEvery { syncPriceTablesUseCase(SyncRequestSource.SCHEDULED, null, files, any()) } returns syncResult

        val result = useCase.invoke(latestEntry, SurveyWeekSelectionMode.LATEST, SyncRequestSource.SCHEDULED, files)

        assertEquals(SelectWeekAndSyncResult.Success(syncResult), result)
    }

    @Test
    fun returnsFailedWhenSyncFails() = runTest {
        stubSelectWeek(latestWeek, SurveyWeekSelectionMode.LATEST)
        coEvery {
            syncPriceTablesUseCase(
                source = SyncRequestSource.MANUAL,
                targetSurveyWeek = latestWeek,
                preDiscoveredWeekTables = any(),
                onSummaryReady = any(),
            )
        } returns SyncPriceTablesResult(
            outcome = SyncJobOutcome.FAILED,
            error = AppError.SyncNetworkError,
        )

        val result = useCase.invoke(
            catalogEntry = latestEntry,
            selectionMode = SurveyWeekSelectionMode.LATEST,
        )

        val failed = assertInstanceOf(SelectWeekAndSyncResult.Failed::class.java, result)
        assertEquals(AppError.SyncNetworkError, failed.error)
    }

    /** B-BR-APP-SURVEY-04: without the prices by station, a week that has only them brings nothing. */
    @Test
    fun aWeekWithNothingToDownloadDoesNotReplaceTheChoice() = runTest {
        stubSelectWeek(latestWeek, SurveyWeekSelectionMode.LATEST)
        val preferences = mockk<UserPreferencesRepository>()
        val priceTables = mockk<PriceTableRepository>()
        coEvery { preferences.getPreferences() } returns UserPreferences(syncStationDetail = false)
        coEvery { priceTables.findPriceSurveyByWeek(latestWeek) } returns null
        val onlyStations = SelectWeekAndSyncUseCase(
            selectSurveyWeekUseCase = selectSurveyWeekUseCase,
            syncPriceTablesUseCase = SyncPriceTablesUseCase(
                syncJobRepository = object : SyncJobRepository {
                    private var state = SyncJobState.IDLE
                    override suspend fun getCurrentState() = state
                    override suspend fun saveState(state: SyncJobState) { this.state = state }
                },
                priceTableRepository = priceTables,
                priceTableSyncGateway = mockk(),
                userPreferencesRepository = preferences,
                eventPublisher = mockk(relaxed = true),
                applyStationDetailRetentionUseCase = mockk(),
                syncExecutionLock = SyncExecutionLock(),
            ),
        )
        val entry = latestEntry.copy(summaryUrl = null)

        assertEquals(
            SelectWeekAndSyncResult.Failed(AppError.StationDetailNotSynced),
            onlyStations(entry, SurveyWeekSelectionMode.LATEST),
        )
        coVerify(exactly = 0) { selectSurveyWeekUseCase(any(), any()) }
    }

    @Test
    fun failedManualDownloadKeepsThePreviouslySelectedWeek() = runTest {
        stubSelectWeek(latestWeek, SurveyWeekSelectionMode.LATEST)
        coEvery { syncPriceTablesUseCase(SyncRequestSource.MANUAL, latestWeek, any(), any()) } returns
            SyncPriceTablesResult(SyncJobOutcome.FAILED, AppError.SyncNetworkError)

        val result = useCase(latestEntry, SurveyWeekSelectionMode.LATEST)

        assertEquals(SelectWeekAndSyncResult.Failed(AppError.SyncNetworkError), result)
        coVerify(exactly = 0) { selectSurveyWeekUseCase(any(), any()) }
    }

    @Test
    fun cancelledManualSelectionIgnoresLateImportCompletion() = runTest {
        stubSelectWeek(latestWeek, SurveyWeekSelectionMode.LATEST)
        coEvery { syncPriceTablesUseCase(SyncRequestSource.MANUAL, latestWeek, any(), any()) } coAnswers {
            try {
                awaitCancellation()
            } catch (_: CancellationException) {
                arg<SurveyWeekActivation>(3).commit()
                SyncPriceTablesResult(SyncJobOutcome.SUCCESS)
            }
        }

        val pending = launch(start = CoroutineStart.UNDISPATCHED) {
            useCase(latestEntry, SurveyWeekSelectionMode.LATEST)
        }
        pending.cancelAndJoin()

        coVerify(exactly = 1) { syncPriceTablesUseCase(SyncRequestSource.MANUAL, latestWeek, any(), any()) }
        coVerify(exactly = 0) { selectSurveyWeekUseCase(any(), any()) }
    }

    @Test
    fun aSavedDateRequiresALocalFileAndNeverStartsSync() = runTest {
        coEvery { syncPriceTablesUseCase.activateDownloaded(any(), any(), any()) } coAnswers {
            val weeks = arg<GetDownloadedSurveyWeeksUseCase>(1)
            if (firstArg<SurveyWeek>() !in weeks()) return@coAnswers false
            arg<SurveyWeekActivation>(2).commit()
            true
        }
        val summaries = mockk<GetDownloadedSurveyWeeksUseCase>()
        coEvery { summaries() } returnsMany listOf(emptySet(), setOf(latestWeek))
        stubSelectWeek(latestWeek, SurveyWeekSelectionMode.SPECIFIC)

        assertNull(useCase.selectDownloaded(latestWeek, summaries))
        coVerify(exactly = 0) { selectSurveyWeekUseCase(any(), any()) }
        val result = useCase.selectDownloaded(latestWeek, summaries)

        assertEquals(SelectWeekAndSyncResult.Success(SyncPriceTablesResult(SyncJobOutcome.NO_NEW_DATA)), result)
        coVerify(exactly = 1) { selectSurveyWeekUseCase(latestWeek, SurveyWeekSelectionMode.SPECIFIC) }
        coVerify(exactly = 0) { syncPriceTablesUseCase(any(), any(), any(), any()) }
    }

    /** B-BR-APP-SURVEY-04: one file is enough, and this path needs no connection. */
    @Test
    fun aSavedWeekOfStationsCanBeChosenWithoutTheCatalog() = runTest {
        val tables = mockk<PriceTableRepository>()
        coEvery { tables.getImportedPriceSurveys() } returns listOf(
            PriceSurvey.restore(DomainId.forSurveyWeek(latestWeek), latestWeek, summaryImportedAt = null, stationImportedAt = Instant.EPOCH),
        )
        stubSelectWeek(latestWeek, SurveyWeekSelectionMode.SPECIFIC)

        val result = pickerWithLock(SyncExecutionLock()).selectDownloaded(latestWeek, GetDownloadedSurveyWeeksUseCase(tables))

        assertEquals(SelectWeekAndSyncResult.Success(SyncPriceTablesResult(SyncJobOutcome.NO_NEW_DATA)), result)
        coVerify(exactly = 1) { selectSurveyWeekUseCase(latestWeek, SurveyWeekSelectionMode.SPECIFIC) }
    }

    private fun pickerWithLock(lock: SyncExecutionLock) = SelectWeekAndSyncUseCase(
        selectSurveyWeekUseCase,
        SyncPriceTablesUseCase(
            syncJobRepository = mockk { coEvery { getCurrentState() } returns SyncJobState.IDLE },
            priceTableRepository = mockk(),
            priceTableSyncGateway = mockk(),
            userPreferencesRepository = mockk(),
            eventPublisher = mockk(),
            applyStationDetailRetentionUseCase = mockk(),
            syncExecutionLock = lock,
        ),
    )

    @Test
    fun storageFailureWhileRecheckingASavedWeekCanBeRetried() = runTest {
        val picker = pickerWithLock(SyncExecutionLock())
        val summaries = mockk<GetDownloadedSurveyWeeksUseCase>()
        coEvery { summaries() } throws IllegalStateException("SQLITE_FULL")

        assertEquals(
            SelectWeekAndSyncResult.Failed(AppError.StorageFull),
            picker.selectDownloaded(latestWeek, summaries),
        )
        coVerify(exactly = 0) { selectSurveyWeekUseCase(any(), any()) }

        coEvery { summaries() } returns setOf(latestWeek)
        stubSelectWeek(latestWeek, SurveyWeekSelectionMode.SPECIFIC)
        assertInstanceOf(SelectWeekAndSyncResult.Success::class.java, picker.selectDownloaded(latestWeek, summaries))
        coVerify(exactly = 1) { selectSurveyWeekUseCase(latestWeek, SurveyWeekSelectionMode.SPECIFIC) }
    }

    @Test
    fun cancelledLocalCheckNeverActivatesASavedWeek() = runTest {
        val picker = pickerWithLock(SyncExecutionLock())
        val summaries = mockk<GetDownloadedSurveyWeeksUseCase>()
        coEvery { summaries() } throws CancellationException("cancelled recheck")
        val exception = runCatching { picker.selectDownloaded(latestWeek, summaries) }.exceptionOrNull()
        assertInstanceOf(CancellationException::class.java, exception)
        coVerify(exactly = 0) { selectSurveyWeekUseCase(any(), any()) }
    }

    @Test
    fun activationFromStartupCannotOvertakeAnotherSyncCompletion() = runTest {
        val lock = SyncExecutionLock()
        val picker = pickerWithLock(lock)
        stubSelectWeek(latestWeek, SurveyWeekSelectionMode.LATEST)

        lock.withLock {
            val scheduled = launch(start = CoroutineStart.UNDISPATCHED) {
                picker(latestEntry, SurveyWeekSelectionMode.LATEST, SyncRequestSource.SCHEDULED)
            }
            scheduled.cancelAndJoin()
        }
        coVerify(exactly = 0) { selectSurveyWeekUseCase(any(), any()) }
    }

    @Test
    fun activationFromStorageRechecksTheSummaryAfterConcurrentSync() = runTest {
        val lock = SyncExecutionLock()
        val picker = pickerWithLock(lock)
        stubSelectWeek(latestWeek, SurveyWeekSelectionMode.SPECIFIC)
        var present = setOf(latestWeek)
        val summaries = mockk<GetDownloadedSurveyWeeksUseCase>()
        coEvery { summaries() } answers { present }

        val choice = lock.withLock {
            val waiting = async(start = CoroutineStart.UNDISPATCHED) {
                picker.selectDownloaded(latestWeek, summaries)
            }
            present = emptySet()
            waiting
        }
        assertNull(choice.await())
        coVerify(exactly = 1) { summaries() }
        coVerify(exactly = 0) { selectSurveyWeekUseCase(any(), any()) }
    }

    @Test
    fun activationFromFailedScheduledImportKeepsTheLastReadableWeek() = runTest {
        stubSelectWeek(latestWeek, SurveyWeekSelectionMode.LATEST)
        coEvery { syncPriceTablesUseCase(SyncRequestSource.SCHEDULED, latestWeek, any(), any()) } returns
            SyncPriceTablesResult(SyncJobOutcome.FAILED, AppError.SyncParseError)

        val result = useCase(latestEntry, SurveyWeekSelectionMode.LATEST, SyncRequestSource.SCHEDULED)
        assertEquals(SelectWeekAndSyncResult.Failed(AppError.SyncParseError), result)
        coVerify(exactly = 0) { selectSurveyWeekUseCase(any(), any()) }
    }

    private fun stubSelectWeek(
        surveyWeek: SurveyWeek,
        selectionMode: SurveyWeekSelectionMode,
    ) {
        coEvery {
            selectSurveyWeekUseCase(surveyWeek, selectionMode)
        } returns SelectSurveyWeekResult(
            preferences = UserPreferences(activeSurveyWeek = surveyWeek),
            surveyWeekSelected = SurveyWeekSelected.create(
                payload = SurveyWeekSelected.Payload(
                    surveyWeek = surveyWeek,
                    selectionMode = selectionMode,
                ),
            ),
            preferencesUpdated = PreferencesUpdated.create(
                payload = PreferencesUpdated.Payload(
                    changedKeys = setOf(SelectSurveyWeekUseCase.KEY_ACTIVE_SURVEY_WEEK),
                ),
            ),
        )
    }
}
