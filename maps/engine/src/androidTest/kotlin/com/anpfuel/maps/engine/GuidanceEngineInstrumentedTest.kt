package com.anpfuel.maps.engine

import android.content.Context
import android.os.SystemClock
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.test.core.app.ApplicationProvider
import androidx.test.ext.junit.runners.AndroidJUnit4
import app.organicmaps.sdk.Framework
import app.organicmaps.sdk.location.TrackRecorder
import com.anpfuel.domain.routing.GuidancePolicy
import com.anpfuel.domain.routing.NativeRoutePreview
import com.anpfuel.domain.routing.NativeRouteRequest
import com.anpfuel.domain.routing.NativeRouteResult
import com.anpfuel.domain.routing.NavigationFix
import com.anpfuel.domain.routing.RoutePoint
import java.io.File
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicBoolean
import java.util.concurrent.atomic.AtomicReference
import kotlin.math.atan2
import kotlin.math.ceil
import kotlin.math.cos
import kotlin.math.hypot
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.runBlocking
import org.junit.Test
import org.junit.runner.RunWith

/** MAP-23 / BUC-NAV-06. Two local Curitiba previews, generated fixes and no trace. */
@RunWith(AndroidJUnit4::class)
class GuidanceEngineInstrumentedTest {
    @get:Rule val compose = createComposeRule()
    private val engine = ComapsMapEngine()
    private val second = 1_000_000_000L

    private class FakeStore : MapCameraStore {
        override fun load(): MapCamera = MapCamera(-25.4295, -49.2719, 15)
        override fun save(camera: MapCamera) = Unit
    }

    @Test fun guidanceDisablesTrackBindsPreviewFeedsProgressAndStops() {
        val context = ApplicationProvider.getApplicationContext<Context>()
        for (name in listOf("World", "WorldCoasts", "Brazil_Parana_East")) {
            assertTrue("missing admitted fixture: $name", File(context.filesDir, "261004/$name.mwm").isFile)
        }
        val rendered = AtomicBoolean()
        val failed = AtomicBoolean()
        compose.setContent {
            MapHost(engine, cameraStore = FakeStore(), showRecenterControls = false,
                onReady = rendered::set, onStartupErrorChanged = failed::set)
        }
        // Compose must advance frames after the asynchronous framework callback
        // for AndroidView to attach and deliver its own render signal.
        compose.waitUntil(90_000) { failed.get() || rendered.get() }
        assertFalse("map startup failed, initialized=" + engine.isInitialized(), failed.get())
        assertTrue("map surface ready", engine.isInitialized() && engine.isRenderingReady())

        val start = RoutePoint(-25.4295, -49.2719, "Synthetic origin")
        val destination = RoutePoint(-25.4222, -49.2640, "Synthetic destination")
        val opposite = RoutePoint(2 * start.latitude - destination.latitude,
            2 * start.longitude - destination.longitude, "Synthetic detour")
        val detour = samples(preview(NativeRouteRequest(listOf(start, opposite))))
        val request = NativeRouteRequest(listOf(start, destination))
        val departure = samples(preview(request)).take(8)
        assertEquals(8, departure.size)
        assertTrue("long enough for a sustained detour", detour.size > 150)
        try {
            compose.runOnUiThread {
                assertFalse(engine.startGuidance(NativeRouteRequest(listOf(start, opposite))))
                assertTrue("guidance start", engine.startGuidance(request))
                assertTrue(engine.isGuiding())
                assertFalse("navigation must not record a trace", TrackRecorder.nativeIsTrackRecordingEnabled())
                assertFalse("MWM swap must refuse while guiding", engine.suspendMapReads())
                assertFalse(engine.beginMapPublication())
            }
            replay(departure, destination, detour)
        } finally {
            compose.runOnUiThread {
                val recorded = TrackRecorder.nativeIsTrackRecordingEnabled()
                engine.stopGuidance()
                Framework.nativeSetAutoReroute(true)
                engine.cancelRoute()
                assertFalse("trace started while feeding", recorded)
                assertFalse(engine.isGuiding())
                assertNull(engine.guidanceProgress())
                assertTrue(engine.guidanceManeuvers("en").isEmpty())
            }
        }
    }

    private fun preview(request: NativeRouteRequest): NativeRoutePreview {
        val result = AtomicReference<NativeRouteResult>()
        val latch = CountDownLatch(1)
        compose.runOnUiThread { assertTrue(engine.buildRoute(request) { result.set(it); latch.countDown() }) }
        assertTrue("native route timeout", latch.await(60, TimeUnit.SECONDS))
        assertTrue("offline preview expected", result.get() is NativeRouteResult.Ready)
        return (result.get() as NativeRouteResult.Ready).preview
    }

    /** Walk every real street segment at most eight metres per simulated second. */
    private fun samples(preview: NativeRoutePreview): List<RoutePoint> = buildList {
        add(preview.geometry.first())
        for ((a, b) in preview.geometry.zipWithNext()) {
            val dy = b.latitude - a.latitude
            val dx = b.longitude - a.longitude
            val count = ceil(hypot(dx, dy) * 111_320 / 8).toInt().coerceAtLeast(1)
            for (i in 1..count) add(RoutePoint(a.latitude + dy * i / count, a.longitude + dx * i / count, ""))
        }
    }

    private fun replay(departure: List<RoutePoint>, destination: RoutePoint, detour: List<RoutePoint>) {
        val base = SystemClock.elapsedRealtimeNanos() - (departure.size - 1) * second
        val utc = System.currentTimeMillis() - 180_000L
        var tick = -1L
        var previous = departure.first()
        fun fix(point: RoutePoint, time: Long): NavigationFix {
            val east = (point.longitude - previous.longitude) * cos(Math.toRadians(point.latitude))
            val north = point.latitude - previous.latitude
            val course = (Math.toDegrees(atan2(east, north)) + 360.0) % 360.0
            return NavigationFix(point.latitude, point.longitude, 5f, utc + time * 1_000L, base + time * second,
                speedMetersPerSecond = (hypot(east, north) * 111_195).toFloat().coerceAtMost(8f),
                bearingDegrees = course.toFloat())
        }
        fun send(sample: NavigationFix): GuidanceFeed = runBlocking(Dispatchers.Main.immediate) {
            checkNotNull(engine.feedGuidanceFix(sample, sample.elapsedRealtimeNanos))
        }
        fun advance(point: RoutePoint): GuidanceFeed {
            // The SDK delivers GPS asynchronously. Yield between distinct 1 Hz
            // timestamps so its background extrapolator can post back to Main.
            Thread.sleep(40)
            val feed = send(fix(point, ++tick))
            previous = point
            assertFalse("valid fix rejected at tick $tick", feed.unreliableFix)
            assertFalse(feed.arrived)
            return feed
        }
        fun reject(sample: NavigationFix) {
            val feed = send(sample)
            assertTrue(feed.unreliableFix)
            assertNull(feed.progress)
            assertTrue(feed.notifications.isEmpty())
            assertNull(engine.guidanceProgress())
        }

        val start = departure.map(::advance)
        val heard = start.flatMap { it.notifications }.toMutableSet()
        val matched = start.filter { it.matchingRoad }
        assertTrue("accepted real street progress", matched.size >= 3)
        assertTrue(matched.zipWithNext().all { (a, b) ->
            checkNotNull(b.progress).completionPercent >= checkNotNull(a.progress).completionPercent
        })
        val revision = start.last().routeRevision
        reject(fix(previous, tick)) // duplicate timestamp
        reject(fix(destination, tick + 1)) // kilometre-scale jump in one second
        val fresh = advance(previous)
        assertTrue(fresh.matchingRoad)
        assertTrue("a rejected fix must not repeat a cue", fresh.notifications.none { it in heard })
        heard += fresh.notifications
        assertEquals(revision, fresh.routeRevision)

        // Hold the detour in the SDK's manual mode to test the deadline without
        // racing the speed of its automatic route builder. Drive back to the
        // shared origin before following the second native road geometry.
        compose.runOnUiThread { Framework.nativeSetAutoReroute(false) }
        var pausedSince = -1L
        var offRoute = false
        var expired = false
        for (point in departure.dropLast(1).asReversed() + detour.drop(1).take(150)) {
            val feed = advance(point)
            if (feed.progress?.nativeState == "OffRoute") offRoute = true
            if (!feed.deviation) {
                pausedSince = -1
                assertFalse(feed.rerouteRecoverable)
                continue
            }
            if (pausedSince < 0) pausedSince = tick
            assertTrue(feed.notifications.isEmpty() && feed.progress?.notifications.orEmpty().isEmpty())
            assertNull(feed.directionAfterTurn)
            assertNull(feed.streetAfterTurn)
            assertEquals((tick - pausedSince) * second > GuidancePolicy.REROUTE_TIMEOUT_NANOS, feed.rerouteRecoverable)
            expired = expired || feed.rerouteRecoverable
        }
        assertTrue("native SDK must confirm the detour", offRoute)
        assertTrue("an unresolved detour must time out", expired)
        compose.runOnUiThread { Framework.nativeSetAutoReroute(true) }

        // Resume at the last point on the real detour. Native route callbacks
        // and the first OnRoute sample must account for only one replacement.
        val deadline = SystemClock.elapsedRealtime() + 60_000
        var restored = false
        while (SystemClock.elapsedRealtime() < deadline) {
            val feed = advance(previous)
            if (feed.deviation || feed.progress?.nativeState != "OnRoute") continue
            assertEquals(revision + 1, feed.routeRevision)
            assertFalse(feed.rerouteRecoverable)
            assertTrue("no cue of the previous road on recovery", feed.notifications.none { it in heard })
            val stable = advance(previous)
            assertTrue(stable.matchingRoad && !stable.deviation)
            assertEquals(feed.routeRevision, stable.routeRevision)
            reject(fix(destination, tick + 1))
            restored = true
            break
        }
        assertTrue("automatic rebuild must recover on the new road", restored)
    }
}
