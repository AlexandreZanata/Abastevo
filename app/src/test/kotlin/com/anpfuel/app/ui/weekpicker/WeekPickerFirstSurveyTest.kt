package com.anpfuel.app.ui.weekpicker

import app.cash.turbine.test
import com.anpfuel.application.error.AppError
import com.anpfuel.application.usecase.network.ObserveNetworkConnectivityUseCase
import com.anpfuel.application.usecase.onboarding.CompleteOnboardingResult
import com.anpfuel.application.usecase.onboarding.CompleteOnboardingUseCase
import com.anpfuel.application.usecase.onboarding.FirstSurveyDownload
import com.anpfuel.application.usecase.sync.DiscoverSurveyWeekCatalogOutcome
import com.anpfuel.application.usecase.sync.DiscoverSurveyWeekCatalogUseCase
import com.anpfuel.application.usecase.sync.DownloadSurveyWeekResult
import com.anpfuel.application.usecase.sync.DownloadSurveyWeekUseCase
import com.anpfuel.application.usecase.sync.GetDownloadedSurveyWeeksUseCase
import com.anpfuel.application.usecase.sync.SelectWeekAndSyncResult
import com.anpfuel.application.usecase.sync.SelectWeekAndSyncUseCase
import com.anpfuel.application.usecase.sync.SyncPriceTablesResult
import com.anpfuel.domain.event.SyncJobOutcome
import com.anpfuel.domain.model.PriceSurvey
import com.anpfuel.domain.model.SurveyWeekCatalogEntry
import com.anpfuel.domain.repository.PriceTableRepository
import com.anpfuel.domain.valueobject.SurveyWeek
import com.anpfuel.domain.valueobject.SurveyWeekSelectionMode
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.every
import io.mockk.mockk
import io.mockk.verify
import java.io.IOException
import java.time.Instant
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.delay
import kotlinx.coroutines.flow.first
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

@OptIn(ExperimentalCoroutinesApi::class)
class WeekPickerFirstSurveyTest {
    private val dispatcher = StandardTestDispatcher()
    private val discover = mockk<DiscoverSurveyWeekCatalogUseCase>()
    private val select = mockk<SelectWeekAndSyncUseCase>()
    private val download = mockk<DownloadSurveyWeekUseCase>()
    private val downloaded = mockk<GetDownloadedSurveyWeeksUseCase>()
    private val complete = mockk<CompleteOnboardingUseCase>()
    private val latest = entry("2026-11-22", "2026-11-28")
    private val older = entry("2026-11-15", "2026-11-21")
    private val cached = SyncPriceTablesResult(SyncJobOutcome.NO_NEW_DATA)

    private fun entry(start: String, end: String) = SurveyWeekCatalogEntry.create(
        surveyWeek = SurveyWeek.fromIsoDates(start, end),
        summaryUrl = "https://example.invalid/$end-summary.xlsx",
        stationUrl = "https://example.invalid/$end-station.xlsx",
    )

    @BeforeEach
    fun setUp() {
        Dispatchers.setMain(dispatcher)
        coEvery { discover() } returns DiscoverSurveyWeekCatalogOutcome.Success(catalog = listOf(latest, older))
        coEvery { downloaded(any()) } returns emptySet()
        coEvery { complete.isPending() } returns true
        coEvery { select(older, SurveyWeekSelectionMode.SPECIFIC, any()) } returns SelectWeekAndSyncResult.Success(cached)
    }

    @AfterEach
    fun tearDown() = Dispatchers.resetMain()

    private fun picker() = WeekPickerViewModel(discover, select, download, downloaded, completeOnboardingUseCase = complete)

    @Test
    fun unavailableCatalogKeepsDownloadedSummariesWithoutSelectingOneAutomatically() = runTest(dispatcher) {
        val local = setOf(older.surveyWeek, latest.surveyWeek)
        coEvery { downloaded(any()) } returns local
        coEvery { discover() } returns DiscoverSurveyWeekCatalogOutcome.Failure(AppError.SyncNetworkError)

        val vm = picker()
        advanceUntilIdle()
        vm.useLatestWeek()
        advanceUntilIdle()

        assertEquals(local, vm.uiState.value.downloadedWeeks)
        assertEquals(AppError.SyncNetworkError, vm.uiState.value.catalogError)
        assertFalse(vm.uiState.value.isLoadingCatalog)
        coVerify(exactly = 0) { select(any(), any(), any()) }
    }

    /** B-BR-APP-SURVEY-04: a saved week of stations can be chosen, but not as the first week of an installation. */
    @Test
    fun aSavedWeekOfStationsIsOfferedWithoutACatalogOnlyAfterTheFirstInstallation() = runTest(dispatcher) {
        val tables = mockk<PriceTableRepository>()
        coEvery { tables.getImportedPriceSurveys() } returns listOf(
            PriceSurvey.create(latest.surveyWeek).apply { markStationImported(Instant.EPOCH) },
            PriceSurvey.create(older.surveyWeek).apply { markSummaryImported(Instant.EPOCH) },
        )
        coEvery { discover() } returns DiscoverSurveyWeekCatalogOutcome.Failure(AppError.SyncNetworkError)
        for ((isFirst, offered) in mapOf(true to listOf(older), false to listOf(latest, older))) {
            coEvery { complete.isPending() } returns isFirst
            val vm = WeekPickerViewModel(
                discover, select, download, GetDownloadedSurveyWeeksUseCase(tables), completeOnboardingUseCase = complete,
            )
            advanceUntilIdle()
            assertEquals(offered.map { it.surveyWeek }, vm.uiState.value.localWeeks)
        }
    }

    @Test
    fun offlineSwitchesBetweenSavedWeeksOncePerChoiceAndRestoresCatalogOnRetry() = runTest(dispatcher) {
        val network = mockk<ObserveNetworkConnectivityUseCase>()
        every { network() } returns flowOf(false)
        coEvery { downloaded(any()) } returns setOf(older.surveyWeek, latest.surveyWeek)
        coEvery { select.selectDownloaded(any(), downloaded) } returns SelectWeekAndSyncResult.Success(cached)
        coEvery { complete.completeAfterSync(cached, any()) } returns CompleteOnboardingResult.AlreadyCompleted

        val vm = WeekPickerViewModel(
            discover, select, download, downloaded, completeOnboardingUseCase = complete, connectivity = network,
        )
        advanceUntilIdle()
        assertEquals(listOf(latest.surveyWeek, older.surveyWeek), vm.uiState.value.localWeeks)
        vm.navigation.test {
            for (entry in listOf(older, latest)) {
                vm.onLocalWeekTapped(entry.surveyWeek)
                vm.onLocalWeekTapped(entry.surveyWeek)
                advanceUntilIdle()
                assertEquals(WeekPickerNavigation.Completed, awaitItem())
                expectNoEvents()
                coVerify(exactly = 1) { select.selectDownloaded(entry.surveyWeek, downloaded) }
                coVerify(exactly = 1) { complete.completeAfterSync(cached, entry.surveyWeek) }
            }
        }
        coVerify(exactly = 0) { discover() }
        coVerify(exactly = 0) { download(any()) }
        coVerify(exactly = 0) { select(any(), any(), any()) }
        every { network() } returns flowOf(true)
        vm.loadCatalog()
        advanceUntilIdle()
        assertNull(vm.uiState.value.catalogError)
        assertEquals(emptyList<SurveyWeek>(), vm.uiState.value.localWeeks)
        assertEquals(listOf(latest, older), vm.uiState.value.catalog)
    }

    @Test
    fun eachOpeningChecksConnectivityOnceAndRotationKeepsTheFailedChoice() = runTest(dispatcher) {
        val network = mockk<ObserveNetworkConnectivityUseCase>()
        every { network() } returns flowOf(true)
        coEvery { downloaded(any()) } returns setOf(older.surveyWeek)
        coEvery { select(older, SurveyWeekSelectionMode.SPECIFIC, any()) } returns
            SelectWeekAndSyncResult.Failed(AppError.SyncNetworkError)
        val vm = WeekPickerViewModel(discover, select, download, downloaded, connectivity = network)
        advanceUntilIdle() // Discovery may finish before Compose attaches the first sheet.
        vm.onSheetOpened("first")
        vm.onWeekRowTapped(older)
        advanceUntilIdle()
        every { network() } returns flowOf(false)
        vm.onSheetOpened("first")
        advanceUntilIdle()
        assertEquals(older, vm.uiState.value.pendingWeekSelection)
        assertEquals(AppError.SyncNetworkError, vm.uiState.value.syncError)
        coVerify(exactly = 1) { downloaded(any()) }

        vm.cancelSync()
        vm.onSheetOpened("second")
        vm.onSheetOpened("second")
        advanceUntilIdle()
        assertEquals(listOf(older.surveyWeek), vm.uiState.value.localWeeks)
        assertEquals(emptyList<SurveyWeekCatalogEntry>(), vm.uiState.value.catalog)
        assertNull(vm.uiState.value.syncError)
        coVerify(exactly = 1) { discover() }
        coVerify(exactly = 2) { downloaded(any()) }

        every { network() } returns flowOf(true)
        vm.onSheetOpened("third")
        advanceUntilIdle()
        vm.onSheetOpened("third")
        advanceUntilIdle()
        assertEquals(listOf(latest, older), vm.uiState.value.catalog)
        coVerify(exactly = 2) { discover() }
        coVerify(exactly = 3) { downloaded(any()) }
        verify(exactly = 3) { network() }
    }

    @Test
    fun reopeningIgnoresAnObsoleteCatalogReply() = runTest(dispatcher) {
        val network = mockk<ObserveNetworkConnectivityUseCase>()
        every { network() } returns flowOf(true)
        coEvery { downloaded(any()) } returns setOf(older.surveyWeek)
        coEvery { discover() } coAnswers {
            try {
                awaitCancellation()
            } catch (_: CancellationException) {
                // The reply comes after the new opening already showed the saved weeks.
                withContext(NonCancellable) { delay(1_000) }
                DiscoverSurveyWeekCatalogOutcome.Success(listOf(latest))
            }
        }
        val vm = WeekPickerViewModel(discover, select, download, downloaded, connectivity = network)
        vm.onSheetOpened("first")
        advanceUntilIdle()
        every { network() } returns flowOf(false)
        vm.onSheetOpened("second")
        advanceUntilIdle()
        assertEquals(listOf(older.surveyWeek), vm.uiState.value.localWeeks)
        assertEquals(emptyList<SurveyWeekCatalogEntry>(), vm.uiState.value.catalog)
        coVerify(exactly = 1) { discover() }
    }

    @Test
    fun rotatingTheSheetDuringDownloadKeepsTheOriginalRequestAndItsOutcome() = runTest(dispatcher) {
        val finish = CompletableDeferred<Unit>()
        coEvery { download(older) } coAnswers {
            finish.await()
            DownloadSurveyWeekResult.Failed(AppError.SyncNetworkError)
        }
        val vm = picker()
        vm.onSheetOpened("same")
        advanceUntilIdle()
        vm.downloadWeek(older)
        advanceUntilIdle()
        vm.onSheetOpened("same")
        vm.loadCatalog()
        advanceUntilIdle()
        assertEquals(older, vm.uiState.value.pendingWeekSelection)
        finish.complete(Unit)
        advanceUntilIdle()
        vm.onSheetOpened("same")
        advanceUntilIdle()
        assertEquals(AppError.SyncNetworkError, vm.uiState.value.syncError)
        assertEquals(true, vm.uiState.value.pendingDownloadOnly)
        coVerify(exactly = 1) { discover() }
        coVerify(exactly = 1) { download(older) }
    }

    @Test
    fun missingLocalSummaryAndUnknownDateKeepThePickerOpen() = runTest(dispatcher) {
        coEvery { downloaded(any()) } returns setOf(older.surveyWeek)
        coEvery { discover() } returns DiscoverSurveyWeekCatalogOutcome.Failure(AppError.SyncNetworkError)
        coEvery { select.selectDownloaded(older.surveyWeek, downloaded) } returns null
        val vm = picker()
        advanceUntilIdle()
        vm.navigation.test {
            vm.onLocalWeekTapped(latest.surveyWeek)
            vm.onLocalWeekTapped(older.surveyWeek)
            advanceUntilIdle()
            expectNoEvents()
            assertEquals(emptyList<SurveyWeek>(), vm.uiState.value.localWeeks)
            assertFalse(vm.uiState.value.isSyncing)
            assertEquals(AppError.SyncNetworkError, vm.uiState.value.catalogError)
        }
        coVerify(exactly = 0) { select.selectDownloaded(latest.surveyWeek, any()) }
        coVerify(exactly = 0) { complete.completeAfterSync(any(), any()) }
    }

    @Test
    fun failedLocalWriteRetainsTheChosenDateForRetry() = runTest(dispatcher) {
        coEvery { downloaded(any()) } returns setOf(older.surveyWeek)
        coEvery { discover() } returns DiscoverSurveyWeekCatalogOutcome.Failure(AppError.SyncNetworkError)
        coEvery { select.selectDownloaded(older.surveyWeek, downloaded) } throws IOException("disk full")
        val vm = picker()
        advanceUntilIdle()
        vm.navigation.test {
            vm.onLocalWeekTapped(older.surveyWeek)
            advanceUntilIdle()
            expectNoEvents()
            assertEquals(AppError.StorageFull, vm.uiState.value.syncError)
            coEvery { select.selectDownloaded(older.surveyWeek, downloaded) } returns SelectWeekAndSyncResult.Success(cached)
            coEvery { complete.completeAfterSync(cached, older.surveyWeek) } returns CompleteOnboardingResult.AlreadyCompleted
            vm.retrySync()
            advanceUntilIdle()
            assertEquals(WeekPickerNavigation.Completed, awaitItem())
            assertNull(vm.uiState.value.syncError)
            assertNull(vm.uiState.value.pendingLocalWeek)
        }
    }

    @Test
    fun latestAndHistoricalSelectionsConfirmTheirOwnWeekBeforeLeaving() = runTest(dispatcher) {
        val partial = SyncPriceTablesResult(SyncJobOutcome.PARTIAL)
        coEvery { select(latest, SurveyWeekSelectionMode.LATEST, any()) } returns SelectWeekAndSyncResult.Success(partial)
        coEvery { complete.completeAfterSync(partial, latest.surveyWeek) } returns CompleteOnboardingResult.Completed
        coEvery { complete.completeAfterSync(cached, older.surveyWeek) } returns CompleteOnboardingResult.AlreadyCompleted
        val vm = picker()
        advanceUntilIdle()
        vm.navigation.test {
            vm.useLatestWeek()
            advanceUntilIdle()
            assertEquals(WeekPickerNavigation.Completed, awaitItem())
            vm.onWeekRowTapped(older)
            advanceUntilIdle()
            assertEquals(WeekPickerNavigation.Completed, awaitItem())
        }
        coVerify(exactly = 1) { complete.completeAfterSync(partial, latest.surveyWeek) }
        coVerify(exactly = 1) { complete.completeAfterSync(cached, older.surveyWeek) }
    }

    @Test
    fun rotationDuringConfirmationDeliversOneCompletionToTheRecreatedPicker() = runTest(dispatcher) {
        val imported = CompletableDeferred<Unit>()
        coEvery { complete.completeAfterSync(cached, older.surveyWeek) } coAnswers {
            imported.await()
            CompleteOnboardingResult.Completed
        }
        val vm = picker()
        advanceUntilIdle()
        vm.onWeekRowTapped(older)
        vm.onWeekRowTapped(older)
        advanceUntilIdle()
        // The old collector has gone and the new screen has not started collecting yet.
        imported.complete(Unit)
        advanceUntilIdle()
        assertEquals(WeekPickerNavigation.Completed, withTimeoutOrNull(1_000) { vm.navigation.first() })
        assertNull(withTimeoutOrNull(1_000) { vm.navigation.first() })
        coVerify(exactly = 1) { select(older, SurveyWeekSelectionMode.SPECIFIC, any()) }
    }

    @Test
    fun dismissingTheSheetDiscardsAQueuedCompletionBeforeAnotherCityOpensIt() = runTest(dispatcher) {
        coEvery { complete.completeAfterSync(cached, older.surveyWeek) } returns CompleteOnboardingResult.Completed
        val vm = picker()
        advanceUntilIdle()
        vm.onWeekRowTapped(older)
        advanceUntilIdle()
        vm.cancelSync()
        assertNull(withTimeoutOrNull(1_000) { vm.navigation.first() })
        assertNull(vm.uiState.value.pendingWeekSelection)
    }

    @Test
    fun noMatchingSummaryKeepsTheExactSelectionForRetry() = runTest(dispatcher) {
        coEvery { complete.completeAfterSync(cached, older.surveyWeek) } returnsMany listOf(
            CompleteOnboardingResult.NotReady, CompleteOnboardingResult.Completed,
        )
        val vm = picker()
        advanceUntilIdle()
        vm.navigation.test {
            vm.onWeekRowTapped(older)
            advanceUntilIdle()
            expectNoEvents()
            assertEquals(AppError.SyncNetworkError, vm.uiState.value.syncError)
            assertEquals(older, vm.uiState.value.pendingWeekSelection)
            assertFalse(vm.uiState.value.isSyncing)
            vm.retrySync()
            advanceUntilIdle()
            assertEquals(WeekPickerNavigation.Completed, awaitItem())
            assertNull(vm.uiState.value.syncError)
        }
        coVerify(exactly = 2) { select(older, SurveyWeekSelectionMode.SPECIFIC, any()) }
    }

    @Test
    fun averagesThatCannotBeReadAreNotAConnectionProblem() = runTest(dispatcher) {
        val onlyStations = SyncPriceTablesResult(SyncJobOutcome.PARTIAL, AppError.SyncParseError)
        coEvery { select(older, SurveyWeekSelectionMode.SPECIFIC, any()) } returns SelectWeekAndSyncResult.Success(onlyStations)
        coEvery { complete.completeAfterSync(onlyStations, older.surveyWeek) } returns CompleteOnboardingResult.NotReady
        val vm = picker()
        advanceUntilIdle()
        vm.onWeekRowTapped(older)
        advanceUntilIdle()
        assertEquals(AppError.SyncParseError, vm.uiState.value.syncError)
    }

    @Test
    fun theFirstWeekIsChosenAmongTheOnesThatHaveAverages() = runTest(dispatcher) {
        val stationsOnly = latest.copy(summaryUrl = null)
        coEvery { discover() } returns DiscoverSurveyWeekCatalogOutcome.Success(catalog = listOf(stationsOnly, older))
        assertEquals(listOf(older), picker().also { advanceUntilIdle() }.uiState.value.catalog)

        coEvery { complete.isPending() } returns false
        assertEquals(listOf(stationsOnly, older), picker().also { advanceUntilIdle() }.uiState.value.catalog)
    }

    @Test
    fun interruptedOrFailedConfirmationKeepsThePickerOpenForRetry() = runTest(dispatcher) {
        for ((failure, error) in listOf(
            IOException("disk full") to AppError.StorageFull,
            CancellationException("interrupted") to AppError.SyncNetworkError,
        )) {
            coEvery { complete.completeAfterSync(cached, older.surveyWeek) } throws failure
            val vm = picker()
            advanceUntilIdle()
            vm.navigation.test {
                vm.onWeekRowTapped(older)
                advanceUntilIdle()
                expectNoEvents()
                assertEquals(error, vm.uiState.value.syncError)
                assertEquals(older, vm.uiState.value.pendingWeekSelection)
                assertFalse(vm.uiState.value.isSyncing)
            }
        }
    }

    @Test
    fun cancellingWhileCheckingSummaryNeverNavigatesOrShowsAnError() = runTest(dispatcher) {
        coEvery { complete.completeAfterSync(cached, older.surveyWeek) } coAnswers {
            try {
                awaitCancellation()
            } catch (_: CancellationException) {
                // A delayed store reply need not cooperate with the dismissed screen.
                CompleteOnboardingResult.Completed
            }
        }
        val vm = picker()
        advanceUntilIdle()
        vm.navigation.test {
            vm.onWeekRowTapped(older)
            advanceUntilIdle()
            vm.cancelSync()
            advanceUntilIdle()
            expectNoEvents()
            assertFalse(vm.uiState.value.isSyncing)
            assertNull(vm.uiState.value.syncError)
            assertNull(vm.uiState.value.pendingWeekSelection)
        }
    }

    @Test
    fun aWeekChosenHereEndsTheFirstDownloadButDownloadingAnotherWeekDoesNot() = runTest(dispatcher) {
        coEvery { download(older) } returns DownloadSurveyWeekResult.Success(cached)
        coEvery { complete.completeAfterSync(cached, older.surveyWeek) } returns CompleteOnboardingResult.Completed
        val firstSurvey = mockk<FirstSurveyDownload>(relaxUnitFun = true)
        val vm = WeekPickerViewModel(
            discover, select, download, downloaded, completeOnboardingUseCase = complete, firstSurvey = firstSurvey,
        )
        advanceUntilIdle()
        vm.downloadWeek(older)
        advanceUntilIdle()
        verify(exactly = 0) { firstSurvey.cancel() }
        vm.onWeekRowTapped(older)
        advanceUntilIdle()
        verify(exactly = 1) { firstSurvey.cancel() }
    }

    @Test
    fun downloadOnlyAndFailedSelectionNeverCompleteOnboarding() = runTest(dispatcher) {
        coEvery { download(older) } returns DownloadSurveyWeekResult.Success(cached)
        coEvery { select(latest, any(), any()) } returns SelectWeekAndSyncResult.Failed(AppError.SyncNetworkError)
        val vm = picker()
        advanceUntilIdle()
        vm.navigation.test {
            vm.downloadWeek(older)
            advanceUntilIdle()
            vm.useLatestWeek()
            advanceUntilIdle()
            expectNoEvents()
            assertEquals(AppError.SyncNetworkError, vm.uiState.value.syncError)
        }
        coVerify(exactly = 0) { complete.completeAfterSync(any(), any()) }
    }
}
