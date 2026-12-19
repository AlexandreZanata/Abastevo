package com.anpfuel.application.usecase.premium

import com.anpfuel.application.port.AdPlayback
import com.anpfuel.application.port.RewardedAdHost
import com.anpfuel.application.port.RewardedAdPlayer
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.domain.portable.PortableAuth
import com.anpfuel.domain.premium.AdRewardOffer
import com.anpfuel.domain.premium.AdRewardPollPolicy
import com.anpfuel.domain.premium.AdRewardRead
import com.anpfuel.domain.premium.AdRewardReason
import com.anpfuel.domain.premium.AdRewardTicket
import com.anpfuel.domain.premium.AdRewardTicketState
import com.anpfuel.domain.premium.AdTicketIssue
import com.anpfuel.domain.repository.AdRewardGateway
import java.time.Duration
import java.time.Instant
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/** B-BR-ADS-02/03/04/07, BUC-ADS-01..04. */
class EarnPremiumWithAdUseCaseTest {
    private val ticketId = "3333abcd-3333-4333-8333-333333333333"
    private val operationId = "4444abcd-4444-4444-8444-444444444444"
    private val until = Instant.parse("2026-12-20T15:00:00Z")
    private val resets = Instant.parse("2026-12-20T03:00:00Z")
    private val offer = AdRewardOffer(
        enabled = true, minutesPerAd = 360, dailyLimit = 4, creditedToday = 0, openTickets = 1,
        canRequest = true, reason = AdRewardReason.OK, earnedUntil = null, dayResetsAt = resets, ticket = null,
    )
    private val host = RewardedAdHost(Any())
    private val session = PortableAuth.Session("fam", "acct", "token", "refresh", Long.MAX_VALUE, Long.MAX_VALUE)
    private val sessions = FakeSessions(session)
    private val gateway = FakeGateway()
    private val player = FakePlayer()
    private val waits = mutableListOf<Duration>()
    private var now = Instant.parse("2026-12-20T12:00:00Z")
    private val useCase = fresh { operationId }

    private fun fresh(newId: () -> String) = EarnPremiumWithAdUseCase(
        gateway = gateway,
        player = player,
        sessions = sessions,
        newId = newId,
        wait = { waits += it },
        policy = AdRewardPollPolicy(Duration.ofSeconds(2), 3),
        clock = { now },
    )

    private fun counted(): () -> String {
        var next = 0
        return { "op-${++next}" }
    }

    private fun ticket(state: AdRewardTicketState, minutes: Int = 0) = AdRewardTicket(ticketId, state, minutes)

    @Test
    fun `a verified credit is reported only after the server reads it back`() = runTest {
        gateway.issue = AdTicketIssue.Issued(ticketId, until, offer)
        gateway.reads += AdRewardRead.Ok(offer.copy(ticket = ticket(AdRewardTicketState.OPEN)))
        gateway.reads += AdRewardRead.Ok(
            offer.copy(creditedToday = 1, earnedUntil = until, ticket = ticket(AdRewardTicketState.CREDITED, 360)),
        )
        player.result = AdPlayback.EARNED
        var confirming = 0

        val outcome = useCase(host) { confirming++ }

        assertEquals(1, confirming)
        val credited = outcome as AdRewardOutcome.Credited
        assertEquals(until, credited.earnedUntil)
        assertEquals(360, credited.minutes)
        assertEquals(listOf("acct" to operationId), gateway.issued)
        assertEquals(listOf(ticketId), player.shown, "the ticket travels only as SSV custom data")
        assertEquals(listOf("acct" to ticketId, "acct" to ticketId), gateway.offerReads)
        assertEquals(listOf(Duration.ofSeconds(2), Duration.ofSeconds(2)), waits)
    }

    @Test
    fun `an earned ad alone never reports a credit and times out as confirming`() = runTest {
        gateway.issue = AdTicketIssue.Issued(ticketId, until, offer)
        repeat(3) { gateway.reads += AdRewardRead.Ok(offer.copy(ticket = ticket(AdRewardTicketState.OPEN))) }
        player.result = AdPlayback.EARNED

        val outcome = useCase(host)

        assertTrue(outcome is AdRewardOutcome.Confirming, outcome.toString())
        assertEquals(3, gateway.offerReads.size)
    }

    @Test
    fun `transient read failures keep polling within the bound`() = runTest {
        gateway.issue = AdTicketIssue.Issued(ticketId, until, offer)
        gateway.reads += AdRewardRead.Unavailable
        gateway.reads += AdRewardRead.Invalid
        gateway.reads += AdRewardRead.Ok(offer.copy(ticket = ticket(AdRewardTicketState.CREDITED, 360), earnedUntil = until))
        player.result = AdPlayback.EARNED

        assertTrue(useCase(host) is AdRewardOutcome.Credited)
    }

    @Test
    fun `a refused or expired ticket reports no credit`() = runTest {
        listOf(AdRewardTicketState.REFUSED, AdRewardTicketState.EXPIRED).forEach { state ->
            gateway.reset()
            gateway.issue = AdTicketIssue.Issued(ticketId, until, offer)
            gateway.reads += AdRewardRead.Ok(offer.copy(ticket = ticket(state), reason = AdRewardReason.DAILY_LIMIT))
            player.result = AdPlayback.EARNED
            val outcome = useCase(host)
            assertTrue(outcome is AdRewardOutcome.Refused, "$state -> $outcome")
        }
    }

    @Test
    fun `a ticket answer for another ticket is never taken as a credit`() = runTest {
        gateway.issue = AdTicketIssue.Issued(ticketId, until, offer)
        val other = AdRewardTicket("5555abcd-5555-4555-8555-555555555555", AdRewardTicketState.CREDITED, 360)
        repeat(3) { gateway.reads += AdRewardRead.Ok(offer.copy(ticket = other)) }
        player.result = AdPlayback.EARNED

        assertTrue(useCase(host) is AdRewardOutcome.Confirming)
    }

    @Test
    fun `no ad is shown when the ticket is refused or a limit is reached`() = runTest {
        val failures = mapOf(
            AdTicketIssue.SignInRequired to AdRewardOutcome.SignInRequired,
            AdTicketIssue.OwnerChanged to AdRewardOutcome.OwnerChanged,
            AdTicketIssue.Denied to AdRewardOutcome.Denied,
            AdTicketIssue.Unavailable to AdRewardOutcome.Unavailable,
            AdTicketIssue.Invalid to AdRewardOutcome.Unavailable,
        )
        failures.forEach { (issue, expected) ->
            gateway.reset()
            gateway.issue = issue
            assertEquals(expected, useCase(host), issue.toString())
        }
        gateway.reset()
        gateway.issue = AdTicketIssue.Limited(60)
        val limited = offer.copy(creditedToday = 4, canRequest = false, reason = AdRewardReason.DAILY_LIMIT)
        gateway.reads += AdRewardRead.Ok(limited)
        val outcome = useCase(host) as AdRewardOutcome.LimitReached
        assertEquals(AdRewardReason.DAILY_LIMIT, outcome.reason)
        assertEquals(resets, outcome.resetsAt)
        assertEquals(listOf("acct" to null), gateway.offerReads)
        assertTrue(player.shown.isEmpty())
    }

    @Test
    fun `a limit with an unreadable offer still shows no ad`() = runTest {
        gateway.issue = AdTicketIssue.Limited(null)
        gateway.reads += AdRewardRead.Unavailable
        val outcome = useCase(host) as AdRewardOutcome.LimitReached
        assertEquals(AdRewardReason.UNKNOWN, outcome.reason)
        assertTrue(player.shown.isEmpty())
    }

    @Test
    fun `an ad closed early or not loaded earns nothing and reads nothing`() = runTest {
        mapOf(
            AdPlayback.CLOSED to AdRewardOutcome.NotEarned,
            AdPlayback.UNAVAILABLE to AdRewardOutcome.NoAd,
            AdPlayback.FAILED to AdRewardOutcome.NoAd,
        ).forEach { (playback, expected) ->
            gateway.reset()
            gateway.issue = AdTicketIssue.Issued(ticketId, until, offer)
            player.result = playback
            var confirming = false
            assertEquals(expected, fresh { operationId }(host) { confirming = true }, playback.name)
            assertTrue(!confirming, "no read-back without an earned ad")
            assertTrue(gateway.offerReads.isEmpty())
        }
    }

    @Test
    fun `signed-out users and builds without ads never reach the server`() = runTest {
        sessions.session = null
        assertEquals(AdRewardOutcome.SignInRequired, useCase(host))
        sessions.session = session
        player.available = false
        assertEquals(AdRewardOutcome.NoAd, useCase(host))
        assertTrue(gateway.issued.isEmpty())
    }

    @Test
    fun `an account switch during the flow discards the result`() = runTest {
        gateway.issue = AdTicketIssue.Issued(ticketId, until, offer)
        player.result = AdPlayback.EARNED
        player.onShow = { sessions.session = session.copy(accountId = "other") }
        gateway.reads += AdRewardRead.Ok(offer.copy(ticket = ticket(AdRewardTicketState.CREDITED, 360)))

        assertEquals(AdRewardOutcome.OwnerChanged, useCase(host))
        assertTrue(gateway.offerReads.isEmpty())
    }

    @Test
    fun `sign-in loss while polling stops the poll`() = runTest {
        gateway.issue = AdTicketIssue.Issued(ticketId, until, offer)
        gateway.reads += AdRewardRead.SignInRequired
        player.result = AdPlayback.EARNED
        assertEquals(AdRewardOutcome.SignInRequired, useCase(host))
        assertEquals(1, gateway.offerReads.size)
    }

    @Test
    fun `an ad that did not play leaves its open ticket for the next tap`() = runTest {
        val earn = fresh(counted())
        gateway.issue = AdTicketIssue.Issued(ticketId, until, offer)
        player.result = AdPlayback.UNAVAILABLE
        assertEquals(AdRewardOutcome.NoAd, earn(host))
        player.result = AdPlayback.CLOSED
        gateway.reads += AdRewardRead.Ok(offer.copy(ticket = ticket(AdRewardTicketState.OPEN)))
        assertEquals(AdRewardOutcome.NotEarned, earn(host))
        player.result = AdPlayback.EARNED
        gateway.reads += AdRewardRead.Ok(offer.copy(ticket = ticket(AdRewardTicketState.OPEN)))
        gateway.reads += AdRewardRead.Ok(offer.copy(earnedUntil = until, ticket = ticket(AdRewardTicketState.CREDITED, 360)))

        assertTrue(earn(host) is AdRewardOutcome.Credited)
        assertEquals(listOf("acct" to "op-1"), gateway.issued, "one ticket for three taps")
        assertEquals(listOf(ticketId, ticketId, ticketId), player.shown)
        assertEquals(listOf("acct" to ticketId, "acct" to ticketId, "acct" to ticketId), gateway.offerReads)
    }

    @Test
    fun `a kept ticket the server no longer reads open is replaced`() = runTest {
        listOf(
            AdRewardRead.Ok(offer.copy(ticket = ticket(AdRewardTicketState.CREDITED, 360))),
            AdRewardRead.Ok(offer.copy(ticket = ticket(AdRewardTicketState.EXPIRED))),
            AdRewardRead.Ok(offer),
            AdRewardRead.Unavailable,
            AdRewardRead.Denied,
        ).forEach { read ->
            gateway.reset()
            player.shown.clear()
            val earn = fresh(counted())
            gateway.issue = AdTicketIssue.Issued(ticketId, until, offer)
            player.result = AdPlayback.UNAVAILABLE
            earn(host)
            gateway.reads += read
            earn(host)
            assertEquals(listOf("acct" to "op-1", "acct" to "op-2"), gateway.issued, read.toString())
        }
    }

    @Test
    fun `a kept ticket near its expiry or of another account is never reused`() = runTest {
        val earn = fresh(counted())
        gateway.issue = AdTicketIssue.Issued(ticketId, now.plus(Duration.ofMinutes(30)), offer)
        player.result = AdPlayback.UNAVAILABLE
        earn(host)
        now = now.plus(Duration.ofMinutes(25))
        earn(host)
        assertEquals(listOf("acct" to "op-1", "acct" to "op-2"), gateway.issued)
        assertTrue(gateway.offerReads.isEmpty(), "an expiring ticket is not even read")

        sessions.session = session.copy(accountId = "other")
        earn(host)
        assertEquals("other" to "op-3", gateway.issued.last())
        assertTrue(gateway.offerReads.isEmpty())
    }

    @Test
    fun `an earned ad never leaves its ticket for reuse`() = runTest {
        val earn = fresh(counted())
        gateway.issue = AdTicketIssue.Issued(ticketId, until, offer)
        player.result = AdPlayback.EARNED
        repeat(3) { gateway.reads += AdRewardRead.Ok(offer.copy(ticket = ticket(AdRewardTicketState.OPEN))) }
        assertTrue(earn(host) is AdRewardOutcome.Confirming)
        gateway.offerReads.clear()
        player.result = AdPlayback.UNAVAILABLE

        earn(host)

        assertEquals(listOf("acct" to "op-1", "acct" to "op-2"), gateway.issued)
        assertTrue(gateway.offerReads.isEmpty(), "a ticket awaiting its callback is not reused")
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
        val issued = mutableListOf<Pair<String, String>>()
        val offerReads = mutableListOf<Pair<String, String?>>()

        fun reset() {
            issue = AdTicketIssue.Unavailable
            reads.clear()
            issued.clear()
            offerReads.clear()
        }

        override suspend fun offer(owner: String, ticketId: String?): AdRewardRead {
            offerReads += owner to ticketId
            return reads.removeFirstOrNull() ?: AdRewardRead.Unavailable
        }

        override suspend fun issueTicket(owner: String, operationId: String): AdTicketIssue {
            issued += owner to operationId
            return issue
        }
    }

    private class FakePlayer : RewardedAdPlayer {
        override var available: Boolean = true
        var result: AdPlayback = AdPlayback.UNAVAILABLE
        var onShow: () -> Unit = {}
        val shown = mutableListOf<String>()

        override suspend fun show(host: RewardedAdHost, customData: String): AdPlayback {
            shown += customData
            onShow()
            return result
        }
    }
}
