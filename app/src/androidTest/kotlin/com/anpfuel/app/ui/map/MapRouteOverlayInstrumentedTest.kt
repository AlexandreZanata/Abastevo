package com.anpfuel.app.ui.map

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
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
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performScrollToNode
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
    private val guidance = mutableStateOf(GuidanceUiState())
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
                            route = route.value, guidance = guidance.value,
                            onCurrentOrigin = {}, onEdit = {}, onDownloads = {}, onStart = {}, onClose = {},
                            onInsetChanged = {}, onGuidanceViewport = { _, _ -> }, onCameraAction = {},
                            onVoiceMuted = {}, loadManeuvers = { emptyList() },
                            // The toll line is what pushed the turns out of sight.
                            tolls = { Box(Modifier.fillMaxWidth().height(48.dp)) },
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

    @Test fun privateLegRequiresConfirmationAndQuickStopsDoNotConfirmArrival() {
        val permit = object : com.anpfuel.application.usecase.map.PrivateGuidancePermit {
            var stops = 0
            var arrivals = 0
            override fun current() = true
            override suspend fun verify() = true
            override suspend fun recalculated(at: java.time.Instant, metres: Long, seconds: Int) = true
            override suspend fun quickStop(): Boolean { stops++; return true }
            override suspend fun confirmArrival(): Boolean { arrivals++; return true }
        }
        val origin = RoutePoint(-15.61, -56.11, "Start")
        val leg = PrivateRouteLeg(permit, station, emptySet())
        route.value = NativeRouteUi(origin = origin, destination = station, tripPreview = true, privateLeg = leg,
            preview = NativeRoutePreview(1800.0, 230, listOf(origin, station), emptyList(), false))
        render(dark = true, fontScale = 1f) { error("A private stop cannot leave the app") }
        compose.onNodeWithTag("map-route-external").assertDoesNotExist()
        compose.onNodeWithTag("guidance-start").performScrollTo().assertHasClickAction()
        compose.runOnIdle { guidance.value = GuidanceUiState(active = true, privateLegId = leg.id) }
        compose.onNodeWithTag("trip-confirm-arrival").assertDoesNotExist()
        compose.onNodeWithTag("trip-mark-stop").assertIsDisplayed().performClick()
        compose.runOnIdle {
            assertEquals(1, permit.stops)
            guidance.value = GuidanceUiState(arrived = true, privateLegId = "other")
        }
        compose.onNodeWithTag("trip-confirm-arrival").assertDoesNotExist()
        compose.runOnIdle { guidance.value = GuidanceUiState(arrived = true, privateLegId = leg.id) }
        val arrived = compose.onNodeWithTag("trip-confirm-arrival").performScrollTo().assertHasClickAction()
        compose.runOnIdle { assertEquals(0, permit.arrivals) }
        arrived.performClick()
        compose.runOnIdle {
            assertEquals(1, permit.arrivals)
            assertEquals(1, permit.stops)
            assertEquals(emptyList<String>(), opened)
        }
    }

    private fun showTurns(count: Int, fontScale: Float) {
        val origin = RoutePoint(-15.61, -56.11, "Origin")
        val turns = List(count) { RouteManeuver("Turn %02d".format(it + 1), 100.0, "Street") }
        route.value = route.value.copy(
            origin = origin, preview = NativeRoutePreview(1800.0, 230, listOf(origin, station), turns, false),
        )
        render(dark = false, fontScale = fontScale) {}
        compose.onNodeWithTag("map-route-maneuvers").performScrollTo().performClick()
        compose.waitForIdle()
    }

    @Test fun openingTheTurnsShowsThemWithoutScrollingAndClosingKeepsThePreview() {
        showTurns(count = 3, fontScale = 1f)
        compose.onNodeWithText("Turn 01", substring = true).assertIsDisplayed()
        compose.onNodeWithText("Turn 03", substring = true).assertIsDisplayed()
        compose.onNodeWithTag("map-route-maneuvers-close").performClick()
        compose.onNodeWithText("Turn 01", substring = true).assertDoesNotExist()
        compose.onNodeWithTag("map-route-estimate").performScrollTo().assertIsDisplayed()
    }

    @Test fun aLongRouteStartsAtItsFirstTurnAndReachesTheLast() {
        showTurns(count = 30, fontScale = 2f)
        compose.onNodeWithText("Turn 01", substring = true).assertIsDisplayed()
        compose.onNodeWithTag("map-route-maneuvers-list").performScrollToNode(hasText("Turn 30", substring = true))
        compose.onNodeWithText("Turn 30", substring = true).assertIsDisplayed()
    }

    @Test fun aNewRouteClosesTheTurnsOfTheOldOne() {
        showTurns(count = 3, fontScale = 1f)
        compose.onNodeWithText("Turn 01", substring = true).assertIsDisplayed()
        compose.runOnIdle {
            route.value = route.value.copy(preview = route.value.preview?.copy(maneuvers = emptyList()))
        }
        compose.onNodeWithText("Turn 01", substring = true).assertDoesNotExist()
    }
}
