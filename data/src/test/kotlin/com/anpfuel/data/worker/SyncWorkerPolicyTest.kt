package com.anpfuel.data.worker

import androidx.datastore.preferences.core.PreferenceDataStoreFactory
import androidx.work.ListenableWorker.Result
import androidx.work.WorkerParameters
import androidx.work.workDataOf
import com.anpfuel.application.usecase.sync.AutoDownloadLatestWeekOutcome
import com.anpfuel.application.usecase.sync.AutoDownloadLatestWeekUseCase
import com.anpfuel.application.usecase.sync.SyncPriceTablesResult
import com.anpfuel.application.usecase.sync.SyncPriceTablesUseCase
import com.anpfuel.data.local.preferences.UserPreferencesDataStore
import com.anpfuel.data.repository.UserPreferencesRepositoryImpl
import com.anpfuel.domain.event.SyncJobOutcome
import com.anpfuel.domain.event.SyncRequestSource
import com.anpfuel.domain.model.UserPreferences
import com.anpfuel.domain.repository.UserPreferencesRepository
import com.anpfuel.domain.valueobject.SurveyWeek
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.every
import io.mockk.mockk
import java.io.File
import java.io.IOException
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.assertThrows
import org.junit.jupiter.api.io.TempDir

/** B-BR-PREF-SYNC-01. No network calls. The real worker controls both use cases. */
class SyncWorkerPolicyTest {
    private val latest = mockk<AutoDownloadLatestWeekUseCase>()
    private val sync = mockk<SyncPriceTablesUseCase>()
    private val prefs = mockk<UserPreferencesRepository>()
    private val week = SurveyWeek.fromIsoDates("2026-10-25", "2026-10-31")

    private fun worker(source: String = SyncWorker.SOURCE_SCHEDULED, store: UserPreferencesRepository = prefs): SyncWorker {
        val params = mockk<WorkerParameters>()
        every { params.inputData } returns workDataOf(SyncWorker.KEY_SOURCE to source)
        coEvery { latest(any()) } returns AutoDownloadLatestWeekOutcome.Disabled
        coEvery { sync(any(), any(), any()) } returns SyncPriceTablesResult(SyncJobOutcome.NO_NEW_DATA)
        return SyncWorker(mockk(), params, sync, latest, store)
    }

    @Test fun missingWeekCannotSilentlySelectTheNewestSurvey() = runTest {
        coEvery { prefs.getPreferences() } returns UserPreferences(autoDownloadLatestWeek = false)
        for (source in listOf(SyncWorker.SOURCE_SCHEDULED, SyncWorker.SOURCE_FIRST_LAUNCH)) {
            assertEquals(Result.success(), worker(source).doWork())
        }
        coVerify(exactly = 0) { sync(any(), any(), any()) }
    }

    @Test fun corruptPreferencesCannotStartAnAutomaticImport(@TempDir directory: File) = runTest {
        val file = File(directory, "worker.preferences_pb").apply { writeBytes(byteArrayOf(10, 127, 1)) }
        val data = PreferenceDataStoreFactory.create(scope = backgroundScope) { file }
        val store = UserPreferencesRepositoryImpl(UserPreferencesDataStore(data))
        assertEquals(Result.success(), worker(store = store).doWork())
        coVerify(exactly = 0) { sync(any(), any(), any()) }
    }

    @Test fun anExplicitManualRequestKeepsTheManualPath() = runTest {
        assertEquals(Result.success(), worker(SyncWorker.SOURCE_MANUAL).doWork())
        coVerify(exactly = 1) { sync(SyncRequestSource.MANUAL, null, null) }
        coVerify(exactly = 0) { prefs.getPreferences() }
    }

    @Test fun scheduledFallbackUsesTheConfirmedWeekEvenIfSettingsChangeDuringDiscovery() = runTest {
        coEvery { prefs.getPreferences() } returns UserPreferences(autoDownloadLatestWeek = false, activeSurveyWeek = week)
        assertEquals(Result.success(), worker().doWork())
        coVerify(exactly = 1) { sync(SyncRequestSource.SCHEDULED, week, null) }
    }

    @Test fun aChangeBackToAutomaticModeWaitsForNormalDiscovery() = runTest {
        coEvery { prefs.getPreferences() } returns UserPreferences(autoDownloadLatestWeek = true, activeSurveyWeek = week)
        assertEquals(Result.success(), worker().doWork())
        coVerify(exactly = 0) { sync(any(), any(), any()) }
    }

    @Test fun readFailureRetriesAndCancellationIsPropagatedWithoutDownloading() = runTest {
        coEvery { prefs.getPreferences() } throws IOException("read failed")
        assertEquals(Result.retry(), worker().doWork())
        coEvery { prefs.getPreferences() } throws CancellationException()
        assertThrows<CancellationException> { worker().doWork() }
        coVerify(exactly = 0) { sync(any(), any(), any()) }
    }

    @Test fun automaticSelectionStillRunsWithoutManualFallback() = runTest {
        val worker = worker()
        coEvery { latest(SyncRequestSource.SCHEDULED) } returns AutoDownloadLatestWeekOutcome.UpToDate
        assertEquals(Result.success(), worker.doWork())
        coVerify(exactly = 1) { latest(SyncRequestSource.SCHEDULED) }
        coVerify(exactly = 0) { prefs.getPreferences() }
        coVerify(exactly = 0) { sync(any(), any(), any()) }
    }
}
