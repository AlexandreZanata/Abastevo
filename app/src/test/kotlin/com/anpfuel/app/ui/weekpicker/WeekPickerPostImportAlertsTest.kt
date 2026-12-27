package com.anpfuel.app.ui.weekpicker

import app.cash.turbine.test
import com.anpfuel.application.error.AppError
import com.anpfuel.application.sync.SyncExecutionLock
import com.anpfuel.application.usecase.sync.DiscoverSurveyWeekCatalogOutcome
import com.anpfuel.application.usecase.sync.DiscoverSurveyWeekCatalogUseCase
import com.anpfuel.application.usecase.sync.DownloadSurveyWeekResult
import com.anpfuel.application.usecase.sync.DownloadSurveyWeekUseCase
import com.anpfuel.application.usecase.sync.GetDownloadedSurveyWeeksUseCase
import com.anpfuel.application.usecase.sync.SelectSurveyWeekUseCase
import com.anpfuel.application.usecase.sync.SelectWeekAndSyncResult
import com.anpfuel.application.usecase.sync.SelectWeekAndSyncUseCase
import com.anpfuel.application.usecase.sync.SyncPriceTablesResult
import com.anpfuel.application.usecase.sync.SyncPriceTablesUseCase
import com.anpfuel.data.worker.SyncWorkScheduler
import com.anpfuel.domain.event.SyncJobOutcome
import com.anpfuel.domain.model.SurveyWeekCatalogEntry
import com.anpfuel.domain.valueobject.SurveyWeek
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.every
import io.mockk.mockk
import io.mockk.verify
import java.time.LocalDate
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.async
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import kotlinx.coroutines.withTimeout
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

/** B-BR-NOTIF-05: a week imported from the list runs the post-import alerts, like a background sync. */
@OptIn(ExperimentalCoroutinesApi::class)
class WeekPickerPostImportAlertsTest {

    private val dispatcher = StandardTestDispatcher()
    private val latest = entry("2026-11-22", "2026-11-28")
    private val older = entry("2026-11-15", "2026-11-21")
    private val discover = mockk<DiscoverSurveyWeekCatalogUseCase>()
    private val select = mockk<SelectWeekAndSyncUseCase>()
    private val download = mockk<DownloadSurveyWeekUseCase>()
    private val downloaded = mockk<GetDownloadedSurveyWeeksUseCase>()
    private val scheduler = mockk<SyncWorkScheduler>(relaxed = true)

    private fun entry(start: String, end: String) = SurveyWeekCatalogEntry.create(
        surveyWeek = SurveyWeek.fromIsoDates(start, end),
        summaryUrl = "https://example.invalid/$end-summary.xlsx",
        stationUrl = "https://example.invalid/$end-station.xlsx",
        publishedAt = LocalDate.parse(end),
    )

    @BeforeEach
    fun setUp() {
        Dispatchers.setMain(dispatcher)
        coEvery { discover() } returns DiscoverSurveyWeekCatalogOutcome.Success(catalog = listOf(latest, older))
        coEvery { downloaded() } returns emptySet()
    }

    @AfterEach
    fun tearDown() = Dispatchers.resetMain()

    private fun viewModel() = WeekPickerViewModel(discover, select, download, downloaded, scheduler)

    @Test
    fun `new imports already scheduled by weekly sync must not be scheduled twice`() = runTest(dispatcher) {
        coEvery { download(older) } returns DownloadSurveyWeekResult.Success(SyncPriceTablesResult(SyncJobOutcome.SUCCESS))
        coEvery { select(latest, any(), any()) } returns SelectWeekAndSyncResult.Success(SyncPriceTablesResult(SyncJobOutcome.PARTIAL))
        val vm = viewModel()
        advanceUntilIdle()
        vm.downloadWeek(older)
        advanceUntilIdle()
        vm.useLatestWeek()
        advanceUntilIdle()

        verify(exactly = 0) { scheduler.enqueuePriceDropEvaluation() }
    }

    @Test
    fun `an already downloaded week still runs the alerts on download and selection`() = runTest(dispatcher) {
        val cached = SyncPriceTablesResult(SyncJobOutcome.NO_NEW_DATA)
        coEvery { download(older) } returns DownloadSurveyWeekResult.Success(cached)
        coEvery { select(latest, any(), any()) } returns SelectWeekAndSyncResult.Success(cached)
        val vm = viewModel()
        advanceUntilIdle()

        vm.downloadWeek(older)
        advanceUntilIdle()
        verify(exactly = 1) { scheduler.enqueuePriceDropEvaluation() }
        vm.useLatestWeek()
        advanceUntilIdle()
        verify(exactly = 2) { scheduler.enqueuePriceDropEvaluation() }
    }

    @Test
    fun `an unavailable scheduler cannot block navigation to an already downloaded week`() = runTest(dispatcher) {
        coEvery { select(latest, any(), any()) } returns SelectWeekAndSyncResult.Success(
            SyncPriceTablesResult(SyncJobOutcome.NO_NEW_DATA),
        )
        every { scheduler.enqueuePriceDropEvaluation() } throws IllegalStateException()
        val vm = viewModel()
        advanceUntilIdle()
        val navigation = async { vm.navigation.first() }

        vm.useLatestWeek()
        advanceUntilIdle()

        assertFalse(vm.uiState.value.isSyncing)
        assertEquals(WeekPickerNavigation.Completed, withTimeout(1_000) { navigation.await() })
    }

    @Test
    fun activatingALocalSummarySchedulesOnlyAfterTheChoiceSucceeds() = runTest(dispatcher) {
        coEvery { downloaded() } returns setOf(older.surveyWeek)
        coEvery { discover() } returns DiscoverSurveyWeekCatalogOutcome.Failure(AppError.SyncNetworkError)
        coEvery { select.selectDownloaded(older.surveyWeek, downloaded) } returnsMany listOf(
            SelectWeekAndSyncResult.Failed(AppError.StorageFull),
            SelectWeekAndSyncResult.Success(SyncPriceTablesResult(SyncJobOutcome.NO_NEW_DATA)),
        )
        val vm = viewModel()
        advanceUntilIdle()
        vm.onLocalWeekTapped(older.surveyWeek)
        advanceUntilIdle()
        verify(exactly = 0) { scheduler.enqueuePriceDropEvaluation() }
        vm.retrySync()
        advanceUntilIdle()
        verify(exactly = 1) { scheduler.enqueuePriceDropEvaluation() }
    }

    @Test
    fun cancellingALocalChoiceWaitingForAnImportNeverActivatesNavigatesOrSchedulesAlerts() = runTest(dispatcher) {
        val lock = SyncExecutionLock()
        val releaseImport = CompletableDeferred<Unit>()
        val importJob = launch { lock.withLock { releaseImport.await() } }
        val activate = mockk<SelectSurveyWeekUseCase>()
        val sync = SyncPriceTablesUseCase(
            syncJobRepository = mockk(),
            priceTableRepository = mockk(),
            priceTableSyncGateway = mockk(),
            userPreferencesRepository = mockk(),
            eventPublisher = mockk(),
            applyStationDetailRetentionUseCase = mockk(),
            syncExecutionLock = lock,
        )
        coEvery { downloaded() } returns setOf(older.surveyWeek)
        coEvery { discover() } returns DiscoverSurveyWeekCatalogOutcome.Failure(AppError.SyncNetworkError)
        val picker = WeekPickerViewModel(discover, SelectWeekAndSyncUseCase(activate, sync), download, downloaded, scheduler)
        advanceUntilIdle()
        picker.navigation.test {
            picker.onLocalWeekTapped(older.surveyWeek)
            advanceUntilIdle()
            assertTrue(picker.uiState.value.isSyncing)
            assertEquals(older.surveyWeek, picker.uiState.value.pendingLocalWeek)
            assertNull(picker.uiState.value.pendingWeekSelection)

            picker.cancelSync()
            advanceUntilIdle()
            assertFalse(picker.uiState.value.isSyncing)
            assertNull(picker.uiState.value.pendingLocalWeek)
            assertNull(picker.uiState.value.syncError)
            assertTrue(importJob.isActive)
            releaseImport.complete(Unit)
            advanceUntilIdle()
            expectNoEvents()
        }
        coVerify(exactly = 1) { downloaded() }
        coVerify(exactly = 0) { activate(any(), any()) }
        verify(exactly = 0) { scheduler.enqueuePriceDropEvaluation() }
    }

    @Test
    fun `a failed download runs nothing`() = runTest(dispatcher) {
        coEvery { download(older) } returns DownloadSurveyWeekResult.Failed(AppError.SyncNetworkError)
        val vm = viewModel()
        advanceUntilIdle()

        vm.downloadWeek(older)
        advanceUntilIdle()

        verify(exactly = 0) { scheduler.enqueuePriceDropEvaluation() }
    }
}
