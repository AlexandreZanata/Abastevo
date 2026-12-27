package com.anpfuel.app.validation

import android.Manifest
import android.content.Context
import android.content.pm.ActivityInfo
import android.content.res.Configuration
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.SemanticsNodeInteraction
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasClickAction
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasScrollToIndexAction
import androidx.compose.ui.test.hasSetTextAction
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isDisplayed
import androidx.compose.ui.test.isSelected
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.performTextReplacement
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.filters.LargeTest
import androidx.test.platform.app.InstrumentationRegistry
import androidx.test.rule.GrantPermissionRule
import com.anpfuel.app.AcceptedTermsRule
import com.anpfuel.app.MainActivity
import com.anpfuel.app.R
import com.anpfuel.app.mapper.SurveyWeekFormatter
import com.anpfuel.app.support.InstrumentedAppDataSeeder
import com.anpfuel.domain.valueobject.SurveyWeek
import kotlinx.coroutines.runBlocking
import org.junit.BeforeClass
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** BUC-NAV-06. Appendix A2 steps 2–10 with the real Home, Room and settings. */
@RunWith(AndroidJUnit4::class)
@LargeTest
class AppendixA2PostSyncTest {
    @get:Rule(order = 0)
    val location: GrantPermissionRule = GrantPermissionRule.grant(
        Manifest.permission.ACCESS_FINE_LOCATION,
        Manifest.permission.ACCESS_COARSE_LOCATION,
    )

    @get:Rule(order = 1) val acceptedTerms = AcceptedTermsRule()
    @get:Rule(order = 2) val compose = createAndroidComposeRule<MainActivity>()

    private val context: Context get() = compose.activity
    private val locale get() = context.resources.configuration.locales[0]
    private fun text(id: Int) = hasText(context.getString(id))
    private fun action(id: Int) = text(id) and hasClickAction()
    private fun active(week: SurveyWeek) =
        hasContentDescription(SurveyWeekFormatter.formatRange(week, locale), substring = true) and hasClickAction()

    private fun await(matcher: SemanticsMatcher, timeout: Long = 60_000): SemanticsNodeInteraction {
        compose.waitUntil("Exactly one matching node: ${matcher.description}", timeout) {
            compose.onAllNodes(matcher).fetchSemanticsNodes().size == 1
        }
        return compose.onNode(matcher)
    }

    private fun tap(matcher: SemanticsMatcher) {
        if (!await(matcher).isDisplayed()) compose.onNode(matcher).performScrollTo()
        compose.onNode(matcher).assertIsDisplayed().assertIsEnabled().performClick()
    }

    private fun search(query: String) {
        await(hasSetTextAction()).performTextReplacement(query)
        // The old list can still contain this row until the new query takes effect.
        await(hasSetTextAction() and hasText(query)).assertIsDisplayed()
    }

    private fun home(week: SurveyWeek) {
        await(text(R.string.home_reference_prices_title))
        await(text(R.string.home_source_anp) and hasAnyAncestor(hasTestTag("home_price_source")) and isSelected())
        compose.onNode(text(R.string.home_empty_message)).assertDoesNotExist()
        await(active(week)).assertIsDisplayed()
    }

    private fun tapResult(matcher: SemanticsMatcher) {
        // With a keyboard and large type a list may have no usable space at all.
        // Require the result to be visible without first dismissing the keyboard.
        compose.waitUntil("Visible search result: ${matcher.description}", 30_000) {
            compose.onNode(matcher).isDisplayed()
        }
        compose.onNode(matcher).assertIsDisplayed().assertIsEnabled().performClick()
    }

    private fun openState(abbreviation: String, stateLabel: Int) {
        tap(action(R.string.nav_location))
        await(text(R.string.location_search_state_hint))
        search(abbreviation.lowercase())
        tapResult(text(stateLabel) and hasText(abbreviation) and hasClickAction())
        await(text(R.string.location_search_municipality_hint))
    }

    private fun selectCuritiba() {
        openState("PR", R.string.state_name_parana)
        search("curitiba")
        tapResult(hasText("CURITIBA") and hasClickAction())
        home(current)
    }

    private fun back() {
        compose.activityRule.scenario.onActivity { it.onBackPressedDispatcher.onBackPressed() }
        compose.waitForIdle()
    }

    private fun changeWeek(week: SurveyWeek) {
        tap(action(R.string.nav_settings))
        tap(action(R.string.settings_change_survey_week))
        await(text(R.string.week_picker_title)).assertIsDisplayed()
        // A2.7. Surface the note if the selected catalog carries one. Saved summaries
        // have no live catalog notes and must not invent a notice.
        val note = text(R.string.week_picker_operational_note_banner)
        val row = hasText(SurveyWeekFormatter.formatRangeCompact(week, locale)) and hasClickAction()
        await(row)
        if (compose.onAllNodes(note).fetchSemanticsNodes().isNotEmpty()) {
            compose.onNode(note).performScrollTo().assertIsDisplayed()
        }
        tap(row)
        await(action(R.string.settings_change_survey_week))
        back()
        home(week)
    }

    private fun rotateAndCheck(week: SurveyWeek, screen: SemanticsMatcher) {
        for ((requested, expected) in listOf(
            ActivityInfo.SCREEN_ORIENTATION_LANDSCAPE to Configuration.ORIENTATION_LANDSCAPE,
            ActivityInfo.SCREEN_ORIENTATION_PORTRAIT to Configuration.ORIENTATION_PORTRAIT,
        )) {
            compose.activityRule.scenario.onActivity { it.requestedOrientation = requested }
            compose.waitUntil("Rotation to $expected", 60_000) {
                context.resources.configuration.orientation == expected
            }
            await(active(week)).assertIsDisplayed()
            await(screen)
        }
    }

    @Test
    fun postSyncFlows_coverAppendixA2StepsTwoThroughTen() {
        // A2.2–3. A selected ANP segment and dated header identify a populated Home.
        home(current)
        selectCuritiba()

        // A2.4–5. The empty-week badge belongs to this row, not just any search result.
        openState("BA", R.string.state_name_bahia)
        search("Bom Jesus")
        val noDataCity = hasText("BOM JESUS DA LAPA") and text(R.string.location_no_data_this_week)
        tapResult(noDataCity and hasClickAction())
        await(text(R.string.prices_empty_no_data_this_week), 90_000).performScrollTo().assertIsDisplayed()
        selectCuritiba()

        // A2.6–8. Both survey weeks are on disk. A missing row is a failure.
        changeWeek(previous)
        rotateAndCheck(previous, text(R.string.home_reference_prices_title))
        val ethanol = context.getString(R.string.fuel_product_ethanol)
        tap(hasContentDescription(ethanol, substring = true) and hasClickAction())
        val stations = text(R.string.stations_title)
        await(stations).assertIsDisplayed()
        rotateAndCheck(previous, stations)

        // A2.9. Require the interactive selector, not another text node in a station row.
        await(action(R.string.fuel_product_ethanol)).performScrollTo().assertIsDisplayed().assertIsEnabled()
        val historical = hasContentDescription("POSTO HISTORICO", substring = true, ignoreCase = true)
        await(hasScrollToIndexAction()).performScrollToNode(historical)
        await(historical and hasClickAction()).assertIsDisplayed().assertIsEnabled()
        back()
        home(previous)

        // A2.10. A second explicit selection must really restore the original week.
        changeWeek(current)
        compose.onNode(active(previous)).assertDoesNotExist()
    }

    companion object {
        private val current = SurveyWeek.fromIsoDates("2026-06-07", "2026-06-13")
        private val previous = SurveyWeek.fromIsoDates("2026-05-31", "2026-06-06")

        @BeforeClass
        @JvmStatic
        fun seedPostSyncState() = runBlocking {
            InstrumentedAppDataSeeder.seedAppendixA2PostSyncState(
                InstrumentationRegistry.getInstrumentation().targetContext,
            )
        }
    }
}
