package com.anpfuel.application.usecase.coins

import com.anpfuel.application.port.CaptureFix
import com.anpfuel.application.port.PresenceEvidence
import com.anpfuel.application.port.PresenceFixSource
import com.anpfuel.application.port.isEligibleForPhotoCapture
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.domain.coins.CoinsSnapshotStore
import com.anpfuel.domain.coins.joined
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.delay
import kotlinx.coroutines.withTimeoutOrNull

/**
 * B-BR-COIN-03 and B-BR-LOC-05: only an account that joined Abastevo Coins
 * sends its position with the photo receipt, and only a real, recent and
 * precise one. Everyone else never causes a location read here. The fix lives
 * for this one request; nothing keeps or logs it.
 */
class JoinedPresenceEvidence(
    private val snapshots: CoinsSnapshotStore,
    private val sessions: AuthSessionStore,
    private val location: PresenceFixSource,
    private val nowMillis: () -> Long = System::currentTimeMillis,
) : PresenceEvidence {
    override suspend fun fixForReceipt(): CaptureFix? = fix(WAIT_MILLIS)

    /** What the phone found while the camera was open; it does not wait. */
    override suspend fun ready(): Boolean = fix(0) != null

    private suspend fun fix(waitMillis: Long): CaptureFix? = try {
        val owner = sessions.load()?.accountId
        if (!snapshots.joined(owner)) {
            null
        } else {
            withTimeoutOrNull(waitMillis + MARGIN_MILLIS) { location.currentFix(waitMillis) }?.takeIf {
                val now = nowMillis()
                it.isEligibleForPhotoCapture(now) && now - it.capturedAtMillis <= MAX_AGE_MILLIS &&
                    // Leaving or switching account during the wait takes the position back.
                    sessions.load()?.accountId == owner && snapshots.joined(owner)
            }
        }
    } catch (cancelled: CancellationException) {
        throw cancelled
    } catch (_: Exception) {
        null
    }

    /** The wallet may still be on its way when the camera opens, as after a new sign-in, so this asks again for a moment. */
    override suspend fun whileCameraOpen() {
        repeat(JOINED_CHECKS) {
            if (snapshots.joined(sessions.load()?.accountId)) {
                try {
                    location.keepLooking()
                } catch (_: SecurityException) {
                    // Permission taken back meanwhile; the photo goes without location.
                }
                return
            }
            delay(JOINED_CHECK_MILLIS)
        }
    }

    companion object {
        private const val JOINED_CHECKS = 10
        private const val JOINED_CHECK_MILLIS = 1_000L

        /** The driver waits for the camera meanwhile. */
        const val WAIT_MILLIS = 3_000L
        private const val MARGIN_MILLIS = 500L

        /** The server refuses more than 120 s; half of it leaves room for a slow network and clock. */
        const val MAX_AGE_MILLIS = 60_000L
    }
}
