package com.anpfuel.data.repository

import com.anpfuel.application.usecase.feedback.FeedbackWriteOutcome
import com.anpfuel.application.usecase.feedback.StationFeedbackCommand
import com.anpfuel.application.usecase.feedback.StationFeedbackDelivery
import com.anpfuel.data.local.feedback.FeedbackOwner
import com.anpfuel.data.local.feedback.StationFeedbackVault
import com.anpfuel.data.remote.FeedbackHttpClient
import com.anpfuel.domain.repository.FeedbackException
import com.anpfuel.domain.repository.FeedbackRejectKind
import com.anpfuel.domain.repository.PendingFeedbackOp
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext

/** One dispatcher for gestures and WorkManager. Freeze before any POST, keep the key on uncertain delivery. */
class DurableStationFeedback(
    private val client: FeedbackHttpClient,
    private val vault: StationFeedbackVault,
    private val enabled: () -> Boolean,
    private val schedule: () -> Unit,
    private val invalidate: () -> Unit,
) : StationFeedbackDelivery {
    private val lock = Mutex()
    private class Answer(val outcome: FeedbackWriteOutcome, val retired: Boolean)

    override suspend fun submit(account: String, command: StationFeedbackCommand): FeedbackWriteOutcome = withContext(Dispatchers.IO) {
        lock.withLock {
            if (!enabled()) return@withLock FeedbackWriteOutcome.Disabled
            val owner = client.offlineOwner()?.takeIf { it.account == account } ?: return@withLock FeedbackWriteOutcome.LoginRequired
            try {
                vault.freeze(owner, command)
            } catch (_: Exception) {
                return@withLock FeedbackWriteOutcome.Rejected(FeedbackRejectKind.TRANSPORT, "Private storage unavailable")
            }
            runCatching(schedule)
            if (owner != client.offlineOwner()) return@withLock FeedbackWriteOutcome.LoginRequired
            // A committed copy is already pending even if the keystore becomes unavailable now.
            val first = try { vault.first(owner) } catch (_: Exception) { null }
            if (first == command) deliver(owner, command)?.let { return@withLock it.outcome }
            if (client.offlineOwner() != owner) return@withLock FeedbackWriteOutcome.LoginRequired
            FeedbackWriteOutcome.Queued(PendingFeedbackOp(command.id, command.kind.name.lowercase(), "", durable = true))
        }
    }

    /** Reopen the vault after process death, bounded per invocation. Never try another owner's rows. */
    suspend fun runOnce(): Boolean = withContext(Dispatchers.IO) {
        lock.withLock {
            if (!enabled()) return@withLock true
            val owner = client.offlineOwner() ?: return@withLock true
            repeat(10) {
                currentCoroutineContext().ensureActive()
                if (!enabled() || owner != client.offlineOwner()) return@withLock true
                val head = try { vault.first(owner) } catch (_: Exception) { return@withLock false }
                val command = head ?: return@withLock true
                if (deliver(owner, command)?.retired != true) return@withLock false
            }
            try { vault.first(owner) == null } catch (_: Exception) { false }
        }
    }

    private suspend fun deliver(owner: FeedbackOwner, command: StationFeedbackCommand): Answer? {
        currentCoroutineContext().ensureActive()
        val result = try {
            if (!client.supportsOffline() || !enabled() || owner != client.offlineOwner()) return null
            currentCoroutineContext().ensureActive()
            client.deliverOffline(owner, command) { enabled() && vault.first(owner) == command }
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (refusal: FeedbackException) {
            if (refusal.kind in setOf(FeedbackRejectKind.TRANSPORT, FeedbackRejectKind.GATE_REQUIRED, FeedbackRejectKind.QUOTA_EXCEEDED)) return null
            FeedbackWriteOutcome.Rejected(refusal.kind, refusal.kind.name)
        } catch (_: Exception) {
            return null
        }
        // A local cleanup failure cannot undo a server acknowledgement. Return it to the same
        // screen and retry only the sealed identity. A worker performs at most one attempt per run.
        val retired = try {
            invalidate()
            vault.retire(owner, command)
            true
        } catch (_: Exception) { false }
        val outcome = if (client.offlineOwner() == owner) result else FeedbackWriteOutcome.LoginRequired
        return Answer(outcome, retired)
    }
}
