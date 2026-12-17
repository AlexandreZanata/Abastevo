package com.anpfuel.app.ui.map

import android.graphics.Bitmap
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.asAndroidBitmap
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assert
import androidx.compose.ui.test.assertHasClickAction
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.StateRestorationTester
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.anpfuel.app.R
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.maps.engine.MapOverlayMarker
import com.anpfuel.maps.engine.MapStationLocationQuality
import java.time.LocalDate
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class StationPanelInstrumentedTest {
    @get:Rule val compose = createComposeRule()

    private val station = MapOverlayMarker(
        uuid = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa",
        latitude = -12.54,
        longitude = -55.71,
        title = "Posto Exemplo",
        subtitle = "Av. Exemplo, 25",
        locationQuality = MapStationLocationQuality.REVIEWED,
    )
    private val price = SheetPrice(
        "GASOLINE_REGULAR", "L", "R$ 5,899", MapPriceSource.COMMUNITY,
        LocalDate.of(2026, 11, 14), conditionKind = "CASH", brand = "Bandeira Exemplo",
    )
    private val model = mutableStateOf(MapSheetUi(
        marker = station,
        source = MapPriceSource.COMMUNITY,
        price = price,
        details = listOf(price.copy(product = "ETHANOL", amount = "R$ 3,959")),
    ))
    private var routes = 0
    private var reports = 0

    private fun render(small: Boolean): StateRestorationTester {
        val tester = StateRestorationTester(compose)
        tester.setContent {
            AnpFuelTheme(darkTheme = small) {
                CompositionLocalProvider(
                    LocalDensity provides Density(2.5f, if (small) 2f else 1f),
                ) {
                    Box(Modifier.size(if (small) 320.dp else 400.dp, 540.dp)) {
                        StationPanel(
                            ui = model.value,
                            distanceMeters = 275,
                            onDismiss = {}, onSelectSource = {}, onRoute = { routes++ },
                            onOpenProfile = {}, onReport = { reports++ }, routeError = false,
                            onExpand = {}, onOpenList = {}, isFavorite = false, onToggleFavorite = {},
                            modifier = Modifier.align(Alignment.BottomCenter),
                        )
                    }
                }
            }
        }
        return tester
    }

    private fun saveSyntheticPanel(name: String) {
        if (InstrumentationRegistry.getArguments().getString("capturePanel") != "true") return
        val bitmap = compose.onNodeWithTag("map-fuel-panel").captureToImage().asAndroidBitmap()
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        context.openFileOutput("panel-$name.png", 0).use { bitmap.compress(Bitmap.CompressFormat.PNG, 100, it) }
    }

    @Test fun priceAndRouteAreImmediateAndDetailsSurviveRestoration() {
        val restore = render(false)
        compose.onNodeWithTag("map-sheet-price", true).assertIsDisplayed()
        compose.onNodeWithText("R$ 5,899 / L", useUnmergedTree = true).assertIsDisplayed()
        compose.onNodeWithTag("map-sheet-condition", true).assertIsDisplayed()
        compose.onNodeWithText("R$ 5,899 / L").assert(
            SemanticsMatcher.expectValue(SemanticsProperties.LiveRegion, LiveRegionMode.Polite),
        )
        compose.onNodeWithTag("map-sheet-route").assertIsDisplayed().performClick()
        compose.runOnIdle { assertEquals(1, routes) }
        saveSyntheticPanel("light")
        compose.onNodeWithTag("map-sheet-expand").performClick()
        // B-BR-MAP-PANEL-01: Prices opens first and lists every fuel.
        compose.onNodeWithTag("map-sheet-tab-prices").assertIsSelected()
        compose.onNodeWithText("R$ 3,959", substring = true).performScrollTo().assertIsDisplayed()
        compose.onNodeWithTag("map-sheet-tab-place").performScrollTo().performClick()
        restore.emulateSavedInstanceStateRestore()
        compose.onNodeWithTag("map-sheet-tab-place").assertIsSelected()
        compose.onNodeWithText(station.subtitle).performScrollTo().assertIsDisplayed()
        compose.onNodeWithText("R$ 3,959", substring = true).assertDoesNotExist()
        compose.onNodeWithTag("map-sheet-tab-source").performScrollTo().performClick()
        compose.onNodeWithTag("map-sheet-source-label").assertDoesNotExist()
        saveSyntheticPanel("source")
        compose.onNodeWithTag("map-sheet-report").assertIsDisplayed().performClick()
        compose.runOnIdle { assertEquals(1, reports) }
    }

    @Test fun darkSmallDoubleFontKeepsPriceScrollableAndRouteReachable() {
        render(true)
        compose.onNodeWithTag("map-sheet-price", true).performScrollTo().assertIsDisplayed()
        compose.onNodeWithTag("map-sheet-route").assertHasClickAction().assertIsDisplayed()
        saveSyntheticPanel("dark")
        compose.onNodeWithTag("map-sheet-expand").performClick()
        compose.onNodeWithTag("map-sheet-profile").assertIsDisplayed()
        compose.onNodeWithTag("map-sheet-route").assertIsDisplayed()
    }

    @Test fun chargingStationUsesTheSamePanelWithoutAnInventedTariff() {
        // B-BR-MAP-04 and B-BR-MAP-PANEL-01
        var switched = 0
        model.value = MapSheetUi(
            marker = station.copy(fuel = false, charging = true, confirmedByTwoSources = true),
            source = MapPriceSource.ANP,
            priceAbsent = true,
            absentReason = "anp-no-tariff",
        )
        compose.setContent {
            AnpFuelTheme {
                Box(Modifier.size(400.dp, 640.dp)) {
                    StationPanel(
                        ui = model.value,
                        distanceMeters = null,
                        onDismiss = {}, onSelectSource = {}, onRoute = {},
                        onOpenProfile = {}, onReport = { reports++ }, routeError = false,
                        onExpand = {}, onOpenList = null, isFavorite = false, onToggleFavorite = null,
                        modifier = Modifier.align(Alignment.BottomCenter),
                        onSwitchToCommunity = { switched++ },
                    )
                }
            }
        }
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        compose.onNodeWithTag("map-sheet-price", true).assertDoesNotExist()
        compose.onNodeWithText(context.getString(R.string.map_sheet_anp_no_tariff)).assertIsDisplayed()
        saveSyntheticPanel("charging")
        compose.onNodeWithTag("map-sheet-switch-community").performClick()
        compose.runOnIdle { assertEquals(1, switched) }
        compose.onNodeWithTag("map-sheet-expand").performClick()
        compose.onNodeWithTag("map-sheet-tab-source").performScrollTo().performClick()
        compose.onNodeWithTag("map-sheet-source-label")
            .assert(hasText(context.getString(R.string.charging_open_sources)))
        compose.onNodeWithText(context.getString(R.string.charging_place_two_sources)).assertIsDisplayed()
        saveSyntheticPanel("charging-source")
        compose.onNodeWithContentDescription(context.getString(R.string.map_sheet_charge_report)).performClick()
        compose.runOnIdle { assertEquals(1, reports) }
    }

    @Test fun unpinnedMissingPriceCannotLaunchDirections() {
        model.value = MapSheetUi(marker = station.copy(hasValidCoordinates = false), priceAbsent = true)
        render(false)
        compose.onNodeWithTag("map-sheet-price", true).assertDoesNotExist()
        compose.onNodeWithTag("map-sheet-route").assertIsNotEnabled()
        compose.onNodeWithTag("map-sheet-route-unavailable").performScrollTo().assertIsDisplayed()
    }
}
