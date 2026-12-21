package com.anpfuel.app.ui.premium

import androidx.compose.foundation.layout.width
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.test.assertContentDescriptionEquals
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.getUnclippedBoundsInRoot
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.anpfuel.app.R
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.domain.premium.PremiumState
import com.anpfuel.domain.premium.PremiumStatus
import com.anpfuel.domain.premium.StoreBillingPeriod
import com.anpfuel.domain.premium.StoreOffer
import com.anpfuel.domain.premium.StorePlan
import com.anpfuel.domain.premium.StoreProduct
import com.anpfuel.domain.premium.StoreProvider
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class PremiumStoreSectionTest {
    @get:Rule
    val compose = createComposeRule()

    private fun eligibleStatus(): PremiumStatus {
        val offer = StoreOffer(
            provider = StoreProvider.PLAY,
            products = listOf(StoreProduct("abastevo_premium", listOf("monthly", "yearly"))),
            accountBinding = "a".repeat(64),
            managementUrl = "https://play.google.com/store/account/subscriptions?package=com.abastevo",
        )
        return PremiumStatus(
            policyVersion = 1,
            state = PremiumState.NONE,
            reason = "no-purchase",
            capabilities = emptySet(),
            validUntil = null,
            retainedDataAccess = true,
            paymentsConfigured = true,
            managementUrl = PremiumStatus.MANAGEMENT_URL,
            storeOffers = listOf(offer),
        )
    }

    @Test
    fun unavailableStoreShowsRetryWithoutPurchaseDetails() {
        val status = eligibleStatus()
        var retries = 0
        compose.setContent {
            AnpFuelTheme {
                PremiumStoreSection(
                    state = PremiumUiState(signedOut = false, status = status, plansUnavailable = true),
                    onSubscribe = { error("Subscribe cannot be called without a store plan") },
                    onRetryPlans = { retries++ },
                )
            }
        }

        val resources = InstrumentationRegistry.getInstrumentation().targetContext.resources
        compose.onNodeWithText(resources.getString(R.string.premium_store_plans_unavailable)).assertIsDisplayed()
        compose.onNodeWithText(resources.getString(R.string.premium_store_plans_retry_hint)).assertIsDisplayed()
        compose.onNodeWithText(resources.getString(R.string.premium_store_billing_note)).assertDoesNotExist()
        compose.onNodeWithText(resources.getString(R.string.premium_vehicle_benefit)).assertDoesNotExist()
        compose.onNodeWithText(resources.getString(R.string.premium_trial_title)).assertDoesNotExist()
        compose.onNode(hasText(resources.getString(R.string.premium_store_subscribe)) and hasClickAction())
            .assertDoesNotExist()
        compose.onNodeWithText(resources.getString(R.string.action_retry)).performClick()
        compose.runOnIdle { assertEquals(1, retries) }
    }

    @Test
    fun smallScreenShowsBenefitAndEligibleTermsBeforePurchaseWithoutClaimingAccess() {
        val resources = InstrumentationRegistry.getInstrumentation().targetContext.resources
        val plan = StorePlan(
            "abastevo_premium", "monthly", "test-offer", "R$ 10,00",
            StoreBillingPeriod(StoreBillingPeriod.PeriodUnit.MONTH, 1), hasOneMonthFreeTrial = true,
        )
        val initial = PremiumUiState(signedOut = false, status = eligibleStatus(), plans = listOf(plan))
        val state = mutableStateOf(initial)
        var selected: StorePlan? = null
        compose.setContent {
            CompositionLocalProvider(LocalDensity provides Density(density = 1f, fontScale = 2f)) {
                AnpFuelTheme {
                    PremiumContent(
                        state = state.value,
                        onBack = {}, onSignIn = {}, onManageSubscription = {}, onRefresh = {},
                        onRestoreUnavailable = {}, onClearNotice = {}, onSubscribe = { selected = it },
                        modifier = Modifier.width(300.dp),
                    )
                }
            }
        }
        fun label(id: Int) = compose.onNodeWithText(resources.getString(id))
        val price = resources.getString(R.string.premium_plan_price_month, plan.formattedPrice)
        val renewal = resources.getString(R.string.premium_trial_renewal, price)
        label(R.string.premium_no_capabilities).assertDoesNotExist()
        label(R.string.premium_capabilities_title).assertDoesNotExist()
        label(R.string.premium_vehicle_benefit).performScrollTo().assertIsDisplayed()
        val heading = label(R.string.premium_trial_title)
        val terms = label(R.string.premium_trial_terms)
        val renewalPrice = compose.onNodeWithText(renewal)
        val startTrial = compose.onNode(hasText(resources.getString(R.string.premium_trial_start)) and hasClickAction())
        val subscribe = compose.onNode(hasText(resources.getString(R.string.premium_store_subscribe)) and hasClickAction())
        subscribe.assertDoesNotExist()
        heading.performScrollTo().assertIsDisplayed()
        renewalPrice.performScrollTo().assertIsDisplayed()
        terms.performScrollTo().assertIsDisplayed()
        assertTrue(heading.getUnclippedBoundsInRoot().bottom <= renewalPrice.getUnclippedBoundsInRoot().top)
        assertTrue(renewalPrice.getUnclippedBoundsInRoot().bottom <= terms.getUnclippedBoundsInRoot().top)
        assertTrue(terms.getUnclippedBoundsInRoot().bottom <= startTrial.getUnclippedBoundsInRoot().top)
        startTrial.performScrollTo().assertIsDisplayed().performClick()
        compose.runOnIdle {
            assertEquals(plan, selected)
            state.value = initial.copy(plans = listOf(plan.copy(hasOneMonthFreeTrial = false)))
        }
        startTrial.assertDoesNotExist()
        heading.assertDoesNotExist()
        terms.assertDoesNotExist()
        val compactMonthlyPrice = "${plan.formattedPrice} ${resources.getString(R.string.premium_plan_price_suffix_month)}"
        compose.onNodeWithText(compactMonthlyPrice).performScrollTo().assertIsDisplayed()
            .assertContentDescriptionEquals(price)
        subscribe.performScrollTo().assertIsDisplayed()
        compose.runOnIdle { state.value = initial.copy(storePending = true) }
        subscribe.assertDoesNotExist()
        startTrial.assertDoesNotExist()
        heading.assertDoesNotExist()
        label(R.string.premium_vehicle_benefit).assertDoesNotExist()
        label(R.string.premium_purchase_pending).performScrollTo().assertIsDisplayed()
        compose.runOnIdle {
            state.value = initial.copy(
                status = eligibleStatus().copy(state = PremiumState.ACTIVE, capabilities = setOf("vehicles.multiple")),
            )
        }
        // The active plan repeats the benefit that was sold, and only that one.
        label(R.string.premium_capabilities_title).performScrollTo().assertIsDisplayed()
        label(R.string.premium_vehicle_benefit).performScrollTo().assertIsDisplayed()
        subscribe.assertDoesNotExist()
        startTrial.assertDoesNotExist()
        heading.assertDoesNotExist()
    }

    @Test
    fun onlyEligiblePlanShowsTrialAndBusyOrMissingOfferCannotStartIt() {
        val resources = InstrumentationRegistry.getInstrumentation().targetContext.resources
        val monthly = StorePlan("abastevo_premium", "monthly", "trial", "R$ 12,49", StoreBillingPeriod.parse("P1M"), true)
        val yearly = StorePlan("abastevo_premium", "yearly", "base", "R$ 98,90", StoreBillingPeriod.parse("P1Y"))
        val initial = PremiumUiState(signedOut = false, status = eligibleStatus(), plans = listOf(monthly, yearly))
        val state = mutableStateOf(initial)
        var selected: StorePlan? = null
        compose.setContent {
            AnpFuelTheme(darkTheme = true, dynamicColor = false) {
                PremiumContent(
                    state = state.value, onBack = {}, onSignIn = {}, onManageSubscription = {}, onRefresh = {},
                    onRestoreUnavailable = {}, onClearNotice = {}, onSubscribe = { selected = it },
                )
            }
        }
        fun action(id: Int) = compose.onNode(hasText(resources.getString(id)) and hasClickAction())
        val trial = action(R.string.premium_trial_start)
        val base = action(R.string.premium_store_subscribe)
        val monthlyPrice = resources.getString(R.string.premium_plan_price_month, monthly.formattedPrice)
        compose.onNodeWithText(resources.getString(R.string.premium_trial_renewal, monthlyPrice)).performScrollTo().assertIsDisplayed()
        trial.performScrollTo().performClick()
        compose.runOnIdle { assertEquals(monthly, selected) }
        val compactYearlyPrice = "${yearly.formattedPrice} ${resources.getString(R.string.premium_plan_price_suffix_year)}"
        val yearlyPrice = resources.getString(R.string.premium_plan_price_year, yearly.formattedPrice)
        compose.onNodeWithText(compactYearlyPrice).performScrollTo().assertIsDisplayed()
            .assertContentDescriptionEquals(yearlyPrice)
        base.performScrollTo().performClick()
        compose.runOnIdle {
            assertEquals(yearly, selected)
            state.value = initial.copy(purchasePhase = PremiumPurchasePhase.LAUNCHING)
        }
        trial.assertIsNotEnabled()
        base.assertIsNotEnabled()
        compose.runOnIdle { state.value = initial.copy(plansLoading = true) }
        trial.assertDoesNotExist()
        base.assertDoesNotExist()
        compose.runOnIdle { state.value = initial.copy(status = eligibleStatus().copy(storeOffers = emptyList())) }
        trial.assertDoesNotExist()
        base.assertDoesNotExist()
    }
}
