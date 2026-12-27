package com.anpfuel.maps.engine

import android.content.Context
import android.view.View
import io.mockk.every
import io.mockk.mockk
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/**
 * B-BR-MAP-HOST-INIT-01: the ViewModel owns native initialization exactly
 * once, on the application context, with error + retry. Covers the
 * production Hilt path (`MapHost()` without an explicit engine), which the
 * fake-host Compose tests do not exercise.
 */
class MapInitTest {
    private class InitFakeEngine(var result: Boolean = true) : MapEngine {
        override var canRetryStartup = true
        var failLater = false
        var failure: (() -> Unit)? = null
        override fun initialize(context: Context, onFailure: () -> Unit, onReady: () -> Unit): Boolean {
            if (!failLater) return initialize(context, onReady)
            failure = onFailure
            pending = onReady
            calls++
            return true
        }
        var calls = 0
        val contexts = mutableListOf<Context>()
        var pending: (() -> Unit)? = null
        override fun initialize(context: Context, onReady: () -> Unit): Boolean {
            calls++
            contexts += context
            if (result) onReady() else pending = onReady
            return result
        }
        val surfaces = mutableListOf<Pair<() -> Unit, () -> Unit>>()
        override fun newMapView(context: Context): View = mockk()
        override fun newMapView(context: Context, onRendered: () -> Unit, onFailure: () -> Unit): View {
            surfaces.add(onRendered to onFailure)
            return newMapView(context)
        }
        override fun setViewport(latitude: Double, longitude: Double, zoom: Int) = Unit
        override fun currentCenter(): MapCenter? = null
        override fun recenter() = false
        override fun isInitialized() = true
        override fun search(context: Context, query: String, onResult: (List<MapSearchResult>) -> Unit) = true
        override fun buildCarRoute(sLat: Double, sLon: Double, eLat: Double, eLon: Double, onResult: (MapRouteInfo?) -> Unit) = true
        override fun setOverlayMarkers(markers: List<MapOverlayMarker>) = true
        override fun overlayClusters() = emptyList<MapOverlayCluster>()
        override fun setOnOverlaySelected(listener: (MapOverlaySelection) -> Unit) = Unit
        override fun cancelSearch() = Unit
        override fun cancelRoute() = Unit
        override fun release() = Unit
    }

    private class FakeStore : MapCameraStore {
        override fun load(): MapCamera? = null
        override fun save(camera: MapCamera) = Unit
    }

    private fun contexts(): Pair<Context, Context> {
        val app = mockk<Context>()
        val activity = mockk<Context>()
        every { activity.applicationContext } returns app
        return activity to app
    }

    @Test fun `rejected submission cannot retry a discarded native queue`() {
        for (failure in listOf(java.util.concurrent.RejectedExecutionException(), UnsatisfiedLinkError())) {
            val engine = ComapsMapEngine(startupWorker = java.util.concurrent.Executor { throw failure })
            val thrown = org.junit.jupiter.api.Assertions.assertThrows(failure.javaClass) {
                engine.submitStartup(Runnable { error("must not run") })
            }
            org.junit.jupiter.api.Assertions.assertSame(failure, thrown)
            assertFalse(engine.canRetryStartup)
        }
    }

    @Test fun `surface failure is retryable and old views cannot affect the replacement`() {
        val engine = InitFakeEngine()
        val vm = MapViewModel(engine, FakeStore())
        val (activity, _) = contexts()
        vm.ensureInitialized(activity)
        vm.newMapView(activity)
        assertEquals(1, engine.surfaces.size)
        val old = engine.surfaces.single()
        old.first()
        old.second()
        assertFalse(vm.state.value.ready)
        assertFalse(vm.state.value.rendered)
        assertEquals("map-surface-failed", vm.state.value.initError)
        assertTrue(vm.canRetryStartup)
        vm.retryInit(activity)
        vm.newMapView(activity)
        old.first()
        old.second()
        assertTrue(vm.state.value.ready)
        assertFalse(vm.state.value.rendered)
        engine.surfaces.last().first()
        assertTrue(vm.state.value.rendered)
        assertEquals(null, vm.state.value.initError)
        vm.dispose()
        engine.surfaces.last().second()
        assertEquals(null, vm.state.value.initError)
    }

    @Test fun `a view left without a surface offers retry and one that drew is kept`() {
        val engine = InitFakeEngine()
        val vm = MapViewModel(engine, FakeStore())
        val (activity, _) = contexts()
        vm.ensureInitialized(activity)
        vm.newMapView(activity)
        vm.onSurfaceMissing()
        // The message and its button only show while the map is not ready.
        assertFalse(vm.state.value.ready)
        assertEquals("map-surface-failed", vm.state.value.initError)
        engine.surfaces.last().first()
        assertFalse(vm.state.value.rendered)
        vm.retryInit(activity)
        assertEquals(null, vm.state.value.initError)
        vm.newMapView(activity)
        engine.surfaces.last().first()
        vm.onSurfaceMissing()
        assertTrue(vm.state.value.ready && vm.state.value.rendered)
        assertEquals(null, vm.state.value.initError)
    }

    @Test fun `ensureInitialized starts engine once on the application context`() {
        val engine = InitFakeEngine()
        val vm = MapViewModel(engine, FakeStore())
        val (activity, app) = contexts()
        vm.ensureInitialized(activity)
        vm.ensureInitialized(activity)
        assertEquals(1, engine.calls)
        assertTrue(engine.contexts.single() === app)
        assertTrue(vm.state.value.ready)
    }

    @Test fun `synchronous init failure surfaces error and retry re-invokes once`() {
        val engine = InitFakeEngine(result = false)
        val vm = MapViewModel(engine, FakeStore())
        val (activity, _) = contexts()
        vm.ensureInitialized(activity)
        assertFalse(vm.state.value.ready)
        assertEquals("map-init-failed", vm.state.value.initError)
        engine.result = true
        vm.retryInit(activity)
        assertEquals(2, engine.calls)
        assertTrue(vm.state.value.ready)
        assertEquals(null, vm.state.value.initError)
    }

    @Test fun `late readiness after disposal never revives the host`() {
        val engine = InitFakeEngine(result = false)
        val vm = MapViewModel(engine, FakeStore())
        val (activity, _) = contexts()
        vm.ensureInitialized(activity)
        vm.dispose()
        engine.pending?.invoke()
        assertFalse(vm.state.value.ready)
    }

    @Test fun `async failure releases the loading screen and invalidates an old reply`() {
        val engine = InitFakeEngine().apply { failLater = true }
        val vm = MapViewModel(engine, FakeStore())
        val (activity, _) = contexts()
        vm.ensureInitialized(activity)
        val stale = engine.pending!!
        val failed = engine.failure!!
        failed()
        assertEquals("map-init-failed", vm.state.value.initError)
        vm.retryInit(activity)
        stale()
        failed()
        assertFalse(vm.state.value.ready)
        assertEquals(null, vm.state.value.initError)
        engine.pending!!()
        assertTrue(vm.state.value.ready)
        assertEquals(2, engine.calls)
    }

    @Test fun `a partial native singleton cannot be retried in this process`() {
        val engine = InitFakeEngine().apply { failLater = true }
        val vm = MapViewModel(engine, FakeStore())
        val context = contexts().first
        vm.ensureInitialized(context)
        engine.canRetryStartup = false
        engine.failure!!()
        vm.retryInit(context)
        assertEquals(1, engine.calls)
        assertFalse(vm.canRetryStartup)
        assertFalse(vm.state.value.ready)
        assertEquals("map-init-failed", vm.state.value.initError)
    }

    @Test fun `closing an overlapping Activity preserves the other startup outcome`() {
        for (success in listOf(true, false)) {
            val waiting = MapReadyCallbacks()
            val engine = object : MapEngine by ComapsMapEngine() {
                var releases = 0
                override fun initialize(context: Context, onFailure: () -> Unit, onReady: () -> Unit): Boolean {
                    waiting.add(onFailure, onReady)
                    return true
                }
                override fun setViewport(latitude: Double, longitude: Double, zoom: Int) = Unit
                override fun release() {
                    releases++
                    waiting.invalidate()
                }
            }
            val first = MapViewModel(engine, FakeStore())
            val second = MapViewModel(engine, FakeStore())
            first.ensureInitialized(contexts().first)
            second.ensureInitialized(contexts().first)
            second.dispose()
            waiting.take(success).forEach { it() }
            assertEquals(success, first.state.value.ready)
            assertEquals(if (success) null else "map-init-failed", first.state.value.initError)
            assertFalse(second.state.value.ready)
            assertEquals(null, second.state.value.initError)
            assertEquals(0, engine.releases)
            first.dispose()
            assertEquals(1, engine.releases)
        }
    }

    @Test fun `explicit release discards old registrations before a new host attaches`() {
        val engine = ComapsMapEngine()
        val old = Any()
        val current = Any()
        engine.attachHost(old)
        engine.release()
        engine.attachHost(current)
        engine.attachHost(current)
        assertFalse(engine.detachHost(old))
        assertTrue(engine.detachHost(current))
    }

    @Test fun `a missing settings directory is retryable without masking other assertions`() {
        val first = createMapPlatform<String> { throw AssertionError("Can't create settingsDir fixture") }
        assertEquals(null, first)
        assertEquals("ready", createMapPlatform { "ready" })
        org.junit.jupiter.api.Assertions.assertThrows(AssertionError::class.java) {
            createMapPlatform<String> { throw AssertionError("unexpected invariant") }
        }
    }

    @Test fun `detached host ignores failed startup`() {
        val engine = InitFakeEngine().apply { failLater = true }
        val vm = MapViewModel(engine, FakeStore())
        vm.ensureInitialized(contexts().first)
        vm.dispose()
        engine.failure!!()
        assertEquals(null, vm.state.value.initError)
    }
}
