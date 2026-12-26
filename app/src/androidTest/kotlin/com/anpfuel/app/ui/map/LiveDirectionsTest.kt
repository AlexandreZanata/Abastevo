package com.anpfuel.app.ui.map

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.unit.Density
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.domain.routing.NavigationProgress
import com.anpfuel.domain.routing.RouteManeuver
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

    private fun show(large: Boolean = false) {
        compose.setContent {
            AnpFuelTheme(darkTheme = large) {
                CompositionLocalProvider(LocalDensity provides Density(1f, if (large) 2f else 1f)) {
                    Box(Modifier.size(320.dp, 560.dp)) {
                        MapRouteOverlay(
                            route = NativeRouteUi(), guidance = state.value,
                            onCurrentOrigin = {}, onEdit = {}, onDownloads = {}, onStart = {}, onClose = { stopped = true },
                            onInsetChanged = {}, onGuidanceViewport = { _, _ -> }, onCameraAction = {},
                            onVoiceMuted = { muted = it },
                            loadManeuvers = { listOf(RouteManeuver("Old street", 120.0, "Praça")) },
                        )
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
        compose.onNodeWithTag("guidance-turn-distance").assertDoesNotExist()
        compose.runOnIdle { state.value = state.value.copy(gpsLost = false) }
        compose.onNodeWithTag("guidance-arrival").assertIsDisplayed()
    }

    @Test fun controlsRemainActionableWithLargeTextAndNightColors() {
        show(large = true)
        compose.onNodeWithTag("guidance-voice-toggle").assertIsDisplayed().performClick()
        compose.onNodeWithTag("guidance-stop").assertIsDisplayed().performClick()
        compose.runOnIdle { assertTrue(stopped && muted) }
    }
}
