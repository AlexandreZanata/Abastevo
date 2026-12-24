package com.anpfuel.application.usecase.coins

import com.anpfuel.application.port.CaptureFix
import com.anpfuel.application.port.PresenceEvidence
import com.anpfuel.application.port.PresenceFixSource
import com.anpfuel.domain.coins.CoinsSnapshot
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.advanceTimeBy
import kotlinx.coroutines.test.currentTime
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertSame
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

@OptIn(ExperimentalCoroutinesApi::class)
class JoinedPresenceEvidenceTest {
    private val now = 1_800_000_000_000L
    private val fix = CaptureFix(-12.5, -55.7, 12.0, now - 1_000, true, true, false)
    private val sessions = Sessions()
    private val snapshots = Snapshots(CoinsSnapshot("a", true, true, 0, 0, NOW))
    private var reads = 0
    private fun evidence(source: suspend () -> CaptureFix?) =
        JoinedPresenceEvidence(snapshots, sessions, PresenceFixSource { reads++; source() }, { now })

    @Test
    fun `a joined account sends its current fix`() = runTest {
        assertSame(fix, evidence { fix }.fixForReceipt())
        assertNull(PresenceEvidence.NONE.fixForReceipt())
    }

    @Test
    fun `ready tells without waiting whether a receipt would carry a fix`() = runTest {
        assertTrue(evidence { fix }.ready())
        assertFalse(evidence { fix.copy(simulated = true) }.ready())
        assertFalse(evidence { awaitCancellation() }.ready())
        assertTrue(currentTime <= 500)
        snapshots.kept = null
        assertFalse(evidence { fix }.ready())
        assertFalse(PresenceEvidence.NONE.ready())
    }

    @Test
    fun `nobody else causes a location read`() = runTest {
        val kept = snapshots.kept!!
        listOf(
            { sessions.account = null }, { sessions.account = "b" }, { sessions.account = "a"; snapshots.kept = null },
            { snapshots.kept = kept.copy(joined = false) }, { snapshots.kept = kept.copy(enabled = false) },
        ).forEach { change ->
            change()
            assertNull(evidence { fix }.fixForReceipt())
        }
        assertEquals(0, reads)
    }

    @Test
    fun `an old simulated coarse or impossible fix stays on the phone`() = runTest {
        listOf(
            null, fix.copy(capturedAtMillis = now - JoinedPresenceEvidence.MAX_AGE_MILLIS - 1), fix.copy(capturedAtMillis = now + 1),
            fix.copy(simulated = true), fix.copy(sourceInfoPresent = false), fix.copy(accuracyMeters = 100.1),
            fix.copy(permissionGranted = false), fix.copy(latitude = Double.NaN),
        ).forEach { assertNull(evidence { it }.fixForReceipt()) }
        val limit = fix.copy(capturedAtMillis = now - JoinedPresenceEvidence.MAX_AGE_MILLIS)
        assertSame(limit, evidence { limit }.fixForReceipt())
    }

    @Test
    fun `a slow or broken phone never holds the photo`() = runTest {
        assertNull(evidence { awaitCancellation() }.fixForReceipt())
        assertTrue(currentTime <= 3_500)
        assertNull(evidence { throw SecurityException("revoked") }.fixForReceipt())
    }

    @Test
    fun `leaving or switching account during the wait takes the position back`() = runTest {
        assertNull(evidence { sessions.account = "b"; fix }.fixForReceipt())
        sessions.account = "a"
        assertNull(evidence { snapshots.kept = null; fix }.fixForReceipt())
    }

    private inner class Looking : PresenceFixSource {
        var running = false
        override suspend fun currentFix(waitMillis: Long): CaptureFix? = null
        override suspend fun keepLooking() {
            running = true
            try { awaitCancellation() } finally { running = false }
        }
    }

    @Test
    fun `B-BR-LOC-05 the position is looked for while the camera is open and only for who joined`() = runTest {
        val looking = Looking()
        val camera = JoinedPresenceEvidence(snapshots, sessions, looking, { now })
        val open = launch { camera.whileCameraOpen() }
        runCurrent()
        assertTrue(looking.running)
        open.cancelAndJoin()
        assertFalse(looking.running, "the camera closed")

        val kept = snapshots.kept!!
        snapshots.kept = kept.copy(joined = false)
        val waiting = launch { camera.whileCameraOpen() }
        advanceTimeBy(3_500)
        assertFalse(looking.running)
        snapshots.kept = kept
        advanceTimeBy(1_000)
        assertTrue(looking.running, "the wallet arrived while the camera was open")
        waiting.cancelAndJoin()

        snapshots.kept = null
        camera.whileCameraOpen()
        assertFalse(looking.running)
        PresenceEvidence.NONE.whileCameraOpen()
    }

    @Test
    fun `cancellation is not swallowed`() = runTest {
        val outcome = runCatching { evidence { throw CancellationException("gone") }.fixForReceipt() }
        assertTrue(outcome.exceptionOrNull() is CancellationException)
    }
}
