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
    fun latestSurveyKeepsItsDateOnTheManualCityStepAndNeverAsksForGps() {
        launch()
        label(R.string.onboarding_view_prices).performClick()
        compose.onNodeWithText(range(0)).assertIsDisplayed()
        label(R.string.onboarding_setup_use_week).performScrollTo().performClick()
        label(R.string.onboarding_setup_city).assertIsDisplayed()
        compose.onNodeWithText(range(0)).assertIsDisplayed()
        label(R.string.onboarding_setup_manual).performScrollTo().performClick()
        compose.runOnIdle {
            assertEquals(weeks.first(), selected)
            assertEquals(1, manual)
            assertEquals(0, location)
        }
    }

    @Test
    fun earlierSurveyCanBeChosenOnSmallScreensWithLargeText() {
        launch(compact = true, initial = OnboardingUiState(step = OnboardingStep.WEEK_PICKER, catalog = weeks))
        compose.onNode(hasScrollToIndexAction()).performScrollToNode(hasText(context.getString(R.string.onboarding_setup_older)))
        label(R.string.onboarding_setup_older).performScrollTo().performClick()
        compose.onNode(hasScrollToIndexAction()).performScrollToNode(hasText(range(1)))
        compose.onNodeWithText(range(1)).performScrollTo().assertIsDisplayed().performClick()
        compose.runOnIdle { assertEquals(weeks.last(), selected) }
    }

    @Test
    fun closingTheArchiveKeepsTheRecommendedWeekAndDoesNotStartASync() {
        launch(initial = OnboardingUiState(step = OnboardingStep.WEEK_PICKER, catalog = weeks))
        label(R.string.onboarding_setup_older).performScrollTo().performClick()
        label(R.string.onboarding_setup_close).performScrollTo().performClick()
        label(R.string.onboarding_setup_week).assertIsDisplayed()
        compose.onNodeWithText(range(0)).assertIsDisplayed()
        compose.runOnIdle { assertEquals(null, selected) }
    }

    @Test
    fun failedImportIdentifiesTheEarlierWeekBeforeRetrying() {
        launch(
            initial = OnboardingUiState(
                step = OnboardingStep.WEEK_PICKER,
                catalog = weeks,
                pendingWeekSelection = weeks.last(),
                error = AppError.SyncNetworkError,
            ),
        )
        compose.onNodeWithText(range(1), substring = true).assertIsDisplayed()
        label(R.string.action_retry).performScrollTo().performClick()
        compose.runOnIdle {
            assertEquals(1, retried)
            assertEquals(null, selected)
        }
    }

    @Test
    fun discoveryFailureKeepsRetryAndSkipAvailable() {
        launch(initial = OnboardingUiState(step = OnboardingStep.WEEK_PICKER, catalogError = AppError.SyncNetworkError))
        label(R.string.action_retry).performScrollTo().performClick()
        label(R.string.onboarding_action_skip).performScrollTo().performClick()
        compose.runOnIdle {
            assertEquals(1, retried)
            assertEquals(1, skipped)
            assertEquals(null, selected)
        }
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
                        onProceedToWeekPicker = {
                            started++
                            state = state.copy(step = OnboardingStep.WEEK_PICKER, catalog = weeks)
                        },
                        onUseLatestWeekAndSync = {
                            selected = weeks.first()
                            state = state.copy(step = OnboardingStep.LOCATION_PROMPT, pendingWeekSelection = selected)
                        },
                        onSelectWeek = { selected = it },
                        onRetryCatalog = { retried++ },
                        onRetrySync = { retried++ },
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
