package com.anpfuel.domain.premium

import java.time.Duration
import java.time.Instant
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.assertThrows

/** B-BR-ADS-01, -03, -06, -07 and -11 on the client side. */
class AdRewardTest {
    private val ticketId = "2222abcd-2222-4222-8222-222222222222"
    private val resets = Instant.parse("2026-12-20T03:00:00Z")
    private val offer = AdRewardOffer(
        enabled = true,
        minutesPerAd = 360,
        dailyLimit = 4,
        creditedToday = 1,
        openTickets = 0,
        canRequest = true,
        reason = AdRewardReason.OK,
        earnedUntil = Instant.parse("2026-12-20T15:00:00Z"),
        dayResetsAt = resets,
        ticket = null,
    )
    private val bundle = setOf("vehicles.multiple", "cloud.sync")
    private val none = PremiumStatus(
        1, PremiumState.NONE, "no-purchase", emptySet(), null,
        retainedDataAccess = true, paymentsConfigured = true, managementUrl = PremiumStatus.MANAGEMENT_URL,
    )
    private val adsOnly = none.copy(
        state = PremiumState.ACTIVE, reason = "verified-ads", capabilities = bundle,
        validUntil = "2026-12-20T15:00:00Z",
        tiers = listOf(PremiumTier("PRO", PremiumSource.ADS, "2026-12-20T15:00:00Z")),
    )

    @Test
    fun `wire values parse and unknown values fail closed`() {
        AdRewardReason.entries.filter { it != AdRewardReason.UNKNOWN }.forEach {
            assertEquals(it, AdRewardReason.parse(it.wire))
        }
        assertEquals(AdRewardReason.UNKNOWN, AdRewardReason.parse("OK"))
        assertEquals(AdRewardReason.UNKNOWN, AdRewardReason.parse("unknown"))
        AdRewardTicketState.entries.filter { it != AdRewardTicketState.UNKNOWN }.forEach {
            assertEquals(it, AdRewardTicketState.parse(it.wire))
        }
        assertEquals(AdRewardTicketState.UNKNOWN, AdRewardTicketState.parse("granted"))
        assertEquals(PremiumSource.ADS, PremiumSource.parse("ads"))
    }

    @Test
    fun `a request is possible only when the server allows it in every field`() {
        assertTrue(offer.mayRequest)
        assertFalse(offer.copy(enabled = false, canRequest = true).mayRequest)
        assertFalse(offer.copy(canRequest = false).mayRequest)
        listOf(AdRewardReason.DAILY_LIMIT, AdRewardReason.BANK_FULL, AdRewardReason.BUSY, AdRewardReason.OFF, AdRewardReason.UNKNOWN)
            .forEach { assertFalse(offer.copy(reason = it).mayRequest, it.name) }
    }

    @Test
    fun `remaining ads today never go below zero`() {
        assertEquals(3, offer.remainingToday)
        assertEquals(0, offer.copy(creditedToday = 4).remainingToday)
        // The owner may lower the limit during a day.
        assertEquals(0, offer.copy(creditedToday = 6).remainingToday)
    }

    @Test
    fun `offer bounds follow the server configuration ranges`() {
        assertThrows<IllegalArgumentException> { offer.copy(minutesPerAd = 0) }
        assertThrows<IllegalArgumentException> { offer.copy(minutesPerAd = 1441) }
        assertThrows<IllegalArgumentException> { offer.copy(dailyLimit = 0) }
        assertThrows<IllegalArgumentException> { offer.copy(dailyLimit = 49) }
        assertThrows<IllegalArgumentException> { offer.copy(creditedToday = -1) }
        assertThrows<IllegalArgumentException> { offer.copy(openTickets = -1) }
        assertThrows<IllegalArgumentException> { offer.copy(openTickets = AdRewardOffer.MAX_OPEN_TICKETS + 1) }
        // A channel that is off may report zeros.
        val off = offer.copy(enabled = false, minutesPerAd = 0, dailyLimit = 0, canRequest = false, reason = AdRewardReason.OFF)
        assertFalse(off.mayRequest)
        assertEquals(0, off.remainingToday)
    }

    @Test
    fun `tickets carry a lowercase uuid and minutes only when credited`() {
        val credited = AdRewardTicket(ticketId, AdRewardTicketState.CREDITED, 360)
        assertEquals(360, credited.creditedMinutes)
        AdRewardTicket(ticketId, AdRewardTicketState.OPEN, 0)
        AdRewardTicket(ticketId, AdRewardTicketState.REFUSED, 0)
        assertThrows<IllegalArgumentException> { AdRewardTicket(ticketId.uppercase(), AdRewardTicketState.OPEN, 0) }
        assertThrows<IllegalArgumentException> { AdRewardTicket("ticket", AdRewardTicketState.OPEN, 0) }
        assertThrows<IllegalArgumentException> { AdRewardTicket(ticketId, AdRewardTicketState.OPEN, 360) }
        assertThrows<IllegalArgumentException> { AdRewardTicket(ticketId, AdRewardTicketState.CREDITED, 0) }
        assertThrows<IllegalArgumentException> { AdRewardTicket(ticketId, AdRewardTicketState.CREDITED, 1441) }
        assertTrue(AdRewardIds.isValid(ticketId))
        assertFalse(AdRewardIds.isValid(""))
    }

    @Test
    fun `the ad offer shows only for a signed-in user without paid premium in a build with ads`() {
        assertTrue(AdRewardRules.offerVisible(signedIn = true, buildHasAds = true, status = none, offer = offer))
        assertTrue(AdRewardRules.offerVisible(true, true, adsOnly, offer), "ad-earned time can grow")
        assertFalse(AdRewardRules.offerVisible(false, true, none, offer))
        assertFalse(AdRewardRules.offerVisible(true, false, none, offer))
        assertFalse(AdRewardRules.offerVisible(true, true, null, offer))
        assertFalse(AdRewardRules.offerVisible(true, true, none, null))
        assertFalse(AdRewardRules.offerVisible(true, true, none, offer.copy(enabled = false)))
        listOf(PremiumSource.PLAY, PremiumSource.APP_STORE, PremiumSource.WEB, PremiumSource.ADMIN, PremiumSource.UNKNOWN).forEach {
            val paid = adsOnly.copy(tiers = adsOnly.tiers + PremiumTier("PRO", it, null))
            assertFalse(AdRewardRules.offerVisible(true, true, paid, offer), it.name)
        }
        // Paid access without tier metadata is treated as paid.
        assertFalse(AdRewardRules.offerVisible(true, true, adsOnly.copy(tiers = emptyList()), offer))
    }

    @Test
    fun `ad-earned premium never counts as a paid source and keeps the purchase open`() {
        assertTrue(adsOnly.onlyAdEarned)
        assertFalse(adsOnly.hasPaidSource)
        assertTrue(adsOnly.canUsePaidCapabilities, "ad-earned time unlocks the same bundle")
        assertFalse(none.onlyAdEarned)
        assertFalse(none.hasPaidSource)
        val playOffer = StoreOffer(
            provider = StoreProvider.PLAY,
            products = listOf(StoreProduct("abastevo_premium", listOf("monthly"))),
            accountBinding = "0".repeat(64),
            managementUrl = PremiumStatus.MANAGEMENT_URL,
        )
        assertEquals(PurchaseEligibility.AVAILABLE, adsOnly.copy(storeOffers = listOf(playOffer)).purchaseEligibility())
        assertEquals(PurchaseEligibility.NO_OFFER, adsOnly.purchaseEligibility())
        val adsAndPlay = adsOnly.copy(
            storeOffers = listOf(playOffer),
            tiers = adsOnly.tiers + PremiumTier("PRO", PremiumSource.PLAY, "2027-01-01T00:00:00Z"),
        )
        assertTrue(adsAndPlay.hasPaidSource)
        assertFalse(adsAndPlay.onlyAdEarned)
        assertEquals(PurchaseEligibility.MANAGED_IN_STORE, adsAndPlay.purchaseEligibility())
    }

    /** B-BR-COIN-16: coin time is not a purchase and does not close one. */
    @Test
    fun `coin time keeps the purchase and the ads open`() {
        assertEquals(PremiumSource.COINS, PremiumSource.parse("coins"))
        val coins = PremiumTier("PRO", PremiumSource.COINS, "2026-12-27T15:00:00Z")
        val playOffer = StoreOffer(
            provider = StoreProvider.PLAY,
            products = listOf(StoreProduct("abastevo_premium", listOf("monthly"))),
            accountBinding = "0".repeat(64),
            managementUrl = PremiumStatus.MANAGEMENT_URL,
        )
        listOf(listOf(coins), adsOnly.tiers + coins).forEach { tiers ->
            val earned = adsOnly.copy(tiers = tiers, storeOffers = listOf(playOffer))
            assertTrue(earned.canUsePaidCapabilities)
            assertTrue(earned.onlyEarned)
            assertFalse(earned.hasPaidSource)
            assertFalse(earned.onlyAdEarned, "the screen shows the end of the coin time")
            assertEquals(PurchaseEligibility.AVAILABLE, earned.purchaseEligibility())
            assertTrue(AdRewardRules.offerVisible(true, true, earned, offer))
        }
        listOf(PremiumSource.PLAY, PremiumSource.APP_STORE, PremiumSource.WEB, PremiumSource.ADMIN, PremiumSource.UNKNOWN).forEach {
            val paid = adsOnly.copy(tiers = listOf(coins, PremiumTier("PRO", it, null)))
            assertFalse(paid.onlyEarned, it.name)
            assertTrue(paid.hasPaidSource, it.name)
        }
        assertFalse(none.onlyEarned)
    }

    @Test
    fun `the ad-earned end is read only from an ads tier`() {
        assertEquals(Instant.parse("2026-12-20T15:00:00Z"), adsOnly.adEarnedUntil)
        assertNull(none.adEarnedUntil)
        assertNull(adsOnly.copy(tiers = listOf(PremiumTier("PRO", PremiumSource.ADS, "not-a-date"))).adEarnedUntil)
        assertNull(adsOnly.copy(state = PremiumState.EXPIRED).adEarnedUntil)
    }

    @Test
    fun `polling after an earned ad is bounded to about twenty seconds`() {
        val policy = AdRewardPollPolicy.DEFAULT
        assertEquals(Duration.ofSeconds(2), policy.interval)
        assertEquals(10, policy.attempts)
        assertEquals(Duration.ofSeconds(20), policy.total)
        assertThrows<IllegalArgumentException> { AdRewardPollPolicy(Duration.ZERO, 10) }
        assertThrows<IllegalArgumentException> { AdRewardPollPolicy(Duration.ofSeconds(2), 0) }
        assertThrows<IllegalArgumentException> { AdRewardPollPolicy(Duration.ofSeconds(2), 61) }
    }

    @Test
    fun `an unplayed ticket is reused only while five of its minutes remain`() {
        val expires = Instant.parse("2026-12-20T12:30:00Z")
        assertEquals(Duration.ofMinutes(5), AdRewardRules.REUSE_MARGIN)
        assertTrue(AdRewardRules.reusable(expires, Instant.parse("2026-12-20T12:00:00Z")))
        assertTrue(AdRewardRules.reusable(expires, Instant.parse("2026-12-20T12:24:59Z")))
        assertFalse(AdRewardRules.reusable(expires, Instant.parse("2026-12-20T12:25:00Z")))
        assertFalse(AdRewardRules.reusable(expires, Instant.parse("2026-12-20T12:31:00Z")))
    }
}
