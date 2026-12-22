package com.anpfuel.app.ui.enterprise

import com.anpfuel.application.enterprise.queue.EnterpriseDeviceWork
import com.anpfuel.application.enterprise.queue.EnterpriseDeviceWorkGateway
import com.anpfuel.application.enterprise.queue.EnterprisePartitionWork
import kotlinx.coroutines.CompletableDeferred
import androidx.lifecycle.ViewModelStore
import com.anpfuel.application.enterprise.*
import com.anpfuel.application.port.NetworkConnectivityGateway
import com.anpfuel.domain.enterprise.EnterprisePartition
import io.mockk.*
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.test.*
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

@OptIn(ExperimentalCoroutinesApi::class)
class EnterpriseContextViewModelTest {
    private val dispatcher = StandardTestDispatcher()
    private val holder = ViewModelStore()
    private val flow = mockk<EnterpriseContextFlow>(relaxed = true)
    private val online = MutableStateFlow(false)
    private val fence = EnterpriseSessionFence()

    @BeforeEach fun setup() {
        Dispatchers.setMain(dispatcher)
        every { flow.state } returns MutableStateFlow(EnterpriseContextState())
    }
    @AfterEach fun cleanup() { holder.clear(); Dispatchers.resetMain() }
    private fun model(work: EnterpriseDeviceWorkGateway? = null) = EnterpriseContextViewModel(flow, object : NetworkConnectivityGateway {
        override fun observeIsConnected() = online
    }, fence, deviceWork = work).also { it.ioDispatcher = dispatcher; holder.put("context", it) }

    // B-BR-EMP-785.
    @Test fun `each company shows its own unsent items and a late count never reaches another account`() = runTest(dispatcher) {
        fun partition(owner: Int, org: Int) = EnterprisePartition.of("10000000-0000-4000-8000-00000000000$owner", "https://example.invalid",
            "20000000-0000-4000-8000-00000000000$org")
        var gate: CompletableDeferred<Unit>? = null
        val vm = model(object : EnterpriseDeviceWorkGateway {
            override suspend fun read(): EnterpriseDeviceWork {
                gate?.await()
                return EnterpriseDeviceWork(listOf(EnterprisePartitionWork(partition(1, 1), 2, 1, 30), EnterprisePartitionWork(partition(1, 2), 0, 0, 0)),
                    unchecked = true)
            }
            override suspend fun send() = error("a count sends nothing")
        })
        advanceUntilIdle()
        assertEquals(WaitingWork(), vm.waiting.value)
        vm.readWaiting(); advanceUntilIdle()
        assertEquals(WaitingWork(mapOf(partition(1, 1) to 3), unchecked = true), vm.waiting.value)
        assertNull(vm.waiting.value.items[partition(2, 1)], "the same company of another account")
        gate = CompletableDeferred()
        val rendered = fence.epoch
        vm.readWaiting(rendered); advanceUntilIdle()
        fence.lock(); advanceUntilIdle()
        assertEquals(WaitingWork(), vm.waiting.value, "the change clears what was shown")
        gate.complete(Unit); advanceUntilIdle()
        assertEquals(WaitingWork(), vm.waiting.value)
        gate = null
        vm.readWaiting(rendered); advanceUntilIdle()
        assertEquals(WaitingWork(), vm.waiting.value, "a gesture from the old screen reads nothing")
    }

    @Test fun `offline source actions are refused and connectivity loss withdraws authority`() = runTest(dispatcher) {
        val vm = model(); advanceUntilIdle()
        vm.refresh(); vm.loadMore(); advanceUntilIdle()
        coVerify(exactly = 0) { flow.refresh() }
        coVerify(exactly = 0) { flow.loadMore() }
        verify(atLeast = 1) { flow.unconfirm() }
        online.value = true; advanceUntilIdle()
        coVerify(exactly = 1) { flow.refresh() }
        online.value = false; advanceUntilIdle()
        assertFalse(vm.connected.value)
        verify(atLeast = 2) { flow.unconfirm() }
    }

    @Test fun `a queued or already stale screen action cannot adopt a new session`() = runTest(dispatcher) {
        online.value = true
        val vm = model(); advanceUntilIdle()
        clearMocks(flow, answers = false)
        val renderedEpoch = fence.epoch
        vm.refresh(renderedEpoch); vm.loadMore(renderedEpoch)
        val context = EnterpriseContextSummary(EnterprisePartition.of(
            "10000000-0000-4000-8000-000000000001", "https://example.invalid",
            "10000000-0000-4000-8000-000000000002",
        ), "10000000-0000-4000-8000-000000000003", "Synthetic company")
        vm.select(context, renderedEpoch)
        fence.markBackground(); advanceUntilIdle()
        vm.refresh(renderedEpoch); vm.loadMore(renderedEpoch); advanceUntilIdle()
        vm.select(context, renderedEpoch); advanceUntilIdle()
        coVerify(exactly = 0) { flow.refresh() }
        coVerify(exactly = 0) { flow.loadMore() }
        coVerify(exactly = 0) { flow.select(any()) }
        verify(atLeast = 1) { flow.invalidateIfStale() }
    }

    @Test fun `leaving the owning view model closes its private context synchronously`() = runTest(dispatcher) {
        model(); advanceUntilIdle()
        holder.clear()
        verify(exactly = 1) { flow.close() }
    }

    @Test fun `explicit empty recovery is forwarded only from a current rendered attempt`() = runTest(dispatcher) {
        online.value = true
        val vm = model(); advanceUntilIdle()
        clearMocks(flow, answers = false)
        val context = EnterpriseContextSummary(EnterprisePartition.of(
            "10000000-0000-4000-8000-000000000001", "https://example.invalid",
            "10000000-0000-4000-8000-000000000002",
        ), "10000000-0000-4000-8000-000000000003", "Synthetic company")
        val rendered = fence.epoch
        vm.select(context, rendered, acknowledgeErasedWork = true)
        fence.markBackground(); advanceUntilIdle()
        vm.select(context, rendered, acknowledgeErasedWork = true); advanceUntilIdle()
        coVerify(exactly = 0) { flow.select(any(), true) }
        vm.select(context, fence.epoch, acknowledgeErasedWork = true); advanceUntilIdle()
        coVerify(exactly = 1) { flow.select(context, true) }
    }
}
