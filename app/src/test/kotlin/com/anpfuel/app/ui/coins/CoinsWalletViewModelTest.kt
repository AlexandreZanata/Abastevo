package com.anpfuel.app.ui.coins

import com.anpfuel.app.ui.premium.PremiumStatusCache
import com.anpfuel.domain.coins.CoinVisitState
import com.anpfuel.domain.coins.CoinsFailure
import com.anpfuel.domain.coins.CoinsGateway
import com.anpfuel.domain.coins.CoinsLedgerEntry
import com.anpfuel.domain.coins.CoinsLedgerKind
import com.anpfuel.domain.coins.CoinsLedgerPage
import com.anpfuel.domain.coins.CoinsMembership
import com.anpfuel.domain.coins.CoinsMovement
import com.anpfuel.domain.coins.CoinsRedemption
import com.anpfuel.domain.coins.CoinsResult
import com.anpfuel.domain.coins.NoCoinsYet
import com.anpfuel.domain.coins.SentCoins
import com.anpfuel.domain.coins.SentStation
import io.mockk.every
import io.mockk.mockk
import io.mockk.verify
import java.time.Duration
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
class CoinsWalletViewModelTest {
    private val dispatcher = StandardTestDispatcher()
    private val phone = CoinsFixture()
    private val premium = mockk<PremiumStatusCache> { every { clear() } returns Unit }

    @BeforeEach fun setup() = Dispatchers.setMain(dispatcher)
    @AfterEach fun cleanup() = Dispatchers.resetMain()

    private fun model(gateway: CoinsGateway = phone.server) =
        CoinsWalletViewModel(phone.account(gateway), phone.missions, phone.location, premium).also { it.now = { phone.now } }

    private val CoinsWalletViewModel.wallet get() = state.value.content as CoinsWalletContent.Wallet

    @Test fun `the wallet shows balance, limits, exchange and movements`() = runTest(dispatcher) {
        val vm = model()
        assertEquals(CoinsWalletContent.Loading, vm.state.value.content)
        vm.load()
        runCurrent()
        assertEquals(65, vm.wallet.balance)
        assertEquals(20, vm.wallet.pendingCoins)
        assertEquals(35, vm.wallet.exchange?.missingCoins)
        assertFalse(vm.wallet.canExchange)
        // Both ledger rows belong to visits already listed.
        assertEquals(4, vm.wallet.movements.size)
        assertFalse(vm.state.value.preciseLocation)
        assertNull(vm.wallet.lastKnownAt)
    }

    @Test fun `without an account the screen offers sign-in`() = runTest(dispatcher) {
        phone.accountId = null
        val vm = model()
        vm.load()
        runCurrent()
        assertEquals(CoinsWalletContent.SignedOut, vm.state.value.content)
    }

    @Test fun `someone who never joined is sent to the invitation`() = runTest(dispatcher) {
        phone.server.membership = CoinsMembership(joined = false)
        phone.server.balance = 0
        phone.server.pendingCoins = 0
        val vm = model()
        vm.load()
        runCurrent()
        assertEquals(CoinsWalletContent.Invite(left = false), vm.state.value.content)
    }

    @Test fun `offline shows the last value with its time and spends nothing`() = runTest(dispatcher) {
        phone.server.balance = 120
        val vm = model()
        vm.load()
        runCurrent()
        assertTrue(vm.wallet.canExchange)
        phone.server.failure = CoinsFailure.OFFLINE
        vm.load()
        runCurrent()
        assertEquals(120, vm.wallet.balance)
        assertEquals(phone.now, vm.wallet.lastKnownAt)
        assertEquals(CoinsFailure.OFFLINE, vm.wallet.staleBecause)
        assertFalse(vm.wallet.canExchange)
        vm.exchange()
        runCurrent()
        assertEquals(120, phone.server.balance)
    }

    @Test fun `nothing known and no answer is an error, and off says so`() = runTest(dispatcher) {
        listOf(CoinsFailure.OFFLINE, CoinsFailure.UNAVAILABLE, CoinsFailure.OFF).forEach { failure ->
            phone.server.failure = failure
            val vm = model()
            vm.load()
            runCurrent()
            assertEquals(CoinsWalletContent.Failed(failure), vm.state.value.content)
        }
    }

    @Test fun `an exchange spends once, shows the new balance and drops the old Premium answer`() = runTest(dispatcher) {
        phone.server.balance = 120
        val vm = model()
        vm.load()
        runCurrent()
        vm.exchange()
        vm.exchange()
        runCurrent()
        assertEquals(20, vm.wallet.balance)
        assertEquals(CoinsWalletMessage.Exchanged(phone.now.plus(Duration.ofDays(7))), vm.state.value.message)
        assertFalse(vm.state.value.busy)
        verify(exactly = 1) { premium.clear() }
        vm.onMessageShown()
        assertNull(vm.state.value.message)
    }

    @Test fun `an exchange without an answer repeats the same operation`() = runTest(dispatcher) {
        phone.server.balance = 250
        val operations = mutableListOf<String>()
        val lossy = object : CoinsGateway by phone.server {
            override suspend fun redeem(owner: String, offerId: String, operationId: String): CoinsResult<CoinsRedemption> {
                val answer = phone.server.redeem(owner, offerId, operationId)
                operations += operationId
                return if (operations.size == 1) CoinsResult.Failed(CoinsFailure.OFFLINE) else answer
            }
        }
        val vm = model(lossy)
        vm.load()
        runCurrent()
        vm.exchange()
        runCurrent()
        assertEquals(CoinsWalletMessage.ExchangeUncertain, vm.state.value.message)
        verify(exactly = 1) { premium.clear() }
        vm.exchange()
        runCurrent()
        assertEquals(1, operations.toSet().size)
        assertEquals(150, phone.server.balance)
    }

    @Test fun `leaving keeps a wallet with coins and closes an empty one`() = runTest(dispatcher) {
        val vm = model()
        vm.load()
        runCurrent()
        vm.leave()
        runCurrent()
        assertFalse(vm.wallet.joined)
        assertEquals(65, vm.wallet.balance)
        phone.server.balance = 0
        phone.server.pendingCoins = 0
        vm.load()
        runCurrent()
        assertEquals(CoinsWalletContent.Invite(left = true), vm.state.value.content)
    }

    @Test fun `the guardian switch follows the server and a failure is told`() = runTest(dispatcher) {
        val vm = model()
        vm.load()
        runCurrent()
        vm.showGuardian(true)
        runCurrent()
        assertEquals(true, vm.wallet.details?.membership?.showGuardian)
        phone.server.failure = CoinsFailure.OFFLINE
        vm.showGuardian(false)
        runCurrent()
        assertEquals(CoinsWalletMessage.Failed(CoinsFailure.OFFLINE), vm.state.value.message)
        assertEquals(true, vm.wallet.details?.membership?.showGuardian)
    }

    @Test fun `the next account never sees the movements of the first one`() = runTest(dispatcher) {
        fun entry(sequence: Long) = CoinsLedgerEntry(sequence, CoinsLedgerKind.REDEEM, -100, 10, null, null, phone.now)
        val perOwner = object : CoinsGateway by phone.server {
            override suspend fun ledger(owner: String, before: Long?): CoinsResult<CoinsLedgerPage> =
                if (owner == "a") CoinsResult.Ok(CoinsLedgerPage(listOf(entry(9)), 9)) else CoinsResult.Failed(CoinsFailure.OFFLINE)
        }
        phone.server.visits = emptyList()
        val vm = model(perOwner)
        vm.load()
        runCurrent()
        assertEquals(1, vm.wallet.movements.size)
        // The screen offers sign-in and comes back with another account, over the same model.
        phone.accountId = null
        vm.load()
        runCurrent()
        phone.accountId = "b"
        vm.load()
        runCurrent()
        assertEquals(emptyList<CoinsMovement>(), vm.wallet.movements)
        assertNull(vm.state.value.moreBefore)
        // Without a sign-out in between, too; and someone who never joined is invited, not sent back.
        phone.accountId = "a"
        vm.load()
        runCurrent()
        phone.accountId = "c"
        phone.server.membership = CoinsMembership(joined = false)
        phone.server.balance = 0
        phone.server.pendingCoins = 0
        vm.load()
        runCurrent()
        assertEquals(CoinsWalletContent.Invite(left = false), vm.state.value.content)
    }

    @Test fun `someone who left with coins sees them offline after a restart`() = runTest(dispatcher) {
        phone.server.membership = CoinsMembership(joined = false)
        phone.account().wallet()
        phone.server.failure = CoinsFailure.OFFLINE
        val vm = model()
        vm.load()
        runCurrent()
        assertEquals(65, vm.wallet.balance)
        assertEquals(20, vm.wallet.pendingCoins)
        assertFalse(vm.wallet.joined)
        assertEquals(phone.now, vm.wallet.lastKnownAt)
    }

    @Test fun `an exchange whose answer got lost is not made again by another process`() = runTest(dispatcher) {
        phone.server.balance = 250
        var lost = true
        val lossy = object : CoinsGateway by phone.server {
            override suspend fun redeem(owner: String, offerId: String, operationId: String): CoinsResult<CoinsRedemption> {
                val answer = phone.server.redeem(owner, offerId, operationId)
                return if (lost) CoinsResult.Failed(CoinsFailure.OFFLINE).also { lost = false } else answer
            }
        }
        repeat(2) {
            val vm = model(lossy)
            vm.load()
            runCurrent()
            vm.exchange()
            runCurrent()
        }
        assertEquals(150, phone.server.balance)
    }

    /** B-BR-COIN-19: the end of the program takes nothing from who took part. */
    @Test fun `while the program is off a wallet stays to look at and to leave`() = runTest(dispatcher) {
        phone.server.balance = 120
        phone.server.enabled = false
        val vm = model()
        vm.load()
        runCurrent()
        assertTrue(vm.wallet.paused)
        assertTrue(vm.wallet.joined)
        assertEquals(120, vm.wallet.balance)
        assertFalse(vm.wallet.canExchange)
        assertEquals(4, vm.wallet.movements.size)
        vm.exchange()
        runCurrent()
        assertEquals(120, phone.server.balance)
        vm.leave()
        runCurrent()
        assertFalse(vm.wallet.joined)
        assertEquals(120, vm.wallet.balance)
        // Nobody else sees anything about coins.
        phone.server.balance = 0
        phone.server.pendingCoins = 0
        vm.load()
        runCurrent()
        assertEquals(CoinsWalletContent.Failed(CoinsFailure.OFF), vm.state.value.content)
    }

    /** B-BR-COIN-15: the ledger is the proof when the answer of the exchange got lost. */
    @Test fun `an exchange that the ledger shows is told as done`() = runTest(dispatcher) {
        phone.server.balance = 250
        val lossy = object : CoinsGateway by phone.server {
            override suspend fun redeem(owner: String, offerId: String, operationId: String): CoinsResult<CoinsRedemption> =
                CoinsResult.Failed(CoinsFailure.OFFLINE).also {
                    phone.server.redeem(owner, offerId, operationId)
                    val entry = CoinsLedgerEntry(3, CoinsLedgerKind.REDEEM, -100, 150, null, phone.server.premiumUntil, phone.now)
                    phone.server.ledger = listOf(entry) + phone.server.ledger
                }
        }
        val vm = model(lossy)
        vm.load()
        runCurrent()
        vm.exchange()
        runCurrent()
        assertEquals(CoinsWalletMessage.Exchanged(phone.now.plus(Duration.ofDays(7))), vm.state.value.message)
        assertEquals(150, vm.wallet.balance)
        vm.onMessageShown()
        vm.load()
        runCurrent()
        assertNull(vm.state.value.message, "told once")
    }

    /** B-BR-COIN-09: one way to count the day for the wallet, the tab and the map. */
    @Test fun `a visit that settles without coins leaves the day free`() = runTest(dispatcher) {
        phone.server.visits = phone.server.visits.mapIndexed { i, visit -> if (i == 0) visit.copy(state = CoinVisitState.OPEN, coins = 0) else visit }
        val vm = model()
        vm.load()
        runCurrent()
        assertEquals(2, vm.wallet.stationsToday)
        phone.missions.markSent(SentStation(phone.server.visits.first().stationId!!, SentCoins.None(NoCoinsYet.NO_LOCATION), null))
        vm.load()
        runCurrent()
        assertEquals(1, vm.wallet.stationsToday)
    }

    @Test fun `see more adds the older page and stops at the last`() = runTest(dispatcher) {
        fun entry(sequence: Long) = CoinsLedgerEntry(sequence, CoinsLedgerKind.EARN, 10, 10, "old-$sequence", null, phone.now.minus(Duration.ofDays(100 - sequence)))
        val paged = object : CoinsGateway by phone.server {
            override suspend fun ledger(owner: String, before: Long?): CoinsResult<CoinsLedgerPage> =
                CoinsResult.Ok(if (before == null) CoinsLedgerPage(listOf(entry(9)), 9) else CoinsLedgerPage(listOf(entry(8)), null))
        }
        val vm = model(paged)
        vm.load()
        runCurrent()
        assertEquals(9L, vm.state.value.moreBefore)
        assertEquals(1, vm.wallet.movements.filterIsInstance<CoinsMovement.EarlierVisit>().size)
        vm.loadMore()
        runCurrent()
        assertEquals(2, vm.wallet.movements.filterIsInstance<CoinsMovement.EarlierVisit>().size)
        assertNull(vm.state.value.moreBefore)
        assertFalse(vm.state.value.loadingMore)
    }
}
