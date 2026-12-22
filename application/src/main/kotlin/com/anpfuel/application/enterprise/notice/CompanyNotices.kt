package com.anpfuel.application.enterprise.notice

import com.anpfuel.application.enterprise.EnterpriseAccessError
import com.anpfuel.application.enterprise.EnterpriseAccessResult
import com.anpfuel.application.enterprise.EnterpriseContextSummary
import com.anpfuel.application.enterprise.EnterpriseSessionFence
import com.anpfuel.domain.enterprise.notice.CompanyNotice
import com.anpfuel.domain.enterprise.notice.CompanyNoticePage
import java.time.Instant
import java.util.UUID
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

/** B-BR-EMP-844: the own notices of one membership, on the company-cookie channel. */
interface CompanyNoticeGateway {
    suspend fun list(context: EnterpriseContextSummary, unreadOnly: Boolean, cursor: String?): EnterpriseAccessResult<CompanyNoticePage>

    /** The same [operation] repeats the same request; the server applies it once. */
    suspend fun markRead(context: EnterpriseContextSummary, notice: String, operation: String): EnterpriseAccessResult<CompanyNotice>
}

data class CompanyNoticeViewState(
    val generation: Long = 0,
    val epoch: Long? = null,
    val context: EnterpriseContextSummary? = null,
    val busy: Boolean = false,
    val page: CompanyNoticePage? = null,
    val unreadOnly: Boolean = false,
    /** When this device received the list. */
    val checkedAt: Instant? = null,
    /** The server did not confirm this notice as read; asking again repeats the same request. */
    val unconfirmed: String? = null,
    val error: EnterpriseAccessError? = null,
) {
    override fun toString(): String = "CompanyNoticeViewState(redacted)"
}

/** One visible owner per screen. The notices live in memory and leave with their context, account or session. */
class CompanyNoticeFlow(
    private val gateway: CompanyNoticeGateway,
    private val fence: EnterpriseSessionFence,
    private val now: () -> Instant = Instant::now,
    private val newOperation: () -> String = { UUID.randomUUID().toString() },
) {
    private val mutable = MutableStateFlow(CompanyNoticeViewState())
    val state: StateFlow<CompanyNoticeViewState> = mutable.asStateFlow()
    private val monitor = Any()
    private var serial = 0L
    private var closed = false
    private class Owner(val token: Long, val context: EnterpriseContextSummary, val epoch: Long, val background: Long)
    private var owner: Owner? = null
    private var pending: Pair<String, String>? = null

    private fun next(): Long = Math.addExact(serial, 1).also { serial = it }
    private fun currentLocked(request: Owner): Boolean = !closed && owner === request &&
        fence.epoch == request.epoch && fence.backgroundEpoch == request.background
    private fun clearLocked(error: EnterpriseAccessError? = null) {
        owner = null
        pending = null
        mutable.value = CompanyNoticeViewState(generation = next(), error = error)
    }
    fun withdraw() = synchronized(monitor) { clearLocked() }
    fun close() = synchronized(monitor) { if (!closed) { clearLocked(); closed = true } }
    fun invalidateIfStale() = synchronized(monitor) {
        val captured = owner
        if (captured != null && !currentLocked(captured)) clearLocked(EnterpriseAccessError.STALE)
    }

    /** Offline it shows no notice; the screen says that the consultation needs a connection. */
    suspend fun open(context: EnterpriseContextSummary, online: Boolean, renderedEpoch: Long) {
        val request = synchronized(monitor) {
            if (closed || fence.epoch != renderedEpoch) return
            pending = null
            Owner(next(), context, renderedEpoch, fence.backgroundEpoch).also {
                owner = it
                mutable.value = CompanyNoticeViewState(generation = it.token, epoch = it.epoch, context = context, busy = online)
            }
        }
        if (online) load(request, unreadOnly = false, previous = null)
    }

    suspend fun refresh(unreadOnly: Boolean, renderedEpoch: Long, generation: Long) {
        val request = begin(renderedEpoch, generation) ?: return
        load(request, unreadOnly, previous = null)
    }

    suspend fun more(renderedEpoch: Long, generation: Long) {
        val page = mutable.value.page?.takeIf { it.next != null } ?: return
        val unreadOnly = mutable.value.unreadOnly
        val request = begin(renderedEpoch, generation) ?: return
        load(request, unreadOnly, previous = page)
    }

    suspend fun markRead(notice: String, renderedEpoch: Long, generation: Long) {
        if (mutable.value.page?.items?.any { it.id == notice && it.unread } != true) return
        val request = begin(renderedEpoch, generation) ?: return
        val operation = synchronized(monitor) {
            if (owner !== request) return
            (pending?.takeIf { it.first == notice } ?: (notice to newOperation())).also { pending = it }.second
        }
        val answer = ask(request) { gateway.markRead(request.context, notice, operation) }
        settle(request) { before ->
            when (answer) {
                is EnterpriseAccessResult.Ok -> try {
                    val page = requireNotNull(before.page).withRead(answer.value, before.unreadOnly)
                    pending = null
                    before.copy(busy = false, page = page, unconfirmed = null, error = null)
                } catch (_: IllegalArgumentException) { unconfirmed(before, notice, EnterpriseAccessError.UNAVAILABLE) }
                    catch (_: NoSuchElementException) { unconfirmed(before, notice, EnterpriseAccessError.UNAVAILABLE) }
                is EnterpriseAccessResult.Err -> if (kept(answer.error)) unconfirmed(before, notice, answer.error) else refused(before, answer.error)
            }
        }
    }

    private fun kept(error: EnterpriseAccessError) = error == EnterpriseAccessError.UNAVAILABLE || error == EnterpriseAccessError.RATE_LIMITED
    private fun unconfirmed(before: CompanyNoticeViewState, notice: String, error: EnterpriseAccessError) =
        before.copy(busy = false, unconfirmed = notice, error = error)
    private fun refused(before: CompanyNoticeViewState, error: EnterpriseAccessError): CompanyNoticeViewState {
        pending = null
        return before.copy(busy = false, page = null, unreadOnly = false, checkedAt = null, unconfirmed = null, error = error)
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

    private suspend fun <T> ask(request: Owner, call: suspend () -> EnterpriseAccessResult<T>): EnterpriseAccessResult<T> = try { call() }
        catch (cancelled: CancellationException) { synchronized(monitor) { if (owner === request) clearLocked() }; throw cancelled }
        catch (_: Exception) { EnterpriseAccessResult.Err(EnterpriseAccessError.UNAVAILABLE) }

    /** Applies an answer only while its request still owns the screen. */
    private fun settle(request: Owner, change: (CompanyNoticeViewState) -> CompanyNoticeViewState) = synchronized(monitor) {
        if (owner !== request) return@synchronized
        if (!currentLocked(request)) clearLocked(EnterpriseAccessError.STALE) else mutable.value = change(mutable.value)
    }

    private suspend fun load(request: Owner, unreadOnly: Boolean, previous: CompanyNoticePage?) {
        val answer = ask(request) { gateway.list(request.context, unreadOnly, previous?.next) }
        settle(request) { before ->
            when (answer) {
                is EnterpriseAccessResult.Ok -> try {
                    val page = previous?.followedBy(answer.value) ?: answer.value
                    if (previous == null) pending = null
                    before.copy(busy = false, page = page, unreadOnly = unreadOnly, checkedAt = now(),
                        unconfirmed = before.unconfirmed.takeIf { previous != null }, error = null)
                } catch (_: IllegalArgumentException) { before.copy(busy = false, error = EnterpriseAccessError.UNAVAILABLE) }
                // An outage keeps the earlier list with its own time. A denial or a lost session withdraws it.
                is EnterpriseAccessResult.Err -> if (kept(answer.error)) before.copy(busy = false, error = answer.error) else refused(before, answer.error)
            }
        }
    }
    override fun toString(): String = "CompanyNoticeFlow(redacted)"
}
