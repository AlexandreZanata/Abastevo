package com.anpfuel.app.ui.map

import android.Manifest
import android.content.pm.ActivityInfo
import androidx.compose.ui.test.assertIsSelected
import androidx.test.rule.GrantPermissionRule
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.performClick
import androidx.core.view.descendants
import com.anpfuel.app.MainActivity
import com.anpfuel.app.R
import com.anpfuel.maps.engine.MapEngineHolder
import org.junit.Assert.assertSame
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import androidx.test.ext.junit.runners.AndroidJUnit4

/**
 * B-BR-MAP-HOST-INIT-01 production-path gate: the real MAP tab of the real
 * app (Hilt activity, real nav graph, real native engine), without
 * `mapContent` overrides and without manual `initialize`/`onEngineReady`
 * calls. Proves opening, surface, tab return, rotation and recreation on a
 * single engine with correct disposal.
 */
@RunWith(AndroidJUnit4::class)
class MapRouteInstrumentedTest {
    @get:Rule(order = 0) val acceptedTerms = com.anpfuel.app.AcceptedTermsRule()
    // Isolate tab and surface transitions from the first system prompt on Explore.
    @get:Rule(order = 1) val approximate = GrantPermissionRule.grant(Manifest.permission.ACCESS_COARSE_LOCATION)
    @get:Rule(order = 2) val compose = createAndroidComposeRule<MainActivity>()

    private fun string(id: Int): String = compose.activity.getString(id)

    private fun waitForContent(timeout: Long, assertions: () -> Unit) {
        // The activity may briefly have no Compose root while a replacement
        // window attaches. An empty root is never evidence that a tab left.
        compose.waitUntil(timeoutMillis = timeout) {
            try {
                assertions()
                true
            } catch (_: AssertionError) {
                false
            } catch (e: IllegalStateException) {
                if (e.message?.startsWith("No compose hierarchies found") != true) throw e
                false
            }
        }
        assertions()
    }

    private fun waitForRecenter(timeout: Long = 45_000) {
        val label = string(R.string.map_recenter)
        waitForContent(timeout) {
            compose.onNodeWithContentDescription(label, substring = false, useUnmergedTree = true)
                .assertIsDisplayed()
            compose.onNodeWithTag("map-controls-card").assertIsDisplayed()
            compose.onNodeWithContentDescription(string(R.string.nav_map), useUnmergedTree = true)
                .assertIsSelected()
        }
    }

    @Test
    fun rejectedSurfaceUncoversRetryAndRendersANewViewOnTheSameEngine() {
        val mapTab = string(R.string.nav_map)
        waitForContent(15_000) { compose.onNodeWithContentDescription(mapTab).assertIsDisplayed() }
        compose.onNodeWithContentDescription(mapTab).performClick()
        waitForRecenter()
        val engine = MapEngineHolder.engine
        assertTrue(engine.isRenderingReady())
        val mapView = Class.forName("app.organicmaps.sdk.MapView")
        fun attachedSurface() = (compose.activity.window.decorView as android.view.ViewGroup)
            .descendants.single { mapView.isInstance(it) && it.isAttachedToWindow }
        val initial = compose.runOnIdle { attachedSurface() }
        // The pinned SDK exposes a setter only. Inject its actual failure signal,
        // without shipping test hooks or damaging the emulator's graphics driver.
        val report = compose.runOnIdle {
            val map = mapView.getDeclaredMethod("getMap").apply { isAccessible = true }.invoke(initial)!!
            val field = map.javaClass.getDeclaredField("mCallbackUnsupported").apply { isAccessible = true }
            val listener = checkNotNull(field.get(map))
            val method = field.type.getMethod("report")
            val signal: () -> Unit = { method.invoke(listener) }
            signal
        }
        val retry = string(R.string.map_retry)
        compose.runOnIdle { report() }
        waitForContent(10_000) {
            compose.onNodeWithContentDescription(retry).assertIsDisplayed()
            compose.onNodeWithTag("map-skeleton").assertDoesNotExist()
            compose.onNodeWithTag("map-controls-toggle").assertDoesNotExist()
        }
        assertTrue(!engine.isRenderingReady())
        compose.onNodeWithContentDescription(retry).performClick()
        waitForRecenter()
        compose.runOnIdle {
            assertTrue(!initial.isAttachedToWindow)
            assertTrue(initial !== attachedSurface())
            report()
        }
        compose.waitForIdle()
        assertSame(engine, MapEngineHolder.engine)
        assertTrue(engine.isRenderingReady())
        compose.onNodeWithContentDescription(retry).assertDoesNotExist()
        compose.onNodeWithTag("map-skeleton").assertDoesNotExist()
        waitForRecenter()
    }

    @Test
    fun productionMapTabInitializesOnceAndSurvivesLifecycle() {
        val externalMapIntent = android.content.Intent(
            android.content.Intent.ACTION_VIEW, android.net.Uri.parse("anpfuel://map"),
        ).setPackage(compose.activity.packageName)
        assertTrue("Android must resolve the external map link", externalMapIntent.resolveActivity(compose.activity.packageManager) != null)
        val mapTab = string(R.string.nav_map)
        waitForContent(15_000) {
            compose.onNodeWithContentDescription(mapTab, substring = false, useUnmergedTree = true)
                .assertIsDisplayed()
        }

        // Open Mapa through the real bottom bar: no manual engine start.
        compose.onNodeWithContentDescription(mapTab, substring = false, useUnmergedTree = true)
            .performClick()
        waitForRecenter()
        val first = MapEngineHolder.engine
        assertTrue(first.isInitialized())

        // Leave to another tab and return. The persistent host keeps the map
        // composed behind the shell, so the Map route controls must be gone
        // while the engine stays alive; the recenter assertion applies after
        // returning to the Map tab.
        val exploreTab = string(R.string.nav_explore)
        compose.onNodeWithContentDescription(exploreTab, substring = false, useUnmergedTree = true)
            .performClick()
        waitForContent(10_000) {
            compose.onNodeWithContentDescription(mapTab, substring = false, useUnmergedTree = true)
                .assertIsDisplayed()
            compose.onNodeWithContentDescription(exploreTab, useUnmergedTree = true).assertIsSelected()
            compose.onNodeWithTag("map-controls-card").assertDoesNotExist()
            compose.onNodeWithContentDescription(string(R.string.map_recenter), useUnmergedTree = true)
                .assertDoesNotExist()
        }
        compose.onNodeWithContentDescription(mapTab, substring = false, useUnmergedTree = true)
            .performClick()
        waitForRecenter()
        assertSame(first, MapEngineHolder.engine)
        assertTrue(MapEngineHolder.engine.isInitialized())

        // Rotation both ways: surface returns on the same engine.
        compose.activity.requestedOrientation = ActivityInfo.SCREEN_ORIENTATION_LANDSCAPE
        waitForRecenter()
        assertSame(first, MapEngineHolder.engine)
        compose.activity.requestedOrientation = ActivityInfo.SCREEN_ORIENTATION_PORTRAIT
        waitForRecenter()
        assertSame(first, MapEngineHolder.engine)

        // Recreation: surface returns on the same engine.
        compose.runOnUiThread { compose.activity.recreate() }
        waitForRecenter()
        assertSame(first, MapEngineHolder.engine)
        assertTrue(MapEngineHolder.engine.isInitialized())
    }
}
