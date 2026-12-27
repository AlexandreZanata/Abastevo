package com.anpfuel.app.ui.stations

import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.test.*
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.anpfuel.app.R
import com.anpfuel.app.ui.model.StationPriceUiModel
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.app.ui.typeWithoutKeyboard
import com.anpfuel.domain.discovery.ServerStation
import com.anpfuel.domain.discovery.StationLocationQuality
import com.anpfuel.domain.rule.PumpPrice
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.FuelProduct
import java.time.LocalDate
import org.junit.Assert.*
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** Synthetic public rows only; no user preference, account or backend mutation. */
@RunWith(AndroidJUnit4::class)
class StationsPaginationDeviceTest {
    @get:Rule val compose = createComposeRule()
    private val context = InstrumentationRegistry.getInstrumentation().targetContext
    private fun station(index: Int) = ServerStation.create(
        "00000000-0000-4000-8000-%012d".format(index), "Synthetic station $index",
        StationLocationQuality.UNKNOWN, null, null, null, "3550308", "SP", null,
    )
    private fun render(state: () -> StationsUiState, discounts: DiscountDraft? = null, more: () -> Unit = {}) {
        compose.setContent {
            AnpFuelTheme {
                StationsContent(state(), onFuelProductSelected = {}, onSearchQueryChanged = {},
                    onFindNearestStation = {}, onDownloadStationDetail = {}, onRetry = {}, onWeekChanged = {},
                    onStationSelected = {}, onNavigateToStation = {}, onDetailDismissed = {},
                    onNavigateToUpdatePrice = {}, onLoadMoreServerStations = more, weekPickerAction = {}, discounts = discounts)
            }
        }
    }
    private fun state(count: Int) = StationsUiState(
        isLoading = false, municipality = "Synthetic City", state = BrazilianState.SAO_PAULO,
        serverStations = (0 until count).map(::station), serverFromCache = true,
    )

    @Test fun denseCatalogComposesOnlyVisibleRowsAndCanReachItsEnd() {
        render({ state(5_000) })
        val list = compose.onNode(hasScrollToIndexAction())
        for (index in listOf(10, 100, 1_000, 2_500, 4_990)) {
            list.performScrollToIndex(index)
            compose.waitForIdle()
            assertTrue("Lazy list must not compose the entire catalog",
                compose.onAllNodes(hasText("Synthetic station", substring = true)).fetchSemanticsNodes().size < 40)
        }
        list.performScrollToKey(StationsListKeys.directoryRow(station(4_999).stationId))
        compose.onNodeWithText("Synthetic station 4999").assertIsDisplayed()
    }

    @Test fun failedContinuationKeepsRowsAndRetryAppendsNextWindow() {
        val initial = state(20).copy(serverNextCursor = "page-2", serverMoreError = "offline")
        val shown = mutableStateOf(initial)
        var calls = 0
        render({ shown.value }) {
            calls++
            shown.value = state(40).copy(serverNextCursor = null)
        }
        val list = compose.onNode(hasScrollToIndexAction())
        val retry = context.getString(R.string.action_retry)
        list.performScrollToNode(hasText(retry))
        compose.onNodeWithText(retry).performClick()
        compose.runOnIdle { assertEquals(1, calls) }
        list.performScrollToNode(hasText("Synthetic station 39"))
        compose.onNodeWithText("Synthetic station 39").assertIsDisplayed()
        list.performScrollToIndex(0)
        list.performScrollToNode(hasText("Synthetic station 0"))
        compose.onNodeWithText("Synthetic station 0").assertIsDisplayed()
    }

    @Test fun theDiscountSheetStaysOpenWhenItsButtonLeavesTheScreen() {
        val fuel = FuelProduct.GASOLINE_REGULAR
        val priced = StationPriceUiModel(
            "00000000000191", "Synthetic priced", null, "Street", "5.50", "2026-11-14", "Street",
            product = fuel, pump = PumpPrice("00000000000191", null, 550, LocalDate.of(2026, 11, 14)),
        )
        render({ state(60).copy(stations = listOf(priced), selectedFuelProduct = fuel) }, DiscountDraft())
        val button = context.getString(R.string.discount_open)
        val field = context.getString(R.string.detour_volume)
        compose.onNode(hasScrollToIndexAction()).performScrollToNode(hasText(button))
        compose.onNodeWithText(button).performClick()
        compose.waitUntil(10_000) { compose.onAllNodesWithText(field).fetchSemanticsNodes().isNotEmpty() }
        compose.onNodeWithText(field).typeWithoutKeyboard("41,5")
        // The list, not the sheet. On a small screen none of its priced rows may be composed at this point.
        compose.onNode(hasScrollToIndexAction() and !hasAnyDescendant(hasText(field)))
            .performScrollToIndex(50)
        compose.onNodeWithText("41,5").assertIsDisplayed()
    }
}
