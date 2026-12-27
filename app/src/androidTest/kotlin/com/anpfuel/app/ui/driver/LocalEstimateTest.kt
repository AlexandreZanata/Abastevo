package com.anpfuel.app.ui.driver

import androidx.activity.findViewTreeOnBackPressedDispatcherOwner
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.ViewRootForTest
import androidx.compose.ui.test.*
import androidx.compose.ui.test.junit4.StateRestorationTester
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.anpfuel.app.R
import com.anpfuel.app.ui.driver.work.EstimateFields
import com.anpfuel.app.ui.model.StationPriceUiModel
import com.anpfuel.app.ui.stations.DiscountDraft
import com.anpfuel.app.ui.stations.PersonalDiscountsButton
import com.anpfuel.app.ui.stations.PersonalDiscountsSheet
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.app.ui.typeWithoutKeyboard
import com.anpfuel.data.local.preferences.DriverDayStore
import com.anpfuel.data.local.preferences.PersonalDiscountStore
import com.anpfuel.domain.driver.DayInput
import com.anpfuel.domain.rule.DiscountPayment
import com.anpfuel.domain.rule.PersonalDiscount
import com.anpfuel.domain.rule.PumpPrice
import com.anpfuel.domain.valueobject.FuelProduct
import java.text.NumberFormat
import java.time.LocalDate
import java.util.Locale
import java.util.UUID
import kotlinx.coroutines.runBlocking
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class LocalEstimateTest {
    @get:Rule val compose = createComposeRule()
    private val context = InstrumentationRegistry.getInstrumentation().targetContext
    private val day = LocalDate.now()
    private val key = UUID.randomUUID().toString()
    private fun money(value: Int) = NumberFormat.getCurrencyInstance(Locale.forLanguageTag("pt-BR")).format(value)

    @Test fun savedDayShowsNetAndProgressAndCanBeCleared() {
        val store = DriverDayStore(context, "test", key) { true }
        val input = DayInput("200", "50", "200", "5", "100", "0,10", "200")
        try {
            assertTrue(runBlocking { store.save(day, ',', input) })
            compose.setContent {
                AnpFuelTheme {
                    Column(Modifier.verticalScroll(rememberScrollState())) { EstimateFields(store, day, ',') }
                }
            }
            compose.waitUntil(10_000) { compose.onAllNodesWithText(money(100)).fetchSemanticsNodes().isNotEmpty() }
            compose.onNodeWithText(money(100)).performScrollTo().assertIsDisplayed()
            compose.onNodeWithText(context.getString(R.string.estimate_progress, 50)).performScrollTo().assertIsDisplayed()
            compose.onNodeWithText(context.getString(R.string.estimate_clear)).performScrollTo().performClick()
            compose.waitUntil(10_000) { compose.onAllNodesWithText(money(100)).fetchSemanticsNodes().isEmpty() }
            assertNull(runBlocking { store.load(day, ',') })
        } finally {
            runBlocking { store.save(day, ',', null) }
        }
    }

    @Composable
    private fun Discounts(row: StationPriceUiModel, draft: DiscountDraft) {
        PersonalDiscountsButton(listOf(row), FuelProduct.GASOLINE_REGULAR, draft)
        PersonalDiscountsSheet(listOf(row), FuelProduct.GASOLINE_REGULAR, draft)
    }

    @Test fun typedDiscountSurvivesRotationAndBackClosesTheEditorBeforeTheSheet() {
        val row = StationPriceUiModel(
            key, "Sample", null, "Street", "5.50", day.toString(), "Street",
            product = FuelProduct.GASOLINE_REGULAR, pump = PumpPrice(key, null, 550, day),
        )
        val draft = DiscountDraft()
        val restoration = StateRestorationTester(compose)
        restoration.setContent { AnpFuelTheme { Discounts(row, draft) } }
        fun text(id: Int) = context.getString(id)
        fun waitFor(value: String, shown: Boolean = true) = compose.waitUntil(10_000) {
            compose.onAllNodesWithText(value).fetchSemanticsNodes().isNotEmpty() == shown
        }
        // Back goes to the window of the sheet, as the system does it.
        fun pressBack(shown: String) {
            val window = (compose.onNodeWithText(shown).fetchSemanticsNode().root as ViewRootForTest).view
            compose.runOnUiThread { requireNotNull(window.findViewTreeOnBackPressedDispatcherOwner()).onBackPressedDispatcher.onBackPressed() }
        }
        compose.onNodeWithText(text(R.string.discount_open)).performClick()
        waitFor(text(R.string.detour_volume))
        compose.onNodeWithText(text(R.string.detour_volume)).typeWithoutKeyboard("41,5")
        compose.onNode(hasScrollToIndexAction()).performScrollToIndex(1)
        compose.onNodeWithText(text(R.string.discount_edit)).performClick()
        waitFor(text(R.string.discount_expiry))
        compose.onNodeWithText(text(R.string.detour_distance)).performScrollTo().typeWithoutKeyboard("7,25")

        restoration.emulateSavedInstanceStateRestore()
        waitFor("7,25")

        pressBack("7,25")
        waitFor("41,5")
        compose.onNodeWithText("7,25").assertDoesNotExist()
        pressBack("41,5")
        waitFor("41,5", shown = false)
        compose.onNodeWithText(text(R.string.discount_open)).performClick()
        waitFor("41,5")
    }

    @Test fun aPersonalDiscountPreservesTheSourcePriceAndDate() {
        val store = PersonalDiscountStore(context)
        val fuel = FuelProduct.GASOLINE_REGULAR
        val before = runBlocking { store.load() }
        val added = before + PersonalDiscount(key, false, fuel, DiscountPayment.CASH, day.plusDays(1), 50, false)
        val row = StationPriceUiModel(
            key, "Sample", null, "Street", "5.50", day.toString(), "Street",
            product = fuel, pump = PumpPrice(key, null, 550, day),
        )
        assertTrue(runBlocking { store.save(before, added) })
        try {
            compose.setContent { AnpFuelTheme { Discounts(row, DiscountDraft()) } }
            compose.onNodeWithText(context.getString(R.string.discount_open)).performClick()
            compose.waitUntil(10_000) { compose.onAllNodes(hasScrollToIndexAction()).fetchSemanticsNodes().isNotEmpty() }
            compose.onNode(hasScrollToIndexAction()).performScrollToIndex(1)
            compose.onNodeWithText("5.50").assertIsDisplayed()
            compose.onNodeWithText(day.toString(), substring = true).assertIsDisplayed()
            compose.onNodeWithText(context.getString(R.string.discount_price, money(5))).assertIsDisplayed()
        } finally {
            assertTrue(runBlocking { store.save(added, before) })
        }
    }
}
