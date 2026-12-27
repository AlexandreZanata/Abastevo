package com.anpfuel.data.local

import androidx.room.Room
import androidx.test.core.app.ApplicationProvider
import androidx.test.ext.junit.runners.AndroidJUnit4
import com.anpfuel.data.local.entity.ContributionOutboxEntity
import com.anpfuel.data.repository.RoomContributionOutboxRepository
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class ContributionLeaseRaceTest {
    @Test fun onlyTheCurrentAttemptCanParkAnInFlightRow() = runBlocking {
        val db = Room.inMemoryDatabaseBuilder(
            ApplicationProvider.getApplicationContext(), AnpFuelDatabase::class.java,
        ).build()
        try {
            val dao = db.contributionOutboxDao()
            val repo = RoomContributionOutboxRepository(dao)
            val command = "synthetic-operation"
            val reason = "contribution.owner-or-origin-changed"
            dao.upsert(ContributionOutboxEntity(command, "contribution.submit", "{}", 1, "QUEUED", 0, 0, ""))
            assertTrue(repo.claimDispatch(command, 1, "first", 1_000L))
            val expires = requireNotNull(dao.findById(command)).nextEligibleTick
            val start = CompletableDeferred<Unit>()
            val jobs = listOf("second", "third").map { nonce ->
                async(Dispatchers.IO) {
                    start.await()
                    repo.claimDispatch(command, 1, nonce, expires)
                }
            }
            start.complete(Unit)
            assertEquals(1, jobs.awaitAll().count { it })
            val active = requireNotNull(dao.findById(command))
            assertTrue(active.nonce in setOf("second", "third"))
            repo.refusePermanently(command, 1, "first", reason)
            assertEquals(active, dao.findById(command))
            repo.refusePermanently(command, 1, active.nonce, reason)
            val parked = requireNotNull(dao.findById(command))
            assertEquals("FAILED", parked.state)
            assertEquals(Long.MAX_VALUE, parked.nextEligibleTick)
            assertEquals(reason, parked.failureReason)
        } finally {
            db.close()
        }
    }
}
