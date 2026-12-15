package com.anpfuel.app.validation

import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performTextReplacement
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.anpfuel.app.MainActivity
import com.anpfuel.app.R
import com.anpfuel.app.support.InstrumentedAppDataSeeder
import com.anpfuel.app.ui.onboarding.OnboardingViewModel
import org.junit.Before
import org.junit.BeforeClass
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** Appendix A2 step 1 — confirm a dated survey before choosing the city. */
@RunWith(AndroidJUnit4::class)
class AppendixA2FreshInstallTest {

  @get:Rule(order = 0) val acceptedTerms = com.anpfuel.app.AcceptedTermsRule()
  @get:Rule(order = 1)
  val composeRule = createAndroidComposeRule<MainActivity>()

  private lateinit var nextLabel: String
  private lateinit var tourLabel: String
  private lateinit var getStartedLabel: String
  private lateinit var useLatestLabel: String
  private lateinit var locationPromptTitle: String

  @Before
  fun bindLabels() {
    val context = InstrumentationRegistry.getInstrumentation().targetContext
    nextLabel = context.getString(R.string.action_next)
    tourLabel = context.getString(R.string.onboarding_take_tour)
    getStartedLabel = context.getString(R.string.onboarding_action_get_started)
    useLatestLabel = context.getString(R.string.onboarding_setup_use_week)
    locationPromptTitle = context.getString(R.string.onboarding_setup_city)
  }

  companion object {
    // Clear the test database before MainActivity opens its Room connections.
    @BeforeClass
    @JvmStatic
    fun prepareFreshInstall() {
      InstrumentedAppDataSeeder.clearAppStorage(InstrumentationRegistry.getInstrumentation().targetContext)
    }
  }

  @Test
  fun freshInstall_confirmsLatestWeekAndRetainsManualCityOnRecreation() {
    waitForText(tourLabel)
    composeRule.onNodeWithText(tourLabel).performClick()
    composeRule.waitForIdle()
    repeat(OnboardingViewModel.PAGE_COUNT - 2) {
      composeRule.onNodeWithText(nextLabel).performClick()
      composeRule.waitForIdle()
    }
    composeRule.onNodeWithText(getStartedLabel).performClick()

    waitForText(useLatestLabel)
    composeRule.onNodeWithText(locationPromptTitle).assertDoesNotExist()
    composeRule.onNodeWithText(useLatestLabel).performScrollTo().assertIsDisplayed().performClick()
    // Allow for the real ANP download and import on a cold device.
    waitForText(locationPromptTitle, timeoutMillis = 300_000L)
    composeRule.onNodeWithText(locationPromptTitle).assertIsDisplayed()
    val manual = composeRule.activity.getString(R.string.onboarding_setup_manual)
    composeRule.onNodeWithText(manual).performScrollTo().assertIsDisplayed().performClick()

    waitForText(composeRule.activity.getString(R.string.location_search_state_hint))
    composeRule.onNode(hasSetTextAction()).performTextReplacement("mt")
    waitForText("MT")
    composeRule.onNodeWithText("MT").performClick()
    waitForText(composeRule.activity.getString(R.string.location_search_municipality_hint))
    composeRule.onNode(hasSetTextAction()).performTextReplacement("sorriso")
    waitForText("SORRISO", substring = true)
    composeRule.onNodeWithText("SORRISO", substring = true).performScrollTo().performClick()
    waitForText("SORRISO, MT")
    composeRule.onNodeWithText("SORRISO, MT").assertIsDisplayed()
    composeRule.activityRule.scenario.recreate()
    waitForText("SORRISO, MT")
    composeRule.onNodeWithText("SORRISO, MT").assertIsDisplayed()
  }

  private fun waitForText(text: String, substring: Boolean = false, timeoutMillis: Long = 120_000L) {
    composeRule.waitUntil(timeoutMillis) {
      runCatching { composeRule.onNodeWithText(text, substring = substring).assertExists() }.isSuccess
    }
  }
}
