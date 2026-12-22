package com.anpfuel.application.enterprise

import com.anpfuel.application.enterprise.expense.OwnReimbursementFlow
import com.anpfuel.application.enterprise.expense.OwnReimbursementGateway
import com.anpfuel.domain.enterprise.EnterprisePartition
import com.anpfuel.domain.enterprise.expense.OwnReimbursement
import com.anpfuel.domain.enterprise.expense.OwnReimbursementPage
import java.math.BigInteger
import java.time.Instant
import java.time.LocalDate
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

/** B-BR-EMP-780, BUC-EMP-401: own balances stay in memory, with their time, and leave with their context. */
@OptIn(ExperimentalCoroutinesApi::class)
class EnterpriseOwnReimbursementFlowTest {
    private fun id(n: Int) = "7e000000-0000-4000-8000-" + n.toString().padStart(12, '0')
    private fun company(n: Int, account: Int = 1) = EnterpriseContextSummary(
        EnterprisePartition.of(id(account), "https://api.example.invalid", id(n)), id(n + 100), "Synthetic company $n", id(n + 200))
    private val a = company(10)
    private val b = company(20)
    private fun page(vararg numbers: Int, next: String? = null) = OwnReimbursementPage(
        numbers.map { OwnReimbursement(id(it), "TOLL", LocalDate.parse("2026-11-15"), 1, 3_250, 2_000) }, 2, BigInteger("3050"), next)

    private class Gateway(var answer: suspend (EnterpriseContextSummary, Boolean, String?) -> EnterpriseAccessResult<OwnReimbursementPage>) : OwnReimbursementGateway {
        val asked = mutableListOf<Triple<String, Boolean, String?>>()
        override suspend fun mine(context: EnterpriseContextSummary, history: Boolean, cursor: String?): EnterpriseAccessResult<OwnReimbursementPage> {
            asked += Triple(context.partition.organizationId, history, cursor)
            return answer(context, history, cursor)
        }
    }
    private val fence = EnterpriseSessionFence()
    private var clock = Instant.parse("2026-11-20T12:00:00Z")
    private fun flow(gateway: Gateway) = OwnReimbursementFlow(gateway, fence) { clock }

    @Test fun `the total and the costs come from the server with the time of the consultation`() = runTest {
        val gateway = Gateway { _, _, cursor -> EnterpriseAccessResult.Ok(if (cursor == null) page(1, 2, next = "n1") else page(3)) }
        val flow = flow(gateway)
        flow.open(a, online = true, renderedEpoch = fence.epoch)
        assertEquals(BigInteger("3050"), flow.state.value.page?.openTotal)
        assertEquals(clock, flow.state.value.checkedAt)
        flow.more(fence.epoch, flow.state.value.generation)
        assertEquals(listOf(id(1), id(2), id(3)), flow.state.value.page!!.items.map { it.expenseId })
        flow.more(fence.epoch, flow.state.value.generation)
        flow.refresh(history = true, fence.epoch, flow.state.value.generation)
        assertTrue(flow.state.value.history)
        val org = a.partition.organizationId
        assertEquals(listOf(Triple(org, false, null), Triple(org, false, "n1"), Triple(org, true, null)), gateway.asked)
        assertFalse(flow.state.value.toString().contains("3050"))
    }

    @Test fun `offline shows nothing and an outage keeps the earlier answer with its own time`() = runTest {
        var up = true
        val gateway = Gateway { _, _, _ -> if (up) EnterpriseAccessResult.Ok(page(1)) else EnterpriseAccessResult.Err(EnterpriseAccessError.UNAVAILABLE) }
        val flow = flow(gateway)
        flow.open(a, online = false, renderedEpoch = fence.epoch)
        assertNull(flow.state.value.page)
        assertNull(flow.state.value.checkedAt)
        assertFalse(flow.state.value.busy)
        assertTrue(gateway.asked.isEmpty())
        flow.refresh(false, fence.epoch, flow.state.value.generation)
        val first = clock
        up = false
        clock = clock.plusSeconds(600)
        flow.refresh(true, fence.epoch, flow.state.value.generation)
        assertEquals(first, flow.state.value.checkedAt)
        assertFalse(flow.state.value.history, "the earlier answer keeps its own filter")
        assertEquals(EnterpriseAccessError.UNAVAILABLE, flow.state.value.error)
        assertEquals(1, flow.state.value.page!!.items.size)
    }

    @Test fun `a denial or a lost session withdraws the balance`() = runTest {
        for (error in listOf(EnterpriseAccessError.ACCESS_DENIED, EnterpriseAccessError.SIGN_IN_REQUIRED, EnterpriseAccessError.STALE)) {
            var denied = false
            val flow = flow(Gateway { _, _, _ -> if (denied) EnterpriseAccessResult.Err(error) else EnterpriseAccessResult.Ok(page(1)) })
            flow.open(a, true, fence.epoch)
            assertNotNull(flow.state.value.page)
            denied = true
            flow.refresh(false, fence.epoch, flow.state.value.generation)
            assertNull(flow.state.value.page)
            assertNull(flow.state.value.checkedAt)
            assertEquals(error, flow.state.value.error)
        }
    }

    @Test fun `a late answer never appears after a change of company, the background or a sign out`() = runTest {
        val leaving = listOf<(OwnReimbursementFlow) -> Unit>({ fence.lock() }, { fence.markBackground() }, { it.withdraw() }, { it.close() })
        for (leave in leaving) {
            val late = CompletableDeferred<EnterpriseAccessResult<OwnReimbursementPage>>()
            val flow = flow(Gateway { _, _, _ -> late.await() })
            val job = launch { flow.open(a, true, fence.epoch) }
            runCurrent()
            assertTrue(flow.state.value.busy)
            leave(flow)
            late.complete(EnterpriseAccessResult.Ok(page(1)))
            job.join()
            assertNull(flow.state.value.page)
            assertNull(flow.state.value.context)
        }
        val late = CompletableDeferred<EnterpriseAccessResult<OwnReimbursementPage>>()
        val flow = flow(Gateway { context, _, _ -> if (context == a) late.await() else EnterpriseAccessResult.Ok(page(9)) })
        val job = launch { flow.open(a, true, fence.epoch) }
        runCurrent()
        flow.open(b, true, fence.epoch)
        late.complete(EnterpriseAccessResult.Ok(page(1)))
        job.join()
        assertEquals(b, flow.state.value.context)
        assertEquals(listOf(id(9)), flow.state.value.page!!.items.map { it.expenseId })
    }

    @Test fun `a page that repeats a cost and an old gesture change nothing`() = runTest {
        val gateway = Gateway { _, _, _ -> EnterpriseAccessResult.Ok(page(1, next = "n1")) }
        val flow = flow(gateway)
        flow.open(a, true, fence.epoch)
        val old = flow.state.value.generation
        flow.more(fence.epoch, old)
        assertEquals(EnterpriseAccessError.UNAVAILABLE, flow.state.value.error)
        assertEquals(1, flow.state.value.page!!.items.size)
        flow.refresh(false, fence.epoch, old)
        assertEquals(2, gateway.asked.size)
    }
}
