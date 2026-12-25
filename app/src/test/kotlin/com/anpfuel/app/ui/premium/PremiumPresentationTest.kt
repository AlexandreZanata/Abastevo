package com.anpfuel.app.ui.premium

import com.anpfuel.app.R
import com.anpfuel.domain.premium.PremiumState
import com.anpfuel.domain.premium.StoreBillingPeriod
import com.anpfuel.domain.premium.StorePlan
import java.time.ZoneId
import java.util.Locale
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class PremiumPresentationTest {

    @Test
    fun `trial terms never apply to neighboring paid plans and catalog order stays intact`() {
        val monthly = StorePlan("abastevo_premium", "monthly", "test-m", "R$ 10,00", StoreBillingPeriod.parse("P1M"))
        val yearly = StorePlan("abastevo_premium", "yearly", "test-y", "R$ 100,00", StoreBillingPeriod.parse("P1Y"))
        val trial = monthly.copy(hasOneMonthFreeTrial = true)
        val annualTrial = yearly.copy(hasOneMonthFreeTrial = true)
        assertEquals(emptyList<List<StorePlan>>(), premiumOfferGroups(emptyList()))
        assertEquals(listOf(listOf(monthly, yearly)), premiumOfferGroups(listOf(monthly, yearly)))
        assertEquals(listOf(listOf(trial, annualTrial)), premiumOfferGroups(listOf(trial, annualTrial)))
        assertEquals(listOf(listOf(trial), listOf(yearly)), premiumOfferGroups(listOf(trial, yearly)))
        assertEquals(listOf(listOf(yearly), listOf(trial)), premiumOfferGroups(listOf(yearly, trial)))
    }

    @Test
    fun `every verified state has its own label`() {
        val labels = PremiumState.entries.map(::premiumStateLabelRes)
        assertEquals(PremiumState.entries.size, labels.toSet().size)
        assertEquals(R.string.premium_status_hold, premiumStateLabelRes(PremiumState.HOLD))
        assertEquals(R.string.premium_status_paused, premiumStateLabelRes(PremiumState.PAUSED))
        assertEquals(R.string.premium_status_none, premiumStateLabelRes(PremiumState.NONE))
        assertEquals(R.string.premium_status_unknown, premiumStateLabelRes(null))
    }

    @Test
    fun `access until is only shown for states that keep paid access`() {
        val date = "2026-11-30T23:59:59Z"
        assertTrue(premiumShowsAccessUntil(PremiumState.ACTIVE, date))
        assertTrue(premiumShowsAccessUntil(PremiumState.CANCELED, date))
        assertTrue(premiumShowsAccessUntil(PremiumState.GRACE, date))
        PremiumState.entries
            .filterNot { it in setOf(PremiumState.ACTIVE, PremiumState.CANCELED, PremiumState.GRACE) }
            .forEach { state ->
                assertFalse(premiumShowsAccessUntil(state, date), "$state must not imply access")
            }
        assertFalse(premiumShowsAccessUntil(PremiumState.ACTIVE, null))
    }

    @Test
    fun `paid through uses the local calendar day and suppresses invalid dates`() {
        val locale = Locale.US
        val zone = ZoneId.of("America/Cuiaba")
        assertEquals("Nov 30, 2026", premiumAccessDate("2026-12-01T02:00:00Z", locale, zone))
        assertEquals("Dec 1, 2026", premiumAccessDate("2026-12-01T04:00:00Z", locale, zone))
        assertNull(premiumAccessDate("2026-12-09 invalid", locale, zone))
    }

    @Test
    fun `the plan lists only benefits this app delivers`() {
        val bundle = setOf(
            "vehicles.multiple", "cloud.sync", "cloud.backup", "cloud.restore",
            "alerts.advanced", "professional.write", "professional.report",
        )
        val vehicles = listOf(R.string.premium_vehicle_benefit)
        val alerts = listOf(R.string.premium_benefit_radar_title, R.string.watch_title)
        val reports = listOf(R.string.garage_name, R.string.road_open_calculator)
        assertEquals(vehicles + alerts + reports, premiumCapabilityLabels(bundle))
        assertEquals(vehicles + alerts + reports, premiumBenefitLabels)
        assertEquals(alerts + reports, premiumCapabilityLabels(bundle - "vehicles.multiple"))
        assertEquals(vehicles + reports, premiumCapabilityLabels(bundle - "alerts.advanced"))
        assertEquals(emptyList<Int>(), premiumCapabilityLabels(bundle - "vehicles.multiple" - "alerts.advanced" - "professional.report"))
    }

    @Test
    fun `unknown capabilities never expose technical identifiers`() {
        assertEquals(emptyList<Int>(), premiumCapabilityLabels(setOf("invented.capability", "")))
    }

    @Test
    fun `store failure has a recoverable notice message`() {
        assertEquals(
            R.string.premium_store_failed,
            premiumNoticeMessageRes(PremiumNotice.STORE_FAILED),
        )
    }

    @Test
    fun `every notice has its own message`() {
        val messages = PremiumNotice.entries.map(::premiumNoticeMessageRes)
        assertEquals(PremiumNotice.entries.size, messages.toSet().size)
        assertTrue(premiumNoticeIsError(PremiumNotice.PURCHASE_DENIED))
        assertFalse(premiumNoticeIsError(PremiumNotice.PURCHASE_PENDING))
    }

    @Test
    fun `purchase phases describe the running step`() {
        assertNull(premiumPurchasePhaseRes(PremiumPurchasePhase.IDLE))
        assertEquals(R.string.premium_purchase_launching, premiumPurchasePhaseRes(PremiumPurchasePhase.LAUNCHING))
        assertEquals(R.string.premium_purchase_verifying, premiumPurchasePhaseRes(PremiumPurchasePhase.VERIFYING))
        assertEquals(R.string.premium_purchase_restoring, premiumPurchasePhaseRes(PremiumPurchasePhase.RESTORING))
    }

    @Test
    fun `plan labels come from the store billing period, never from plan ids`() {
        val month = StoreBillingPeriod(StoreBillingPeriod.PeriodUnit.MONTH, 1)
        val year = StoreBillingPeriod(StoreBillingPeriod.PeriodUnit.YEAR, 1)
        val week = StoreBillingPeriod(StoreBillingPeriod.PeriodUnit.WEEK, 1)
        val quarter = StoreBillingPeriod(StoreBillingPeriod.PeriodUnit.MONTH, 3)
        val days = StoreBillingPeriod(StoreBillingPeriod.PeriodUnit.DAY, 3)
        assertEquals(PremiumPlanLabel(R.string.premium_plan_title_month), premiumPlanTitle(month))
        assertEquals(PremiumPlanLabel(R.string.premium_plan_title_year), premiumPlanTitle(year))
        assertEquals(PremiumPlanLabel(R.string.premium_plan_title_week), premiumPlanTitle(week))
        assertEquals(PremiumPlanLabel(R.string.premium_plan_title_months, 3), premiumPlanTitle(quarter))
        assertEquals(PremiumPlanLabel(R.string.premium_plan_title_other), premiumPlanTitle(days))
        assertEquals(PremiumPlanLabel(R.string.premium_plan_title_other), premiumPlanTitle(null))
        assertEquals(PremiumPlanLabel(R.string.premium_plan_price_month), premiumPlanPrice(month))
        assertEquals(PremiumPlanLabel(R.string.premium_plan_price_year), premiumPlanPrice(year))
        assertEquals(PremiumPlanLabel(R.string.premium_plan_price_week), premiumPlanPrice(week))
        assertEquals(PremiumPlanLabel(R.string.premium_plan_price_every_months, 3), premiumPlanPrice(quarter))
        assertEquals(PremiumPlanLabel(R.string.premium_plan_price_other), premiumPlanPrice(days))
        assertEquals(PremiumPlanLabel(R.string.premium_plan_price_other), premiumPlanPrice(null))
        assertEquals(PremiumPlanLabel(R.string.premium_plan_price_suffix_month), premiumPlanPriceSuffix(month))
        assertEquals(PremiumPlanLabel(R.string.premium_plan_price_suffix_year), premiumPlanPriceSuffix(year))
        assertEquals(PremiumPlanLabel(R.string.premium_plan_price_suffix_week), premiumPlanPriceSuffix(week))
        assertEquals(PremiumPlanLabel(R.string.premium_plan_price_suffix_months, 3), premiumPlanPriceSuffix(quarter))
        assertEquals(PremiumPlanLabel(R.string.premium_plan_price_suffix_other), premiumPlanPriceSuffix(days))
        assertEquals(PremiumPlanLabel(R.string.premium_plan_price_suffix_other), premiumPlanPriceSuffix(null))
    }
}
