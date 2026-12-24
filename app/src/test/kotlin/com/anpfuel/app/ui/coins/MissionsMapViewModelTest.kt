package com.anpfuel.app.ui.coins

import androidx.lifecycle.SavedStateHandle
import com.anpfuel.domain.coins.CoinVisitState
import com.anpfuel.domain.coins.CoinsFailure
import com.anpfuel.domain.coins.CoinsMembership
import com.anpfuel.domain.coins.CoinsProgram
import com.anpfuel.domain.coins.NoCoinsYet
import com.anpfuel.domain.coins.SentCoins
import com.anpfuel.domain.coins.SentStation
import io.mockk.coVerify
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
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

@OptIn(ExperimentalCoroutinesApi::class)
class MissionsMapViewModelTest {
    private val dispatcher = StandardTestDispatcher()
    private val phone = CoinsFixture()
    private val all = phone.server.missions

    @BeforeEach fun setup() = Dispatchers.setMain(dispatcher)
    @AfterEach fun cleanup() = Dispatchers.resetMain()

    private fun saved(station: String? = null) = SavedStateHandle(if (station == null) emptyMap() else mapOf("stationId" to station))
    private fun model(saved: SavedStateHandle = saved()) =
        MissionsMapViewModel(phone.account(), phone.missions, phone.feed, phone.location, saved).also { it.now = { phone.now } }

    @Test fun `the nearest mission is selected and the others follow`() = runTest(dispatcher) {
        phone.allowLocation()
        val vm = model()
        assertTrue(vm.state.value.loading)
        runCurrent()
        val state = vm.state.value
        assertEquals("Posto Avenida", state.selected?.stationName)
        assertEquals(state.selected, state.focus)
        assertEquals(3, state.next.size)
        assertFalse(state.loading)
        assertFalse(state.closed)
        assertEquals(3, state.day?.limit)
    }

    @Test fun `a row opens on its mission and a choice survives a new process`() = runTest(dispatcher) {
        val saved = saved(all[2].stationId)
        val vm = model(saved)
        runCurrent()
        assertEquals("Posto Industrial", vm.state.value.selected?.stationName)
        vm.select(all[1].stationId)
        assertEquals("Posto do Trevo", vm.state.value.selected?.stationName)
        vm.select("a pin that is not a mission")
        assertEquals("Posto do Trevo", vm.state.value.selected?.stationName)
        val again = model(saved)
        runCurrent()
        assertEquals("Posto do Trevo", again.state.value.selected?.stationName)
    }

    @Test fun `without a permission the city's missions come without a distance`() = runTest(dispatcher) {
        val vm = model()
        runCurrent()
        assertNull(vm.state.value.selected?.distanceMeters)
        coVerify(exactly = 0) { phone.location.getCurrentLocation(any()) }
    }

    @Test fun `after a price the sent station keeps the focus and the next mission waits below`() = runTest(dispatcher) {
        phone.missions.markSent(SentStation(all[0].stationId, SentCoins.Pending(20), all[0]))
        val vm = model(saved(all[0].stationId))
        runCurrent()
        val state = vm.state.value
        assertEquals(SentCoins.Pending(20), state.sent?.coins)
        assertEquals("Posto Avenida", state.focus?.stationName)
        assertEquals("Posto do Trevo", state.selected?.stationName)
        assertFalse(state.board.all.any { it.stationId == all[0].stationId })
        // Choosing the next one leaves the celebration.
        vm.select(all[1].stationId)
        assertNull(vm.state.value.sent)
        assertEquals("Posto do Trevo", vm.state.value.focus?.stationName)
    }

    @Test fun `someone who did not join sees the missions without a day card`() = runTest(dispatcher) {
        phone.server.membership = CoinsMembership(joined = false)
        val vm = model()
        runCurrent()
        assertTrue(vm.state.value.program is CoinsProgram.NotJoined)
        assertNull(vm.state.value.day)
        assertFalse(vm.state.value.closed)
    }

    @Test fun `the screen closes when the program is off and stays when the connection fails`() = runTest(dispatcher) {
        phone.server.failure = CoinsFailure.OFF
        assertTrue(model().also { runCurrent() }.state.value.closed)
        phone.server.failure = CoinsFailure.OFFLINE
        val offline = model()
        runCurrent()
        assertFalse(offline.state.value.closed)
        assertEquals(CoinsFailure.OFFLINE, offline.state.value.failure)
        assertNull(offline.state.value.selected)
        phone.server.failure = null
        offline.load()
        runCurrent()
        assertNull(offline.state.value.failure)
        assertEquals("Posto Avenida", offline.state.value.selected?.stationName)
        phone.server.failure = CoinsFailure.OFFLINE
        offline.load()
        runCurrent()
        assertEquals("Posto Avenida", offline.state.value.selected?.stationName, "the known missions stay")
    }

    @Test fun `coming back shows the balance and the day of now`() = runTest(dispatcher) {
        phone.server.ownStations = setOf(all[3].stationId)
        phone.server.visits = phone.server.visits.mapIndexed { i, visit -> if (i == 0) visit.copy(state = CoinVisitState.OPEN, coins = 0) else visit }
        val vm = model()
        runCurrent()
        assertEquals(2, vm.state.value.day?.stations)
        assertFalse(vm.state.value.board.all.any { it.stationId == all[3].stationId }, "B-BR-COIN-07")
        phone.server.balance = 5
        // B-BR-COIN-09: a visit that was told to earn nothing takes no place of the day.
        phone.missions.markSent(SentStation(phone.server.visits.first().stationId!!, SentCoins.None(NoCoinsYet.NO_LOCATION), null))
        vm.onResumed()
        runCurrent()
        assertEquals(5, (vm.state.value.program as CoinsProgram.Joined).balance)
        assertEquals(1, vm.state.value.day?.stations)
    }

    /** B-BR-COIN-09. */
    @Test fun `a full day leaves the missions and takes the amount`() = runTest(dispatcher) {
        val vm = model()
        runCurrent()
        assertEquals(20, vm.state.value.board.coins)
        phone.server.limits = phone.server.limits.copy(dayVisits = 3)
        vm.onResumed()
        runCurrent()
        assertNull(vm.state.value.board.coins)
        assertEquals("Posto Avenida", vm.state.value.selected?.stationName)
        assertEquals(DayUse(3, 3), vm.state.value.day)
    }

    /** B-BR-COIN-19. */
    @Test fun `a member finds no missions while the program is off`() = runTest(dispatcher) {
        phone.server.enabled = false
        assertTrue(model().also { runCurrent() }.state.value.closed)
    }
}
