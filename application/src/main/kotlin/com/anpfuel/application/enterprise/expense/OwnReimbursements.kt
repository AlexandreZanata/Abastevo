package com.anpfuel.application.enterprise.expense

import com.anpfuel.application.enterprise.EnterpriseAccessError
import com.anpfuel.application.enterprise.EnterpriseAccessResult
import com.anpfuel.application.enterprise.EnterpriseContextSummary
import com.anpfuel.application.enterprise.EnterpriseSessionFence
import com.anpfuel.domain.enterprise.expense.OwnReimbursementPage
import java.time.Instant
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

/** B-BR-EMP-780: the member's own balances, on the author's company-cookie channel. */
fun interface OwnReimbursementGateway {
    /** [history] adds the costs already paid; [cursor] continues the answer that gave it. */
    suspend fun mine(context: EnterpriseContextSummary, history: Boolean, cursor: String?): EnterpriseAccessResult<OwnReimbursementPage>
}

data class OwnReimbursementViewState(
    val generation: Long = 0,
    val epoch: Long? = null,
    val context: EnterpriseContextSummary? = null,
    val busy: Boolean = false,
    /** The latest answer of the server, never a stored or computed balance. */
    val page: OwnReimbursementPage? = null,
    /** The page also holds the costs that were already paid. */
    val history: Boolean = false,
    /** When this device received [page]. */
    val checkedAt: Instant? = null,
    val error: EnterpriseAccessError? = null,
) {
    override fun toString(): String = "OwnReimbursementViewState(redacted)"
}

/** One visible owner per screen. The answer lives in memory and leaves with its context, account or session. */
class OwnReimbursementFlow(
    private val gateway: OwnReimbursementGateway,
    private val fence: EnterpriseSessionFence,
    private val now: () -> Instant = Instant::now,
) {
    private val mutable = MutableStateFlow(OwnReimbursementViewState())
    val state: StateFlow<OwnReimbursementViewState> = mutable.asStateFlow()
    private val monitor = Any()
    private var serial = 0L
    private var closed = false
    private class Owner(val token: Long, val context: EnterpriseContextSummary, val epoch: Long, val background: Long)
    private var owner: Owner? = null

    private fun next(): Long = Math.addExact(serial, 1).also { serial = it }
    private fun currentLocked(request: Owner): Boolean = !closed && owner === request &&
        fence.epoch == request.epoch && fence.backgroundEpoch == request.background
    private fun clearLocked(error: EnterpriseAccessError? = null) {
        owner = null
        mutable.value = OwnReimbursementViewState(generation = next(), error = error)
    }
    fun withdraw() = synchronized(monitor) { clearLocked() }
    fun close() = synchronized(monitor) { if (!closed) { clearLocked(); closed = true } }
    fun invalidateIfStale() = synchronized(monitor) {
        val captured = owner
        if (captured != null && !currentLocked(captured)) clearLocked(EnterpriseAccessError.STALE)
    }

    /** Offline it shows no balance; the screen says that the consultation needs a connection. */
    suspend fun open(context: EnterpriseContextSummary, online: Boolean, renderedEpoch: Long) {
        val request = synchronized(monitor) {
            if (closed || fence.epoch != renderedEpoch) return
            Owner(next(), context, renderedEpoch, fence.backgroundEpoch).also {
                owner = it
                mutable.value = OwnReimbursementViewState(generation = it.token, epoch = it.epoch, context = context, busy = online)
            }
        }
        if (online) load(request, history = false, previous = null)
    }

    suspend fun refresh(history: Boolean, renderedEpoch: Long, generation: Long) {
        val request = begin(renderedEpoch, generation) ?: return
        load(request, history, previous = null)
    }

    suspend fun more(renderedEpoch: Long, generation: Long) {
        val page = mutable.value.page?.takeIf { it.next != null } ?: return
        val history = mutable.value.history
        val request = begin(renderedEpoch, generation) ?: return
        load(request, history, previous = page)
    }

    private fun begin(renderedEpoch: Long, generation: Long): Owner? {
        invalidateIfStale()
        return synchronized(monitor) {
            val before = owner ?: return@synchronized null
            if (closed || mutable.value.busy || before.epoch != renderedEpoch || before.token != generation) return@synchronized null
            Owner(next(), before.context, before.epoch, before.background).also {
                owner = it
                mutable.value = mutable.value.copy(generation = it.token, busy = true, error = null)
            }
        }
    }

    private suspend fun load(request: Owner, history: Boolean, previous: OwnReimbursementPage?) {
        val answer = try { gateway.mine(request.context, history, previous?.next) }
            catch (cancelled: CancellationException) { synchronized(monitor) { if (owner === request) clearLocked() }; throw cancelled }
            catch (_: Exception) { EnterpriseAccessResult.Err(EnterpriseAccessError.UNAVAILABLE) }
        val joined = when (answer) {
            is EnterpriseAccessResult.Err -> answer
            is EnterpriseAccessResult.Ok -> try { EnterpriseAccessResult.Ok(previous?.followedBy(answer.value) ?: answer.value) }
                catch (_: IllegalArgumentException) { EnterpriseAccessResult.Err(EnterpriseAccessError.UNAVAILABLE) }
        }
        synchronized(monitor) {
            if (owner !== request) return
            if (!currentLocked(request)) { clearLocked(EnterpriseAccessError.STALE); return }
            mutable.value = when (joined) {
                is EnterpriseAccessResult.Ok -> mutable.value.copy(busy = false, page = joined.value, history = history, checkedAt = now(), error = null)
                // An outage keeps the earlier answer with its own time. A denial or a lost session withdraws it.
                is EnterpriseAccessResult.Err -> if (joined.error == EnterpriseAccessError.UNAVAILABLE || joined.error == EnterpriseAccessError.RATE_LIMITED)
                    mutable.value.copy(busy = false, error = joined.error)
                else mutable.value.copy(busy = false, page = null, history = false, checkedAt = null, error = joined.error)
            }
        }
    }
    override fun toString(): String = "OwnReimbursementFlow(redacted)"
}
