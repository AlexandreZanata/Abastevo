package com.anpfuel.app.startup

import android.Manifest
import android.content.res.Resources
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasAnyAncestor
import androidx.compose.ui.test.hasAnyDescendant
import androidx.compose.ui.test.hasContentDescription
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isDisplayed
import androidx.compose.ui.test.junit4.createEmptyComposeRule
import androidx.test.core.app.ActivityScenario
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import androidx.test.rule.GrantPermissionRule
import com.anpfuel.app.MainActivity
import com.anpfuel.app.R
import com.anpfuel.app.mapper.FuelProductI18n
import com.anpfuel.app.mapper.PriceFormatter
import com.anpfuel.app.mapper.SurveyWeekFormatter
import com.anpfuel.app.support.InstrumentedAppDataSeeder
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.PriceAmount
import com.anpfuel.domain.valueobject.SurveyWeek
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertTrue
import org.junit.BeforeClass
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import kotlin.time.TimeSource

/**
 * Phase 9.2.3 — From Activity launch to visible cached ANP figures in under two seconds.
 * Instrumentation has already started the application process to seed the cache.
 */
@RunWith(AndroidJUnit4::class)
class AppStartupPerformanceTest {

    @get:Rule(order = 0) val acceptedTerms = com.anpfuel.app.AcceptedTermsRule()

    // Keep the system permission dialog from covering the returning driver's first screen.
    @get:Rule(order = 1)
    val location: GrantPermissionRule =
        GrantPermissionRule.grant(Manifest.permission.ACCESS_FINE_LOCATION, Manifest.permission.ACCESS_COARSE_LOCATION)

    @get:Rule(order = 2)
    val composeTestRule = createEmptyComposeRule()

    @Test
    fun reachesHomeScreenWithinTwoSecondsWithCachedPreferences() {
        val start = TimeSource.Monotonic.markNow()
        ActivityScenario.launch(MainActivity::class.java).use { scenario ->
            val launchMs = start.elapsedNow().inWholeMilliseconds
            lateinit var expected: CachedSurvey
            scenario.onActivity { expected = cachedSurvey(it.resources) }
            val remainingMs = STARTUP_LIMIT_MS - start.elapsedNow().inWholeMilliseconds
            assertTrue("Activity startup exhausted the ${STARTUP_LIMIT_MS}ms budget (launch ${launchMs}ms)", remainingMs > 0)

            // The source picker alone also exists during loading and on errors. The first
            // figure on Home is the low-vs-average difference for the seeded ANP survey.
            val figure = composeTestRule.onNode(expected.savings, useUnmergedTree = true)
            composeTestRule.waitUntil("Cached ANP gasoline comparison after ${launchMs}ms launch", remainingMs) {
                figure.isDisplayed()
            }
            val elapsedMs = start.elapsedNow().inWholeMilliseconds
            println("STARTUP_TO_HOME_MS=$elapsedMs")
            assertTrue(
                "Cached ANP data not visible within ${STARTUP_LIMIT_MS}ms (launch ${launchMs}ms, total ${elapsedMs}ms)",
                elapsedMs < STARTUP_LIMIT_MS,
            )
            composeTestRule.onNode(expected.sourceWeek, useUnmergedTree = true).assertIsDisplayed()
            // The reference cards can be below the fold. Also check the exact underlying
            // average and its own source badge, without scrolling or changing the timer.
            composeTestRule.onNode(expected.average, useUnmergedTree = true).assertExists()
        }
    }

    private data class CachedSurvey(
        val savings: SemanticsMatcher,
        val sourceWeek: SemanticsMatcher,
        val average: SemanticsMatcher,
    )

    private fun cachedSurvey(resources: Resources): CachedSurvey {
        val locale = resources.configuration.locales[0]
        val gasoline = resources.getString(FuelProductI18n.toStringRes(FuelProduct.GASOLINE_REGULAR))
        val week = SurveyWeek.fromIsoDates("2026-06-07", "2026-06-13")
        val basis = resources.getString(R.string.detour_basis, SurveyWeekFormatter.formatRangeCompact(week, locale))
        val average = requireNotNull(PriceFormatter.formatAmount(PriceAmount.of("5.89"), locale))
        // seedReturningUserHomeState: (BRL 5.89 average - BRL 5.50 minimum) × 50 litres.
        val difference = requireNotNull(PriceFormatter.formatAmount(PriceAmount.of("19.50"), locale))
        val summary = hasTestTag("home_savings") and
            hasAnyDescendant(hasText(resources.getString(R.string.home_savings_overline, gasoline, 50))) and
            hasAnyDescendant(hasText(basis))
        val card = hasContentDescription(resources.getString(R.string.a11y_fuel_price_card, gasoline, average)) and
            hasAnyDescendant(hasText(resources.getString(R.string.home_reference_source)))
        return CachedSurvey(
            savings = hasText(resources.getString(R.string.home_savings_amount, difference)) and hasAnyAncestor(summary),
            sourceWeek = hasText(basis) and hasAnyAncestor(hasTestTag("home_savings")),
            average = hasText(average) and hasAnyAncestor(card),
        )
    }

    companion object {
        const val STARTUP_LIMIT_MS = 2_000L

        @BeforeClass
        @JvmStatic
        fun seedCachedPreferences() {
            val context = InstrumentationRegistry.getInstrumentation().targetContext
            runBlocking {
                InstrumentedAppDataSeeder.seedReturningUserHomeState(context)
            }
        }
    }
}
