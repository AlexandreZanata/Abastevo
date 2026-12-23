package com.anpfuel.app.ui.coins

import com.anpfuel.domain.coins.CoinsFailure
import com.anpfuel.domain.coins.CoinsMembership
import com.anpfuel.domain.coins.CommunityMissionsGateway
import com.anpfuel.domain.coins.NoCoinsYet
import com.anpfuel.domain.coins.SentCoins
import com.anpfuel.domain.coins.SentGoal
import com.anpfuel.domain.community.FeedCity
import com.anpfuel.application.usecase.coins.CommunityMissions
import io.mockk.coVerify
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.awaitCancellation
import kotlinx.coroutines.delay
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.advanceTimeBy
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
class PriceSentViewModelTest {
    private val dispatcher = StandardTestDispatcher()
    private val phone = CoinsFixture().also {
        it.server.visits = emptyList()
        it.server.stationsWithPrice = 5
    }
    private val station = phone.server.missions.first().stationId
    private val city = checkNotNull(phone.city)
    private val sent = PriceSending.Sent(station, "POSTO AVENIDA", locationSent = true, externalCamera = false)

    @BeforeEach fun setup() = Dispatchers.setMain(dispatcher)
    @AfterEach fun cleanup() = Dispatchers.resetMain()

    private fun model(missions: CommunityMissions = phone.missions) =
        PriceSentViewModel(phone.account(), missions, phone.location).also { it.now = { phone.now } }

    @Test fun `a mission sent with its place shows the goal, the coins and the visits`() = runTest(dispatcher) {
        phone.allowLocation()
        val vm = model()
        vm.prepare(station, city, sendStarted = false)
        runCurrent()
        phone.server.stationsWithPrice = 6
        vm.onSending(PriceSending.Queued(retrying = false))
        runCurrent()
        assertTrue(vm.state.value.waiting)
        vm.onSending(sent)
        runCurrent()
        val shown = checkNotNull(vm.state.value.sent)
        assertFalse(vm.state.value.waiting)
        assertTrue(shown.summary.goal is SentGoal.HalfReached)
        assertEquals(SentCoins.Pending(20), shown.summary.coins)
        assertEquals(9, shown.summary.visits?.visits)
        assertEquals("Posto Avenida", shown.stationName)
        assertEquals("Posto do Trevo", shown.summary.next?.stationName)
        assertEquals(SentCoins.Pending(20), phone.missions.lastSent(station)?.coins)
    }

    @Test fun `without the program nothing waits and nothing appears`() = runTest(dispatcher) {
        phone.allowLocation()
        listOf<() -> Unit>(
            { phone.server.failure = CoinsFailure.OFF },
            { phone.server.failure = CoinsFailure.OFFLINE },
            { phone.server.failure = null; phone.server.enabled = false },
        ).forEach { situation ->
            listOf("a", null).forEach { account ->
                situation()
                phone.accountId = account
                val vm = model()
                vm.prepare(station, city, sendStarted = false)
                runCurrent()
                vm.onSending(PriceSending.Queued(retrying = false))
                runCurrent()
                assertEquals(PriceSentUiState(), vm.state.value)
                vm.onSending(sent)
                runCurrent()
                assertEquals(PriceSentUiState(), vm.state.value)
                assertNull(phone.missions.lastSent(station))
            }
        }
    }

    @Test fun `a slow or failed upload gives today's feedback back`() = runTest(dispatcher) {
        val vm = model()
        vm.prepare(station, city, sendStarted = false)
        runCurrent()
        vm.onSending(PriceSending.Queued(retrying = false))
        runCurrent()
        assertTrue(vm.state.value.waiting)
        advanceTimeBy(8_001)
        assertEquals(PriceSentUiState(), vm.state.value)
        vm.onSending(PriceSending.Queued(retrying = true))
        runCurrent()
        assertEquals(PriceSentUiState(), vm.state.value)
        // It still arrives later, while the screen is open.
        vm.onSending(sent)
        runCurrent()
        assertNotNull(vm.state.value.sent)
    }

    @Test fun `no place, no participation and an own camera never promise coins`() = runTest(dispatcher) {
        fun coins(sending: PriceSending.Sent): SentCoins? {
            val vm = model()
            vm.prepare(station, city, sendStarted = false)
            runCurrent()
            vm.onSending(sending)
            runCurrent()
            return vm.state.value.sent?.summary?.coins
        }
        assertEquals(SentCoins.None(NoCoinsYet.NO_LOCATION), coins(sent.copy(locationSent = false)))
        assertEquals(SentCoins.Checking, coins(sent.copy(externalCamera = true)))
        assertEquals(SentCoins.Checking, coins(sent.copy(stationId = "another")))
        phone.server.membership = CoinsMembership(joined = false)
        assertEquals(SentCoins.None(NoCoinsYet.NOT_JOINED), coins(sent))
        phone.accountId = null
        assertEquals(SentCoins.None(NoCoinsYet.NOT_JOINED), coins(sent))
        coVerify(exactly = 0) { phone.location.getCurrentLocation(any()) }
    }

    @Test fun `reads made after the send started prove nothing`() = runTest(dispatcher) {
        val vm = model()
        vm.prepare(station, city, sendStarted = true)
        runCurrent()
        phone.server.stationsWithPrice = 6
        vm.onSending(sent)
        runCurrent()
        val summary = checkNotNull(vm.state.value.sent).summary
        assertTrue(summary.goal is SentGoal.Progress)
        assertEquals(SentCoins.Checking, summary.coins)
        assertNull(summary.mission)
    }

    @Test fun `a goal or a standing that does not answer is left out`() = runTest(dispatcher) {
        val stuck = object : CommunityMissionsGateway by phone.server {
            var after = false
            override suspend fun goal(city: FeedCity) = if (after) awaitCancellation() else phone.server.goal(city)
            override suspend fun standing(owner: String, city: FeedCity) = run { delay(60_000); phone.server.standing(owner, city) }
        }
        val vm = model(CommunityMissions(stuck, phone.sessions, { phone.now }))
        vm.prepare(station, city, sendStarted = false)
        runCurrent()
        stuck.after = true
        vm.onSending(sent)
        advanceTimeBy(4_100)
        val summary = checkNotNull(vm.state.value.sent).summary
        assertNull(summary.goal)
        assertNull(summary.visits)
        assertEquals(SentCoins.Pending(20), summary.coins)
    }

    @Test fun `an unknown city leaves the goal out and another photo closes the celebration`() = runTest(dispatcher) {
        phone.allowLocation()
        val vm = model()
        vm.prepare(station, null, sendStarted = false)
        vm.onSending(sent)
        runCurrent()
        assertNull(checkNotNull(vm.state.value.sent).summary.goal)
        vm.onSending(PriceSending.Other)
        assertEquals(PriceSentUiState(), vm.state.value)
    }
}
