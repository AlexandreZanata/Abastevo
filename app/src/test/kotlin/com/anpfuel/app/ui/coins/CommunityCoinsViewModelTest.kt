package com.anpfuel.app.ui.coins

import com.anpfuel.application.usecase.coins.CoinsAccount
import com.anpfuel.domain.coins.CoinsFailure
import com.anpfuel.domain.coins.CoinsMembership
import com.anpfuel.domain.coins.CoinsProgram
import com.anpfuel.domain.coins.CommunityTab
import com.anpfuel.domain.coins.EarningRoom
import com.anpfuel.domain.community.FeedCity
import com.anpfuel.domain.valueobject.BrazilianState
import io.mockk.coVerify
import io.mockk.verify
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
import org.junit.jupiter.api.Assertions.assertNotNull
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

@OptIn(ExperimentalCoroutinesApi::class)
class CommunityCoinsViewModelTest {
    private val dispatcher = StandardTestDispatcher()
    private val phone = CoinsFixture()

    @BeforeEach fun setup() = Dispatchers.setMain(dispatcher)
    @AfterEach fun cleanup() = Dispatchers.resetMain()

    private fun model(account: CoinsAccount = phone.account()) =
        CommunityCoinsViewModel(account, phone.missions, phone.feed, phone.sessions, phone.location).also { it.now = { phone.now } }

    private val CommunityCoinsViewModel.withCoins get() = state.value.tab as CommunityTab.WithCoins

    @Test fun `without the program the tab is today's one and no position is read`() = runTest(dispatcher) {
        phone.allowLocation()
        val situations = listOf<(CoinsFixture) -> Unit>(
            { it.server.failure = CoinsFailure.OFF },
            { it.server.enabled = false },
            { it.server.failure = CoinsFailure.OFFLINE },
            { it.server.failure = CoinsFailure.UNAVAILABLE },
        )
        situations.forEach { situation ->
            listOf("a", null).forEach { account ->
                phone.server.failure = null
                phone.server.enabled = true
                phone.accountId = account
                situation(phone)
                val vm = model()
                assertEquals(CommunityTab.Today, vm.state.value.tab)
                vm.setForeground(true)
                assertEquals(CommunityTab.Today, vm.state.value.tab)
                runCurrent()
                assertEquals(CommunityTab.Today, vm.state.value.tab)
                assertFalse(vm.state.value.missionsLoading)
                vm.setForeground(false)
            }
        }
        coVerify(exactly = 0) { phone.location.getCurrentLocation(any()) }
    }

    @Test fun `a member sees balance, nearest mission, room, place and guardian row`() = runTest(dispatcher) {
        phone.allowLocation()
        val vm = model()
        vm.setForeground(true)
        runCurrent()
        val tab = vm.withCoins
        assertEquals(65, (tab.program as CoinsProgram.Joined).balance)
        assertEquals("Posto Avenida", tab.board.hero?.stationName)
        assertTrue(tab.board.heroIsNearest)
        assertEquals(3, tab.board.rows.size)
        assertEquals(EarningRoom.Open(2), tab.room)
        assertEquals(4, tab.standing?.inCity?.place)
        assertEquals("Posto Central", tab.guardian?.stationName)
        assertFalse(vm.state.value.missionsLoading)
    }

    @Test fun `without a permission the city's missions show and nothing is asked`() = runTest(dispatcher) {
        val vm = model()
        vm.setForeground(true)
        runCurrent()
        assertFalse(vm.withCoins.board.heroIsNearest)
        assertNull(vm.withCoins.board.hero?.distanceMeters)
        coVerify(exactly = 0) { phone.location.getCurrentLocation(any()) }
        verify(atLeast = 1) { phone.location.hasLocationPermission() }
    }

    @Test fun `someone who did not join sees the missions and an invitation`() = runTest(dispatcher) {
        phone.server.membership = CoinsMembership(joined = false)
        phone.server.balance = 0
        phone.server.pendingCoins = 0
        val vm = model()
        vm.setForeground(true)
        runCurrent()
        assertFalse(vm.withCoins.program.hasWallet)
        assertNotNull(vm.withCoins.board.hero)
        assertNull(vm.withCoins.room)
        phone.accountId = null
        vm.refresh()
        runCurrent()
        assertEquals(CoinsProgram.NotJoined(signedIn = false), vm.withCoins.program)
        assertNull(vm.withCoins.standing)
    }

    @Test fun `no station left brings the usual invitation back`() = runTest(dispatcher) {
        phone.server.missions = emptyList()
        val vm = model()
        vm.setForeground(true)
        runCurrent()
        assertNull(vm.withCoins.board.hero)
        assertFalse(vm.state.value.missionsLoading)
    }

    @Test fun `a lost connection keeps what was on the screen and the program going off clears it`() = runTest(dispatcher) {
        phone.allowLocation()
        val vm = model()
        vm.setForeground(true)
        runCurrent()
        phone.server.failure = CoinsFailure.OFFLINE
        vm.refresh()
        runCurrent()
        assertEquals("Posto Avenida", vm.withCoins.board.hero?.stationName)
        assertEquals(65, (vm.withCoins.program as CoinsProgram.Joined).balance)
        assertNull(vm.withCoins.room, "old limits promise nothing")
        phone.server.failure = CoinsFailure.OFF
        vm.refresh()
        runCurrent()
        assertEquals(CommunityTab.Today, vm.state.value.tab)
    }

    @Test fun `the first frame of a new visit already has the balance`() = runTest(dispatcher) {
        val account = phone.account()
        model(account).also { it.setForeground(true); runCurrent(); it.setForeground(false) }
        val vm = model(account)
        vm.setForeground(true)
        assertEquals(65, (vm.withCoins.program as CoinsProgram.Joined).balance)
        assertTrue(vm.state.value.missionsLoading)
    }

    @Test fun `a station sent a moment ago is no mission and another account sees no old place`() = runTest(dispatcher) {
        phone.allowLocation()
        val vm = model()
        vm.setForeground(true)
        runCurrent()
        phone.missions.markSent(vm.withCoins.board.hero!!.stationId)
        vm.refresh()
        assertEquals("Posto do Trevo", vm.withCoins.board.hero?.stationName)
        runCurrent()
        phone.accountId = "b"
        vm.refresh()
        assertNull((vm.state.value.tab as? CommunityTab.WithCoins)?.standing)
    }

    @Test fun `another city replaces missions without distance`() = runTest(dispatcher) {
        val vm = model()
        vm.setForeground(true)
        runCurrent()
        phone.city = FeedCity("5103403", BrazilianState.MATO_GROSSO, "Cuiaba")
        phone.server.missions = phone.server.missions.takeLast(1)
        vm.refresh()
        runCurrent()
        assertEquals("Posto São Jorge", vm.withCoins.board.hero?.stationName)
        assertTrue(vm.withCoins.board.rows.isEmpty())
    }
}
