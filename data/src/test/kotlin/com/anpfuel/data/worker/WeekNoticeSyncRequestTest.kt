package com.anpfuel.data.worker

import androidx.work.ExistingWorkPolicy
import androidx.work.NetworkType
import com.anpfuel.domain.model.UserPreferences
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Test

/** B-BR-NOTIF-07: the notice runs the same automatic sync as the daily one. */
class WeekNoticeSyncRequestTest {

    @Test
    fun `automatic syncs honour the Wi-Fi-only preference`() {
        assertEquals(NetworkType.UNMETERED, SyncWorkScheduler.automaticSyncConstraints(UserPreferences(autoSyncOnWifi = true)).requiredNetworkType)
        assertEquals(NetworkType.CONNECTED, SyncWorkScheduler.automaticSyncConstraints(UserPreferences(autoSyncOnWifi = false)).requiredNetworkType)
    }

    @Test
    fun `the request is a delayed scheduled sync`() {
        val constraints = SyncWorkScheduler.automaticSyncConstraints(UserPreferences(autoSyncOnWifi = true))
        val request = SyncWorkScheduler.weekNoticeSyncRequest(constraints, 17 * 60_000L)
        assertEquals(SyncWorker::class.java.name, request.workSpec.workerClassName)
        assertEquals(17 * 60_000L, request.workSpec.initialDelay)
        assertEquals(SyncWorker.SOURCE_SCHEDULED, request.workSpec.input.getString(SyncWorker.KEY_SOURCE))
        assertEquals(NetworkType.UNMETERED, request.workSpec.constraints.requiredNetworkType)
    }

    @Test
    fun `a negative delay runs at once and waiting notices collapse`() {
        val request = SyncWorkScheduler.weekNoticeSyncRequest(SyncWorkScheduler.automaticSyncConstraints(UserPreferences()), -5L)
        assertEquals(0L, request.workSpec.initialDelay)
        assertEquals(ExistingWorkPolicy.KEEP, SyncWorkScheduler.WEEK_NOTICE_SYNC_POLICY)
        assertEquals("anp_week_notice_sync", SyncWorkScheduler.WEEK_NOTICE_SYNC_WORK_NAME)
    }
}
