package com.anpfuel.app.ui.onboarding

import androidx.compose.foundation.layout.size
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.anpfuel.app.R
import com.anpfuel.app.mapper.SurveyWeekFormatter
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.application.error.AppError
import com.anpfuel.application.usecase.onboarding.FirstSurveyPhase
import com.anpfuel.application.usecase.onboarding.FirstSurveyState
import com.anpfuel.domain.model.SurveyWeekCatalogEntry
import com.anpfuel.domain.valueobject.SurveyWeek
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class OnboardingContentTest {
    @get:Rule val compose = createComposeRule()

    private var started = 0
    private var skipped = 0
    private var manual = 0
    private var location = 0
    private var retried = 0
    private var selected: SurveyWeekCatalogEntry? = null
    private val weeks = listOf("2026-11-08" to "2026-11-14", "2026-11-01" to "2026-11-07").map { (start, end) ->
        SurveyWeekCatalogEntry.create(
            surveyWeek = SurveyWeek.fromIsoDates(start, end),
            summaryUrl = "https://example.invalid/summary",
            stationUrl = "https://example.invalid/stations",
            publishedAt = null,
        )
    }
    private fun range(index: Int) = SurveyWeekFormatter.formatRangeCompact(
        weeks[index].surveyWeek, context.resources.configuration.locales[0],
    )
    private val context get() = InstrumentationRegistry.getInstrumentation().targetContext
    private fun label(id: Int) = compose.onNodeWithText(context.getString(id))

    @Test
    fun firstScreenOffersPricesWithoutRequiringTheTour() {
        launch()
        label(R.string.onboarding_compare_title).assertIsDisplayed()
        label(R.string.onboarding_view_prices).assertIsDisplayed().performClick()
        compose.runOnIdle { assertEquals(1, started) }
    }

    @Test
    fun optionalTourExplainsPremiumAndCanFinishWithoutStartingSync() {
        launch()
        label(R.string.onboarding_take_tour).performClick()
        label(R.string.onboarding_title_offline).assertIsDisplayed()
        label(R.string.action_next).performClick()
        label(R.string.onboarding_title_contribute).assertIsDisplayed()
        label(R.string.action_next).performClick()
        label(R.string.onboarding_premium_title).assertIsDisplayed()
        label(R.string.onboarding_premium_body).assertIsDisplayed()
        label(R.string.onboarding_action_skip_intro).performClick()
        label(R.string.onboarding_action_skip).performClick()
        compose.runOnIdle {
            assertEquals(1, skipped)
            assertEquals(0, started)
        }
    }

    @Test
    fun largeTextOnShortScreensKeepsTheFreePathReachable() {
        launch(compact = true)
        label(R.string.onboarding_view_prices).performScrollTo().assertIsDisplayed().performClick()
        compose.runOnIdle { assertEquals(1, started) }
    }

    @Test
    fun oneStepAsksForTheCityWithTheNewestSurveyDatedAndNeverAsksForGps() {
        launch()
        label(R.string.onboarding_view_prices).performClick()
        label(R.string.onboarding_setup_city).assertIsDisplayed()
        compose.onNodeWithText(range(0)).assertIsDisplayed()
        label(R.string.onboarding_survey_downloading).assertIsDisplayed()
        label(R.string.onboarding_setup_manual).assertIsDisplayed().performClick()
        compose.runOnIdle {
            assertEquals(1, manual)
            assertEquals(0, location)
            assertEquals(null, selected)
        }
    }

    @Test
    fun earlierSurveyCanBeChosenOnSmallScreensWithLargeText() {
        launch(compact = true, initial = setup(FirstSurveyPhase.IMPORTING))
        scrollTo(context.getString(R.string.onboarding_survey_change))
        label(R.string.onboarding_survey_change).performClick()
        scrollTo(range(1))
        compose.onNodeWithText(range(1)).assertIsDisplayed().performClick()
        compose.runOnIdle { assertEquals(weeks.last(), selected) }
    }

    @Test
    fun keepingTheWeekClosesTheListAndChangesNothing() {
        launch(initial = setup(FirstSurveyPhase.READY))
        label(R.string.onboarding_survey_ready).assertIsDisplayed()
        label(R.string.onboarding_survey_change).performClick()
        compose.onNodeWithText(range(1)).assertIsDisplayed()
        label(R.string.onboarding_survey_keep).performClick()
        compose.onNodeWithText(range(1)).assertDoesNotExist()
        compose.onNodeWithText(range(0)).assertIsDisplayed()
        compose.runOnIdle { assertEquals(null, selected) }
    }

    @Test
    fun withAutomaticUpdatesOffTheWeeksAreAlreadyOpen() {
        launch(initial = OnboardingUiState(
            step = OnboardingStep.SETUP,
            survey = FirstSurveyState(FirstSurveyPhase.NEEDS_CHOICE, catalog = weeks),
        ))
        label(R.string.onboarding_setup_week).assertIsDisplayed()
        scrollTo(range(1))
        compose.onNodeWithText(range(1)).performClick()
        compose.runOnIdle { assertEquals(weeks.last(), selected) }
    }

    @Test
    fun failedDownloadNamesItsWeekAndLeavesBothCityAnswersAvailable() {
        launch(initial = setup(FirstSurveyPhase.FAILED, weeks.last(), AppError.SyncNetworkError))
        compose.onNodeWithText(range(1)).assertIsDisplayed()
        label(R.string.error_sync_network).assertIsDisplayed()
        label(R.string.onboarding_location_use_device).assertIsDisplayed()
        label(R.string.action_retry).performScrollTo().performClick()
        compose.runOnIdle {
            assertEquals(1, retried)
            assertEquals(null, selected)
        }
    }

    @Test
    fun discoveryFailureKeepsRetryAndSkipAvailable() {
        launch(initial = OnboardingUiState(
            step = OnboardingStep.SETUP,
            survey = FirstSurveyState(FirstSurveyPhase.FAILED, error = AppError.SyncNetworkError),
        ))
        label(R.string.action_retry).performScrollTo().performClick()
        scrollTo(context.getString(R.string.onboarding_action_skip))
        label(R.string.onboarding_action_skip).performClick()
        compose.runOnIdle {
            assertEquals(1, retried)
            assertEquals(1, skipped)
            assertEquals(null, selected)
        }
    }

    private fun setup(phase: FirstSurveyPhase, week: SurveyWeekCatalogEntry = weeks.first(), error: AppError? = null) =
        OnboardingUiState(
            step = OnboardingStep.SETUP,
            survey = FirstSurveyState(phase, catalog = weeks, selected = week, error = error),
        )

    private fun scrollTo(text: String) {
        compose.onNode(hasScrollToIndexAction()).performScrollToNode(hasText(text))
    }

    private fun launch(compact: Boolean = false, initial: OnboardingUiState = OnboardingUiState()) {
        compose.setContent {
            var state by remember { mutableStateOf(initial) }
            val density = LocalDensity.current
            CompositionLocalProvider(
                LocalDensity provides if (compact) Density(density.density, fontScale = 2f) else density,
            ) {
                AnpFuelTheme(darkTheme = compact, dynamicColor = false) {
                    OnboardingContent(
                        uiState = state,
                        onNextPage = { state = state.copy(pageIndex = state.pageIndex + 1) },
                        onPreviousPage = { state = state.copy(pageIndex = state.pageIndex - 1) },
                        onPageSelected = { state = state.copy(pageIndex = it) },
                        onSkipIntro = { state = state.copy(pageIndex = state.pageCount - 1) },
                        onProceedToSetup = {
                            started++
                            state = setup(FirstSurveyPhase.IMPORTING)
                        },
                        onSelectWeek = { selected = it },
                        onRetrySurvey = { retried++ },
                        onSkipSync = { skipped++ },
                        onBackToIntro = {},
                        onUseDeviceLocation = { location++ },
                        onChooseManualLocation = { manual++ },
                        modifier = if (compact) Modifier.size(320.dp, 460.dp) else Modifier,
                    )
                }
            }
        }
    }
}
