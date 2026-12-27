package com.anpfuel.app.ui.map

import android.content.Context
import android.util.Log
import androidx.test.core.app.ApplicationProvider
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.anpfuel.domain.routing.NativeRoutePreview
import com.anpfuel.domain.routing.NativeRouteRequest
import com.anpfuel.domain.routing.NativeRouteResult
import com.anpfuel.domain.routing.NavigationFix
import com.anpfuel.domain.routing.RoutePoint
import com.anpfuel.maps.engine.DirectedRoadLeg
import com.anpfuel.maps.engine.DirectedRoadRouter
import com.anpfuel.maps.engine.DynamicRoadNavigator
import com.anpfuel.maps.engine.MapEngineHolder
import java.io.File
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicReference
import kotlin.math.ceil
import kotlin.math.hypot
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith

/** Real offline car geometry with generated samples. Emits counts and timings only. */
@RunWith(AndroidJUnit4::class)
class DynamicRoadNavigatorInstrumentedTest {
    private val instrumentation = InstrumentationRegistry.getInstrumentation()
    private val engine get() = MapEngineHolder.engine

    private fun route(points: List<RoutePoint>): NativeRoutePreview {
        val result = AtomicReference<NativeRouteResult>()
        val done = CountDownLatch(1)
        instrumentation.runOnMainSync {
            assertTrue(engine.buildRoute(NativeRouteRequest(points)) {
                result.set(it)
                done.countDown()
            })
        }
        assertTrue("offline car route", done.await(60, TimeUnit.SECONDS))
        return (result.get() as NativeRouteResult.Ready).preview
    }

    @Test
    fun replayOfflineStreetsAndSelectOnlyDirectedLegs() {
        val app = ApplicationProvider.getApplicationContext<Context>()
        assertTrue("Curitiba fixture required", File(app.filesDir, "261004/Brazil_Parana_East.mwm").isFile)
        val ready = CountDownLatch(1)
        instrumentation.runOnMainSync { assertTrue(engine.initialize(app) { ready.countDown() }) }
        assertTrue(ready.await(45, TimeUnit.SECONDS))
        instrumentation.runOnMainSync { assertTrue(engine.reloadMaps()) }
        try {
            // Same public city fixtures as the offline car route contract.
            val a = RoutePoint(-25.4295, -49.2719, "Fixture A")
            val b = RoutePoint(-25.4280, -49.2630, "Fixture B")
            val c = RoutePoint(-25.4222, -49.2640, "Fixture C")
            val ab = route(listOf(a, b))
            val bc = route(listOf(b, c))
            val ac = route(listOf(a, c))
            val legs = listOf(DirectedRoadLeg(0, 1, ab), DirectedRoadLeg(1, 2, bc), DirectedRoadLeg(0, 2, ac))
            val choice = checkNotNull(DirectedRoadRouter.fastest(3, 0, 2, legs))
            val direct = ac.seconds < ab.seconds + bc.seconds ||
                (ac.seconds == ab.seconds + bc.seconds && ac.distanceMeters <= ab.distanceMeters + bc.distanceMeters)
            assertTrue(choice.contentEquals(if (direct) intArrayOf(2) else intArrayOf(0, 1)))
            assertNull(DirectedRoadRouter.fastest(3, 2, 0, legs))
            replay(ac)
        } finally {
            instrumentation.runOnMainSync { engine.cancelRoute() }
        }
    }

    private fun replay(preview: NativeRoutePreview) {
        assertTrue(preview.geometry.size > 2)
        val navigator = DynamicRoadNavigator()
        val fixes = mutableListOf<NavigationFix>()
        fun add(lat: Double, lon: Double) {
            val second = fixes.size + 1L
            fixes += NavigationFix(lat, lon, 4f, second * 1000L, second * 1_000_000_000L, speedMetersPerSecond = 8f)
        }
        val first = preview.geometry.first()
        add(first.latitude, first.longitude)
        preview.geometry.zipWithNext { start, end ->
            val dy = end.latitude - start.latitude
            val dx = end.longitude - start.longitude
            val steps = ceil(hypot(dx, dy) * 111_320 / 8).toInt().coerceAtLeast(1)
            repeat(steps) { i ->
                val fraction = (i + 1.0) / steps
                add(start.latitude + fraction * dy, start.longitude + fraction * dx)
            }
        }
        try {
            assertTrue(navigator.bind(preview))
            var last = 0.0
            val start = System.nanoTime()
            for (fix in fixes) {
                val frame = checkNotNull(navigator.update(fix, fix.elapsedRealtimeNanos))
                assertTrue(frame.snapped && !frame.offRoute)
                assertTrue(frame.traveledMeters >= last)
                assertTrue(frame.completionPercent in 0.0..100.0)
                assertTrue(frame.bearingDegrees in 0.0..360.0 && frame.zoom in 15..18)
                last = frame.traveledMeters
            }
            val micros = (System.nanoTime() - start) / 1000
            assertTrue("reached end of preview", last >= preview.distanceMeters - 1.0)
            assertNull(navigator.update(fixes.last(), fixes.last().elapsedRealtimeNanos))
            Log.i("RoadNavigatorTest", "points=${preview.geometry.size} fixes=${fixes.size} elapsedUs=$micros")
            navigator.clear()
            assertFalse(navigator.isBound)
            assertTrue(navigator.bind(preview))
        } finally {
            navigator.close()
        }
        assertFalse(navigator.bind(preview))
    }
}
