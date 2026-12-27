package com.anpfuel.application.usecase.onboarding

import com.anpfuel.application.error.AppError
import com.anpfuel.application.usecase.sync.DiscoverSurveyWeekCatalogOutcome
import com.anpfuel.application.usecase.sync.DiscoverSurveyWeekCatalogUseCase
import com.anpfuel.application.usecase.sync.SyncPriceTablesResult
import com.anpfuel.domain.event.SyncJobOutcome
import com.anpfuel.domain.exception.DomainException
import com.anpfuel.domain.model.SurveyWeekCatalogEntry
import com.anpfuel.domain.model.UserPreferences
import com.anpfuel.domain.repository.UserPreferencesRepository
import com.anpfuel.domain.valueobject.SurveyWeek
import com.anpfuel.domain.valueobject.SurveyWeekSelectionMode
import com.anpfuel.domain.valueobject.SurveyWeekSelectionMode.LATEST
import com.anpfuel.domain.valueobject.SurveyWeekSelectionMode.SPECIFIC
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.mockk
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.withContext
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/** UC-002, BR-018, BR-020 — the first survey downloads beside the city question. */
@OptIn(ExperimentalCoroutinesApi::class)
class FirstSurveyDownloadTest {
    private val discover = mockk<DiscoverSurveyWeekCatalogUseCase>()
    private val importWeek = mockk<OnboardingSelectWeekAndSyncUseCase>()
    private val preferences = mockk<UserPreferencesRepository>()
    private val latest = entry("2026-11-08", "2026-11-14")
    private val older = entry("2026-11-01", "2026-11-07")
    private val completed = OnboardingSelectWeekAndSyncResult.Completed(
        SyncPriceTablesResult(outcome = SyncJobOutcome.SUCCESS), CompleteOnboardingResult.Completed,
    )
    private val offline = OnboardingSelectWeekAndSyncResult.SyncFailed(AppError.SyncNetworkError)

    private fun entry(start: String, end: String) = SurveyWeekCatalogEntry.create(
        surveyWeek = SurveyWeek.fromIsoDates(start, end),
        summaryUrl = "https://example.invalid/$start/summary.xlsx",
        stationUrl = "https://example.invalid/$start/stations.xlsx",
    )

    private fun TestScope.download(automatic: Boolean = true): FirstSurveyDownload {
        coEvery { preferences.getPreferences() } returns UserPreferences(autoDownloadLatestWeek = automatic)
        coEvery { discover() } returns DiscoverSurveyWeekCatalogOutcome.Success(listOf(latest, older))
        return FirstSurveyDownload(discover, importWeek, preferences, backgroundScope)
    }

    private fun onImport(entry: SurveyWeekCatalogEntry, mode: SurveyWeekSelectionMode, answer: suspend () -> OnboardingSelectWeekAndSyncResult) =
        coEvery { importWeek(entry, mode) } coAnswers { answer() }

    @Test
    fun theNewestSurveyDownloadsWithoutBeingAskedFor() = runTest {
        onImport(latest, LATEST) { completed }
        val download = download()
        download.start()
        assertEquals(FirstSurveyPhase.DISCOVERING, download.state.value.phase)

        assertEquals(FirstSurveyPhase.READY, download.awaitSettled().phase)
        assertEquals(latest, download.state.value.selected)
        coVerify(exactly = 1) { importWeek(latest, LATEST) }
    }

    @Test
    fun theFirstSurveyIsTheNewestOneWithAverages() = runTest {
        onImport(older, LATEST) { completed }
        val download = download()
        val stationsOnly = latest.copy(summaryUrl = null)
        coEvery { discover() } returns DiscoverSurveyWeekCatalogOutcome.Success(listOf(stationsOnly, older))
        download.start()

        assertEquals(FirstSurveyPhase.READY, download.awaitSettled().phase)
        assertEquals(older, download.state.value.selected)
        assertEquals(listOf(older), download.state.value.catalog)
    }

    @Test
    fun withAutomaticUpdatesOffNothingDownloadsBeforeAWeekIsChosen() = runTest {
        onImport(older, SPECIFIC) { completed }
        val download = download(automatic = false)
        download.start()
        assertEquals(FirstSurveyPhase.NEEDS_CHOICE, download.awaitSettled().phase)
        assertNull(download.state.value.selected)
        coVerify(exactly = 0) { importWeek(any(), any()) }

        download.select(older)
        assertEquals(FirstSurveyPhase.READY, download.awaitSettled().phase)
        coVerify(exactly = 1) { importWeek(older, SPECIFIC) }
    }

    @Test
    fun aChosenWeekReplacesTheOneInProgressOnlyAfterItHasStopped() = runTest {
        val order = mutableListOf<String>()
        val released = CompletableDeferred<Unit>()
        onImport(latest, LATEST) {
            try { awaitCancellation() } finally {
                withContext(NonCancellable) { released.await() }
                order += "latest stopped"
            }
        }
        onImport(older, SPECIFIC) { order += "older started"; completed }
        val download = download()
        download.start()
        runCurrent()

        download.select(older)
        runCurrent()
        assertEquals(FirstSurveyPhase.IMPORTING, download.state.value.phase)
        assertEquals(older, download.state.value.selected)
        assertTrue(order.isEmpty())

        released.complete(Unit)
        assertEquals(FirstSurveyPhase.READY, download.awaitSettled().phase)
        assertEquals(listOf("latest stopped", "older started"), order)
        assertEquals(older, download.state.value.selected)
    }

    @Test
    fun aFailedDownloadKeepsItsWeekAndRepeatsExactlyThatOne() = runTest {
        coEvery { importWeek(latest, LATEST) } returns completed
        coEvery { importWeek(older, SPECIFIC) } returnsMany listOf(offline, completed)
        val download = download()
        download.start()
        download.awaitSettled()
        download.select(older)
        assertEquals(
            FirstSurveyState(FirstSurveyPhase.FAILED, listOf(latest, older), older, SPECIFIC, AppError.SyncNetworkError),
            download.awaitSettled(),
        )

        download.retry()
        download.retry()
        assertEquals(FirstSurveyPhase.READY, download.awaitSettled().phase)
        coVerify(exactly = 2) { importWeek(older, SPECIFIC) }
        coVerify(exactly = 1) { importWeek(latest, LATEST) }
    }

    @Test
    fun aFailedCatalogIsAskedForAgain() = runTest {
        onImport(latest, LATEST) { completed }
        val download = download()
        coEvery { discover() } throws DomainException("BR-001")
        download.start()
        assertEquals(AppError.SyncParseError, download.awaitSettled().error)

        coEvery { discover() } returns DiscoverSurveyWeekCatalogOutcome.Success(listOf(latest))
        download.retry()
        assertEquals(FirstSurveyPhase.READY, download.awaitSettled().phase)
    }

    @Test
    fun anImportThatLeftNothingUsableIsAFailure() = runTest {
        onImport(latest, LATEST) { completed.copy(onboardingResult = CompleteOnboardingResult.NotReady) }
        val download = download()
        download.start()
        assertEquals(FirstSurveyPhase.FAILED, download.awaitSettled().phase)
    }

    @Test
    fun averagesThatCannotBeReadAreNotAConnectionProblem() = runTest {
        val onlyStations = SyncPriceTablesResult(outcome = SyncJobOutcome.PARTIAL, error = AppError.SyncParseError)
        onImport(latest, LATEST) { OnboardingSelectWeekAndSyncResult.Completed(onlyStations, CompleteOnboardingResult.NotReady) }
        val download = download()
        download.start()
        assertEquals(FirstSurveyPhase.FAILED, download.awaitSettled().phase)
        assertEquals(AppError.SyncParseError, download.state.value.error)
    }

    @Test
    fun skippingStopsTheDownloadAndALateResultCannotBringItBack() = runTest {
        var stopped = false
        onImport(latest, LATEST) { try { awaitCancellation() } finally { stopped = true } }
        val download = download()
        download.start()
        runCurrent()
        download.cancel()
        runCurrent()
        assertTrue(stopped)
        assertEquals(FirstSurveyState(), download.state.value)

        download.retry()
        download.select(latest)
        runCurrent()
        coVerify(exactly = 1) { importWeek(any(), any()) }
    }

    @Test
    fun tappingTheWeekInHandOrAnUnknownOneStartsNothing() = runTest {
        onImport(latest, LATEST) { completed }
        val download = download()
        download.start()
        download.awaitSettled()
        download.select(latest)
        download.select(entry("2025-01-05", "2025-01-11"))
        runCurrent()
        assertEquals(FirstSurveyPhase.READY, download.state.value.phase)
        coVerify(exactly = 1) { importWeek(any(), any()) }
    }
}
