package com.anpfuel.app.ui.home

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue

import androidx.compose.ui.test.assertHasClickAction
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onFirst
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.unit.Density
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.anpfuel.app.R
import com.anpfuel.app.mapper.FuelProductI18n
import com.anpfuel.app.navigation.Routes
import com.anpfuel.app.ui.model.AveragePriceUiModel
import com.anpfuel.app.ui.model.TankFillCostEstimateUiModel
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.application.usecase.onboarding.FirstSurveyPhase
import com.anpfuel.application.usecase.onboarding.FirstSurveyState
import com.anpfuel.application.error.AppError
import com.anpfuel.domain.model.SurveyWeekCatalogEntry
import com.anpfuel.domain.rule.NewerSurveyWeek
import com.anpfuel.domain.model.TankFillCostUnitPriceSource
import com.anpfuel.domain.state.DataReadinessState
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.DomainId
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.SurveyWeek
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class HomeScreenTest {

    @get:Rule
    val composeTestRule = createComposeRule()

    /** B-BR-APP-SURVEY-07: two weeks on the screen, each one with its dates and its source. */
    @Test
    fun serverAveragesSayWhereTheyComeFromAndKeepTheLastGoodWeek() {
        val shown = SurveyWeek.fromIsoDates("2026-06-07", "2026-06-13")
        val newer = SurveyWeek.fromIsoDates("2026-06-14", "2026-06-20")
        val state = HomeUiState(
            isLoading = false,
            readiness = DataReadinessState.READY,
            hasCachedData = true,
            hasLocation = true,
            municipality = "Curitiba",
            state = BrazilianState.PARANA,
            surveyWeek = shown,
            newerWeek = NewerSurveyWeek(newer, NewerSurveyWeek.Reason.UNREADABLE),
            prices = listOf(AveragePriceUiModel(FuelProduct.ETHANOL, "R$ 4,35", "R$ 4,19", "R$ 4,59", 12)),
            serverPrices = listOf(AveragePriceUiModel(FuelProduct.ETHANOL, "R$ 4,29", "R$ 4,09", "R$ 4,49", 11)),
        )
        composeTestRule.setContent {
            AnpFuelTheme {
                HomeContent(state, false, onNavigate = {}, onRefresh = {}, onRetry = {}, onWeekChanged = {}, includeSurveyWeekChip = false)
            }
        }

        val context = InstrumentationRegistry.getInstrumentation().targetContext
        composeTestRule.onNodeWithText(context.getString(R.string.home_averages_by_server), substring = true).assertExists()
        composeTestRule.onNodeWithText(context.getString(R.string.home_averages_by_anp), substring = true).assertExists()
        composeTestRule.onNode(hasText("R$ 4,29") and hasText(context.getString(R.string.home_source_server))).assertExists()
        composeTestRule.onNode(hasText("R$ 4,35") and hasText(context.getString(R.string.home_reference_source))).assertExists()
    }

    /** B-BR-APP-SURVEY-05 */
    @Test
    fun aNewerWeekThatCouldNotBeReadIsToldAboveTheLastGoodPrices() {
        val shown = SurveyWeek.fromIsoDates("2026-06-07", "2026-06-13")
        val newer = SurveyWeek.fromIsoDates("2026-06-14", "2026-06-20")
        val state = HomeUiState(
            isLoading = false,
            readiness = DataReadinessState.STALE,
            hasCachedData = true,
            hasLocation = true,
            municipality = "Curitiba",
            state = BrazilianState.PARANA,
            surveyWeek = shown,
            newerWeek = NewerSurveyWeek(newer, NewerSurveyWeek.Reason.UNREADABLE),
            syncError = AppError.SyncParseError,
            prices = listOf(AveragePriceUiModel(FuelProduct.ETHANOL, "R$ 4,35", "R$ 4,19", "R$ 4,59", 12)),
        )
        composeTestRule.setContent {
            AnpFuelTheme {
                HomeContent(state, false, onNavigate = {}, onRefresh = {}, onRetry = {}, onWeekChanged = {}, includeSurveyWeekChip = false)
            }
        }

        composeTestRule.onNodeWithTag("home_newer_week").assertIsDisplayed()
        composeTestRule.onNodeWithText("R$ 4,35", substring = true).assertExists()
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        // The notice says it all: no second line about the same file, and no general doubt about the data.
        composeTestRule.onNodeWithTag("home_sync_error").assertDoesNotExist()
        composeTestRule.onNodeWithText(context.getString(R.string.banner_stale_data)).assertDoesNotExist()
        composeTestRule.onNodeWithText(context.getString(R.string.onboarding_action_sync_now)).assertExists()
    }

    @Test
    fun showsMunicipalityPricesWhenDataIsAvailable() {
        composeTestRule.setContent {
            AnpFuelTheme {
                HomeContent(
                    uiState = HomeUiState(
                        isLoading = false,
                        readiness = DataReadinessState.READY,
                        hasCachedData = true,
                        hasLocation = true,
                        municipality = "Curitiba",
                        state = BrazilianState.PARANA,
                        surveyWeek = SurveyWeek.fromIsoDates("2026-06-07", "2026-06-13"),
                        prices = listOf(
                            AveragePriceUiModel(
                                fuelProduct = FuelProduct.ETHANOL,
                                averageFormatted = "R$ 3,42",
                                minimumFormatted = "R$ 3,10",
                                maximumFormatted = "R$ 3,80",
                                stationCount = 42,
                            ),
                        ),
                    ),
                    darkTheme = false,
                    onNavigate = {},
                    onRefresh = {},
                    onRetry = {},
                    onWeekChanged = {},
                    includeSurveyWeekChip = false,
                )
            }
        }

        composeTestRule.onNodeWithText("Curitiba, PR").assertIsDisplayed()
        composeTestRule.onNodeWithText("R$ 3,42", substring = true).performScrollTo().assertIsDisplayed()
    }

    @Test
    fun tappingFuelCardOpensStationListForThatFuel() {
        var navigatedRoute: String? = null

        composeTestRule.setContent {
            AnpFuelTheme {
                HomeContent(
                    uiState = HomeUiState(
                        isLoading = false,
                        readiness = DataReadinessState.READY,
                        hasCachedData = true,
                        hasLocation = true,
                        municipality = "Curitiba",
                        state = BrazilianState.PARANA,
                        surveyWeek = SurveyWeek.fromIsoDates("2026-06-07", "2026-06-13"),
                        prices = listOf(
                            AveragePriceUiModel(
                                fuelProduct = FuelProduct.ETHANOL,
                                averageFormatted = "R$ 3,42",
                                minimumFormatted = "R$ 3,10",
                                maximumFormatted = "R$ 3,80",
                                stationCount = 42,
                            ),
                        ),
                    ),
                    darkTheme = false,
                    onNavigate = { route -> navigatedRoute = route },
                    onRefresh = {},
                    onRetry = {},
                    onWeekChanged = {},
                    includeSurveyWeekChip = false,
                )
            }
        }

        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val fuelLabel = context.getString(FuelProductI18n.toStringRes(FuelProduct.ETHANOL))
        val cardDescription = context.getString(R.string.a11y_fuel_price_card, fuelLabel, "R$ 3,42")

        composeTestRule.onNodeWithContentDescription(cardDescription).performScrollTo().performClick()

        assertEquals(Routes.stations(FuelProduct.ETHANOL), navigatedRoute)
    }

    @Test
    fun showsEmptyStateWhenNoCachedData() {
        val routes = mutableListOf<String>()
        composeTestRule.setContent {
            AnpFuelTheme {
                HomeContent(
                    uiState = HomeUiState(
                        isLoading = false,
                        readiness = DataReadinessState.EMPTY,
                        hasCachedData = false,
                    ),
                    darkTheme = false,
                    onNavigate = { routes.add(it) },
                    onRefresh = {},
                    onRetry = {},
                    onWeekChanged = {},
                    includeSurveyWeekChip = false,
                )
            }
        }

        val context = InstrumentationRegistry.getInstrumentation().targetContext
        composeTestRule.onNodeWithText(context.getString(R.string.home_empty_message))
            .performScrollTo().assertIsDisplayed()
        assertEquals(emptyList<String>(), routes)
        composeTestRule.onNodeWithText(context.getString(R.string.home_choose_survey_week))
            .assertIsDisplayed().assertHasClickAction().performClick()
        composeTestRule.runOnIdle { assertEquals(listOf(Routes.WEEK_PICKER), routes) }
        composeTestRule.onNodeWithText(context.getString(R.string.home_hero_contribute))
            .performScrollTo().assertIsDisplayed()
    }

    /** B-BR-FIRST-01: Back from the first city list reaches Home before the survey does. */
    @Test
    fun emptyHomeExplainsTheFirstDownloadAndLetsAFailureBeRetried() {
        var retried = 0
        val routes = mutableListOf<String>()
        var survey by mutableStateOf(FirstSurveyState(FirstSurveyPhase.DISCOVERING))
        composeTestRule.setContent {
            AnpFuelTheme {
                HomeContent(
                    uiState = HomeUiState(
                        isLoading = false,
                        readiness = DataReadinessState.EMPTY,
                        hasCachedData = false,
                        firstSurvey = survey,
                    ),
                    darkTheme = false,
                    onNavigate = { routes.add(it) },
                    onRefresh = {},
                    onRetry = {},
                    onWeekChanged = {},
                    includeSurveyWeekChip = false,
                    onRetryFirstSurvey = { retried++ },
                )
            }
        }
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        composeTestRule.onNodeWithText(context.getString(R.string.onboarding_survey_finding)).assertIsDisplayed()
        composeTestRule.onNodeWithText(context.getString(R.string.home_choose_survey_week)).assertDoesNotExist()

        // Without a known week, changing it is not an answer to the failure.
        composeTestRule.runOnIdle { survey = FirstSurveyState(FirstSurveyPhase.FAILED) }
        composeTestRule.onNodeWithText(context.getString(R.string.onboarding_survey_change)).assertDoesNotExist()

        val week = SurveyWeekCatalogEntry.create(
            surveyWeek = SurveyWeek.fromIsoDates("2026-11-08", "2026-11-14"),
            summaryUrl = "https://example.invalid/summary",
            stationUrl = "https://example.invalid/stations",
        )
        composeTestRule.runOnIdle {
            survey = FirstSurveyState(FirstSurveyPhase.FAILED, catalog = listOf(week), selected = week)
        }
        composeTestRule.onNodeWithText(context.getString(R.string.action_retry)).performScrollTo().performClick()
        composeTestRule.onNodeWithText(context.getString(R.string.onboarding_survey_change)).performScrollTo().performClick()
        composeTestRule.runOnIdle {
            assertEquals(1, retried)
            assertEquals(listOf(Routes.WEEK_PICKER), routes)
        }
    }

    @Test
    fun importedWeekOffersCityWithoutAnotherDownload() {
        var route: String? = null
        composeTestRule.setContent {
            AnpFuelTheme {
                HomeContent(
                    uiState = HomeUiState(
                        isLoading = false,
                        readiness = DataReadinessState.READY,
                        hasCachedData = true,
                        hasLocation = false,
                    ),
                    darkTheme = false,
                    onNavigate = { route = it },
                    onRefresh = {},
                    onRetry = {},
                    onWeekChanged = {},
                    includeSurveyWeekChip = false,
                )
            }
        }
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        composeTestRule.onNodeWithText(context.getString(R.string.home_choose_survey_week))
            .assertDoesNotExist()
        composeTestRule.onNodeWithText(context.getString(R.string.onboarding_setup_manual))
            .assertIsDisplayed().performClick()
        composeTestRule.runOnIdle { assertEquals(Routes.LOCATION, route) }
    }

    @Test
    fun showsCommunityHeroWhenNoVehiclesAreRegistered() {
        composeTestRule.setContent {
            AnpFuelTheme {
                HomeContent(
                    uiState = HomeUiState(
                        isLoading = false,
                        readiness = DataReadinessState.READY,
                        hasCachedData = true,
                        hasLocation = true,
                        municipality = "Curitiba",
                        state = BrazilianState.PARANA,
                        surveyWeek = SurveyWeek.fromIsoDates("2026-06-07", "2026-06-13"),
                        prices = emptyList(),
                        tankFillCostEstimates = emptyList(),
                    ),
                    darkTheme = false,
                    onNavigate = {},
                    onRefresh = {},
                    onRetry = {},
                    onWeekChanged = {},
                    includeSurveyWeekChip = false,
                )
            }
        }

        val context = InstrumentationRegistry.getInstrumentation().targetContext
        composeTestRule.onNodeWithText(context.getString(R.string.home_hero_title))
            .performScrollTo().assertIsDisplayed()
        composeTestRule.onNodeWithTag("home_vehicle_carousel").assertDoesNotExist()
    }

    @Test
    fun showsTankFillCostCardWhenVehicleRegistered() {
        composeTestRule.setContent {
            AnpFuelTheme {
                HomeContent(
                    uiState = HomeUiState(
                        isLoading = false,
                        readiness = DataReadinessState.READY,
                        hasCachedData = true,
                        hasLocation = true,
                        municipality = "Curitiba",
                        state = BrazilianState.PARANA,
                        surveyWeek = SurveyWeek.fromIsoDates("2026-06-07", "2026-06-13"),
                        prices = emptyList(),
                        tankFillCostEstimates = listOf(
                            TankFillCostEstimateUiModel(
                                vehicleId = DomainId.generate(),
                                displayName = "Gol",
                                tankCapacityLiters = 50,
                                tankCapacityLitersLabel = "50",
                                fuelProduct = FuelProduct.GASOLINE_REGULAR,
                                totalCostFormatted = "R$ 274,50",
                                stationDisplayName = null,
                                stationNavigationQuery = null,
                                unitPriceSource = TankFillCostUnitPriceSource.CHEAPEST_STATION,
                            ),
                        ),
                    ),
                    darkTheme = false,
                    onNavigate = {},
                    onRefresh = {},
                    onRetry = {},
                    onWeekChanged = {},
                    includeSurveyWeekChip = false,
                )
            }
        }

        composeTestRule.onNodeWithTag("home_vehicle_carousel").performScrollTo()
        composeTestRule.onNodeWithContentDescription("Gol", substring = true).assertIsDisplayed()
        composeTestRule.onNodeWithContentDescription("R$ 274,50", substring = true).assertIsDisplayed()
    }

    @Test
    fun heroContributionOpensCaptureWithoutAStationTarget() {
        var route: String? = null
        showCommercialHome(onNavigate = { route = it })
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        composeTestRule.onNodeWithText(context.getString(R.string.home_hero_contribute)).performClick()
        composeTestRule.runOnIdle { assertEquals(Routes.CAPTURE, route) }
    }

    @Test
    fun citySelectorOpensExistingLocationJourney() {
        var route: String? = null
        showCommercialHome(onNavigate = { route = it })
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val cityLabel = context.getString(R.string.home_location_format, "Curitiba", BrazilianState.PARANA.abbreviation)
        composeTestRule.onNode(hasText(cityLabel) and hasClickAction()).performClick()
        composeTestRule.runOnIdle { assertEquals(Routes.LOCATION, route) }
    }

    @Test
    fun darkThemeShowsTheFuelSourceWithoutRepeatingTheFullAttribution() {
        var route: String? = null
        showCommercialHome(darkTheme = true, onNavigate = { route = it })
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        composeTestRule.onNodeWithText(context.getString(R.string.prices_anp_attribution))
            .assertDoesNotExist()
        val fuelLabel = context.getString(FuelProductI18n.toStringRes(FuelProduct.ETHANOL))
        val description = context.getString(R.string.a11y_fuel_price_card, fuelLabel, "R$ 3,42")
        val fuelCard = composeTestRule.onNodeWithContentDescription(description)
        fuelCard.performScrollTo().assertHasClickAction()
        composeTestRule.onNode(
            hasText(context.getString(R.string.home_reference_source)) and
                hasAnyAncestor(hasContentDescription(description)),
            useUnmergedTree = true,
        ).assertIsDisplayed()
        fuelCard.performClick()
        assertEquals(Routes.stations(FuelProduct.ETHANOL), route)
    }

    @Test
    fun largeFontKeepsContributionAndPriceCardsReachable() {
        showCommercialHome(fontScale = 2f)
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        composeTestRule.onNodeWithText(context.getString(R.string.home_hero_contribute))
            .performScrollTo().assertIsDisplayed()
        val benefitBounds = listOf(
            R.string.home_benefit_savings,
            R.string.home_benefit_community,
            R.string.home_benefit_trust,
        ).map { title ->
            composeTestRule.onAllNodesWithText(context.getString(title)).onFirst()
                .performScrollTo().assertIsDisplayed().fetchSemanticsNode().boundsInRoot
        }
        benefitBounds.zipWithNext().forEach { (left, right) ->
            assertEquals(left.width, right.width, 1f)
        }
        assertEquals(
            benefitBounds[1].center.x - benefitBounds[0].center.x,
            benefitBounds[2].center.x - benefitBounds[1].center.x,
            1f,
        )
        composeTestRule.onNodeWithText("R$ 3,42").performScrollTo().assertIsDisplayed()
    }

    @Test
    fun alertOfferTakesTheBenefitsPlaceAndAnswersBothActions() {
        var enabled = 0
        var dismissed = 0
        showCommercialHome(fontScale = 2f, alertOfferDue = true, canAskForAlerts = true,
            onEnableAlerts = { enabled++ }, onCloseAlertOffer = { dismissed++ })
        val context = InstrumentationRegistry.getInstrumentation().targetContext

        composeTestRule.onNodeWithText(context.getString(R.string.home_alert_offer_title, "Curitiba"))
            .performScrollTo().assertIsDisplayed()
        composeTestRule.onNodeWithText(context.getString(R.string.home_benefit_trust)).assertDoesNotExist()
        composeTestRule.onNodeWithText(context.getString(R.string.weekly_alert_allow)).performScrollTo().performClick()
        composeTestRule.onNodeWithTag("home_alert_offer_dismiss").performScrollTo().performClick()

        assertEquals(1, enabled)
        assertEquals(1, dismissed)
    }

    @Test
    fun alertOfferStaysHiddenWhenAndroidCannotAsk() {
        showCommercialHome(alertOfferDue = true, canAskForAlerts = false)
        val context = InstrumentationRegistry.getInstrumentation().targetContext

        composeTestRule.onNodeWithTag("home_alert_offer").assertDoesNotExist()
        composeTestRule.onAllNodesWithText(context.getString(R.string.home_benefit_trust)).onFirst().assertExists()
    }

    private fun showCommercialHome(
        darkTheme: Boolean = false,
        fontScale: Float = 1f,
        alertOfferDue: Boolean = false,
        canAskForAlerts: Boolean = false,
        onEnableAlerts: () -> Unit = {},
        onCloseAlertOffer: () -> Unit = {},
        onNavigate: (String) -> Unit = {},
    ) {
        composeTestRule.setContent {
            val density = LocalDensity.current
            CompositionLocalProvider(LocalDensity provides Density(density.density, fontScale)) {
                AnpFuelTheme(darkTheme = darkTheme, dynamicColor = false) {
                    HomeContent(
                        uiState = HomeUiState(
                            isLoading = false,
                            readiness = DataReadinessState.READY,
                            hasCachedData = true,
                            hasLocation = true,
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
                        ),
                        canAskForAlerts = canAskForAlerts,
                        onEnableAlerts = onEnableAlerts,
                        onCloseAlertOffer = onCloseAlertOffer,
                        darkTheme = darkTheme,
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
    @Test fun communityFailureRetainsPriceAndOffersRetry() {
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        var retries = 0
        composeTestRule.setContent {
            AnpFuelTheme {
                HomeContent(
                    HomeUiState(
                        priceSource = HomePriceSource.COMMUNITY, isLoading = false,
                        hasLocation = true, municipality = "Synthetic city", state = BrazilianState.MATO_GROSSO,
                        hasCachedData = false, showBenefits = false, communityFailed = true, communityStale = true,
                        communityPrices = listOf(AveragePriceUiModel(FuelProduct.ETHANOL, "R$ 4,500", "R$ 4,000", "R$ 5,000", 65)),
                    ),
                    false, {}, {}, { retries++ }, {}, includeSurveyWeekChip = false,
                )
            }
        }
        composeTestRule.onNodeWithText("R$ 4,500").performScrollTo().assertIsDisplayed()
        composeTestRule.onNodeWithText(context.getString(R.string.feed_cached_hint)).performScrollTo().assertIsDisplayed()
        composeTestRule.onNodeWithText(context.getString(R.string.feed_retry)).performScrollTo().performClick()
        assertEquals(1, retries)
    }

    @Test fun communitySourceWorksWithoutANPCacheAndKeepsThreePriceFilters() {
        val context=androidx.test.platform.app.InstrumentationRegistry.getInstrumentation().targetContext
        composeTestRule.setContent {
            var sort by androidx.compose.runtime.remember { androidx.compose.runtime.mutableStateOf(HomePriceSortOrder.DEFAULT) }
            AnpFuelTheme { HomeContent(HomeUiState(priceSource=HomePriceSource.COMMUNITY,isLoading=false,hasLocation=true,
                municipality="Synthetic city",state=BrazilianState.MATO_GROSSO,hasCachedData=false,showBenefits=false,
                communityPrices=listOf(AveragePriceUiModel(FuelProduct.ETHANOL,"R$ 4,500","R$ 4,000","R$ 5,000",65,
                    com.anpfuel.domain.community.CommunityConfirmationCounts(19, 0, 7))),priceSort=sort),
                false,{}, {}, {}, {},includeSurveyWeekChip=false,onPriceSortChanged={sort=it}) }
        }
        composeTestRule.onNodeWithText("R$ 4,500").assertExists()
        composeTestRule.onNodeWithContentDescription(context.getString(R.string.community_confirmation_count, "19")).assertExists()
        composeTestRule.onNodeWithText(context.getString(R.string.home_filter_button)).performScrollTo().performClick()
        composeTestRule.onNodeWithText(context.getString(R.string.home_filter_lowest)).performClick()
        composeTestRule.onNodeWithText("R$ 4,000").assertExists()
        composeTestRule.onNodeWithContentDescription(context.getString(R.string.community_confirmation_count, "0")).assertExists()
        composeTestRule.onNodeWithText(context.getString(R.string.home_filter_button)).performScrollTo().performClick()
        composeTestRule.onNodeWithText(context.getString(R.string.home_filter_highest)).performClick()
        composeTestRule.onNodeWithText("R$ 5,000").assertExists()
        composeTestRule.onNodeWithContentDescription(context.getString(R.string.community_confirmation_count, "7")).assertExists()
    }

}
