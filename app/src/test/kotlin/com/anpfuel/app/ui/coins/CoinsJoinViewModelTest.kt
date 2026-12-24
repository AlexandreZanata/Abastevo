package com.anpfuel.app.ui.coins

import androidx.lifecycle.SavedStateHandle
import com.anpfuel.domain.coins.CoinsFailure
import com.anpfuel.domain.coins.CoinsMembership
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

@OptIn(ExperimentalCoroutinesApi::class)
class CoinsJoinViewModelTest {
    private val dispatcher = StandardTestDispatcher()
    private val phone = CoinsFixture().apply { server.membership = CoinsMembership(joined = false) }

    @BeforeEach fun setup() = Dispatchers.setMain(dispatcher)
    @AfterEach fun cleanup() = Dispatchers.resetMain()

    private fun model(saved: SavedStateHandle = SavedStateHandle()) = CoinsJoinViewModel(phone.account(), phone.location, saved)
    private val CoinsJoinViewModel.step get() = state.value.step

    @Test fun `sign-in, then location, then joining`() = runTest(dispatcher) {
        phone.accountId = null
        val vm = model()
        vm.participate()
        assertEquals(CoinsJoinStep.SIGN_IN, vm.step)
        vm.onSignInOpened()
        assertEquals(CoinsJoinStep.READING, vm.step)
        phone.accountId = "a"
        vm.onResumed()
        runCurrent()
        assertEquals(CoinsJoinStep.LOCATION, vm.step)
        assertFalse(phone.server.membership.joined, "nothing is accepted before the last answer")
        // The answer does not matter: a refused permission still joins.
        vm.onLocationAnswered()
        runCurrent()
        assertEquals(CoinsJoinStep.JOINED, vm.step)
        assertTrue(phone.server.membership.joined)
    }

    @Test fun `coming back without signing in joins nobody`() = runTest(dispatcher) {
        phone.accountId = null
        val vm = model()
        vm.participate()
        vm.onSignInOpened()
        vm.onResumed()
        runCurrent()
        assertEquals(CoinsJoinUiState(), vm.state.value)
        phone.accountId = "a"
        vm.onResumed()
        runCurrent()
        assertEquals(CoinsJoinUiState(), vm.state.value, "a later sign-in elsewhere is no consent")
    }

    @Test fun `the wait for sign-in survives the process`() = runTest(dispatcher) {
        val saved = SavedStateHandle()
        phone.accountId = null
        model(saved).run { participate(); onSignInOpened() }
        phone.accountId = "a"
        phone.allowLocation()
        val vm = model(saved)
        vm.onResumed()
        runCurrent()
        assertEquals(CoinsJoinStep.JOINED, vm.step)
    }

    @Test fun `with the permission nothing is asked and a member goes straight to the wallet`() = runTest(dispatcher) {
        phone.allowLocation()
        model().run { participate(); runCurrent(); assertEquals(CoinsJoinStep.JOINED, step) }
        phone.server.membership = CoinsMembership(joined = true)
        phone.accountId = null
        val vm = model()
        vm.participate()
        vm.onSignInOpened()
        phone.accountId = "a"
        vm.onResumed()
        runCurrent()
        assertEquals(CoinsJoinStep.JOINED, vm.step)
    }

    @Test fun `a session that ended goes to sign-in and never in a circle`() = runTest(dispatcher) {
        phone.server.failure = CoinsFailure.SESSION_REQUIRED
        val vm = model()
        vm.participate()
        runCurrent()
        assertEquals(CoinsJoinStep.SIGN_IN, vm.step)
        vm.onSignInOpened()
        vm.onResumed()
        runCurrent()
        assertEquals(CoinsJoinUiState(error = CoinsFailure.SESSION_REQUIRED), vm.state.value)
    }

    @Test fun `the permission is not asked for a joining that cannot work`() = runTest(dispatcher) {
        listOf(CoinsFailure.OFFLINE, CoinsFailure.UNAVAILABLE, CoinsFailure.OFF).forEach { failure ->
            phone.server.failure = failure
            val vm = model()
            vm.participate()
            runCurrent()
            assertEquals(CoinsJoinUiState(error = failure), vm.state.value)
        }
    }

    @Test fun `refusals stay on the screen and can be tried again`() = runTest(dispatcher) {
        phone.allowLocation()
        assertTrue(phone.server.join("other", "phone", "coins-terms-v1") is com.anpfuel.domain.coins.CoinsResult.Ok)
        phone.server.membership = CoinsMembership(joined = false)
        val vm = model()
        vm.participate()
        runCurrent()
        assertEquals(CoinsJoinUiState(error = CoinsFailure.DEVICE_IN_USE), vm.state.value)
        phone.server.failure = CoinsFailure.OFFLINE
        vm.participate()
        runCurrent()
        assertEquals(CoinsJoinUiState(error = CoinsFailure.OFFLINE), vm.state.value)
        phone.server.failure = null
        phone.server.enabled = false
        vm.participate()
        runCurrent()
        assertEquals(CoinsJoinUiState(error = CoinsFailure.OFF), vm.state.value)
    }
}
