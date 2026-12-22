package com.anpfuel.application.enterprise

import com.anpfuel.application.enterprise.notice.CompanyNoticeFlow
import com.anpfuel.application.enterprise.notice.CompanyNoticeGateway
import com.anpfuel.domain.enterprise.EnterprisePartition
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
}
