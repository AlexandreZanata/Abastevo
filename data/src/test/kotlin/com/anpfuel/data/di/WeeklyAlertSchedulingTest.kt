package com.anpfuel.data.di

import androidx.work.ExistingWorkPolicy
import com.anpfuel.application.sync.SyncExecutionLock
import com.anpfuel.application.usecase.sync.AutoDownloadLatestWeekOutcome
import com.anpfuel.data.worker.SyncWorkScheduler
import com.anpfuel.domain.event.DomainEvent
import com.anpfuel.domain.event.PriceTableImported
import com.anpfuel.domain.event.SyncJobCompleted
import com.anpfuel.domain.event.SyncJobOutcome
import com.anpfuel.domain.event.SyncRequestSource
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
import com.anpfuel.domain.valueobject.PriceTableType
import com.anpfuel.domain.valueobject.SurveyWeek
import com.anpfuel.domain.valueobject.SurveyWeekSelectionMode
import io.mockk.coEvery
import io.mockk.every
import io.mockk.mockk
import io.mockk.verify
import java.io.IOException
import java.time.Instant
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.yield
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertSame
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

/** Exercise the production weekly sync binding shared by Home, startup and WorkManager. */
class WeeklyAlertSchedulingTest {
    private val week = SurveyWeek.fromIsoDates("2026-11-22", "2026-11-28")
    private val summary = PriceTable.create(week, PriceTableType.WEEKLY_SUMMARY, "https://example.invalid/week")
    private val stations = PriceTable.create(week, PriceTableType.STATION_DETAIL, "https://example.invalid/stations")
    private val survey = PriceSurvey.create(week)
    private val gateway = mockk<PriceTableSyncGateway>()
    private val tables = mockk<PriceTableRepository>(relaxUnitFun = true)
    private val preferences = mockk<UserPreferencesRepository>()
    private val scheduler = mockk<SyncWorkScheduler>(relaxUnitFun = true)
    private val published = mutableListOf<DomainEvent>()
    private var state = SyncJobState.IDLE
    private val sync = UseCaseModule.provideSyncPriceTablesUseCase(
        syncJobRepository = object : SyncJobRepository {
            override suspend fun getCurrentState() = state
            override suspend fun saveState(state: SyncJobState) { this@WeeklyAlertSchedulingTest.state = state }
        },
        priceTableRepository = tables,
        priceTableSyncGateway = gateway,
        userPreferencesRepository = preferences,
        eventPublisher = object : DomainEventPublisher {
            override suspend fun publish(event: DomainEvent) { published += event }
        },
        applyStationDetailRetentionUseCase = mockk(relaxUnitFun = true),
        syncExecutionLock = SyncExecutionLock(),
        syncWorkScheduler = scheduler,
    )

    @BeforeEach
    fun setUp() {
        coEvery { preferences.getPreferences() } returns UserPreferences()
        coEvery { gateway.discoverPriceTables() } returns listOf(summary)
        coEvery { gateway.downloadPriceTable(any()) } answers { firstArg() }
        coEvery { tables.findPriceSurveyByWeek(week) } returns survey
        coEvery { tables.findPriceTableByUrl(summary.sourceUrl) } returns summary.copy(checksum = "imported")
        coEvery { gateway.importWeeklySummary(any()) } coAnswers {
            yield()
            survey.markSummaryImported(Instant.EPOCH)
            PriceTableImported.Payload(survey.id, summary.tableType, 1)
        }
    }

    @Test
    fun concurrentHomeAndStartupRequestsScheduleOnceForOneNewSummary() = runTest {
        val results = listOf(SyncRequestSource.MANUAL, SyncRequestSource.SCHEDULED)
            .map { source -> async { sync(source).outcome } }.awaitAll()

        assertEquals(listOf(SyncJobOutcome.SUCCESS, SyncJobOutcome.NO_NEW_DATA), results)
        assertEquals(results, published.filterIsInstance<SyncJobCompleted>().map { it.payload.outcome })
        verify(exactly = 1) { scheduler.enqueuePriceDropEvaluation() }
    }

    @Test
    fun partialImportStillSchedulesOnceAfterStationDetailFailed() = runTest {
        coEvery { gateway.importStationDetail(stations) } throws IOException()
        val result = sync(SyncRequestSource.SCHEDULED, week, listOf(summary, stations))

        assertEquals(SyncJobOutcome.PARTIAL, result.outcome)
        assertEquals(result.events, published)
        verify(exactly = 1) { scheduler.enqueuePriceDropEvaluation() }
    }

    @Test
    fun selectedWeekIsSavedBeforeItsImportSchedulesVehicleAndWeeklyAlerts() = runTest {
        var saved = UserPreferences(syncStationDetail = false)
        var activeWhenScheduled: SurveyWeek? = null
        coEvery { preferences.getPreferences() } answers { saved }
        coEvery { preferences.selectSurveyWeek(any()) } answers {
            saved.copy(activeSurveyWeek = firstArg()).also { saved = it }
        }
        every { scheduler.enqueuePriceDropEvaluation() } answers { activeWhenScheduled = saved.activeSurveyWeek }
        val select = UseCaseModule.provideSelectWeekAndSyncUseCase(
            UseCaseModule.provideSelectSurveyWeekUseCase(preferences, mockk(relaxUnitFun = true)),
            sync,
        )
        val entry = SurveyWeekCatalogEntry.create(week, summary.sourceUrl, stations.sourceUrl)

        select(entry, SurveyWeekSelectionMode.SPECIFIC)

        assertEquals(week, activeWhenScheduled)
        verify(exactly = 1) { scheduler.enqueuePriceDropEvaluation() }
    }

    private fun pendingStationDetail() {
        survey.markSummaryImported(Instant.EPOCH)
        coEvery { gateway.importStationDetail(any()) } answers {
            survey.markStationImported(Instant.EPOCH)
            PriceTableImported.Payload(survey.id, PriceTableType.STATION_DETAIL, 1)
        }
    }

    @Test
    fun completingStationDetailWithoutActivationDoesNotScheduleWeeklyAlerts() = runTest {
        pendingStationDetail()

        val result = sync(SyncRequestSource.MANUAL, week, listOf(summary, stations))

        assertEquals(SyncJobOutcome.SUCCESS, result.outcome)
        assertEquals(result.events, published)
        assertEquals(listOf(PriceTableType.STATION_DETAIL), published.filterIsInstance<PriceTableImported>().map { it.payload.tableType })
        verify(exactly = 0) { scheduler.enqueuePriceDropEvaluation() }
    }

    @Test
    fun completingStationDetailDuringWeekActivationRechecksVehiclesOnce() = runTest {
        pendingStationDetail()
        var saved = UserPreferences(activeSurveyWeek = SurveyWeek.fromIsoDates("2026-11-15", "2026-11-21"))
        val evaluated = mutableListOf<SurveyWeek?>()
        coEvery { preferences.getPreferences() } answers { saved }
        coEvery { preferences.selectSurveyWeek(any()) } answers {
            saved.copy(activeSurveyWeek = firstArg()).also { saved = it }
        }
        every { scheduler.enqueuePriceDropEvaluation() } answers { evaluated += saved.activeSurveyWeek }
        val select = UseCaseModule.provideSelectWeekAndSyncUseCase(
            UseCaseModule.provideSelectSurveyWeekUseCase(preferences, mockk(relaxUnitFun = true)),
            sync,
        )
        val entry = SurveyWeekCatalogEntry.create(week, summary.sourceUrl, stations.sourceUrl)

        select(entry, SurveyWeekSelectionMode.SPECIFIC)

        assertEquals(SyncJobOutcome.SUCCESS, published.filterIsInstance<SyncJobCompleted>().single().payload.outcome)
        assertEquals(listOf(week), evaluated)
        verify(exactly = 1) { scheduler.enqueuePriceDropEvaluation() }
    }

    @Test
    fun automaticSelectionRechecksVehicleAfterHomeImportedTheLatestWeekWithoutActivatingIt() = runTest {
        val previous = SurveyWeek.fromIsoDates("2026-11-15", "2026-11-21")
        var saved = UserPreferences(syncStationDetail = false, activeSurveyWeek = previous)
        val evaluatedWeeks = mutableListOf<SurveyWeek?>()
        coEvery { preferences.getPreferences() } answers { saved }
        coEvery { preferences.selectSurveyWeek(any()) } answers {
            saved.copy(activeSurveyWeek = firstArg()).also { saved = it }
        }
        every { scheduler.enqueuePriceDropEvaluation() } answers { evaluatedWeeks += saved.activeSurveyWeek }
        val entry = SurveyWeekCatalogEntry.create(week, summary.sourceUrl, stations.sourceUrl)
        coEvery { gateway.discoverSurveyWeekCatalog() } returns listOf(entry)
        val automatic = UseCaseModule.provideAutoDownloadLatestWeekUseCase(
            preferences,
            tables,
            UseCaseModule.provideDiscoverSurveyWeekCatalogUseCase(gateway),
            UseCaseModule.provideSelectWeekAndSyncUseCase(
                UseCaseModule.provideSelectSurveyWeekUseCase(preferences, mockk(relaxUnitFun = true)),
                sync,
            ),
            scheduler,
        )

        assertEquals(SyncJobOutcome.SUCCESS, sync(SyncRequestSource.MANUAL).outcome)
        val activation = automatic() as AutoDownloadLatestWeekOutcome.Success
        assertEquals(SyncJobOutcome.NO_NEW_DATA, activation.syncResult.outcome)
        assertEquals(AutoDownloadLatestWeekOutcome.UpToDate, automatic())
        assertEquals(listOf(previous, week), evaluatedWeeks)

        // Settings uses the same activation path after a manual selection of an older week.
        saved = saved.copy(activeSurveyWeek = previous)
        val manual = automatic(SyncRequestSource.MANUAL) as AutoDownloadLatestWeekOutcome.Success
        assertEquals(SyncJobOutcome.NO_NEW_DATA, manual.syncResult.outcome)
        assertEquals(listOf(previous, week, week), evaluatedWeeks)
    }

    @Test
    fun aSecondEvaluationMustWaitForTheCurrentDeliveryWithoutCancellingIt() {
        assertEquals(ExistingWorkPolicy.APPEND_OR_REPLACE, SyncWorkScheduler.PRICE_DROP_EVALUATION_POLICY)
    }

    @Test
    fun cancelledSchedulingPropagatesWithoutConvertingTheCommittedImportIntoAFailure() {
        val cancellation = CancellationException("cancelled")
        every { scheduler.enqueuePriceDropEvaluation() } throws cancellation
        val thrown = assertThrows(CancellationException::class.java) {
            runTest { sync(SyncRequestSource.MANUAL) }
        }
        assertSame(cancellation, thrown)
        assertEquals(SyncJobState.IDLE, state)
        assertEquals(SyncJobOutcome.SUCCESS, published.filterIsInstance<SyncJobCompleted>().single().payload.outcome)
    }

    @Test
    fun failedSummaryDoesNotSchedule() = runTest {
        coEvery { gateway.importWeeklySummary(summary) } throws IOException()
        assertEquals(SyncJobOutcome.FAILED, sync(SyncRequestSource.MANUAL).outcome)
        verify(exactly = 0) { scheduler.enqueuePriceDropEvaluation() }
    }

    @Test
    fun unavailableSchedulerCannotUndoAnImportedWeekOrStrandTheSyncJob() = runTest {
        every { scheduler.enqueuePriceDropEvaluation() } throws IllegalStateException()
        val result = sync(SyncRequestSource.FIRST_LAUNCH, week, listOf(summary))

        assertEquals(SyncJobOutcome.SUCCESS, result.outcome)
        assertEquals(SyncJobState.IDLE, state)
        assertEquals(result.events, published)
        verify(exactly = 1) { scheduler.enqueuePriceDropEvaluation() }
    }
}
