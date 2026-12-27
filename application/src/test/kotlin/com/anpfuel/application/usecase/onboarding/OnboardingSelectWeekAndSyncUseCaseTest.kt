package com.anpfuel.application.usecase.onboarding

import com.anpfuel.application.error.AppError
import com.anpfuel.application.sync.SyncExecutionLock
import com.anpfuel.application.usecase.sync.SelectSurveyWeekResult
import com.anpfuel.application.usecase.sync.SelectSurveyWeekUseCase
import com.anpfuel.application.usecase.sync.SurveyWeekActivation
import com.anpfuel.application.usecase.sync.SyncPriceTablesResult
import com.anpfuel.application.usecase.sync.SyncPriceTablesUseCase
import com.anpfuel.domain.event.DomainEvent
import com.anpfuel.domain.event.PreferencesUpdated
import com.anpfuel.domain.event.PriceTableImported
import com.anpfuel.domain.event.SyncJobCompleted
import com.anpfuel.domain.event.SyncJobOutcome
import com.anpfuel.domain.event.SyncRequestSource
import com.anpfuel.domain.event.SurveyWeekSelected
import com.anpfuel.domain.model.PriceSurvey
import com.anpfuel.domain.model.PriceTable
import com.anpfuel.domain.model.SurveyWeekCatalogEntry
import com.anpfuel.domain.model.UserPreferences
import com.anpfuel.domain.repository.DomainEventPublisher
import com.anpfuel.domain.repository.PriceTableRepository
import com.anpfuel.domain.repository.PriceTableSyncGateway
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
import java.io.IOException
import java.time.Instant
import kotlinx.coroutines.CoroutineStart
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertInstanceOf
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

class OnboardingSelectWeekAndSyncUseCaseTest {

    private val selectSurveyWeekUseCase = mockk<SelectSurveyWeekUseCase>()
    private val syncPriceTablesUseCase = mockk<SyncPriceTablesUseCase>()
    private val completeOnboardingUseCase = mockk<CompleteOnboardingUseCase>()

    private lateinit var useCase: OnboardingSelectWeekAndSyncUseCase

    private val latestWeek = SurveyWeek.fromIsoDates("2026-06-07", "2026-06-13")
    private val historicalWeek = SurveyWeek.fromIsoDates("2026-05-31", "2026-06-06")
    private val latestEntry = SurveyWeekCatalogEntry.create(
        surveyWeek = latestWeek,
        summaryUrl = "https://example.com/summary.xlsx",
        stationUrl = "https://example.com/station.xlsx",
    )
    private val historicalEntry = SurveyWeekCatalogEntry.create(
        surveyWeek = historicalWeek,
        summaryUrl = "https://example.com/summary-old.xlsx",
        stationUrl = "https://example.com/station-old.xlsx",
    )

    @BeforeEach
    fun setUp() {
        useCase = OnboardingSelectWeekAndSyncUseCase(
            selectSurveyWeekUseCase = selectSurveyWeekUseCase,
            syncPriceTablesUseCase = syncPriceTablesUseCase,
            completeOnboardingUseCase = completeOnboardingUseCase,
        )
    }

    @Test
    fun selectsWeekSyncsTargetWeekAndCompletesOnboarding() = runTest {
        val syncResult = SyncPriceTablesResult(outcome = SyncJobOutcome.SUCCESS)
        stubSelectWeek(latestWeek, SurveyWeekSelectionMode.LATEST)
        coEvery {
            syncPriceTablesUseCase(
                source = SyncRequestSource.FIRST_LAUNCH,
                targetSurveyWeek = latestWeek,
                preDiscoveredWeekTables = any(),
                onSummaryReady = any(),
            )
        } coAnswers {
            arg<SurveyWeekActivation>(3).commit()
            syncResult
        }
        coEvery { completeOnboardingUseCase.completeAfterSync(syncResult, latestWeek) } returns
            CompleteOnboardingResult.Completed

        val result = useCase.invoke(
            catalogEntry = latestEntry,
            selectionMode = SurveyWeekSelectionMode.LATEST,
        )

        val completed = assertInstanceOf(
            OnboardingSelectWeekAndSyncResult.Completed::class.java,
            result,
        )
        assertEquals(CompleteOnboardingResult.Completed, completed.onboardingResult)
        coVerify(exactly = 1) {
            selectSurveyWeekUseCase(latestWeek, SurveyWeekSelectionMode.LATEST)
        }
        coVerify(exactly = 1) {
            syncPriceTablesUseCase(
                source = SyncRequestSource.FIRST_LAUNCH,
                targetSurveyWeek = latestWeek,
                preDiscoveredWeekTables = any(),
                onSummaryReady = any(),
            )
        }
    }

    @Test
    fun syncsSpecificHistoricalWeek() = runTest {
        val syncResult = SyncPriceTablesResult(outcome = SyncJobOutcome.SUCCESS)
        stubSelectWeek(historicalWeek, SurveyWeekSelectionMode.SPECIFIC)
        coEvery {
            syncPriceTablesUseCase(
                source = SyncRequestSource.FIRST_LAUNCH,
                targetSurveyWeek = historicalWeek,
                preDiscoveredWeekTables = any(),
                onSummaryReady = any(),
            )
        } coAnswers {
            arg<SurveyWeekActivation>(3).commit()
            syncResult
        }
        coEvery { completeOnboardingUseCase.completeAfterSync(syncResult, historicalWeek) } returns
            CompleteOnboardingResult.Completed

        useCase.invoke(
            catalogEntry = historicalEntry,
            selectionMode = SurveyWeekSelectionMode.SPECIFIC,
        )

        coVerify(exactly = 1) {
            selectSurveyWeekUseCase(historicalWeek, SurveyWeekSelectionMode.SPECIFIC)
        }
    }

    @Test
    fun retriesFirstLaunchSyncOnceAfterFailure() = runTest {
        val syncResult = SyncPriceTablesResult(outcome = SyncJobOutcome.SUCCESS)
        stubSelectWeek(latestWeek, SurveyWeekSelectionMode.LATEST)
        var attempts = 0
        coEvery {
            syncPriceTablesUseCase(
                source = SyncRequestSource.FIRST_LAUNCH,
                targetSurveyWeek = latestWeek,
                preDiscoveredWeekTables = any(),
                onSummaryReady = any(),
            )
        } coAnswers {
            if (++attempts == 1) {
                SyncPriceTablesResult(SyncJobOutcome.FAILED, AppError.SyncNetworkError)
            } else {
                arg<SurveyWeekActivation>(3).commit()
                syncResult
            }
        }
        coEvery { completeOnboardingUseCase.completeAfterSync(syncResult, latestWeek) } returns
            CompleteOnboardingResult.Completed

        val result = useCase.invoke(
            catalogEntry = latestEntry,
            selectionMode = SurveyWeekSelectionMode.LATEST,
        )

        assertInstanceOf(OnboardingSelectWeekAndSyncResult.Completed::class.java, result)
        coVerify(exactly = 2) {
            syncPriceTablesUseCase(
                source = SyncRequestSource.FIRST_LAUNCH,
                targetSurveyWeek = latestWeek,
                preDiscoveredWeekTables = any(),
                onSummaryReady = any(),
            )
        }
    }

    @Test
    fun returnsSyncFailedWithoutCompletingOnboardingWhenBothAttemptsFail() = runTest {
        stubSelectWeek(latestWeek, SurveyWeekSelectionMode.LATEST)
        coEvery {
            syncPriceTablesUseCase(
                source = SyncRequestSource.FIRST_LAUNCH,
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

        val failed = assertInstanceOf(
            OnboardingSelectWeekAndSyncResult.SyncFailed::class.java,
            result,
        )
        assertEquals(AppError.SyncNetworkError, failed.error)
        coVerify(exactly = 0) { completeOnboardingUseCase.completeAfterSync(any(), any()) }
        coVerify(exactly = 0) { selectSurveyWeekUseCase(any(), any()) }
        coVerify(exactly = 2) {
            syncPriceTablesUseCase(
                source = SyncRequestSource.FIRST_LAUNCH,
                targetSurveyWeek = latestWeek,
                preDiscoveredWeekTables = any(),
                onSummaryReady = any(),
            )
        }
    }

    @Test
    fun propagatesNotReadyOnboardingWhenSummaryNotImported() = runTest {
        val syncResult = SyncPriceTablesResult(outcome = SyncJobOutcome.PARTIAL)
        stubSelectWeek(latestWeek, SurveyWeekSelectionMode.LATEST)
        coEvery {
            syncPriceTablesUseCase(
                source = SyncRequestSource.FIRST_LAUNCH,
                targetSurveyWeek = latestWeek,
                preDiscoveredWeekTables = any(),
                onSummaryReady = any(),
            )
        } coAnswers {
            arg<SurveyWeekActivation>(3).commit()
            syncResult
        }
        coEvery { completeOnboardingUseCase.completeAfterSync(syncResult, latestWeek) } returns
            CompleteOnboardingResult.NotReady

        val result = useCase.invoke(
            catalogEntry = latestEntry,
            selectionMode = SurveyWeekSelectionMode.LATEST,
        )

        val completed = assertInstanceOf(
            OnboardingSelectWeekAndSyncResult.Completed::class.java,
            result,
        )
        assertEquals(CompleteOnboardingResult.NotReady, completed.onboardingResult)
    }

    @Test
    fun firstLaunchRetryActivatesTheSelectedWeekOnlyAfterItsSummaryIsReady() = runTest {
        val first = FirstRun()
        var attempts = 0
        coEvery { first.gateway.downloadPriceTable(any()) } answers {
            if (++attempts == 1) throw IOException("Survey temporarily unavailable")
            firstArg<PriceTable>().copy(checksum = "verified")
        }

        val result = first.choose(latestEntry, SurveyWeekSelectionMode.LATEST)

        assertEquals(2, attempts)
        assertEquals(listOf(SyncJobOutcome.FAILED to null, SyncJobOutcome.SUCCESS to latestWeek), first.completed)
        assertEquals(listOf(latestWeek), first.selections)
        val success = assertInstanceOf(OnboardingSelectWeekAndSyncResult.Completed::class.java, result)
        assertEquals(CompleteOnboardingResult.Completed, success.onboardingResult)
        assertEquals(first.initial.copy(activeSurveyWeek = latestWeek, onboardingCompleted = true), first.current)
    }

    @Test
    fun firstLaunchKeepsThePreviousChoiceWhenBothSummaryImportsFail() = runTest {
        val first = FirstRun(previous = historicalWeek)
        coEvery { first.gateway.importWeeklySummary(any()) } throws IOException("Summary unavailable")

        val result = first.choose(latestEntry, SurveyWeekSelectionMode.LATEST)

        assertEquals(OnboardingSelectWeekAndSyncResult.SyncFailed(AppError.SyncNetworkError), result)
        assertEquals(List(2) { SyncJobOutcome.FAILED to historicalWeek }, first.completed)
        assertEquals(emptyList<SurveyWeek>(), first.selections)
        assertEquals(first.initial, first.current)
        coVerify(exactly = 2) { first.gateway.importWeeklySummary(any()) }
    }

    @Test
    fun cancellationDuringFirstLaunchRetryDelayLeavesTheSelectionUntouched() = runTest {
        val first = FirstRun()
        coEvery { first.gateway.downloadPriceTable(any()) } throws IOException("Survey unavailable")
        val job = launch(start = CoroutineStart.UNDISPATCHED) {
            first.choose(historicalEntry, SurveyWeekSelectionMode.SPECIFIC)
        }
        job.cancelAndJoin()

        assertEquals(listOf(SyncJobOutcome.FAILED to null), first.completed)
        assertEquals(emptyList<SurveyWeek>(), first.selections)
        assertEquals(first.initial, first.current)
        coVerify(exactly = 1) { first.gateway.downloadPriceTable(any()) }
    }

    @Test
    fun firstLaunchCannotFinishWithOnlyAnotherWeeksSummaryAfterAnImport() = runTest {
        val first = FirstRun(previous = historicalWeek)
        first.afterCompletion = { first.imported.remove(latestWeek) }

        val result = first.choose(latestEntry, SurveyWeekSelectionMode.LATEST)

        assertEquals(listOf(SyncJobOutcome.SUCCESS to latestWeek), first.completed)
        assertEquals(setOf(historicalWeek), first.imported.keys)
        val completion = assertInstanceOf(OnboardingSelectWeekAndSyncResult.Completed::class.java, result)
        assertEquals(CompleteOnboardingResult.NotReady, completion.onboardingResult)
        assertEquals(false, first.current.onboardingCompleted)
    }

    /** Run the real first-launch, selection, sync and completion logic against in-memory storage. */
    private class FirstRun(previous: SurveyWeek? = null) : UserPreferencesRepository, DomainEventPublisher {
        val initial = UserPreferences(activeSurveyWeek = previous, syncStationDetail = false)
        var current = initial
        val imported = mutableMapOf<SurveyWeek, PriceSurvey>()
        val gateway = mockk<PriceTableSyncGateway>()
        val selections = mutableListOf<SurveyWeek>()
        val completed = mutableListOf<Pair<SyncJobOutcome, SurveyWeek?>>()
        var afterCompletion: () -> Unit = {}
        private val tables = mockk<PriceTableRepository>()
        private val jobs = object : SyncJobRepository {
            var state = SyncJobState.IDLE
            override suspend fun getCurrentState() = state
            override suspend fun saveState(state: SyncJobState) { this.state = state }
        }
        val choose = OnboardingSelectWeekAndSyncUseCase(
            SelectSurveyWeekUseCase(this, this),
            SyncPriceTablesUseCase(jobs, tables, gateway, this, this, mockk(), SyncExecutionLock()),
            CompleteOnboardingUseCase(this, tables),
        )

        init {
            if (previous != null) storeSummary(previous)
            coEvery { tables.getImportedPriceSurveys() } answers { imported.values.toList() }
            coEvery { tables.findPriceSurveyByWeek(any()) } answers { imported[firstArg<SurveyWeek>()] }
            coEvery { tables.saveDiscoveredPriceTable(any()) } returns Unit
            coEvery { gateway.downloadPriceTable(any()) } answers { firstArg<PriceTable>().copy(checksum = "verified") }
            coEvery { gateway.importWeeklySummary(any()) } answers {
                val week = firstArg<PriceTable>().surveyWeek
                storeSummary(week)
                PriceTableImported.Payload(DomainId.forSurveyWeek(week), PriceTableType.WEEKLY_SUMMARY, 1)
            }
        }

        override suspend fun getPreferences() = current
        override suspend fun savePreferences(preferences: UserPreferences) { current = preferences }

        override suspend fun publish(event: DomainEvent) {
            if (event is SurveyWeekSelected) selections += event.payload.surveyWeek
            if (event is SyncJobCompleted) {
                completed += event.payload.outcome to current.activeSurveyWeek
                afterCompletion()
            }
        }

        private fun storeSummary(week: SurveyWeek) {
            imported[week] = PriceSurvey.create(week).apply { markSummaryImported(Instant.EPOCH) }
        }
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
