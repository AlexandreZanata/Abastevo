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
import androidx.compose.ui.test.captureToImage
import androidx.compose.ui.test.junit4.StateRestorationTester
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.maps.engine.MapOverlayMarker
import com.anpfuel.maps.engine.MapStationLocationQuality
import java.time.LocalDate
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class FuelStationPanelInstrumentedTest {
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
                        FuelStationPanel(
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
        restore.emulateSavedInstanceStateRestore()
        compose.onNodeWithText(station.subtitle).performScrollTo().assertIsDisplayed()
        compose.onNodeWithText("R$ 3,959", substring = true).performScrollTo().assertIsDisplayed()
        compose.onNodeWithTag("map-sheet-report").performScrollTo().performClick()
        compose.runOnIdle { assertEquals(1, reports) }
    }

    @Test fun darkSmallDoubleFontKeepsPriceScrollableAndRouteReachable() {
        render(true)
        compose.onNodeWithTag("map-sheet-price", true).performScrollTo().assertIsDisplayed()
        compose.onNodeWithTag("map-sheet-route").assertHasClickAction().assertIsDisplayed()
        saveSyntheticPanel("dark")
        compose.onNodeWithTag("map-sheet-expand").performClick()
        compose.onNodeWithTag("map-sheet-profile").performScrollTo().assertIsDisplayed()
        compose.onNodeWithTag("map-sheet-route").assertIsDisplayed()
    }

    @Test fun unpinnedMissingPriceCannotLaunchDirections() {
        model.value = MapSheetUi(marker = station.copy(hasValidCoordinates = false), priceAbsent = true)
        render(false)
        compose.onNodeWithTag("map-sheet-price", true).assertDoesNotExist()
        compose.onNodeWithTag("map-sheet-route").assertIsNotEnabled()
        compose.onNodeWithTag("map-sheet-route-unavailable").performScrollTo().assertIsDisplayed()
    }
}
