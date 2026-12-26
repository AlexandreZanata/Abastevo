package com.anpfuel.app.ui.map

import android.graphics.Bitmap
import android.os.SystemClock
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.domain.routing.NativeRouteRequest
import com.anpfuel.domain.routing.NativeRouteResult
import com.anpfuel.domain.routing.NavigationFix
import com.anpfuel.domain.routing.RoutePoint
import com.anpfuel.maps.engine.MapCamera
import com.anpfuel.maps.engine.MapCameraStore
import com.anpfuel.maps.engine.MapEngineHolder
import com.anpfuel.maps.engine.MapHost
import java.io.File
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicReference
import kotlin.math.ceil
import kotlin.math.hypot
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** The engine renders its own synthetic fix. No location subscription or saved track. */
@RunWith(AndroidJUnit4::class)
class VehicleReplayTest {
    @get:Rule val compose = createComposeRule()
    private val instrumentation = InstrumentationRegistry.getInstrumentation()
    private val engine get() = MapEngineHolder.engine
    private val camera = object : MapCameraStore {
        override fun load() = MapCamera(-25.4295, -49.2719, 16)
        override fun save(camera: MapCamera) = Unit
    }

    @Test fun renderCuritibaAndDismissDirectionsOnSignalLoss() {
        val app = instrumentation.targetContext
        assertTrue(File(app.filesDir, "261004/Brazil_Parana_East.mwm").isFile)
        val origin = RoutePoint(-25.4295, -49.2719, "Centro")
        val destination = RoutePoint(-25.4222, -49.2640, "Curitiba")
        val request = NativeRouteRequest(listOf(origin, destination), language = "pt")
        val state = mutableStateOf(GuidanceUiState())
        val route = mutableStateOf(NativeRouteUi(origin = origin, destination = destination))
        compose.setContent {
            AnpFuelTheme(darkTheme = false) {
                Box(Modifier.fillMaxSize()) {
                    MapHost(engine, Modifier.fillMaxSize(), cameraStore = camera, showRecenterControls = false)
                    if (state.value.active) {
                        MapRouteOverlay(
                            route = route.value, guidance = state.value,
                            onCurrentOrigin = {}, onEdit = {}, onDownloads = {}, onStart = {},
                            onClose = { engine.stopGuidance(); state.value = GuidanceUiState() },
                            onInsetChanged = {}, onGuidanceViewport = engine::setGuidanceViewport,
                            onCameraAction = engine::controlGuidanceCamera,
                            onVoiceMuted = { state.value = state.value.copy(voiceMuted = it) },
                            loadManeuvers = { engine.guidanceManeuvers("pt") },
                        )
                    }
                }
            }
        }
        compose.waitUntil(60_000) { engine.isInitialized() && engine.isRenderingReady() }
        val result = AtomicReference<NativeRouteResult>()
        val done = CountDownLatch(1)
        val start = SystemClock.elapsedRealtime()
        instrumentation.runOnMainSync {
            assertTrue(engine.buildRoute(request) { result.set(it); done.countDown() })
        }
        assertTrue(done.await(60, TimeUnit.SECONDS))
        val preview = (result.get() as NativeRouteResult.Ready).preview
        assertTrue(preview.geometry.size > 2 && preview.maneuvers.isNotEmpty())
        android.util.Log.i("VehicleReplay", "buildMs=${SystemClock.elapsedRealtime() - start} distanceM=${preview.distanceMeters} seconds=${preview.seconds} turns=${preview.maneuvers.size}")
        try {
            instrumentation.runOnMainSync {
                assertTrue(engine.startGuidance(request))
                route.value = route.value.copy(preview = preview)
                state.value = GuidanceUiState(active = true, destinationLabel = destination.label)
            }
            compose.waitForIdle()
            val base = SystemClock.elapsedRealtimeNanos() - 12_000_000_000L
            val utc = System.currentTimeMillis() - 12_000L
            var count = 0
            var matches = 0
            loop@ for ((a, b) in preview.geometry.zipWithNext()) {
                val dy = b.latitude - a.latitude
                val dx = b.longitude - a.longitude
                val n = ceil(hypot(dx, dy) * 111_320 / 8).toInt().coerceAtLeast(1)
                for (index in 0 until n) {
                    val timestamp = base + count * 1_000_000_000L
                    val fix = NavigationFix(
                        a.latitude + dy * index / n, a.longitude + dx * index / n,
                        4f, utc + count * 1_000L, timestamp, speedMetersPerSecond = 8f,
                    )
                    instrumentation.runOnMainSync {
                        val feed = checkNotNull(engine.feedGuidanceFix(fix, timestamp))
                        if (feed.matchingRoad) matches++
                        state.value = state.value.advance(feed, System.currentTimeMillis())
                    }
                    if (++count >= 12) break@loop
                }
            }
            assertTrue("car matched the street geometry", matches >= 5)
            compose.waitUntil(15_000) { state.value.progress != null && !state.value.instructionsPaused }
            compose.onNodeWithTag("guidance-recenter").performClick()
            compose.onNodeWithTag("guidance-arrival").assertIsDisplayed()
            compose.onNodeWithTag("guidance-progress-bar").assertIsDisplayed()
            // Allow the native renderer to finish the camera animation.
            Thread.sleep(2500)
            val image = checkNotNull(instrumentation.uiAutomation.takeScreenshot())
            File(app.cacheDir, "vehicle-replay.png").outputStream().use { out ->
                assertTrue(image.compress(Bitmap.CompressFormat.PNG, 100, out))
            }
            image.recycle()
            compose.onNodeWithTag("guidance-overview").performClick()
            compose.onNodeWithTag("guidance-recenter").performClick()
            compose.onNodeWithTag("guidance-directions").performClick()
            compose.onNodeWithTag("map-route-maneuvers-list").assertIsDisplayed()
            compose.runOnIdle { state.value = state.value.copy(gpsLost = true) }
            compose.onNodeWithTag("map-route-maneuvers-list").assertDoesNotExist()
            compose.onNodeWithTag("guidance-status").assertIsDisplayed()
            compose.onNodeWithTag("guidance-stop").performClick()
            compose.runOnIdle { assertFalse(engine.isGuiding()) }
        } finally {
            instrumentation.runOnMainSync {
                if (engine.isGuiding()) engine.stopGuidance()
                engine.cancelRoute()
            }
        }
    }
}
