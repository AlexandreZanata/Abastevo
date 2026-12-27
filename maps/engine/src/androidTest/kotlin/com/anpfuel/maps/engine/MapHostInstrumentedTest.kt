package com.anpfuel.maps.engine

import android.Manifest
import androidx.activity.compose.LocalActivityResultRegistryOwner
import androidx.activity.result.ActivityResultRegistry
import androidx.activity.result.ActivityResultRegistryOwner
import androidx.activity.result.contract.ActivityResultContract
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.mutableStateOf
import androidx.core.app.ActivityOptionsCompat
import android.content.Context
import android.view.SurfaceView
import android.view.View
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.Assert.assertFalse
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class MapHostInstrumentedTest {
    @get:Rule val compose = createComposeRule()

    private class FakeEngine(
        private val readyImmediately: Boolean = true,
        var initResult: Boolean = true,
        /** Creates the map view, and the test reports when it has drawn. */
        private val mapView: ((Context) -> View)? = null,
    ) : MapEngine {
        val drawn = mutableListOf<() -> Unit>()
        var readiness: (() -> Unit)? = null
        var initialized = false
        var initCalls = 0
        var viewCreated = false
        var recenterCalls = 0
        override fun initialize(context: Context, onReady: () -> Unit): Boolean {
            initCalls++
            if (!initResult) return false
            initialized = true
            readiness = onReady
            if (readyImmediately) onReady()
            return true
        }
        override fun newMapView(context: Context): View {
            viewCreated = true
            return View(context)
        }
        override fun newMapView(context: Context, onRendered: () -> Unit, onFailure: () -> Unit): View {
            val create = mapView ?: return super.newMapView(context, onRendered, onFailure)
            drawn += onRendered
            return create(context)
        }
        override fun setViewport(latitude: Double, longitude: Double, zoom: Int) = Unit
        override fun currentCenter(): MapCenter? = MapCenter(-25.42, -49.27)
        override fun recenter(): Boolean { recenterCalls++; return true }
        override fun isInitialized(): Boolean = initialized
        override fun search(context: Context, query: String, onResult: (List<MapSearchResult>) -> Unit): Boolean = true
        override fun buildCarRoute(startLatitude: Double, startLongitude: Double, endLatitude: Double, endLongitude: Double, onResult: (MapRouteInfo?) -> Unit): Boolean = true
        override fun setOverlayMarkers(markers: List<MapOverlayMarker>): Boolean = true
        override fun overlayClusters(): List<MapOverlayCluster> = emptyList()
        override fun setOnOverlaySelected(listener: (MapOverlaySelection) -> Unit) = Unit
        override fun cancelSearch() = Unit
        override fun cancelRoute() = Unit
        override fun release() = Unit
    }

    private class FakeStore : MapCameraStore {
        var camera: MapCamera? = null
        override fun load(): MapCamera? = camera
        override fun save(camera: MapCamera) { this.camera = camera }
    }

    // B-BR-MAP-HOST-INIT-01. An inactive map must never offer actions to accessibility services.
    @Test
    fun switchingTabsHidesRecenterWithoutReinitializingTheMap() {
        val engine = FakeEngine()
        val active = mutableStateOf(true)
        val camera = FakeStore()
        compose.setContent { MapHost(engine, active = active.value, cameraStore = camera) }
        compose.onNodeWithContentDescription("Recenter map").assertIsDisplayed()
        compose.runOnIdle { active.value = false }
        compose.onNodeWithContentDescription("Recenter map").assertDoesNotExist()
        compose.runOnIdle { active.value = true }
        compose.onNodeWithContentDescription("Recenter map").assertIsDisplayed()
        compose.runOnIdle { assertEquals(1, engine.initCalls) }
    }

    @Test
    fun retryAndFailureAreAvailableOnlyOnTheMapTab() {
        val engine = FakeEngine(initResult = false)
        val active = mutableStateOf(false)
        val camera = FakeStore()
        compose.setContent { MapHost(engine, active = active.value, cameraStore = camera) }
        compose.onNodeWithText("Map unavailable").assertDoesNotExist()
        compose.onNodeWithContentDescription("Retry").assertDoesNotExist()
        compose.runOnIdle { active.value = true }
        compose.onNodeWithText("Map unavailable").assertIsDisplayed()
        compose.onNodeWithContentDescription("Retry").assertIsDisplayed()
    }

    // B-BR-MAP-SURFACE-02. A view that stays invisible never gets a surface from the system.
    @Test
    fun aMapViewWithoutASurfaceEndsInTheRetryMessageAndTheNextOneIsUsed() {
        val engine = FakeEngine(mapView = { context ->
            object : SurfaceView(context) {
                override fun setVisibility(visibility: Int) = super.setVisibility(INVISIBLE)
            }
        })
        val camera = FakeStore()
        compose.mainClock.autoAdvance = false
        compose.setContent { MapHost(engine, cameraStore = camera) }
        compose.mainClock.advanceTimeBy(9_000)
        compose.onNodeWithText("Map unavailable").assertDoesNotExist()
        compose.mainClock.advanceTimeBy(2_000)
        compose.onNodeWithText("Map unavailable").assertIsDisplayed()
        compose.onNodeWithContentDescription("Retry").performClick()
        compose.mainClock.advanceTimeBy(1_000)
        compose.onNodeWithText("Map unavailable").assertDoesNotExist()
        compose.runOnIdle {
            assertEquals(2, engine.initCalls)
            assertEquals(2, engine.drawn.size)
            engine.drawn.first()()
            engine.drawn.last()()
        }
        compose.mainClock.advanceTimeBy(20_000)
        compose.onNodeWithText("Map unavailable").assertDoesNotExist()
        compose.onNodeWithContentDescription("Recenter map").assertIsDisplayed()
    }

    // Approximate location is sufficient for recentering. Keep precise location optional.
    @Test
    fun recenterRequestsBothGranularitiesInOnePrompt() {
        val requests = mutableListOf<List<String>>()
        val registry = object : ActivityResultRegistry() {
            override fun <I, O> onLaunch(
                requestCode: Int, contract: ActivityResultContract<I, O>, input: I, options: ActivityOptionsCompat?,
            ) {
                val permissions = contract.createIntent(InstrumentationRegistry.getInstrumentation().targetContext, input)
                    .getStringArrayExtra(ActivityResultContracts.RequestMultiplePermissions.EXTRA_PERMISSIONS)
                requests.add(requireNotNull(permissions).toList())
            }
        }
        val owner = object : ActivityResultRegistryOwner {
            override val activityResultRegistry = registry
        }
        val engine = FakeEngine()
        val camera = FakeStore()
        compose.setContent {
            CompositionLocalProvider(LocalActivityResultRegistryOwner provides owner) {
                MapHost(engine, cameraStore = camera)
            }
        }
        compose.onNodeWithContentDescription("Recenter map").performClick()
        compose.runOnIdle {
            assertEquals(listOf(listOf(Manifest.permission.ACCESS_FINE_LOCATION, Manifest.permission.ACCESS_COARSE_LOCATION)), requests)
            assertEquals(0, engine.recenterCalls)
        }
    }

    @Test
    fun surfaceWaitsForNativeInitialization() {
        val engine = FakeEngine(readyImmediately = false)
        compose.setContent { MapHost(engine, cameraStore = FakeStore()) }
        compose.waitForIdle()
        assertFalse(engine.viewCreated)
        compose.runOnIdle { engine.readiness?.invoke() }
        compose.waitForIdle()
        assertTrue(engine.viewCreated)
    }

    @Test
    fun hostCreatesMapAndDoesNotStartLocationOnEntry() {
        val engine = FakeEngine()
        compose.setContent { MapHost(engine, cameraStore = FakeStore()) }
        compose.waitForIdle()
        assertTrue(engine.initialized)
        assertTrue(engine.viewCreated)
        compose.onNodeWithContentDescription("Recenter map").assertIsDisplayed()
        assertEquals(0, engine.recenterCalls)
    }

    @Test
    fun initFailureShowsErrorAndRetryStartsEngineOnce() {
        val engine = FakeEngine(readyImmediately = false, initResult = false)
        compose.setContent {
            MapHost(
                engine,
                cameraStore = FakeStore(),
                initErrorMessage = "Map unavailable",
                retryLabel = "Retry",
            )
        }
        compose.waitForIdle()
        assertEquals(1, engine.initCalls)
        assertFalse(engine.viewCreated)
        compose.onNodeWithText("Map unavailable").assertIsDisplayed()
        compose.onNodeWithContentDescription("Retry").assertIsDisplayed()
    }

    @Test
    fun retryAfterFailureReachesReadySurface() {
        val engine = FakeEngine(readyImmediately = true, initResult = false)
        compose.setContent {
            MapHost(
                engine,
                cameraStore = FakeStore(),
                initErrorMessage = "Map unavailable",
                retryLabel = "Retry",
            )
        }
        compose.waitForIdle()
        compose.onNodeWithText("Map unavailable").assertIsDisplayed()
        compose.runOnIdle { engine.initResult = true }
        compose.onNodeWithContentDescription("Retry").performClick()
        compose.waitForIdle()
        assertEquals(2, engine.initCalls)
        assertTrue(engine.viewCreated)
        compose.onNodeWithContentDescription("Recenter map").assertIsDisplayed()
    }
}
