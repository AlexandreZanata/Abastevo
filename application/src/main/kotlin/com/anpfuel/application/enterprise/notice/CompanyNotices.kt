package com.anpfuel.application.enterprise.notice

import com.anpfuel.application.enterprise.EnterpriseAccessError
import com.anpfuel.application.enterprise.EnterpriseAccessResult
import com.anpfuel.application.enterprise.EnterpriseContextSummary
import com.anpfuel.application.enterprise.EnterpriseSessionFence
import com.anpfuel.domain.enterprise.notice.CompanyNotice
import com.anpfuel.domain.enterprise.notice.CompanyNoticePage
import com.anpfuel.domain.enterprise.notice.CompanyNoticeSubject.Decision
import com.anpfuel.domain.enterprise.notice.ReturnedPage
import com.anpfuel.domain.enterprise.notice.ReturnedRecord
import com.anpfuel.domain.enterprise.notice.ReturnedReview
import com.anpfuel.domain.enterprise.notice.UnreadNotices
import java.time.Instant
import java.util.UUID
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

/** B-BR-EMP-844: the own notices of one membership, on the company-cookie channel. */
interface CompanyNoticeGateway {
    suspend fun count(context: EnterpriseContextSummary): EnterpriseAccessResult<UnreadNotices> =
        EnterpriseAccessResult.Err(EnterpriseAccessError.UNAVAILABLE)
    suspend fun returns(context: EnterpriseContextSummary, kind: Decision.Record,
        cursor: String?, notice: String?): EnterpriseAccessResult<ReturnedPage> =
        EnterpriseAccessResult.Err(EnterpriseAccessError.UNAVAILABLE)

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
    val unread: UnreadNotices? = null,
    val returned: ReturnedPage? = null,
    val review: ReturnedReview? = null,
) {
    override fun toString(): String = "CompanyNoticeViewState(redacted)"
}

/** One visible owner per screen. The notices live in memory and leave with their context, account or session. */
class CompanyNoticeFlow(
    private val gateway: CompanyNoticeGateway,
    private val fence: EnterpriseSessionFence,
    private val now: () -> Instant = Instant::now,
    private val newOperation: () -> String = { UUID.randomUUID().toString() },
    val countEnabled: Boolean = false,
    private val reader: ReturnedReviewReader? = null,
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

    val returnsEnabled: Boolean get() = reader != null

    /** A visible company menu may request the number only. No inbox contents, timer or login. */
    suspend fun badge(context: EnterpriseContextSummary, renderedEpoch: Long) {
        if (!countEnabled) return
        val request = synchronized(monitor) {
            if (closed || fence.epoch != renderedEpoch) return
            pending = null
            Owner(next(), context, renderedEpoch, fence.backgroundEpoch).also {
                owner = it
                mutable.value = CompanyNoticeViewState(generation = it.token, epoch = it.epoch, context = context)
            }
        }
        recount(request)
    }

    private suspend fun recount(request: Owner) {
        if (!countEnabled || !synchronized(monitor) { currentLocked(request) && mutable.value.error == null }) return
        val answer = ask(request) { gateway.count(request.context) }
        settle(request) { before ->
            when (answer) {
                is EnterpriseAccessResult.Ok -> before.copy(unread = answer.value)
                is EnterpriseAccessResult.Err -> if (kept(answer.error)) before.copy(unread = null)
                    else refused(before, answer.error)
            }
        }
    }

    suspend fun returns(kind: Decision.Record, notice: String?, more: Boolean, renderedEpoch: Long, generation: Long) {
        if (reader == null) return
        val state = mutable.value
        if (notice != null) {
            val subject = state.page?.items?.singleOrNull { it.id == notice }?.subject as? Decision ?: return
            if (more || subject.rejected || subject.record != kind) return
        }
        val previous = if (more) state.returned?.takeIf { it.kind == kind && it.next != null } ?: return else null
        val request = begin(renderedEpoch, generation) ?: return
        val answer = ask(request) { gateway.returns(request.context, kind, previous?.next, notice) }
        when (answer) {
            is EnterpriseAccessResult.Err -> settle(request) { refused(it, answer.error) }
            is EnterpriseAccessResult.Ok -> {
                val page = try {
                    require(answer.value.kind == kind)
                    require(notice == null || (answer.value.items.size <= 1 && answer.value.next == null))
                    previous?.followedBy(answer.value) ?: answer.value
                } catch (_: IllegalArgumentException) {
                    settle(request) { refused(it, EnterpriseAccessError.UNAVAILABLE) }
                    return
                }
                if (notice != null && page.items.isNotEmpty()) read(request, page, page.items.single())
                else settle(request) { it.copy(busy = false, checkedAt = now(), returned = page, review = null) }
            }
        }
    }

    suspend fun review(id: String, renderedEpoch: Long, generation: Long) {
        val page = mutable.value.returned ?: return
        val row = page.items.singleOrNull { it.id == id } ?: return
        val request = begin(renderedEpoch, generation) ?: return
        read(request, page, row)
    }

    private suspend fun read(request: Owner, page: ReturnedPage, row: ReturnedRecord) {
        if (!synchronized(monitor) { currentLocked(request) }) {
            invalidateIfStale()
            return
        }
        val review = ask(request) { checkNotNull(reader).read(request.context, page.kind, row) }
        settle(request) { before ->
            when (review) {
                is EnterpriseAccessResult.Err -> refused(before, review.error)
                is EnterpriseAccessResult.Ok -> if (review.value.record !== row) refused(before, EnterpriseAccessError.STALE)
                    else before.copy(busy = false, checkedAt = now(), returned = page, review = review.value)
            }
        }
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
        if (answer is EnterpriseAccessResult.Ok) recount(request)
    }

    private fun kept(error: EnterpriseAccessError) = error == EnterpriseAccessError.UNAVAILABLE || error == EnterpriseAccessError.RATE_LIMITED
    private fun unconfirmed(before: CompanyNoticeViewState, notice: String, error: EnterpriseAccessError) =
        before.copy(busy = false, unconfirmed = notice, error = error)
    private fun refused(before: CompanyNoticeViewState, error: EnterpriseAccessError): CompanyNoticeViewState {
        pending = null
        return before.copy(busy = false, page = null, unreadOnly = false, checkedAt = null, unconfirmed = null,
            unread = null, returned = null, review = null, error = error)
    }

    private fun begin(renderedEpoch: Long, generation: Long): Owner? {
        invalidateIfStale()
        return synchronized(monitor) {
            val before = owner ?: return@synchronized null
            if (closed || mutable.value.busy || before.epoch != renderedEpoch || before.token != generation) return@synchronized null
            Owner(next(), before.context, before.epoch, before.background).also {
                owner = it
                mutable.value = mutable.value.copy(generation = it.token, busy = true, review = null, error = null)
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
                    before.copy(busy = false, page = page, unreadOnly = unreadOnly, checkedAt = now(), returned = null, review = null,
                        unconfirmed = before.unconfirmed.takeIf { previous != null }, error = null)
                } catch (_: IllegalArgumentException) { before.copy(busy = false, error = EnterpriseAccessError.UNAVAILABLE) }
                // An outage keeps the earlier list with its own time. A denial or a lost session withdraws it.
                is EnterpriseAccessResult.Err -> if (kept(answer.error)) before.copy(busy = false, error = answer.error) else refused(before, answer.error)
            }
        }
        if (answer is EnterpriseAccessResult.Ok) recount(request)
    }
    override fun toString(): String = "CompanyNoticeFlow(redacted)"
}
