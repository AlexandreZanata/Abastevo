package com.anpfuel.app.ui.roadcost

import androidx.activity.ComponentActivity
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.test.ext.junit.runners.AndroidJUnit4
import com.anpfuel.app.R
import com.anpfuel.app.ui.premium.PremiumTeaser
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.domain.premium.StoreBillingPeriod
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** The calculator without Premium: what it would give, the store's price and what stays free. */
@RunWith(AndroidJUnit4::class)
class TripCalculatorLockedTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    private var premium = 0
    private var signIn = 0
    private var retry = 0

    private fun render(access: TripAccess, teaser: PremiumTeaser? = null) {
        compose.setContent {
            AnpFuelTheme(dynamicColor = false) {
                TripCalculatorContent(
                    ui = TripCalculatorUi(access = access, teaser = teaser),
                    actions = TripCalculatorActions(
                        onOpenPremium = { premium++ },
                        onSignIn = { signIn++ },
                        onRetryAccess = { retry++ },
                    ),
                )
            }
        }
    }

    private fun text(id: Int): String = compose.activity.getString(id)

    @Test fun showsTheBenefitsTheStorePriceAndTheFreeTolls() {
        render(TripAccess.LOCKED, PremiumTeaser("R$ 9,90", StoreBillingPeriod(StoreBillingPeriod.PeriodUnit.MONTH, 1), freeMonth = false))
        listOf(
            R.string.road_locked_title, R.string.road_benefit_fuel_tolls_title, R.string.road_benefit_extras_title,
            R.string.road_benefit_saved_title, R.string.road_free_tolls_title, R.string.road_free_tolls_body,
        ).forEach { compose.onNodeWithText(text(it)).assertExists() }
        compose.onNodeWithText("R$ 9,90").assertExists()
        compose.onNodeWithTag("trip-open-premium").performScrollTo().performClick()
        assertEquals(1, premium)
    }

    @Test fun withoutAStorePriceShowsNoPrice() {
        render(TripAccess.LOCKED)
        compose.onNodeWithText("R$", substring = true).assertDoesNotExist()
        compose.onNodeWithText(text(R.string.vehicle_view_premium), useUnmergedTree = true).assertExists()
    }

    @Test fun signedOutOffersSignInBesidePremium() {
        render(TripAccess.SIGNED_OUT)
        compose.onNodeWithTag("trip-open-premium").assertExists()
        compose.onNodeWithTag("trip-sign-in").performScrollTo().performClick()
        assertEquals(1, signIn)
    }

    @Test fun offlineOffersRetryAndNoSale() {
        render(TripAccess.OFFLINE)
        compose.onNodeWithText(text(R.string.road_access_offline)).assertExists()
        compose.onNodeWithText(text(R.string.driver_hub_retry)).performScrollTo().performClick()
        assertEquals(1, retry)
        compose.onNodeWithTag("trip-open-premium").assertDoesNotExist()
        compose.onNodeWithText(text(R.string.road_free_tolls_title)).assertExists()
    }
}
