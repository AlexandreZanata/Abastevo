package com.anpfuel.app.ui.map

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.platform.UriHandler
import androidx.compose.ui.semantics.LiveRegionMode
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.SemanticsMatcher
import androidx.compose.ui.test.assert
import androidx.compose.ui.test.assertHasClickAction
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.domain.routing.NativeRoutePreview
import com.anpfuel.domain.routing.RouteManeuver
import com.anpfuel.domain.routing.RoutePoint
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class MapRouteOverlayInstrumentedTest {
    @get:Rule val compose = createComposeRule()
    private val station = RoutePoint(-15.6, -56.1, "Synthetic station")
    private val route = mutableStateOf(NativeRouteUi(destination = station, stationSelected = true))
    private val opened = mutableListOf<String>()

    private fun render(dark: Boolean, fontScale: Float, open: (String) -> Unit) {
        val handler = object : UriHandler {
            override fun openUri(uri: String) {
                opened += uri
                open(uri)
            }
        }
        compose.setContent {
            AnpFuelTheme(darkTheme = dark) {
                CompositionLocalProvider(
                    LocalDensity provides Density(density = 1f, fontScale = fontScale),
                    LocalUriHandler provides handler,
                ) {
                    Box(Modifier.size(320.dp, 540.dp)) {
                        MapRouteOverlay(
                            route = route.value, guidance = GuidanceUiState(),
                            onCurrentOrigin = {}, onEdit = {}, onDownloads = {}, onStart = {}, onClose = {},
                            onInsetChanged = {}, onGuidanceViewport = { _, _ -> }, onCameraAction = {},
                            onVoiceMuted = {}, loadManeuvers = { emptyList() },
                        )
                    }
                }
            }
        }
    }

    @Test fun deniedLocationAnnouncesFailureAndRequiresExplicitBrowserFallbackAtDoubleFontSize() {
        route.value = route.value.copy(error = "no-permission")
        render(dark = true, fontScale = 2f) { if (it.startsWith("geo:")) throw IllegalArgumentException() }
        compose.onNodeWithTag("map-route-error").performScrollTo().assertIsDisplayed()
            .assert(SemanticsMatcher.expectValue(SemanticsProperties.LiveRegion, LiveRegionMode.Polite))
        compose.onNodeWithTag("map-route-estimate").assertDoesNotExist()
        compose.onNodeWithTag("guidance-start").assertDoesNotExist()
        compose.onNodeWithTag("map-route-edit").performScrollTo().assertHasClickAction().assertIsDisplayed()
        val external = compose.onNodeWithTag("map-route-external")
        external.performScrollTo().assertHasClickAction().assertIsDisplayed().performClick()
        compose.runOnIdle { assertEquals(listOf("geo:-15.6,-56.1?q=-15.6,-56.1"), opened) }
        external.performScrollTo().performClick()
        compose.runOnIdle {
            assertEquals("https://www.google.com/maps/dir/?api=1&destination=-15.6,-56.1&travelmode=driving", opened.last())
            assertEquals(2, opened.size)
        }
    }

    @Test fun missingMapUsesTheSameRegionNameAsDownloadsWithoutInventingAnEstimate() {
        route.value = route.value.copy(error = "native-missing", missingMaps = listOf("Brazil_Parana_East"))
        render(dark = false, fontScale = 1f) {}
        compose.onNodeWithText("Paraná – Leste").performScrollTo().assertIsDisplayed()
        compose.onNodeWithText("Brazil_Parana_East").assertDoesNotExist()
        compose.onNodeWithTag("map-route-estimate").assertDoesNotExist()
    }

    @Test fun externalNavigationKeepsThePreviewAndPrivateTripsHaveNoHandoff() {
        val origin = RoutePoint(-15.61, -56.11, "Origin")
        route.value = route.value.copy(
            origin = origin, preview = NativeRoutePreview(1800.0, 230, listOf(origin, station), emptyList(), false),
        )
        render(dark = false, fontScale = 1f) {}
        compose.onNodeWithTag("map-route-external").performScrollTo().performClick()
        compose.onNodeWithTag("map-route-estimate").performScrollTo().assertIsDisplayed()
        compose.onNodeWithTag("guidance-start").performScrollTo().assertHasClickAction()
        compose.runOnIdle {
            assertEquals(listOf("geo:-15.6,-56.1?q=-15.6,-56.1"), opened)
            route.value = route.value.copy(tripPreview = true, stationSelected = false)
        }
        compose.onNodeWithTag("map-route-external").assertDoesNotExist()
    }

    @Test fun maneuversOpenInFullViewInsteadOfBelowTheCard() {
        val origin = RoutePoint(-15.61, -56.11, "Origin")
        val steps = List(12) { RouteManeuver("Synthetic step $it", 100.0, "Street $it") }
        route.value = route.value.copy(
            origin = origin, preview = NativeRoutePreview(1800.0, 230, listOf(origin, station), steps, false),
        )
        render(dark = false, fontScale = 1f) {}
        compose.onNodeWithText("Synthetic step 0", substring = true).assertDoesNotExist()
        compose.onNodeWithTag("map-route-steps").performScrollTo().performClick()
        compose.onNodeWithText("1. Synthetic step 0").assertIsDisplayed()
    }
}
