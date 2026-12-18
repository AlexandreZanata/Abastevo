package com.anpfuel.domain.rule

import java.time.LocalDate
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/** B-BR-STORE-15: when Explorar may offer Premium. */
class PremiumOfferRuleTest {

    private val day = LocalDate.of(2026, 12, 18)
    private fun engaged(visitDays: Int = 4) = DriverEngagement(visitDays = visitDays, lastVisit = day)

    @Test
    fun `waits for the fourth day with a station visit`() {
        for (days in 0..3) assertFalse(DriverEngagementRule.mayOfferPremium(engaged(days), day), "$days")
        assertTrue(DriverEngagementRule.mayOfferPremium(engaged(4), day))
        assertTrue(DriverEngagementRule.mayOfferPremium(engaged(40), day))
    }

    @Test
    fun `a day it showed stays open and then rests thirty days`() {
        val shown = DriverEngagementRule.recordPremiumOfferShown(engaged(), day)
        assertEquals(1, shown.premiumOfferDays)
        assertTrue(DriverEngagementRule.mayOfferPremium(shown, day), "the rest of the same day")
        assertFalse(DriverEngagementRule.mayOfferPremium(shown, day.plusDays(1)))
        assertFalse(DriverEngagementRule.mayOfferPremium(shown, day.plusDays(29)))
        assertTrue(DriverEngagementRule.mayOfferPremium(shown, day.plusDays(30)))
    }

    @Test
    fun `showing again the same day counts once`() {
        val once = DriverEngagementRule.recordPremiumOfferShown(engaged(), day)
        assertEquals(once, DriverEngagementRule.recordPremiumOfferShown(once, day))
    }

    @Test
    fun `three offer days in all`() {
        var e = engaged()
        for (n in 0 until 3) {
            val on = day.plusDays(30L * n)
            assertTrue(DriverEngagementRule.mayOfferPremium(e, on), "offer day ${n + 1}")
            e = DriverEngagementRule.recordPremiumOfferShown(e, on)
        }
        assertEquals(3, e.premiumOfferDays)
        assertTrue(DriverEngagementRule.mayOfferPremium(e, day.plusDays(60)), "still the third day")
        assertFalse(DriverEngagementRule.mayOfferPremium(e, day.plusDays(90)))
        assertFalse(DriverEngagementRule.mayOfferPremium(e, day.plusDays(400)))
    }

    @Test
    fun `closing hides it for the rest of that day`() {
        val shown = DriverEngagementRule.recordPremiumOfferShown(engaged(), day)
        val closed = DriverEngagementRule.closePremiumOffer(shown, day)
        assertFalse(DriverEngagementRule.mayOfferPremium(closed, day))
        assertFalse(DriverEngagementRule.mayOfferPremium(closed, day.plusDays(29)))
        assertTrue(DriverEngagementRule.mayOfferPremium(closed, day.plusDays(30)))
    }

    @Test
    fun `a clock set back never reopens a rested offer`() {
        val shown = DriverEngagementRule.recordPremiumOfferShown(engaged(), day)
        assertFalse(DriverEngagementRule.mayOfferPremium(shown, day.minusDays(1)))
    }

    @Test
    fun `the offer leaves the alert offer and the rating request untouched`() {
        val e = DriverEngagementRule.recordPremiumOfferShown(DriverEngagement(visitDays = 2, lastVisit = day), day)
        assertTrue(DriverEngagementRule.offersAlert(e))
        assertTrue(DriverEngagementRule.mayRequestReview(e, day))
    }
}
