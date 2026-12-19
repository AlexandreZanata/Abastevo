package com.anpfuel.app.ui.home

import android.content.res.Configuration
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.test.assertHasClickAction
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onAllNodesWithTag
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.anpfuel.app.R
import com.anpfuel.app.navigation.Routes
import com.anpfuel.app.ui.model.AveragePriceUiModel
import com.anpfuel.app.ui.premium.PremiumTeaser
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.domain.premium.StoreBillingPeriod
import com.anpfuel.domain.state.DataReadinessState
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.SurveyWeek
import java.util.Locale
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** B-BR-STORE-15: the Explorar Premium offer card on a device. */
@RunWith(AndroidJUnit4::class)
class HomePremiumOfferCardTest {

    @get:Rule
    val composeTestRule = createComposeRule()

    private val context = InstrumentationRegistry.getInstrumentation().targetContext
    private val month = StoreBillingPeriod(StoreBillingPeriod.PeriodUnit.MONTH, 1)
    private val freeMonth = PremiumTeaser("R$ 10,00", month, freeMonth = true)

    private fun showHome(
        offer: PremiumTeaser?,
        alertOfferDue: Boolean = false,
        onNavigate: (String) -> Unit = {},
        onClose: () -> Unit = {},
    ) {
        composeTestRule.setContent {
            val density = LocalDensity.current
            CompositionLocalProvider(LocalDensity provides Density(density.density, 2f)) {
                AnpFuelTheme(darkTheme = false, dynamicColor = false) {
                    HomeContent(
                        uiState = HomeUiState(
                            isLoading = false,
                            readiness = DataReadinessState.READY,
                            hasCachedData = true,
                            hasLocation = true,
                            hasVehicle = true,
                            municipality = "Curitiba",
                            state = BrazilianState.PARANA,
                            surveyWeek = SurveyWeek.fromIsoDates("2026-06-07", "2026-06-13"),
                            prices = listOf(AveragePriceUiModel(
                                fuelProduct = FuelProduct.ETHANOL,
                                averageFormatted = "R$ 3,42",
                                minimumFormatted = "R$ 3,10",
                                maximumFormatted = "R$ 3,80",
                                stationCount = 42,
                            )),
                            alertOfferDue = alertOfferDue,
                            premiumOffer = offer,
                        ),
                        canAskForAlerts = true,
                        onClosePremiumOffer = onClose,
                        darkTheme = false,
                        onNavigate = onNavigate,
                        onRefresh = {},
                        onRetry = {},
                        onWeekChanged = {},
                        includeSurveyWeekChip = false,
                    )
                }
            }
        }
    }

    @Test
    fun offerTakesTheBenefitsPlaceAndOpensPremium() {
        val routes = mutableListOf<String>()
        var closed = 0
        showHome(freeMonth, onNavigate = { routes += it }, onClose = { closed++ })

        composeTestRule.onNodeWithText(context.getString(R.string.home_premium_offer_title)).performScrollTo().assertIsDisplayed()
        composeTestRule.onNodeWithText(context.getString(R.string.home_benefit_trust)).assertDoesNotExist()
        val price = context.getString(R.string.premium_store_trial_then, context.getString(R.string.premium_plan_price_month, "R$ 10,00"))
        composeTestRule.onNodeWithText(price).performScrollTo().assertIsDisplayed()
        composeTestRule.onNodeWithTag("home_premium_offer_open").performScrollTo().assertHasClickAction().performClick()

        assertEquals(listOf(Routes.PREMIUM), routes)
        assertEquals(1, closed)
    }

    @Test
    fun closingTheOfferAsksToHideIt() {
        var closed = 0
        showHome(PremiumTeaser("R$ 10,00", month, freeMonth = false), onClose = { closed++ })

        composeTestRule.onNodeWithText(context.getString(R.string.vehicle_view_premium)).performScrollTo().assertIsDisplayed()
        composeTestRule.onNodeWithTag("home_premium_offer_dismiss").performScrollTo().performClick()
        assertEquals(1, closed)
    }

    @Test
    fun alertOfferGoesFirst() {
        showHome(freeMonth, alertOfferDue = true)

        composeTestRule.onNodeWithTag("home_alert_offer").performScrollTo().assertIsDisplayed()
        composeTestRule.onNodeWithTag("home_premium_offer").assertDoesNotExist()
    }

    @Test
    fun cardFitsEveryLocaleAtLargeText() {
        val locales = listOf("en", "pt-BR", "es", "de", "fr", "ja", "ru", "zh-CN").map(Locale::forLanguageTag)
        composeTestRule.setContent {
            val density = LocalDensity.current
            CompositionLocalProvider(LocalDensity provides Density(density.density, 2f)) {
                AnpFuelTheme(darkTheme = false, dynamicColor = false) {
                    Column(Modifier.verticalScroll(rememberScrollState()), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        locales.forEach { locale ->
                            val config = Configuration(context.resources.configuration).apply { setLocale(locale) }
                            val localized = context.createConfigurationContext(config)
                            CompositionLocalProvider(LocalContext provides localized, LocalConfiguration provides config) {
                                HomePremiumOfferCard(freeMonth, onOpen = {}, onDismiss = {})
                            }
                        }
                    }
                }
            }
        }

        val buttons = composeTestRule.onAllNodesWithTag("home_premium_offer_open")
        locales.forEachIndexed { index, locale ->
            val localized = context.createConfigurationContext(Configuration(context.resources.configuration).apply { setLocale(locale) })
            composeTestRule.onNodeWithText(localized.getString(R.string.home_premium_offer_title)).performScrollTo().assertIsDisplayed()
            composeTestRule.onNodeWithText(localized.getString(R.string.premium_offer_try_free)).performScrollTo().assertIsDisplayed()
            buttons[index].performScrollTo().assertIsDisplayed().assertHasClickAction()
        }
    }
}
