package com.anpfuel.app.ui.premium

import com.anpfuel.app.R
import com.anpfuel.domain.premium.StoreBillingPeriod
import com.anpfuel.domain.premium.StoreBillingPeriod.PeriodUnit
import com.anpfuel.domain.premium.StorePlan
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

/** B-BR-STORE-15: which Play plan an offer quotes. */
class PremiumTeaserTest {

    private fun plan(id: String, price: String, unit: PeriodUnit?, trial: Boolean = false) = StorePlan(
        "abastevo_premium", id, "token-$id", price, unit?.let { StoreBillingPeriod(it, 1) }, hasOneMonthFreeTrial = trial,
    )

    @Test
    fun `quotes the monthly plan even when the yearly comes first`() {
        val teaser = PremiumTeaser.from(listOf(plan("yearly", "R$ 99,90", PeriodUnit.YEAR), plan("monthly", "R$ 9,90", PeriodUnit.MONTH, trial = true)))
        assertEquals(PremiumTeaser("R$ 9,90", StoreBillingPeriod(PeriodUnit.MONTH, 1), freeMonth = true), teaser)
    }

    @Test
    fun `falls back to the first plan without a monthly one`() {
        val teaser = PremiumTeaser.from(listOf(plan("yearly", "R$ 99,90", PeriodUnit.YEAR), plan("weekly", "R$ 2,90", PeriodUnit.WEEK)))
        assertEquals("R$ 99,90", teaser?.formattedPrice)
        assertEquals(false, teaser?.freeMonth)
    }

    @Test
    fun `a two-month plan is not the monthly plan`() {
        val twoMonths = StorePlan("abastevo_premium", "bimonthly", "t", "R$ 18,00", StoreBillingPeriod(PeriodUnit.MONTH, 2), false)
        assertEquals("R$ 18,00", PremiumTeaser.from(listOf(twoMonths, plan("yearly", "R$ 99,90", PeriodUnit.YEAR)))?.formattedPrice)
    }

    @Test
    fun `no plan or no price means nothing to quote`() {
        assertNull(PremiumTeaser.from(emptyList()))
        assertNull(PremiumTeaser.from(listOf(plan("monthly", " ", PeriodUnit.MONTH))))
    }

    @Test
    fun `the button names the free month only when Play returns it`() {
        val month = StoreBillingPeriod(PeriodUnit.MONTH, 1)
        assertEquals(R.string.premium_offer_try_free, premiumTeaserActionRes(PremiumTeaser("R$ 9,90", month, freeMonth = true)))
        assertEquals(R.string.vehicle_view_premium, premiumTeaserActionRes(PremiumTeaser("R$ 9,90", month, freeMonth = false)))
        assertEquals(R.string.vehicle_view_premium, premiumTeaserActionRes(null))
    }
}
