package com.anpfuel.app.ui.stations

import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.unit.Density
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.anpfuel.app.R
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.domain.comparison.ComparisonPeriod
import com.anpfuel.domain.comparison.ComparisonState
import com.anpfuel.domain.comparison.StationComparison
import com.anpfuel.domain.valueobject.FuelProduct
import java.time.LocalDate
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class StationComparisonSheetTest {
    @get:Rule val compose = createComposeRule()
    private val context = InstrumentationRegistry.getInstrumentation().targetContext
    private val day = LocalDate.parse("2026-12-13")

    @Test fun light() = rendersRuler(false, 1f)
    @Test fun darkWithLargeType() = rendersRuler(true, 2f)

    private fun rendersRuler(dark: Boolean, size: Float) {
        val report = StationComparison(day, 5550, day, "5300108", 8, 5600,
            listOf(ComparisonPeriod(4, -41, -100), ComparisonPeriod(12, 53, null), ComparisonPeriod(52, null, 400)))
            .withRange(5200, 5900)
        compose.setContent {
            CompositionLocalProvider(LocalDensity provides Density(LocalDensity.current.density, size)) {
                AnpFuelTheme(darkTheme = dark) {
                    StationComparisonContent(ComparisonState.Available(report), FuelProduct.ETHANOL) {}
                }
            }
        }
        val prices = listOf(5.200, 5.600, 5.900, 5.550).map { "R$ " + "%.3f".format(it) }
        compose.onNode(prices.map { hasText(it, substring = true) }.reduce { a, b -> a and b }).assertExists()
        compose.onNodeWithText("52 " + context.getString(R.string.anp_comparison_weeks)).performScrollTo().assertIsDisplayed()
    }

    @Test fun noPurchaseMessageOnMissingOrSparseDataAndOfflineCanRetry() {
        val state = mutableStateOf<ComparisonState>(ComparisonState.Loading)
        var retried = false
        compose.setContent {
            AnpFuelTheme { StationComparisonContent(state.value, FuelProduct.ETHANOL) { retried = true } }
        }
        compose.onNodeWithContentDescription(context.getString(R.string.a11y_loading)).assertExists()
        for ((next, label) in listOf(
            ComparisonState.Unsurveyed to R.string.anp_comparison_missing,
            ComparisonState.Insufficient(day) to R.string.anp_comparison_few,
            ComparisonState.Unavailable to R.string.anp_comparison_offline,
        )) {
            compose.runOnIdle { state.value = next }
            compose.onNodeWithText(context.getString(label)).assertExists()
            compose.onNodeWithText(context.getString(R.string.anp_comparison_locked)).assertDoesNotExist()
        }
        compose.onNodeWithText(context.getString(R.string.action_retry)).performScrollTo().performClick()
        compose.runOnIdle { assertTrue(retried); state.value = ComparisonState.Premium(day) }
        compose.onNodeWithText(context.getString(R.string.anp_comparison_locked)).assertExists()
    }
}
