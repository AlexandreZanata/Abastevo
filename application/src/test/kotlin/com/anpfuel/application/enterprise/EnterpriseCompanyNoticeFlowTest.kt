package com.anpfuel.application.enterprise

import com.anpfuel.application.enterprise.expense.ExpenseAuthorReviewGateway
import com.anpfuel.application.enterprise.notice.ReturnedReviews
import com.anpfuel.domain.enterprise.expense.ExpenseAuthorReview
import com.anpfuel.domain.enterprise.expense.ExpenseCorrection
import com.anpfuel.domain.enterprise.expense.ExpenseReviewValues
import com.anpfuel.domain.enterprise.fueling.FillLevel
import com.anpfuel.domain.enterprise.fueling.FuelProduct
import com.anpfuel.domain.enterprise.fueling.FuelingAuthorReview
import com.anpfuel.domain.enterprise.fueling.FuelingRevisionValues
import com.anpfuel.domain.enterprise.review.ReviewState
import com.anpfuel.domain.enterprise.trip.TripAuthorReview
import com.anpfuel.domain.enterprise.trip.TripReviewState
import com.anpfuel.application.enterprise.notice.CompanyNoticeFlow
import com.anpfuel.application.enterprise.notice.CompanyNoticeGateway
import com.anpfuel.domain.enterprise.EnterprisePartition
import com.anpfuel.application.enterprise.notice.ReturnedReviewReader
import com.anpfuel.domain.enterprise.notice.CompanyNoticeSubject.Decision
import com.anpfuel.domain.enterprise.notice.ReturnedPage
import com.anpfuel.domain.enterprise.notice.ReturnedRecord
import com.anpfuel.domain.enterprise.notice.ReturnedReview
import com.anpfuel.domain.enterprise.notice.UnreadNotices
import com.anpfuel.domain.enterprise.notice.CompanyNotice
import com.anpfuel.domain.enterprise.notice.CompanyNoticePage
import com.anpfuel.domain.enterprise.notice.CompanyNoticeSubject
import java.time.Instant
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

/** B-BR-EMP-844, BUC-EMP-421: own notices stay in memory, leave with their context, and only the server marks one as read. */
@OptIn(ExperimentalCoroutinesApi::class)
class EnterpriseCompanyNoticeFlowTest {
    private fun id(n: Int) = "7e000000-0000-4000-8000-" + n.toString().padStart(12, '0')
    private fun company(n: Int) = EnterpriseContextSummary(
        EnterprisePartition.of(id(1), "https://api.example.invalid", id(n)), id(n + 100), "Synthetic company $n", id(n + 200))
    private val a = company(10)
    private val b = company(20)
    private val created = Instant.parse("2026-12-20T12:00:00Z")
    private fun notice(n: Int, read: Boolean = false) =
        CompanyNotice(id(n), CompanyNoticeSubject.Reimbursement(reversed = false), created, if (read) created.plusSeconds(60) else null)
    private fun page(vararg items: CompanyNotice, next: String? = null) = EnterpriseAccessResult.Ok(CompanyNoticePage(items.toList(), next))

    private class Gateway(
        var mark: suspend (String) -> EnterpriseAccessResult<CompanyNotice> = { EnterpriseAccessResult.Err(EnterpriseAccessError.UNAVAILABLE) },
        var answer: suspend (EnterpriseContextSummary, Boolean, String?) -> EnterpriseAccessResult<CompanyNoticePage>,
    ) : CompanyNoticeGateway {
        var counting: suspend (EnterpriseContextSummary) -> EnterpriseAccessResult<UnreadNotices> = { EnterpriseAccessResult.Ok(UnreadNotices(1, false)) }
        var returned: suspend (Decision.Record, String?, String?) -> EnterpriseAccessResult<ReturnedPage> =
            { _, _, _ -> EnterpriseAccessResult.Err(EnterpriseAccessError.UNAVAILABLE) }
        override suspend fun count(context: EnterpriseContextSummary) = counting(context)
        override suspend fun returns(context: EnterpriseContextSummary, kind: Decision.Record, cursor: String?, notice: String?) =
            returned(kind, cursor, notice)
        val asked = mutableListOf<Pair<Boolean, String?>>()
        val marked = mutableListOf<Pair<String, String>>()
        override suspend fun list(context: EnterpriseContextSummary, unreadOnly: Boolean, cursor: String?): EnterpriseAccessResult<CompanyNoticePage> {
            asked += unreadOnly to cursor
            return answer(context, unreadOnly, cursor)
        }
        override suspend fun markRead(context: EnterpriseContextSummary, notice: String, operation: String): EnterpriseAccessResult<CompanyNotice> {
            marked += notice to operation
            return mark(notice)
        }
    }
    private val fence = EnterpriseSessionFence()
    private var clock = Instant.parse("2026-12-22T12:00:00Z")
    private var operations = 0
    private fun flow(gateway: Gateway) = CompanyNoticeFlow(gateway, fence, { clock }, { "operation-${++operations}" })
    private val CompanyNoticeFlow.generation get() = state.value.generation

    @Test fun `the list keeps the order of the server and the time of the consultation`() = runTest {
        val gateway = Gateway { _, unread, cursor -> if (cursor == null) page(notice(2), notice(1, read = !unread), next = "n1") else page(notice(3)) }
        val flow = flow(gateway)
        flow.open(a, online = true, renderedEpoch = fence.epoch)
        assertEquals(clock, flow.state.value.checkedAt)
        flow.more(fence.epoch, flow.generation)
        assertEquals(listOf(id(2), id(1), id(3)), flow.state.value.page!!.items.map { it.id })
        flow.more(fence.epoch, flow.generation)
        flow.refresh(unreadOnly = true, fence.epoch, flow.generation)
        assertTrue(flow.state.value.unreadOnly)
        assertEquals(listOf(false to null, false to "n1", true to null), gateway.asked)
        assertFalse(flow.state.value.toString().contains(id(2)))
    }

    @Test fun `a notice is read only after the server confirms and a retry repeats the operation`() = runTest {
        val gateway = Gateway { _, _, _ -> page(notice(1), notice(2)) }
        val flow = flow(gateway)
        flow.open(a, true, fence.epoch)
        flow.markRead(id(1), fence.epoch, flow.generation)
        assertTrue(flow.state.value.page!!.items.first().unread, "an unanswered mark changes nothing")
        assertEquals(id(1), flow.state.value.unconfirmed)
        assertEquals(EnterpriseAccessError.UNAVAILABLE, flow.state.value.error)
        gateway.mark = { EnterpriseAccessResult.Ok(notice(1, read = true)) }
        flow.markRead(id(1), fence.epoch, flow.generation)
        assertFalse(flow.state.value.page!!.items.first().unread)
        assertNull(flow.state.value.unconfirmed)
        assertNull(flow.state.value.error)
        assertEquals(1, gateway.marked.map { it.second }.toSet().size, "the retry repeats the same operation")
        // Another notice is another operation; a notice already read or unknown asks nothing.
        gateway.mark = { EnterpriseAccessResult.Ok(notice(2, read = true)) }
        flow.markRead(id(2), fence.epoch, flow.generation)
        assertEquals(2, gateway.marked.map { it.second }.toSet().size)
        flow.markRead(id(2), fence.epoch, flow.generation)
        flow.markRead(id(9), fence.epoch, flow.generation)
        assertEquals(3, gateway.marked.size)
    }

    @Test fun `a confirmed notice leaves the list of new ones`() = runTest {
        val flow = flow(Gateway(mark = { EnterpriseAccessResult.Ok(notice(1, read = true)) }) { _, _, _ -> page(notice(1), next = "n1") })
        flow.open(a, true, fence.epoch)
        flow.refresh(true, fence.epoch, flow.generation)
        flow.markRead(id(1), fence.epoch, flow.generation)
        assertTrue(flow.state.value.page!!.items.isEmpty())
        assertNull(flow.state.value.page!!.next)
    }

    @Test fun `offline shows nothing and an outage keeps the earlier list with its own time and filter`() = runTest {
        var up = true
        val gateway = Gateway { _, _, _ -> if (up) page(notice(1)) else EnterpriseAccessResult.Err(EnterpriseAccessError.UNAVAILABLE) }
        val flow = flow(gateway)
        flow.open(a, online = false, renderedEpoch = fence.epoch)
        assertNull(flow.state.value.page)
        assertFalse(flow.state.value.busy)
        assertTrue(gateway.asked.isEmpty())
        flow.refresh(false, fence.epoch, flow.generation)
        val first = clock
        up = false
        clock = clock.plusSeconds(600)
        flow.refresh(true, fence.epoch, flow.generation)
        assertEquals(first, flow.state.value.checkedAt)
        assertFalse(flow.state.value.unreadOnly)
        assertEquals(1, flow.state.value.page!!.items.size)
        assertEquals(EnterpriseAccessError.UNAVAILABLE, flow.state.value.error)
    }

    @Test fun `a denial or a lost session withdraws every notice, also from a read mark`() = runTest {
        for (error in listOf(EnterpriseAccessError.ACCESS_DENIED, EnterpriseAccessError.SIGN_IN_REQUIRED, EnterpriseAccessError.STALE)) {
            for (byMark in listOf(false, true)) {
                var denied = false
                val flow = flow(Gateway(mark = { EnterpriseAccessResult.Err(error) }) { _, _, _ -> if (denied) EnterpriseAccessResult.Err(error) else page(notice(1)) })
                flow.open(a, true, fence.epoch)
                denied = true
                if (byMark) flow.markRead(id(1), fence.epoch, flow.generation) else flow.refresh(false, fence.epoch, flow.generation)
                assertNull(flow.state.value.page)
                assertNull(flow.state.value.checkedAt)
                assertEquals(error, flow.state.value.error)
            }
        }
    }

    @Test fun `a late answer never appears after a change of company, the background or a sign out`() = runTest {
        val leaving = listOf<(CompanyNoticeFlow) -> Unit>({ fence.lock() }, { fence.markBackground() }, { it.withdraw() }, { it.close() })
        for (leave in leaving) {
            val late = CompletableDeferred<EnterpriseAccessResult<CompanyNoticePage>>()
            val flow = flow(Gateway { _, _, _ -> late.await() })
            val job = launch { flow.open(a, true, fence.epoch) }
            runCurrent()
            assertTrue(flow.state.value.busy)
            leave(flow)
            late.complete(page(notice(1)))
            job.join()
            assertNull(flow.state.value.page)
            assertNull(flow.state.value.context)
        }
        // The mark of company A may not touch the list of company B.
        val late = CompletableDeferred<EnterpriseAccessResult<CompanyNotice>>()
        val flow = flow(Gateway(mark = { late.await() }) { context, _, _ -> page(notice(if (context == a) 1 else 9)) })
        flow.open(a, true, fence.epoch)
        val job = launch { flow.markRead(id(1), fence.epoch, flow.generation) }
        runCurrent()
        flow.open(b, true, fence.epoch)
        late.complete(EnterpriseAccessResult.Ok(notice(1, read = true)))
        job.join()
        assertEquals(b, flow.state.value.context)
        assertEquals(listOf(id(9)), flow.state.value.page!!.items.map { it.id })
        assertTrue(flow.state.value.page!!.items.single().unread)
    }

    @Test fun `a page that repeats a notice and an old gesture change nothing`() = runTest {
        val gateway = Gateway { _, _, _ -> page(notice(1), next = "n1") }
        val flow = flow(gateway)
        flow.open(a, true, fence.epoch)
        val old = flow.generation
        flow.more(fence.epoch, old)
        assertEquals(EnterpriseAccessError.UNAVAILABLE, flow.state.value.error)
        assertEquals(1, flow.state.value.page!!.items.size)
        flow.refresh(false, fence.epoch, old)
        flow.markRead(id(1), fence.epoch, old)
        assertEquals(2, gateway.asked.size)
        assertTrue(gateway.marked.isEmpty())
    }

    @Test fun `a delayed badge cannot follow another membership or a background event`() = runTest {
        val delay = CompletableDeferred<Unit>()
        val gateway = Gateway { _, _, _ -> page(notice(1)) }
        gateway.counting = { context ->
            if (context == a) delay.await()
            EnterpriseAccessResult.Ok(UnreadNotices(if (context == a) 23 else 4, false))
        }
        val flow = CompanyNoticeFlow(gateway, fence, countEnabled = true)
        launch { flow.badge(a, fence.epoch) }
        runCurrent()
        flow.badge(b, fence.epoch)
        delay.complete(Unit)
        runCurrent()
        assertTrue(gateway.asked.isEmpty())
        assertEquals("4", flow.state.value.unread?.label)
        assertEquals(b.membershipId, flow.state.value.context?.membershipId)
        fence.markBackground()
        flow.invalidateIfStale()
        assertNull(flow.state.value.unread)
        gateway.counting = { EnterpriseAccessResult.Err(EnterpriseAccessError.SIGN_IN_REQUIRED) }
        flow.badge(a, fence.epoch)
        assertNull(flow.state.value.unread)
    }

    @Test fun `the count follows confirmed reads without optimistic subtraction`() = runTest {
        val gateway = Gateway { _, _, _ -> page(notice(1)) }
        var queries = 0
        gateway.counting = {
            queries++
            EnterpriseAccessResult.Ok(UnreadNotices(if (queries == 1) 99 else 12, queries == 1))
        }
        val flow = CompanyNoticeFlow(gateway, fence, countEnabled = true)
        flow.open(a, true, fence.epoch)
        assertEquals("99+", flow.state.value.unread?.label)
        flow.markRead(id(1), fence.epoch, flow.generation)
        assertEquals(1, queries)
        gateway.mark = { EnterpriseAccessResult.Ok(notice(1, true)) }
        flow.markRead(id(1), fence.epoch, flow.generation)
        assertEquals("12", flow.state.value.unread?.label)
    }

    @Test fun `returned notices require the exact private row and a second author check`() = runTest {
        val kind = Decision.Record.TRIP
        val gateway = Gateway { _, _, _ ->
            page(CompanyNotice(id(4), Decision(kind, false), created, null), CompanyNotice(id(5), Decision(kind, true), created, null))
        }
        val row = ReturnedRecord(id(12), created, "Test reason")
        val asks = mutableListOf<String?>()
        gateway.returned = { type, _, notice ->
            asks += notice
            EnterpriseAccessResult.Ok(ReturnedPage(type, listOf(row), null))
        }
        var denied = false
        val reader = ReturnedReviewReader { context, type, target ->
            assertEquals(a, context)
            assertEquals(kind, type)
            assertSame(row, target)
            if (denied) EnterpriseAccessResult.Err(EnterpriseAccessError.ACCESS_DENIED)
            else EnterpriseAccessResult.Ok(ReturnedReview(row, 7))
        }
        val flow = CompanyNoticeFlow(gateway, fence, reader = reader)
        flow.open(a, true, fence.epoch)
        flow.returns(kind, id(5), false, fence.epoch, flow.generation)
        flow.returns(Decision.Record.EXPENSE, id(4), false, fence.epoch, flow.generation)
        assertTrue(asks.isEmpty())
        flow.returns(kind, id(4), false, fence.epoch, flow.generation)
        assertEquals(listOf(id(4)), asks)
        assertEquals(7L, flow.state.value.review?.revision)
        denied = true
        flow.review(row.id, fence.epoch, flow.generation)
        assertNull(flow.state.value.review)
        assertNull(flow.state.value.returned)
        assertNull(flow.state.value.page)
    }

    @Test fun `a late returned list cannot move to a second company`() = runTest {
        val gateway = Gateway { _, _, _ -> page(notice(1)) }
        val pending = CompletableDeferred<Unit>()
        gateway.returned = { type, _, _ ->
            pending.await()
            EnterpriseAccessResult.Ok(ReturnedPage(type, listOf(ReturnedRecord(id(8), created, "Synthetic")), null))
        }
        val flow = CompanyNoticeFlow(gateway, fence, reader = ReturnedReviewReader { _, _, _ -> error("no detail") })
        flow.open(a, true, fence.epoch)
        launch { flow.returns(Decision.Record.EXPENSE, null, false, fence.epoch, flow.generation) }
        runCurrent()
        flow.open(b, true, fence.epoch)
        pending.complete(Unit)
        runCurrent()
        assertNull(flow.state.value.returned)
        assertEquals(b, flow.state.value.context)
    }

    @Test fun `the three review readers expose only the current returned revision`() = runTest {
        val row = ReturnedRecord(id(8), created, "Synthetic reason")
        val fuel = FuelingRevisionValues(FuelProduct.ETHANOL, 15000L, 4350L, FillLevel.FULL)
        val amounts = ExpenseReviewValues("TOLL", "COMPANY", 4200L, 3800L)
        var changed = false
        val reader = ReturnedReviews(
            fuelings = { context, record ->
                assertEquals(a, context)
                EnterpriseAccessResult.Ok(FuelingAuthorReview(record, ReviewState.RETURNED, 2, 3, row.reason,
                    if (changed) created.plusSeconds(60) else created, fuel))
            },
            expenses = object : ExpenseAuthorReviewGateway {
                override suspend fun read(context: EnterpriseContextSummary, expenseId: String): EnterpriseAccessResult<ExpenseAuthorReview> {
                    assertEquals(a, context)
                    return EnterpriseAccessResult.Ok(ExpenseAuthorReview(expenseId, id(10), 3, 2,
                        ReviewState.RETURNED, amounts, if (changed) "Changed" else row.reason, recordedAt = created))
                }
                override suspend fun resubmit(context: EnterpriseContextSummary, request: ExpenseCorrection) = error("write")
            },
            trips = { context, record ->
                assertEquals(a, context)
                EnterpriseAccessResult.Ok(TripAuthorReview(record, if (changed) TripReviewState.REJECTED else TripReviewState.RETURNED,
                    2, 3, row.reason, created))
            },
        )
        for (kind in Decision.Record.entries) {
            val review = (reader.read(a, kind, row) as EnterpriseAccessResult.Ok).value
            assertSame(row, review.record)
            assertEquals(2L, review.revision)
            assertEquals(fuel.takeIf { kind == Decision.Record.FUELING }, review.fueling)
            assertEquals(amounts.takeIf { kind == Decision.Record.EXPENSE }, review.expense)
            assertFalse(review.toString().contains(row.reason))
        }
        // The reviewer sent the same expense back a second time with the same reason.
        val earlierReturn = ReturnedRecord(row.id, created.minusSeconds(60), row.reason)
        assertEquals(EnterpriseAccessResult.Err(EnterpriseAccessError.STALE),
            reader.read(a, Decision.Record.EXPENSE, earlierReturn))
        changed = true
        for (kind in Decision.Record.entries) assertEquals(EnterpriseAccessError.STALE,
            (reader.read(a, kind, row) as EnterpriseAccessResult.Err).error)
    }

    @Test fun `the current kind may continue in record order only and never reuse a cursor`() {
        val kind = Decision.Record.EXPENSE
        val x = ReturnedRecord(id(8), created, "Synthetic")
        val y = ReturnedRecord(id(9), created.plusSeconds(10), "Another")
        val first = ReturnedPage(kind, listOf(x), "n1")
        assertEquals(listOf(x, y), first.followedBy(ReturnedPage(kind, listOf(y), null)).items)
        for (bad in listOf(ReturnedPage(kind, listOf(x), null), ReturnedPage(kind, listOf(y), "n1"),
            ReturnedPage(Decision.Record.TRIP, listOf(y), null))) {
            assertThrows(IllegalArgumentException::class.java) { first.followedBy(bad) }
        }
        assertThrows(IllegalArgumentException::class.java) { ReturnedPage(kind, listOf(y, x), null) }
    }
}
