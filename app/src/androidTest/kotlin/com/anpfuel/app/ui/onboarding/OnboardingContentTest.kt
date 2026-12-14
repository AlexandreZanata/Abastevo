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
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class OnboardingContentTest {
    @get:Rule val compose = createComposeRule()

    private var started = 0
    private var skipped = 0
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

    private fun launch(compact: Boolean = false) {
        compose.setContent {
            var state by remember { mutableStateOf(OnboardingUiState()) }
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
                        onProceedToWeekPicker = { started++ },
                        onUseLatestWeekAndSync = {},
                        onSelectWeek = {},
                        onRetryCatalog = {},
                        onRetrySync = {},
                        onSkipSync = { skipped++ },
                        onBackToIntro = {},
                        onUseDeviceLocation = {},
                        onChooseManualLocation = {},
                        modifier = if (compact) Modifier.size(320.dp, 460.dp) else Modifier,
                    )
                }
            }
        }
    }
}
