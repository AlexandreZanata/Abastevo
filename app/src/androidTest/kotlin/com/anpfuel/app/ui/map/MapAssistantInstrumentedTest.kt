package com.anpfuel.app.ui.map

import android.content.Context
import android.content.Intent
import android.view.View
import androidx.activity.ComponentActivity
import androidx.compose.ui.semantics.SemanticsProperties
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.assertIsOff
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onAllNodesWithTag
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performTextReplacement
import androidx.lifecycle.SavedStateHandle
import androidx.test.ext.junit.runners.AndroidJUnit4
import com.anpfuel.app.R
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.domain.discovery.NearbyServerStation
import com.anpfuel.domain.discovery.ServerStation
import com.anpfuel.domain.discovery.ServerStationPage
import com.anpfuel.domain.discovery.StationLocationQuality
import com.anpfuel.domain.repository.ServerStationGateway
import com.anpfuel.maps.engine.MapEngine
import com.anpfuel.maps.engine.MapOverlayCluster
import com.anpfuel.maps.engine.MapOverlayMarker
import com.anpfuel.maps.engine.MapOverlaySelection
import com.anpfuel.maps.engine.MapRouteInfo
import com.anpfuel.maps.engine.MapSearchResult
import com.anpfuel.maps.engine.MapStationLocationQuality
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** No installed provider, clipboard access, GPS, or requests to a backend. */
@RunWith(AndroidJUnit4::class)
class MapAssistantInstrumentedTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()

    @Test
    fun explicitNamedTargetsOnlyReceiveReviewedPlainTextAndOtherOpensChooser() {
        val packages = mapOf(
            AssistantTarget.CHATGPT to "com.openai.chatgpt",
            AssistantTarget.GEMINI to "com.google.android.apps.bard",
            AssistantTarget.CLAUDE to "com.anthropic.claude",
        )
        for ((target, packageName) in packages) {
            val intent = target.intent("sample")
            assertEquals(Intent.ACTION_SEND, intent.action)
            assertEquals("text/plain", intent.type)
            assertEquals(packageName, intent.getPackage())
            assertEquals("sample", intent.getStringExtra(Intent.EXTRA_TEXT))
            assertEquals(setOf(Intent.EXTRA_TEXT), intent.extras!!.keySet())
            assertNull(intent.data)
        }
        assertEquals(Intent.ACTION_CHOOSER, AssistantTarget.OTHER.intent("sample").action)
    }

    @Test
    fun missingAppConsumesConsentAndExplicitCopyThenLocalLookupRequiresAPinTap() {
        val pin = MapOverlayMarker(
            "local", 0.0, 0.0, "Posto Aurora", locationQuality = MapStationLocationQuality.REVIEWED,
        )
        val city = "Cidade Exemplo"
        val map = MapDiscoveryUi(municipalityName = city, selectableByUuid = mapOf(pin.uuid to pin))
        val transfers = mutableListOf<Pair<AssistantTarget, String>>()
        val copies = mutableListOf<String>()
        val selections = mutableListOf<MapOverlayMarker>()
        val citySearches = mutableListOf<String>()
        compose.setContent {
            AnpFuelTheme(darkTheme = false) {
                MapAssistantSheet(
                    ui = map,
                    onShare = { app, message -> transfers.add(app to message); false },
                    onCopy = { copies.add(it) },
                    onSelect = { selections.add(it) },
                    onSearchCity = { citySearches.add(it) },
                    onDismiss = {},
                )
            }
        }
        fun tap(tag: String) = compose.onNodeWithTag(tag).performScrollTo().performClick()
        fun preview() = compose.onNodeWithTag("assistant-preview").fetchSemanticsNode()
            .config[SemanticsProperties.Text].single().text

        compose.onNodeWithTag("assistant-send").assertIsNotEnabled()
        compose.onNodeWithTag("assistant-city").assertIsOff()
        val anonymous = preview()
        assertFalse(anonymous.contains(city))
        tap("assistant-city")
        tap("assistant-CHATGPT")
        val reviewed = preview()
        assertTrue(reviewed.contains(city))
        assertFalse(reviewed.contains(pin.title))
        assertFalse(reviewed.contains("0.0"))
        assertTrue(transfers.isEmpty())
        compose.onNodeWithTag("assistant-send").assertIsEnabled()
        tap("assistant-send")
        compose.onNodeWithTag("assistant-city").assertIsOff()
        assertEquals(anonymous, preview())
        assertEquals(listOf(AssistantTarget.CHATGPT to reviewed), transfers)
        assertTrue(copies.isEmpty())
        tap("assistant-copy")
        fun enterAndSearch(text: String) {
            val input = compose.onNodeWithTag("assistant-reply")
            input.performScrollTo().performTextReplacement(text)
            assertEquals(text, input.fetchSemanticsNode().config[SemanticsProperties.EditableText].text)
            // Request the field change first and synchronize with the UI before
            // tapping the moving sheet. Check both feedback states independently.
            compose.waitForIdle()
            compose.onNodeWithTag("assistant-lookup").performScrollTo().assertIsDisplayed().assertIsEnabled().performClick()
        }
        enterAndSearch("geo:0,0")
        assertEquals(listOf(anonymous), copies)
        val rejected = compose.onNodeWithText(compose.activity.getString(R.string.map_assistant_invalid))
        rejected.assertExists()
        compose.onNodeWithTag("assistant-match-0").assertDoesNotExist()
        enterAndSearch("ABAST: Posto\nAurora")
        rejected.assertExists()
        compose.onNodeWithTag("assistant-search-city").assertDoesNotExist()
        enterAndSearch("ABAST: Posto Distante")
        compose.runOnIdle { assertTrue(citySearches.isEmpty()) }
        tap("assistant-search-city")
        compose.runOnIdle { assertEquals(listOf("Posto Distante"), citySearches) }
        enterAndSearch("ABAST: Posto Aurora.\n")
        rejected.assertDoesNotExist()
        compose.onNodeWithTag("assistant-match-0").assertExists()
        assertTrue(selections.isEmpty())
        tap("assistant-match-0")
        compose.runOnIdle {
            assertEquals(listOf(pin), selections)
            assertEquals(1, transfers.size)
            assertEquals(1, copies.size)
        }
    }

    @Test
    fun aSuggestedNameOutsideTheLoadedPinsOpensAListAndNeverARoute() {
        val far = ServerStation.create(
            "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", "POSTO SAO JOSE", StationLocationQuality.REVIEWED,
            -25.5, -49.3, null, "4106902", "PR", null,
        )
        val engine = object : MapEngine {
            override fun initialize(context: Context, onReady: () -> Unit) = true
            override fun newMapView(context: Context): View = throw UnsupportedOperationException()
            override fun setViewport(latitude: Double, longitude: Double, zoom: Int) = Unit
            override fun currentCenter() = null
            override fun recenter() = false
            override fun isInitialized() = true
            override fun search(context: Context, query: String, onResult: (List<MapSearchResult>) -> Unit) = true
            override fun buildCarRoute(startLatitude: Double, startLongitude: Double, endLatitude: Double, endLongitude: Double, onResult: (MapRouteInfo?) -> Unit) = true
            override fun setOverlayMarkers(markers: List<MapOverlayMarker>) = true
            override fun overlayClusters() = emptyList<MapOverlayCluster>()
            override fun setOnOverlaySelected(listener: (MapOverlaySelection) -> Unit) = Unit
            override fun cancelSearch() = Unit
            override fun cancelRoute() = Unit
            override fun release() = Unit
        }
        val gateway = object : ServerStationGateway {
            override suspend fun list(limit: Int, cursor: String?) = ServerStationPage(emptyList(), null)
            override suspend fun listInMunicipality(municipalityCode: String, limit: Int, cursor: String?) =
                ServerStationPage(emptyList(), null)
            override suspend fun search(municipalityCode: String, query: String, limit: Int, cursor: String?) =
                ServerStationPage(listOf(far).filter { it.displayName.contains(query, ignoreCase = true) }, null)
            override suspend fun nearby(lat: Double, lon: Double, radiusMeters: Int, limit: Int) =
                emptyList<NearbyServerStation>()
            override suspend fun byCnpj(cnpj: String) = null
            override suspend fun detail(stationId: String) = error("not used")
        }
        val discovery = MapDiscoveryViewModel(gateway, ChargingMarkersSource { emptyList() }, engine)
        val sheet = MapSheetViewModel(SheetPriceSource { _, _, _ -> null })
        val planner = NativeRouteViewModel(engine, SavedStateHandle())
        val map = MapScreenViewModel(NoMapPackages)
        val guidance = testGuidance()
        compose.setContent {
            AnpFuelTheme(darkTheme = false) {
                MapScreen(
                    onOpenStation = { _, _ -> },
                    onOpenDownloads = {},
                    viewModel = map,
                    discovery = discovery,
                    sheet = sheet,
                    planner = planner,
                    guidance = guidance,
                    mapContent = {},
                )
            }
        }
        compose.onNodeWithTag("map-assistant", useUnmergedTree = true).performClick()
        compose.onNodeWithText(compose.activity.getString(R.string.map_assistant_find)).performScrollTo().performClick()
        compose.onNodeWithTag("assistant-reply").performScrollTo().performTextReplacement("ABAST: Posto São José.")
        compose.onNodeWithTag("assistant-lookup").performScrollTo().performClick()
        compose.onNodeWithTag("assistant-search-city").performScrollTo().performClick()
        compose.waitUntil(10_000) { compose.onAllNodesWithTag("map-search-results").fetchSemanticsNodes().isNotEmpty() }
        compose.runOnIdle {
            assertEquals("Posto Sao Jose", discovery.ui.value.searchQuery)
            assertNull(planner.ui.value.destination)
            assertNull(discovery.ui.value.selectedUuid)
        }
        compose.onNodeWithTag("map-route-overlay").assertDoesNotExist()
        compose.onNodeWithText(far.displayName).performClick()
        compose.waitUntil(10_000) { sheet.ui.value.marker?.uuid == far.stationId }
        compose.runOnIdle { assertNull(planner.ui.value.destination) }
    }
}
