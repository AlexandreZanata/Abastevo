package com.anpfuel.app.ui.map

import androidx.activity.compose.setContent
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.LocalSaveableStateRegistry
import androidx.compose.runtime.saveable.SaveableStateRegistry
import androidx.compose.runtime.setValue
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithTag
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithTag
import androidx.lifecycle.SavedStateHandle
import androidx.test.ext.junit.runners.AndroidJUnit4
import com.anpfuel.app.AcceptedTermsRule
import com.anpfuel.app.MainActivity
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.data.local.map.MapGenerationEntity
import com.anpfuel.data.local.map.MapPackageEntity
import com.anpfuel.data.map.MapPackageStore
import com.anpfuel.maps.engine.MapEngineHolder
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** B-BR-MAP22-PRIVATE on the real map screen and route sheet. The activity only supplies the view models. */
@RunWith(AndroidJUnit4::class)
class CompanyAddressRouteTest {
    @get:Rule(order = 0) val acceptedTerms = AcceptedTermsRule()
    @get:Rule(order = 1) val compose = createAndroidComposeRule<MainActivity>()

    private val handle = SavedStateHandle()
    private var planner by mutableStateOf(NativeRouteViewModel(MapEngineHolder.engine, handle))
    private var ready by mutableStateOf(false)
    private var shown by mutableStateOf(true)
    private var registry = SaveableStateRegistry(null) { true }
    private lateinit var send: (MapRouteTarget) -> Unit

    @Test fun aCompanyAddressSurvivesRotationAndIsGoneAfterProcessDeath() {
        val query = "Rua da Entrega, 100"
        show()
        compose.runOnIdle { send(MapRouteTarget.Address(query)) }
        rotate()
        compose.runOnIdle { ready = true }
        awaitSheet(query)
        rotate()
        awaitSheet(query)
        compose.runOnIdle {
            assertFalse(registry.performSave().toString().contains("Entrega"))
            assertFalse(handle.keys().any { handle.get<Any>(it).toString().contains("Entrega") })
        }
        restartProcess()
        compose.onNodeWithTag("native-route-close").assertDoesNotExist()
        compose.onNodeWithTag("map-route-overlay").assertDoesNotExist()
        compose.onNodeWithTag("map-controls-toggle").assertExists()
    }

    @Test fun aPublicStationAddressAlsoReturnsAfterProcessDeath() {
        val query = "Avenida Central, 200"
        show()
        compose.runOnIdle { ready = true; send(MapRouteTarget.Address(query, publicStation = true)) }
        awaitSheet(query)
        compose.runOnIdle { assertTrue(registry.performSave().toString().contains("Avenida Central")) }
        restartProcess()
        awaitSheet(query)
    }

    private fun show() = compose.activityRule.scenario.onActivity { activity ->
        val map = MapScreenViewModel(NoPackages)
        val guidance = testGuidance()
        activity.setContent {
            if (shown) {
                CompositionLocalProvider(LocalSaveableStateRegistry provides registry) {
                    var pending by rememberPendingRouteTarget()
                    send = { pending = it }
                    AnpFuelTheme(darkTheme = false) {
                        MapScreen(
                            onOpenStation = { _, _ -> },
                            onOpenDownloads = {},
                            viewModel = map,
                            guidance = guidance,
                            planner = planner,
                            mapReady = ready,
                            mapContent = {},
                            routeTarget = pending,
                            onRouteTargetConsumed = { pending = null },
                        )
                    }
                }
            }
        }
    }

    /** A new composition from the saved state, with the same view models. */
    private fun rotate() = recreate(planner)

    private fun restartProcess() = recreate(NativeRouteViewModel(MapEngineHolder.engine, handle))

    private fun recreate(next: NativeRouteViewModel) {
        compose.runOnIdle {
            registry = SaveableStateRegistry(registry.performSave()) { true }
            shown = false
        }
        compose.runOnIdle {
            planner = next
            shown = true
        }
        compose.waitForIdle()
    }

    private fun awaitSheet(query: String) {
        compose.waitUntil(15_000) {
            compose.onAllNodesWithTag("native-route-close").fetchSemanticsNodes().isNotEmpty() &&
                compose.onAllNodesWithText(query, substring = true).fetchSemanticsNodes().isNotEmpty()
        }
    }

    private object NoPackages : MapPackageStore {
        override suspend fun insertGeneration(generation: MapGenerationEntity, packages: List<MapPackageEntity>) = Unit
        override suspend fun generation(generation: String): MapGenerationEntity? = null
        override suspend fun activeGeneration(): MapGenerationEntity? = null
        override suspend fun packages(generation: String) = emptyList<MapPackageEntity>()
        override suspend fun updatePackage(
            generation: String, packageId: String, status: String, downloadedBytes: Long,
            etag: String?, error: String?, updatedAtMillis: Long,
        ) = Unit
        override suspend fun activate(generation: String, activatedAtMillis: Long) = Unit
        override suspend fun deleteInactive(generation: String) = Unit
    }
}
