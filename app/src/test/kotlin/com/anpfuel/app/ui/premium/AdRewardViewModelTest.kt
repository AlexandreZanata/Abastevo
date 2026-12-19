package com.anpfuel.app.ui.premium

import com.anpfuel.app.R
import com.anpfuel.application.port.AdPlayback
import com.anpfuel.application.port.RewardedAdHost
import com.anpfuel.application.port.RewardedAdPlayer
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.application.usecase.premium.EarnPremiumWithAdUseCase
import com.anpfuel.domain.portable.PortableAuth
import com.anpfuel.domain.premium.AdRewardOffer
import com.anpfuel.domain.premium.AdRewardPollPolicy
import com.anpfuel.domain.premium.AdRewardRead
import com.anpfuel.domain.premium.AdRewardReason
import com.anpfuel.domain.premium.AdRewardTicket
import com.anpfuel.domain.premium.AdRewardTicketState
import com.anpfuel.domain.premium.AdTicketIssue
import com.anpfuel.domain.premium.PremiumSource
import com.anpfuel.domain.premium.PremiumState
import com.anpfuel.domain.premium.PremiumStatus
import com.anpfuel.domain.premium.PremiumTier
import com.anpfuel.domain.repository.AdRewardGateway
import java.time.Duration
import java.time.Instant
import java.time.ZoneOffset
import java.util.Locale
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.resetMain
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
class AdRewardViewModelTest {
    private val dispatcher = StandardTestDispatcher()
    private val ticketId = "8888abcd-8888-4888-8888-888888888888"
    private val until = Instant.parse("2026-12-20T15:00:00Z")
    private val offer = AdRewardOffer(
        enabled = true, minutesPerAd = 360, dailyLimit = 4, creditedToday = 1, openTickets = 0,
        canRequest = true, reason = AdRewardReason.OK, earnedUntil = null,
        dayResetsAt = Instant.parse("2026-12-20T03:00:00Z"), ticket = null,
    )
    private val none = PremiumStatus(
        1, PremiumState.NONE, "no-purchase", emptySet(), null,
        retainedDataAccess = true, paymentsConfigured = true, managementUrl = PremiumStatus.MANAGEMENT_URL,
    )
    private val play = none.copy(
        state = PremiumState.ACTIVE, reason = "verified", capabilities = setOf("vehicles.multiple"),
        validUntil = "2027-01-01T00:00:00Z", tiers = listOf(PremiumTier("PRO", PremiumSource.PLAY, "2027-01-01T00:00:00Z")),
    )
    private val session = PortableAuth.Session("fam", "acct", "token", "refresh", Long.MAX_VALUE, Long.MAX_VALUE)
    private val sessions = FakeSessions(session)
    private val gateway = FakeGateway()
    private val player = FakePlayer()
    private val host = RewardedAdHost(Any())

    @BeforeEach fun setup() { Dispatchers.setMain(dispatcher) }

    @AfterEach fun teardown() { Dispatchers.resetMain() }

    private fun viewModel() = AdRewardViewModel(
        gateway = gateway,
        earn = EarnPremiumWithAdUseCase(
            gateway, player, sessions, newId = { "9999abcd-9999-4999-8999-999999999999" }, wait = {},
            policy = AdRewardPollPolicy(Duration.ofSeconds(2), 2),
        ),
        player = player,
        sessions = sessions,
    )

    @Test
    fun `the offer shows for a free signed-in user after the server enables it`() = runTest(dispatcher) {
        gateway.reads += AdRewardRead.Ok(offer)
        val vm = viewModel()
        vm.onStatus(none)
        advanceUntilIdle()
        val state = vm.uiState.value
        assertTrue(state.visible)
        assertTrue(state.canWatch)
        assertEquals(offer, state.offer)
        assertEquals(listOf<String?>(null), gateway.offerReads)
    }

    @Test
    fun `paid users, signed-out users and builds without ads never read the offer`() = runTest(dispatcher) {
        val vm = viewModel()
        vm.onStatus(play)
        vm.onStatus(null)
        sessions.session = null
        vm.onStatus(none)
        sessions.session = session
        player.available = false
        vm.onStatus(none)
        advanceUntilIdle()
        assertFalse(vm.uiState.value.visible)
        assertTrue(gateway.offerReads.isEmpty())
    }

    @Test
    fun `an unchanged status does not read the offer again`() = runTest(dispatcher) {
        gateway.reads += AdRewardRead.Ok(offer)
        val vm = viewModel()
        vm.onStatus(none)
        advanceUntilIdle()
        vm.onStatus(none)
        advanceUntilIdle()
        assertEquals(1, gateway.offerReads.size)
    }

    @Test
    fun `a credit is shown only after the server confirms it and refreshes premium`() = runTest(dispatcher) {
        gateway.reads += AdRewardRead.Ok(offer)
        gateway.issue = AdTicketIssue.Issued(ticketId, until, offer)
        val credited = offer.copy(
            creditedToday = 2, earnedUntil = until,
            ticket = AdRewardTicket(ticketId, AdRewardTicketState.CREDITED, 360),
        )
        gateway.reads += AdRewardRead.Ok(credited)
        val shown = CompletableDeferred<AdPlayback>()
        player.next = shown
        val vm = viewModel()
        vm.onStatus(none)
        advanceUntilIdle()

        vm.watch(host)
        advanceUntilIdle()
        assertEquals(AdRewardPhase.LOADING_AD, vm.uiState.value.phase)
        assertFalse(vm.uiState.value.canWatch, "one ad at a time")
        vm.watch(host)
        shown.complete(AdPlayback.EARNED)
        advanceUntilIdle()

        val state = vm.uiState.value
        assertEquals(AdRewardPhase.IDLE, state.phase)
        assertEquals(AdRewardMessage.Credited(until), state.message)
        assertEquals(1, state.creditVersion)
        assertEquals(credited, state.offer)
        assertEquals(1, gateway.issued, "a second tap while busy starts nothing")
    }

    @Test
    fun `an unconfirmed ad says so and still refreshes premium`() = runTest(dispatcher) {
        gateway.reads += AdRewardRead.Ok(offer)
        gateway.issue = AdTicketIssue.Issued(ticketId, until, offer)
        player.result = AdPlayback.EARNED
        val vm = viewModel()
        vm.onStatus(none)
        advanceUntilIdle()
        vm.watch(host)
        advanceUntilIdle()
        assertEquals(AdRewardMessage.ConfirmingLater, vm.uiState.value.message)
        assertEquals(1, vm.uiState.value.creditVersion)
    }

    @Test
    fun `an ad closed early or missing says so and changes nothing`() = runTest(dispatcher) {
        mapOf(
            AdPlayback.CLOSED to AdRewardMessage.ClosedEarly,
            AdPlayback.UNAVAILABLE to AdRewardMessage.NoAd,
        ).forEach { (playback, message) ->
            gateway.reads.clear()
            gateway.reads += AdRewardRead.Ok(offer)
            gateway.issue = AdTicketIssue.Issued(ticketId, until, offer)
            player.result = playback
            val vm = viewModel()
            vm.onStatus(none)
            advanceUntilIdle()
            vm.watch(host)
            advanceUntilIdle()
            assertEquals(message, vm.uiState.value.message, playback.name)
            assertEquals(0, vm.uiState.value.creditVersion)
        }
    }

    @Test
    fun `a reached limit disables the button from the server offer`() = runTest(dispatcher) {
        val limited = offer.copy(creditedToday = 4, canRequest = false, reason = AdRewardReason.DAILY_LIMIT)
        gateway.reads += AdRewardRead.Ok(limited)
        val vm = viewModel()
        vm.onStatus(none)
        advanceUntilIdle()
        assertTrue(vm.uiState.value.visible)
        assertFalse(vm.uiState.value.canWatch)
        vm.watch(host)
        advanceUntilIdle()
        assertEquals(0, gateway.issued)
        assertEquals(R.string.premium_ads_daily_limit, adRewardBlockedRes(limited))
    }

    @Test
    fun `an account switch hides the old owner's offer`() = runTest(dispatcher) {
        gateway.reads += AdRewardRead.Ok(offer)
        val vm = viewModel()
        vm.onStatus(none)
        advanceUntilIdle()
        sessions.session = session.copy(accountId = "other")
        vm.onStatus(null)
        advanceUntilIdle()
        assertFalse(vm.uiState.value.visible)
        assertNull(vm.uiState.value.offer)
    }

    @Test
    fun `presentation names the earned time and every blocked reason`() {
        assertEquals(AdRewardDuration(R.plurals.premium_ads_offer_hours, 6), adRewardDuration(360))
        assertEquals(AdRewardDuration(R.plurals.premium_ads_offer_minutes, 90), adRewardDuration(90))
        assertEquals(AdRewardDuration(R.plurals.premium_ads_offer_minutes, 30), adRewardDuration(30))
        assertNull(adRewardBlockedRes(offer))
        assertEquals(R.string.premium_ads_bank_full, adRewardBlockedRes(offer.copy(canRequest = false, reason = AdRewardReason.BANK_FULL)))
        assertEquals(R.string.premium_ads_busy, adRewardBlockedRes(offer.copy(canRequest = false, reason = AdRewardReason.BUSY)))
        assertEquals(R.string.premium_ads_off, adRewardBlockedRes(offer.copy(reason = AdRewardReason.UNKNOWN)))
        assertEquals(
            R.string.premium_ads_daily_limit_tomorrow,
            adRewardBlockedRes(offer.copy(canRequest = false, reason = AdRewardReason.DAILY_LIMIT, dayResetsAt = null)),
        )
        assertEquals(R.string.premium_ads_credited_no_date, adRewardMessageRes(AdRewardMessage.Credited(null)))
        assertEquals(R.string.premium_ads_credited, adRewardMessageRes(AdRewardMessage.Credited(until)))
        val text = adRewardDateTime(until, Locale.US, ZoneOffset.UTC)
        assertTrue(text.contains("2026") && text.contains("3:00"), text)
    }

    private class FakeSessions(var session: PortableAuth.Session?) : AuthSessionStore {
        override fun save(session: PortableAuth.Session) {
            this.session = session
        }

        override fun load(): PortableAuth.Session? = session

        override fun clear() {
            session = null
        }
    }

    private class FakeGateway : AdRewardGateway {
        var issue: AdTicketIssue = AdTicketIssue.Unavailable
        val reads = ArrayDeque<AdRewardRead>()
        val offerReads = mutableListOf<String?>()
        var issued = 0

        override suspend fun offer(owner: String, ticketId: String?): AdRewardRead {
            offerReads += ticketId
            return reads.removeFirstOrNull() ?: AdRewardRead.Unavailable
        }

        override suspend fun issueTicket(owner: String, operationId: String): AdTicketIssue {
            issued++
            return issue
        }
    }

    private class FakePlayer : RewardedAdPlayer {
        override var available: Boolean = true
        var result: AdPlayback = AdPlayback.UNAVAILABLE
        var next: CompletableDeferred<AdPlayback>? = null

        override suspend fun show(host: RewardedAdHost, customData: String): AdPlayback =
            next?.await() ?: result
    }
}
