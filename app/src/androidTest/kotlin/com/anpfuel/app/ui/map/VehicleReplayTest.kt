package com.anpfuel.app.ui.map

import android.graphics.Bitmap
import android.os.SystemClock
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertTextEquals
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
import kotlin.math.atan2
import kotlin.math.ceil
import kotlin.math.cos
import kotlin.math.hypot
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.runBlocking
import org.junit.Test
import org.junit.runner.RunWith

/** The engine renders its own synthetic fix. No location subscription or saved track. */
@RunWith(AndroidJUnit4::class)
class VehicleReplayTest {
    @get:Rule val compose = createComposeRule()
    private val instrumentation = InstrumentationRegistry.getInstrumentation()
    private val engine get() = MapEngineHolder.engine
    private var pixels = IntArray(0)

    private fun readFrame(image: Bitmap): IntArray {
        val size = image.width * image.height
        if (pixels.size != size) pixels = IntArray(size)
        image.getPixels(pixels, 0, image.width, 0, 0, image.width, image.height)
        return pixels
    }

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
        // A surface can exist while the initial camera is still travelling
        // from a world view. Check the street paint before planning starts moving the camera.
        waitForStreets(origin, requirePaint = true)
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
            val output = File(app.cacheDir, "vehicle-replay.png")
            check(!output.exists() || output.delete()) { "stale replay screenshot" }
            val deadline = SystemClock.elapsedRealtime() + 90_000L
            var due = SystemClock.elapsedRealtime()
            var count = 0
            var matches = 0
            var recentered = false
            var captured = false
            val immediateTurns = mutableSetOf<String>()
            loop@ for ((a, b) in preview.geometry.zipWithNext()) {
                val dy = b.latitude - a.latitude
                val dx = (b.longitude - a.longitude) * cos(Math.toRadians(a.latitude))
                val meters = hypot(dx, dy) * 111_320
                if (meters < 0.01) continue
                val n = ceil(meters / 8).toInt().coerceAtLeast(1)
                val course = ((Math.toDegrees(atan2(dx, dy)) + 360) % 360).toFloat()
                for (index in 0 until n) {
                    Thread.sleep((due - SystemClock.elapsedRealtime()).coerceAtLeast(0L))
                    if (SystemClock.elapsedRealtime() >= deadline) break@loop
                    // Never catch up with a burst of fixes after a slow renderer or screenshot.
                    val timestamp = SystemClock.elapsedRealtimeNanos()
                    due = SystemClock.elapsedRealtime() + 1_000L
                    val fix = NavigationFix(
                        a.latitude + dy * index / n, a.longitude + (b.longitude - a.longitude) * index / n,
                        4f, System.currentTimeMillis(), timestamp, speedMetersPerSecond = (meters / n).toFloat(),
                        bearingDegrees = if (course == 0f) 360f else course,
                    )
                    runBlocking(Dispatchers.Main.immediate) {
                        val feed = checkNotNull(engine.feedGuidanceFix(fix, timestamp))
                        if (feed.matchingRoad) matches++
                        state.value = state.value.advance(feed, System.currentTimeMillis())
                    }
                    // Advance Compose even on fixes without a screenshot.
                    compose.waitForIdle()
                    count++
                    if (count == 12) assertTrue("car matched the street geometry", matches >= 5)
                    if (count < 12 || state.value.progress == null || state.value.instructionsPaused) continue
                    if (!recentered) {
                        compose.onNodeWithTag("guidance-recenter").performClick()
                        recentered = true
                    }
                    val progress = checkNotNull(state.value.progress)
                    if (progress.turnMeters < 1 && progress.direction != "NO_TURN") {
                        compose.onNodeWithTag("guidance-turn-distance", useUnmergedTree = true)
                            .assertIsDisplayed().assertTextEquals(app.getString(com.anpfuel.app.R.string.drive_now))
                        immediateTurns.add(progress.nextStreet)
                    }
                    if (captured && immediateTurns.size >= 2) break@loop
                    if (captured || count % 2 != 0) continue
                    compose.waitForIdle()
                    val image = checkNotNull(instrumentation.uiAutomation.takeScreenshot())
                    try {
                        if (!renderedVehicleOnRoute(readFrame(image), image.width, image.height)) continue
                        compose.onNodeWithTag("guidance-arrival").assertIsDisplayed()
                        compose.onNodeWithTag("guidance-progress-bar").assertIsDisplayed()
                        waitForStreets(origin)
                        output.outputStream().use { out ->
                            assertTrue(image.compress(Bitmap.CompressFormat.PNG, 100, out))
                        }
                        captured = true
                        if (immediateTurns.size >= 2) break@loop
                    } finally {
                        image.recycle()
                    }
                }
            }
            assertTrue("expected the vehicle and route in one live map frame after $count fixes", captured)
            assertTrue("both distinct intersections must display the immediate cue", immediateTurns.size >= 2)
            assertTrue(state.value.progress != null && !state.value.instructionsPaused)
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

    private fun waitForStreets(origin: RoutePoint, requirePaint: Boolean = false) {
        var painted = !requirePaint
        var nextCapture = 0L
        var scale = 0
        var centered = false
        val until = SystemClock.elapsedRealtime() + 60_000L
        do {
            instrumentation.runOnMainSync {
                engine.liveView()?.let { frame ->
                    scale = frame.drawScale
                    centered = hypot(frame.center.latitude - origin.latitude, frame.center.longitude - origin.longitude) < 0.02
                }
            }
            if (centered && scale >= 14) {
                if (painted) break
                if (SystemClock.elapsedRealtime() >= nextCapture) {
                    val image = checkNotNull(instrumentation.uiAutomation.takeScreenshot())
                    try {
                        painted = renderedStreetFrame(readFrame(image), image.width, image.height, requireVehicle = false)
                    } finally {
                        image.recycle()
                    }
                    if (painted) break
                    nextCapture = SystemClock.elapsedRealtime() + 1_000L
                }
            }
            Thread.sleep(250)
        } while (SystemClock.elapsedRealtime() < until)
        android.util.Log.i("VehicleReplay", "streetScale=$scale centered=$centered")
        assertTrue("expected a street-level view around the route, scale=$scale", centered && scale >= 14)
        assertTrue("expected painted streets before route planning", painted)
    }

    @Test fun vehicleAndRouteCannotHideMissingMapTiles() {
        val width = 240
        val height = 480
        fun frame(blank: (Int, Int) -> Boolean): Boolean {
            val pixels = IntArray(width * height) {
                if (blank(it % width, it / width)) 0xf7f7f7 else 0xdadad6
            }
            fun stripe(x: Int, y: Int, w: Int, h: Int, color: Int) {
                for (row in y until y + h) pixels.fill(color, row * width + x, row * width + x + w)
            }
            stripe(30, 209, 90, 6, 0x005bd2)
            stripe(30, 210, 90, 4, 0x0087ff)
            stripe(114, 206, 12, 10, 0x0f84ef)
            stripe(115, 207, 10, 2, 0x2fb8ef)
            stripe(124, 212, 2, 4, 0xf04451)
            return renderedVehicleOnRoute(pixels, width, height)
        }
        assertTrue(frame { _, _ -> false })
        assertFalse(frame { _, y -> y >= height * 5 / 8 })
        assertFalse(frame { x, y -> x in 60..179 && y in 150..269 })
    }
}

// BUC-NAV-02. Match the installed light map style and the app's textured vehicle.
// The route alone also appears in a preview. The blue origin pin has no windows or tail lights.
internal fun renderedVehicleOnRoute(pixels: IntArray, width: Int, height: Int): Boolean =
    renderedStreetFrame(pixels, width, height, requireVehicle = true)

private fun renderedStreetFrame(pixels: IntArray, width: Int, height: Int, requireVehicle: Boolean): Boolean {
    val short = minOf(width, height)
    val radius = (short / 12).coerceAtLeast(24)
    val columns = width / radius + 1
    val cells = Array(columns * (height / radius + 1)) { IntArray(6) }
    var lane = 0
    var outline = 0
    // Reject an early route overlay floating above unpainted tiles. This fixed
    // downtown 3D fixture has grey buildings across the middle half of the map.
    val painted = IntArray(4)
    val lower = IntArray(4)
    var minX = width
    var maxX = 0
    var minY = height
    var maxY = 0
    for (y in height / 8 until height * 7 / 8) {
        for (x in 0 until width) {
            val color = pixels[y * width + x]
            val r = color ushr 16 and 255
            val g = color ushr 8 and 255
            val b = color and 255
            val building = r in 155..229 && g in (r - 8)..(r + 8) && b in (r - 18)..(r + 8)
            if (building && y in height / 4 until height * 3 / 4) {
                val column = x * 4 / width
                painted[column]++
                if (y >= height * 5 / 8) lower[column]++
            }
            if (!requireVehicle) continue
            val part = when {
                building -> 5
                r in 222..255 && g in 38..86 && b in 54..102 -> 4 // tail lights
                r in 26..70 && g in 159..203 && b >= 225 -> 3 // glass
                r <= 24 && g in 77..113 && b in 187..223 -> 1 // outline
                r <= 4 && g in 130..140 && b >= 250 -> 0 // route
                r in 5..24 && g in 121..157 && b >= 230 -> 2 // roof
                else -> continue
            }
            if (part == 0) {
                lane++
                minX = minOf(minX, x)
                maxX = maxOf(maxX, x)
                minY = minOf(minY, y)
                maxY = maxOf(maxY, y)
            }
            if (part == 1) outline++
            // Overlapping windows avoid splitting the car at a cell boundary.
            val cell = y / radius * columns + x / radius
            cells[cell][part]++
            if (x >= radius) cells[cell - 1][part]++
            if (y >= radius) {
                cells[cell - columns][part]++
                if (x >= radius) cells[cell - columns - 1][part]++
            }
        }
    }
    if (painted.count { it >= width * height / 200 } < 3) return false
    // The far blocks may load first. Require 8% building paint in three quarters
    // of the lower street band, then 12.5% in the same 2x2 window as the car.
    if (lower.count { it >= width * height / 400 } < 3) return false
    if (!requireVehicle) return true
    if (lane < short || outline < short / 8 || maxOf(maxX - minX, maxY - minY) < short / 6) return false
    return cells.any {
        it[0] >= 40 && it[1] >= 8 && it[2] >= 24 && it[3] >= 8 && it[4] >= 4 && it[5] >= radius * radius / 2
    }
}
