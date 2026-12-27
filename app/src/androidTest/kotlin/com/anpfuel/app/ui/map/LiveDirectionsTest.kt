package com.anpfuel.app.ui.map

import android.content.res.Configuration
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.Composable
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.SideEffect
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.platform.LocalLayoutDirection
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.test.DeviceConfigurationOverride
import androidx.compose.ui.test.FontScale
import androidx.compose.ui.test.ForcedSize
import androidx.compose.ui.test.LayoutDirection
import androidx.compose.ui.test.assertHeightIsEqualTo
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertWidthIsEqualTo
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.then
import androidx.compose.ui.unit.DpSize
import androidx.compose.ui.unit.IntRect
import androidx.compose.ui.unit.IntSize
import androidx.compose.ui.unit.LayoutDirection as Direction
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.domain.routing.NavigationProgress
import com.anpfuel.domain.routing.RouteManeuver
import com.anpfuel.maps.engine.GuidanceCameraAction
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class LiveDirectionsTest {
    @get:Rule val compose = createComposeRule()
    private var stopped = false
    private var muted = false
    private val progress = NavigationProgress(1450.0, 215, 120.0, 44.0, "TURN_LEFT", "Praça", "OnRoute", emptyList())
    private val state = mutableStateOf(GuidanceUiState(active = true, progress = progress, etaEpochMillis = 1_000_000L))

    private var visible: IntRect? = null
    private var camera: GuidanceCameraAction? = null

    private var surface = IntSize.Zero

    @Composable
    private fun overlay() {
        MapRouteOverlay(
            route = NativeRouteUi(), guidance = state.value,
            onCurrentOrigin = {}, onEdit = {}, onDownloads = {}, onStart = {}, onClose = { stopped = true },
            onInsetChanged = {},
            onGuidanceViewport = { rect, size -> surface = size; visible = rect },
            onCameraAction = { camera = it },
            onVoiceMuted = { muted = it },
            loadManeuvers = { listOf(RouteManeuver("Old street", 120.0, "Praça")) },
        )
    }

    private fun show(large: Boolean = false, wide: Boolean = false) {
        compose.setContent {
            AnpFuelTheme(darkTheme = large) {
                // Scale the window with the device. A fake mdpi density subtracts
                // the host's physical cutout and navigation bars from a 320 px box.
                val size = if (wide) DpSize(600.dp, 320.dp) else DpSize(320.dp, 560.dp)
                DeviceConfigurationOverride(
                    DeviceConfigurationOverride.ForcedSize(size) then
                        DeviceConfigurationOverride.FontScale(if (large) 2f else 1f),
                ) {
                    val metrics = LocalDensity.current
                    Box(Modifier.fillMaxSize().testTag("guidance-test-window")) {
                        SideEffect {
                            check(!large || metrics.fontScale == 2f)
                        }
                        overlay()
                    }
                }
            }
        }
    }

    @Test fun aDetourDismissesOldGuidanceAndGpsLossNeverInventsAnArrivalTime() {
        show()
        compose.onNodeWithTag("guidance-arrival").assertIsDisplayed()
        compose.onNodeWithTag("guidance-progress-bar").assertIsDisplayed()
        compose.onNodeWithTag("guidance-directions").performClick()
        compose.onNodeWithText("Old street", substring = true).assertIsDisplayed()
        compose.runOnIdle { state.value = state.value.copy(recalculating = true) }
        compose.onNodeWithTag("map-route-maneuvers-list").assertDoesNotExist()
        compose.onNodeWithText("Praça").assertDoesNotExist()
        compose.onNodeWithTag("guidance-arrival").assertDoesNotExist()
        compose.runOnIdle { state.value = state.value.copy(recalculating = false, gpsLost = true) }
        compose.onNodeWithTag("guidance-status").assertIsDisplayed()
        compose.onNodeWithTag("guidance-turn-distance", useUnmergedTree = true).assertDoesNotExist()
        compose.runOnIdle { state.value = state.value.copy(gpsLost = false) }
        compose.onNodeWithTag("guidance-arrival").assertIsDisplayed()
    }

    @Test fun controlsRemainActionableWithLargeTextAndNightColors() {
        show(large = true)
        compose.onNodeWithTag("guidance-voice-toggle").assertIsDisplayed().performClick()
        compose.onNodeWithTag("guidance-stop").assertIsDisplayed().performClick()
        compose.runOnIdle { assertTrue(stopped && muted) }
    }

    @Test fun landscapeAtDoubleFontLeavesTheMapClearAndEveryCameraActionReachable() {
        show(large = true, wide = true)
        compose.onNodeWithTag("guidance-test-window").assertWidthIsEqualTo(600.dp).assertHeightIsEqualTo(320.dp)
        compose.onNodeWithTag("guidance-side-panel").assertIsDisplayed()
        compose.onNodeWithTag("guidance-turn-distance", useUnmergedTree = true).assertIsDisplayed()
        compose.waitUntil(10_000) { visible != null }
        compose.runOnIdle {
            val map = checkNotNull(visible)
            assertTrue(map.left >= 232 && map.width >= 100 && map.height >= 100)
        }
        for ((tag, action) in listOf(
            "zoom-out" to GuidanceCameraAction.ZOOM_OUT,
            "zoom-in" to GuidanceCameraAction.ZOOM_IN,
            "orientation" to GuidanceCameraAction.ORIENTATION,
            "overview" to GuidanceCameraAction.OVERVIEW,
            "recenter" to GuidanceCameraAction.RECENTER,
        )) {
            compose.onNodeWithTag("guidance-$tag").assertIsDisplayed().performClick()
            compose.runOnIdle { assertTrue(camera == action) }
        }
        compose.runOnIdle { state.value = state.value.pauseSignal(lost = true) }
        compose.onNodeWithTag("guidance-status").assertIsDisplayed()
        compose.onNodeWithTag("guidance-voice-toggle").assertIsDisplayed().performClick()
        compose.onNodeWithTag("guidance-stop").assertIsDisplayed().performClick()
        compose.runOnIdle { assertTrue(stopped && muted) }
    }

    @Test fun forcedWindowMirrorsTheDrivingPanelAndRestoresThePortraitViewport() {
        val portrait = DpSize(320.dp, 640.dp)
        val landscape = DpSize(640.dp, 320.dp)
        val window = mutableStateOf(portrait)
        val direction = mutableStateOf(Direction.Ltr)
        var density = 0f
        var actualDirection = Direction.Ltr
        var fontScale = 0f
        compose.setContent {
            AnpFuelTheme(darkTheme = true) {
                val size = window.value
                DeviceConfigurationOverride(
                    DeviceConfigurationOverride.ForcedSize(size) then
                        DeviceConfigurationOverride.FontScale(2f) then
                        DeviceConfigurationOverride.LayoutDirection(direction.value),
                ) {
                    // ForcedSize constrains the real layout. The footer also reads
                    // screenHeightDp, which can otherwise describe the host Activity.
                    val config = Configuration(LocalConfiguration.current).apply {
                        screenWidthDp = size.width.value.toInt()
                        screenHeightDp = size.height.value.toInt()
                        orientation = if (screenWidthDp > screenHeightDp) Configuration.ORIENTATION_LANDSCAPE
                            else Configuration.ORIENTATION_PORTRAIT
                    }
                    val metrics = LocalDensity.current
                    val layout = LocalLayoutDirection.current
                    SideEffect {
                        density = metrics.density
                        fontScale = metrics.fontScale
                        actualDirection = layout
                    }
                    CompositionLocalProvider(LocalConfiguration provides config) {
                        Box(Modifier.fillMaxSize().testTag("driving-window")) { overlay() }
                    }
                }
            }
        }

        fun bounds(tag: String) = compose.onNodeWithTag(tag, useUnmergedTree = true)
            .assertIsDisplayed().fetchSemanticsNode().boundsInRoot

        fun checkWindow(size: DpSize, layout: Direction): IntRect {
            compose.runOnIdle {
                if (window.value != size || direction.value != layout) {
                    visible = null
                    window.value = size
                    direction.value = layout
                }
            }
            compose.waitForIdle()
            val frame = bounds("driving-window")
            val map = compose.runOnIdle { checkNotNull(visible) { "No fresh viewport for $size $layout" } }
            val label = "$size $layout, surface=$surface viewport=$map"
            assertEquals(label, layout, actualDirection)
            assertEquals(label, 2f, fontScale, .01f)
            assertEquals(label, size.width.value * density, frame.width, 1f)
            assertEquals(label, size.height.value * density, frame.height, 1f)
            assertEquals(label, frame.width, surface.width.toFloat(), 1f)
            assertEquals(label, frame.height, surface.height.toFloat(), 1f)
            assertTrue(label, map.left >= 0 && map.top >= 0 && map.right <= surface.width && map.bottom <= surface.height)
            assertTrue(label, map.width >= 100 && map.height >= 100)
            val distance = bounds("guidance-turn-distance")
            if (size == landscape) {
                val panel = bounds("guidance-side-panel")
                if (layout == Direction.Rtl) {
                    assertTrue(label, panel.left >= frame.left + map.right)
                } else {
                    assertTrue(label, panel.right <= frame.left + map.left)
                }
            } else {
                compose.onNodeWithTag("guidance-side-panel").assertDoesNotExist()
                assertTrue(label, distance.bottom <= frame.top + map.top)
            }
            for (tag in listOf("zoom-out", "zoom-in", "orientation", "overview", "recenter")) {
                val button = bounds("guidance-$tag")
                assertTrue("$tag covers the road: $label", button.top >= frame.top + map.bottom - 1f)
                assertTrue("$tag clipped: $label", button.width >= 48 * density - 1f && button.height >= 48 * density - 1f)
            }
            return map
        }

        val initial = checkWindow(portrait, Direction.Ltr)
        checkWindow(landscape, Direction.Ltr)
        checkWindow(landscape, Direction.Rtl)
        compose.onNodeWithTag("guidance-recenter").performClick()
        compose.runOnIdle { assertEquals(GuidanceCameraAction.RECENTER, camera) }
        assertEquals(initial, checkWindow(portrait, Direction.Ltr))
        compose.onNodeWithTag("guidance-voice-toggle").assertIsDisplayed().performClick()
        compose.onNodeWithTag("guidance-stop").assertIsDisplayed().performClick()
        compose.runOnIdle { assertTrue(stopped && muted) }
    }
}
