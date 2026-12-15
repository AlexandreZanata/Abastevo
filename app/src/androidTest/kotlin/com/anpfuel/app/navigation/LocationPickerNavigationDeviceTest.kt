package com.anpfuel.app.navigation

import androidx.activity.ComponentActivity
import androidx.compose.material3.Text
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.navigation.NavHostController
import androidx.navigation.compose.NavHost
import androidx.navigation.compose.composable
import androidx.navigation.compose.rememberNavController
import androidx.test.ext.junit.runners.AndroidJUnit4
import com.anpfuel.app.R
import com.anpfuel.app.ui.location.LocationPickerContent
import com.anpfuel.app.ui.location.LocationPickerStep
import com.anpfuel.app.ui.location.LocationPickerUiState
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.application.usecase.location.CatalogMunicipalityItem
import com.anpfuel.application.usecase.onboarding.FirstSurveyPhase
import com.anpfuel.application.usecase.onboarding.FirstSurveyState
import com.anpfuel.domain.model.MunicipalitySearchResult
import com.anpfuel.domain.model.SurveyWeekCatalogEntry
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.DataAvailability
import com.anpfuel.domain.valueobject.SurveyWeek
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** The real controller and picker UI with a local catalog and no permission or repository access. */
@RunWith(AndroidJUnit4::class)
class LocationPickerNavigationDeviceTest {
    @get:Rule
    val compose = createAndroidComposeRule<ComponentActivity>()

    private lateinit var controller: NavHostController
    private var homeResumes = 0
    private val city = "Cidade Exemplo"
    private val match = "Outra Cidade"

    private val week = SurveyWeekCatalogEntry.create(
        surveyWeek = SurveyWeek.fromIsoDates("2026-11-08", "2026-11-14"),
        summaryUrl = "https://example.invalid/summary",
        stationUrl = "https://example.invalid/stations",
    )
    private val failedSurvey = FirstSurveyState(FirstSurveyPhase.FAILED, catalog = listOf(week), selected = week)

    /** A city already tapped while the first survey downloads (B-BR-FIRST-01). */
    private var awaitingSurvey by mutableStateOf(false)

    private fun launchPicker() {
        compose.setContent {
            controller = rememberNavController()
            AnpFuelTheme(dynamicColor = false) {
                NavHost(controller, startDestination = Routes.ONBOARDING) {
                    composable(Routes.ONBOARDING) { Text(Routes.ONBOARDING) }
                    composable(Routes.HOME) {
                        LifecycleEventEffect(Lifecycle.Event.ON_RESUME) { homeResumes++ }
                        Text(Routes.HOME)
                    }
                    composable(Routes.LOCATION) {
                        var step by remember { mutableStateOf<LocationPickerStep>(LocationPickerStep.StateList) }
                        LocationPickerContent(
                            uiState = LocationPickerUiState(
                                step = step,
                                isLoading = false,
                                states = listOf(BrazilianState.MATO_GROSSO),
                                municipalities = listOf(CatalogMunicipalityItem(city, DataAvailability.NEVER_IN_ANP)),
                                cityMatches = listOf(MunicipalitySearchResult(match, BrazilianState.SAO_PAULO, DataAvailability.HAS_DATA)),
                                firstSurvey = failedSurvey,
                                isAwaitingFirstSurvey = awaitingSurvey,
                            ),
                            onNavigateBack = { controller.popBackStack() },
                            onStateSelected = { step = LocationPickerStep.MunicipalityList(it) },
                            onBackToStates = { step = LocationPickerStep.StateList },
                            onMunicipalitySelected = { controller.returnHomeAfterCitySelection() },
                            onRetry = {},
                            onStateSearchQueryChange = {},
                            onMunicipalitySearchQueryChange = {},
                            onUseCurrentLocation = { error("No device location needed") },
                            onStopAwaitingFirstSurvey = { awaitingSurvey = false },
                            onCityMatchSelected = { controller.returnHomeAfterCitySelection() },
                        )
                    }
                }
            }
        }
        compose.runOnIdle { controller.openFirstCityPicker() }
        compose.onNodeWithText("MT").assertIsDisplayed()
        compose.runOnIdle {
            assertEquals(Routes.HOME, controller.previousBackStackEntry?.destination?.route)
            // Home's permission prompt runs only on resume, never while choosing a city.
            assertEquals(0, homeResumes)
        }
    }

    private fun assertOnlyHomeRemains() {
        compose.onNodeWithText(Routes.HOME).assertIsDisplayed()
        compose.runOnIdle {
            assertEquals(Routes.HOME, controller.currentDestination?.route)
            assertNull(controller.previousBackStackEntry)
            assertEquals(1, homeResumes)
        }
    }

    @Test
    fun systemBackReturnsToStatesThenToolbarBackLeavesHome() {
        launchPicker()
        compose.onNodeWithText("MT").performClick()
        compose.onNodeWithText(city).assertIsDisplayed()
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.onNodeWithText("MT").assertIsDisplayed()
        compose.onNodeWithContentDescription(compose.activity.getString(R.string.action_back)).performClick()
        assertOnlyHomeRemains()
    }

    @Test
    fun backFromTheSurveyWaitReturnsToTheSameCityList() {
        launchPicker()
        compose.onNodeWithText("MT").performClick()
        compose.runOnIdle { awaitingSurvey = true }
        compose.onNodeWithText(compose.activity.getString(R.string.action_retry)).assertIsDisplayed()
        compose.onNodeWithText(compose.activity.getString(R.string.onboarding_survey_change)).assertIsDisplayed()
        compose.onNodeWithText(city).assertDoesNotExist()
        compose.runOnIdle { compose.activity.onBackPressedDispatcher.onBackPressed() }
        compose.onNodeWithText(city).assertIsDisplayed()
    }

    @Test
    fun selectingACityRemovesThePickerAndOnboarding() {
        launchPicker()
        compose.onNodeWithText("MT").performClick()
        compose.onNodeWithText(city).performClick()
        assertOnlyHomeRemains()
    }

    @Test
    fun aCityFoundByNameIsChosenFromTheFirstScreen() {
        launchPicker()
        compose.onNodeWithText("SP", substring = true).assertIsDisplayed()
        compose.onNodeWithText(match).performClick()
        assertOnlyHomeRemains()
    }

    @Test
    fun exploreDuringFirstCitySelectionReturnsToHome() {
        launchPicker()
        compose.runOnIdle { controller.navigateToTabBase(Routes.HOME) }
        assertOnlyHomeRemains()
    }
}
