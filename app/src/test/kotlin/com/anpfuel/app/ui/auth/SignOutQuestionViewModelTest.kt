package com.anpfuel.app.ui.auth

import com.anpfuel.application.enterprise.queue.EnterpriseDeviceWork
import com.anpfuel.application.enterprise.queue.EnterpriseDeviceWorkGateway
import com.anpfuel.application.enterprise.queue.EnterprisePartitionWork
import com.anpfuel.application.port.NetworkConnectivityGateway
import com.anpfuel.application.portable.AuthApiResult
import com.anpfuel.application.portable.AuthFlow
import com.anpfuel.data.repository.OwnerLocalErasure
import com.anpfuel.domain.enterprise.EnterprisePartition
import com.anpfuel.domain.portable.PortableAuth
import io.mockk.every
import io.mockk.mockk
import io.mockk.verify
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

/** B-BR-EMP-783, 784 (BUC-EMP-403): unsent company work is asked about while the session can still send it. */
@OptIn(ExperimentalCoroutinesApi::class)
class SignOutQuestionViewModelTest {
    private val dispatcher = StandardTestDispatcher()
    private val auth = mockk<AuthFlow>()
    private val erasure = mockk<OwnerLocalErasure>(relaxed = true)
    private val online = MutableStateFlow(true)
    private val device = Device()

    private class Device : EnterpriseDeviceWorkGateway {
        var work = EnterpriseDeviceWork.NONE
        var fail = false
        var sends = 0
        var reads = 0
        var onSend: suspend () -> Unit = {}
        override suspend fun read(): EnterpriseDeviceWork { reads++; if (fail) error("synthetic"); return work }
        override suspend fun send() { sends++; onSend() }
    }

    private fun work(records: Int = 0, photos: Int = 0, trip: Boolean = false, unchecked: Boolean = false) = EnterpriseDeviceWork(
        listOf(EnterprisePartitionWork(EnterprisePartition.of("10000000-0000-4000-8000-000000000001", "https://example.invalid",
            "10000000-0000-4000-8000-000000000002"), records, photos, 1_000L * (records + photos), trip)), unchecked)

    @BeforeEach fun setup() {
        Dispatchers.setMain(dispatcher)
        every { auth.rehydrate() } returns AuthFlow.AuthState.Active(PortableAuth.Session("family-1", "account-1", "access-1", "refresh-1", 1_000_900L, 4_259_200L))
        every { auth.currentKey() } returns null
        every { auth.profile() } returns AuthApiResult.Err(PortableAuth.UNAVAILABLE)
        every { auth.logout("account-1") } returns AuthApiResult.Ok(Unit)
    }
    @AfterEach fun cleanup() = Dispatchers.resetMain()

    private fun TestScope.model(): AuthViewModel {
        val vm = AuthViewModel(auth, erasure, null, null, device, object : NetworkConnectivityGateway {
            override fun observeIsConnected() = online
        }).also { it.ioDispatcher = dispatcher }
        advanceUntilIdle()
        return vm
    }
    private fun assertStayed(vm: AuthViewModel) {
        assertEquals(AuthStep.AUTHENTICATED, vm.uiState.value.step)
        verify(exactly = 0) { auth.logout(any()) }
    }
    private fun assertLeft(vm: AuthViewModel) {
        assertNull(vm.signOutQuestion.value)
        assertEquals(AuthStep.ENTRY, vm.uiState.value.step)
        verify(exactly = 1) { auth.logout("account-1") }
    }

    @Test fun `without company work the account leaves at once and a double tap leaves once`() = runTest(dispatcher) {
        val vm = model()
        vm.onLogout(); vm.onLogout(); advanceUntilIdle()
        assertEquals(1, device.reads)
        assertLeft(vm)
    }

    @Test fun `unsent work shows its count and size and nothing leaves before an answer`() = runTest(dispatcher) {
        device.work = work(records = 2, photos = 1)
        val vm = model()
        vm.onLogout(); advanceUntilIdle()
        val question = vm.signOutQuestion.value!!
        assertEquals(SignOutQuestion.Stage.WORK, question.stage)
        assertEquals(Triple(2, 1, 3_000L), Triple(question.records, question.photos, question.bytes))
        assertTrue(question.canSend)
        assertStayed(vm)
        // A return to the screen refreshes the account and keeps the question.
        vm.refreshAccount(); advanceUntilIdle()
        assertEquals(question, vm.signOutQuestion.value)
        vm.onLogout(); advanceUntilIdle()
        assertEquals(1, device.reads)
        vm.onSignOutCancel(); advanceUntilIdle()
        assertNull(vm.signOutQuestion.value)
        assertStayed(vm)
        assertEquals(0, device.sends)
    }

    @Test fun pendingWorkCannotSendOrSignOutAsAReplacementOwner() = runTest(dispatcher) {
        device.work = work(records = 1)
        val vm = model()
        vm.onLogout()
        advanceUntilIdle()
        val second = PortableAuth.Session("family-2", "account-2", "access-2", "refresh-2", 1_000_900L, 4_259_200L)
        every { auth.rehydrate() } returns AuthFlow.AuthState.Active(second)
        vm.onSignOutSend()
        advanceUntilIdle()
        assertEquals(0, device.sends)
        assertStayed(vm)
        assertNull(vm.signOutQuestion.value)
        assertEquals(second.accountId, vm.uiState.value.accountId)
    }

    @Test fun `keeping the work leaves without sending`() = runTest(dispatcher) {
        device.work = work(records = 1)
        val vm = model()
        vm.onLogout(); advanceUntilIdle()
        vm.onSignOutLeave(); vm.onSignOutLeave(); advanceUntilIdle()
        assertLeft(vm)
        assertEquals(0, device.sends)
    }

    @Test fun `send now leaves only when nothing is left`() = runTest(dispatcher) {
        device.work = work(records = 3)
        val vm = model()
        vm.onLogout(); advanceUntilIdle()
        device.onSend = { device.work = work(records = 1) }
        vm.onSignOutSend(); vm.onSignOutSend(); advanceUntilIdle()
        assertEquals(1, device.sends)
        val left = vm.signOutQuestion.value!!
        assertEquals(1, left.records); assertTrue(left.sendIncomplete); assertFalse(left.sending)
        assertStayed(vm)
        device.onSend = { device.work = work(records = 0) }
        vm.onSignOutSend(); advanceUntilIdle()
        assertLeft(vm)
    }

    @Test fun `a failed send stays in the account and offline cannot send`() = runTest(dispatcher) {
        device.work = work(records = 1)
        val vm = model()
        vm.onLogout(); advanceUntilIdle()
        device.onSend = { error("synthetic") }
        vm.onSignOutSend(); advanceUntilIdle()
        assertTrue(vm.signOutQuestion.value!!.sendIncomplete)
        online.value = false; advanceUntilIdle()
        assertFalse(vm.signOutQuestion.value!!.canSend)
        vm.onSignOutSend(); advanceUntilIdle()
        assertEquals(1, device.sends)
        assertStayed(vm)
    }

    @Test fun `cancelling during a send keeps the person in the account when it ends`() = runTest(dispatcher) {
        device.work = work(records = 1)
        val vm = model()
        vm.onLogout(); advanceUntilIdle()
        val gate = CompletableDeferred<Unit>()
        device.onSend = { gate.await(); device.work = work() }
        vm.onSignOutSend(); advanceUntilIdle()
        assertTrue(vm.signOutQuestion.value!!.sending)
        vm.onSignOutLeave(); advanceUntilIdle()
        assertStayed(vm)
        vm.onSignOutCancel(); gate.complete(Unit); advanceUntilIdle()
        assertNull(vm.signOutQuestion.value)
        assertStayed(vm)
    }

    @Test fun `what could not be checked is announced and never read as nothing`() = runTest(dispatcher) {
        for (failure in listOf(false, true)) {
            device.work = work(unchecked = true); device.fail = failure
            val vm = model()
            vm.onLogout(); advanceUntilIdle()
            val question = vm.signOutQuestion.value!!
            assertTrue(question.unchecked); assertFalse(question.unsent); assertFalse(question.canSend)
            assertStayed(vm)
            vm.onSignOutCancel()
        }
    }

    @Test fun `a running trip comes first and the driver can still leave`() = runTest(dispatcher) {
        device.work = work(records = 1, trip = true)
        val vm = model()
        vm.onLogout(); advanceUntilIdle()
        assertEquals(SignOutQuestion.Stage.TRIP, vm.signOutQuestion.value!!.stage)
        assertFalse(vm.signOutQuestion.value!!.canSend)
        vm.onSignOutLeave(); advanceUntilIdle()
        assertEquals(SignOutQuestion.Stage.WORK, vm.signOutQuestion.value!!.stage)
        assertStayed(vm)
        // The trip was already answered: a send does not ask about it again.
        device.onSend = { device.work = work(trip = true) }
        vm.onSignOutSend(); advanceUntilIdle()
        assertLeft(vm)
    }

    @Test fun `a trip without unsent records leaves after its own warning`() = runTest(dispatcher) {
        device.work = work(trip = true)
        val vm = model()
        vm.onLogout(); advanceUntilIdle()
        vm.onSignOutLeave(); advanceUntilIdle()
        assertLeft(vm)
    }

    @Test fun `a session that ended by itself closes the question`() = runTest(dispatcher) {
        device.work = work(records = 1)
        val vm = model()
        vm.onLogout(); advanceUntilIdle()
        every { auth.rehydrate() } returns AuthFlow.AuthState.LoggedOut
        vm.refreshAccount(); advanceUntilIdle()
        assertNull(vm.signOutQuestion.value)
        assertEquals(AuthStep.ENTRY, vm.uiState.value.step)
    }
}
