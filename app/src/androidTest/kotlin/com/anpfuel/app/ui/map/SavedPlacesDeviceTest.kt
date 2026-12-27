package com.anpfuel.app.ui.map

import android.content.Context
import android.net.Uri
import androidx.activity.compose.LocalActivityResultRegistryOwner
import androidx.activity.result.ActivityResultRegistry
import androidx.activity.result.ActivityResultRegistryOwner
import androidx.activity.result.contract.ActivityResultContract
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.Modifier
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.junit4.StateRestorationTester
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onAllNodesWithTag
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.assertContentDescriptionEquals
import androidx.compose.ui.test.assertHasClickAction
import androidx.compose.ui.test.hasTestTag
import androidx.compose.ui.test.isEnabled
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.performScrollToNode
import androidx.compose.ui.test.performScrollToKey
import androidx.compose.ui.unit.dp
import androidx.core.app.ActivityOptionsCompat
import androidx.room.Room
import androidx.test.core.app.ApplicationProvider
import androidx.test.ext.junit.runners.AndroidJUnit4
import com.anpfuel.app.R
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.application.usecase.mapsaved.*
import com.anpfuel.data.local.AnpFuelDatabase
import com.anpfuel.data.local.saved.RoomSavedStore
import com.anpfuel.domain.map.saved.*
import com.anpfuel.domain.portable.PortableAuth
import com.anpfuel.maps.engine.MapOverlayMarker
import com.anpfuel.maps.engine.MapStationLocationQuality
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.*
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/**
 * MAP-25 real UI -> ViewModel -> use cases -> Room on a device (in-memory database, synthetic data, no network).
 * The system file chooser is not driven here; its bytes are produced/consumed by the same use cases.
 */
@RunWith(AndroidJUnit4::class)
class SavedPlacesDeviceTest {
    @get:Rule val compose = createComposeRule()
    private lateinit var context: Context
    private lateinit var db: AnpFuelDatabase
    private lateinit var store: RoomSavedStore
    private lateinit var vm: SavedViewModel
    private var signedIn: String? = null
    private val origin = "https://api.example.test"
    private val stationId = "33333333-3333-4333-8333-333333333333"

    @Before fun prepare() {
        context = ApplicationProvider.getApplicationContext()
        db = Room.inMemoryDatabaseBuilder(context, AnpFuelDatabase::class.java).build()
        store = RoomSavedStore(db)
        val sessions = object : AuthSessionStore {
            override fun save(session: PortableAuth.Session) = Unit
            override fun load(): PortableAuth.Session? = signedIn?.let { PortableAuth.Session("fam", it, "a", "r", 0, 0) }
            override fun clear() = Unit
        }
        val owners = SavedOwnerResolver(sessions, origin)
        vm = SavedViewModel(
            ListSavedUseCase(store, owners), ToggleStationFavoriteUseCase(store, owners), SaveRoutePlanUseCase(store, owners),
            DeleteSavedUseCase(store, owners), ImportExchangeUseCase(store, owners), ExportExchangeUseCase(store, owners),
            TrackRecordingUseCase(store, owners), owners,
        )
        // With the test rule the screen is told on the thread that writes the state. Off the main thread that
        // write can meet a frame and be lost, which the dispatcher of a real window does not allow.
        vm.exchangeDispatcher = Dispatchers.Main
    }

    @After fun finish() { db.close() }

    private fun text(id: Int, vararg args: Any) = context.getString(id, *args)
    private val guest get() = SavedOwner(SavedOwner.GUEST, origin)

    @Test fun stationSheetFavoriteTogglesAndPersistsForTheOwnerOnly() {
        val marker = MapOverlayMarker(stationId, -25.4295, -49.2719, "Posto Sintético", locationQuality = MapStationLocationQuality.REVIEWED)
        val sheetVm = MapSheetViewModel(SheetPriceSource { _, _, _ -> null })
        compose.setContent {
            MapScreen(
                onOpenStation = { _, _ -> }, onOpenDownloads = {},
                viewModel = MapScreenViewModel(object : com.anpfuel.data.map.MapPackageStore {
                    override suspend fun insertGeneration(generation: com.anpfuel.data.local.map.MapGenerationEntity, packages: List<com.anpfuel.data.local.map.MapPackageEntity>) = Unit
                    override suspend fun generation(generation: String): com.anpfuel.data.local.map.MapGenerationEntity? = null
                    override suspend fun activeGeneration(): com.anpfuel.data.local.map.MapGenerationEntity? = null
                    override suspend fun packages(generation: String) = emptyList<com.anpfuel.data.local.map.MapPackageEntity>()
                    override suspend fun updatePackage(generation: String, packageId: String, status: String, downloadedBytes: Long, etag: String?, error: String?, updatedAtMillis: Long) = Unit
                    override suspend fun activate(generation: String, activatedAtMillis: Long) = Unit
                    override suspend fun deleteInactive(generation: String) = Unit
                }),
                sheet = sheetVm, saved = vm, guidance = testGuidance(),
                mapContent = { Box(Modifier.size(10.dp)) },
            )
        }
        compose.runOnIdle { sheetVm.select(marker, MapPriceSource.ANP) }
        compose.waitForIdle()
        compose.onNodeWithTag("map-sheet-favorite").assertIsDisplayed().assertHasClickAction()
            .assertContentDescriptionEquals(text(R.string.map25_favorite_add))
        compose.onNodeWithTag("map-sheet-favorite").assertIsDisplayed().performClick()
        compose.waitUntil(5_000) { stationId in vm.ui.value.favoriteStationIds && runBlocking { store.stationFavorite(guest, stationId) } != null }
        compose.onNodeWithTag("map-sheet-favorite").assertIsDisplayed().assertHasClickAction()
            .assertContentDescriptionEquals(text(R.string.map25_favorite_remove))
        assertEquals("Posto Sintético", runBlocking { store.stationFavorite(guest, stationId)!!.name })
        // Another account does not see it.
        assertNull(runBlocking { store.stationFavorite(SavedOwner("acct-b", origin), stationId) })
        compose.onNodeWithTag("map-sheet-favorite").assertIsDisplayed().performClick()
        compose.waitUntil(5_000) { stationId !in vm.ui.value.favoriteStationIds && runBlocking { store.stationFavorite(guest, stationId) } == null }
        compose.onNodeWithTag("map-sheet-favorite").assertIsDisplayed().assertHasClickAction()
            .assertContentDescriptionEquals(text(R.string.map25_favorite_add))
    }

    private fun gpx(vararg names: String) = GeoExchange.writeGpx(
        names.mapIndexed { i, n -> SavedPlace(String.format(java.util.Locale.ROOT, "00000000-0000-4000-8000-%012d", i + 1), SavedPlaceKind.PLACE, n, GeoPoint(i.toLong() + 1, 1), null, SavedSourceKind.MANUAL, null, null, 0) },
        emptyList(),
    )

    @Test fun savedScreenListsImportsRefusesMaliciousFilesAndNeedsConfirmationForDeletedItems() {
        compose.setContent { SavedScreen(onBack = {}, viewModel = vm) }
        compose.onNodeWithText(text(R.string.map25_privacy)).assertIsDisplayed()
        compose.onNodeWithTag("saved-record-start").assertIsDisplayed()
        // A malicious file is refused and nothing is stored.
        val xxe = """<?xml version="1.0"?><!DOCTYPE gpx [<!ENTITY x SYSTEM "file:///data/data/com.anpfuel.app.debug">]><gpx><wpt lat="1" lon="1"><name>&x;</name></wpt></gpx>"""
        compose.runOnIdle { vm.importFile(xxe.toByteArray()) }
        compose.waitUntil(5_000) { compose.onAllNodesWithTag("saved-message").fetchSemanticsNodes().isNotEmpty() }
        compose.onNodeWithText(text(R.string.map25_msg_file_refused)).assertIsDisplayed()
        assertTrue(runBlocking { store.places(guest) }.isEmpty())
        // A valid file imports, a second identical import is recognised.
        compose.runOnIdle { vm.importFile(gpx("Casa", "Trabalho")) }
        compose.waitUntil(5_000) { runBlocking { store.places(guest) }.size == 2 }
        compose.waitUntil(5_000) { vm.ui.value.places.size == 2 }
        compose.onNodeWithTag("saved-list").performScrollToNode(androidx.compose.ui.test.hasText("Casa"))
        compose.onNodeWithText("Casa").assertIsDisplayed()
        compose.onNodeWithTag("saved-list").performScrollToNode(hasTestTag("saved-record-start"))
        compose.runOnIdle { vm.importFile(gpx("Casa", "Trabalho")) }
        compose.waitUntil(5_000) { vm.ui.value.message == "import-already" }
        compose.onNodeWithTag("saved-list").performScrollToNode(hasTestTag("saved-message"))
        compose.onNodeWithText(text(R.string.map25_msg_import_already)).assertIsDisplayed()
        assertEquals(2, runBlocking { store.places(guest) }.size)
        // Delete through the UI, then a different file naming the deleted id asks for confirmation.
        val casa = runBlocking { store.places(guest) }.first { it.name == "Casa" }
        compose.onNodeWithTag("saved-list").performScrollToNode(hasTestTag("saved-delete-place-${casa.id}"))
        compose.onNodeWithTag("saved-delete-place-${casa.id}").assertIsDisplayed().performClick()
        compose.waitUntil(5_000) { runBlocking { store.places(guest) }.size == 1 }
        compose.runOnIdle { vm.importFile(gpx("Casa", "Trabalho", "Extra")) }
        compose.waitUntil(5_000) { compose.onAllNodesWithTag("saved-reimport-confirm").fetchSemanticsNodes().isNotEmpty() }
        assertEquals("deleted record must not return without confirmation", 1, runBlocking { store.places(guest) }.size)
        compose.onNodeWithTag("saved-reimport-confirm").performClick()
        compose.waitUntil(5_000) { runBlocking { store.places(guest) }.size == 3 }
    }

    @Test fun largeCollectionAtDoubleFontOnlyComposesNearbyItemsAndKeepsDeleteReachable() {
        compose.setContent {
            val density = androidx.compose.ui.platform.LocalDensity.current
            androidx.compose.runtime.CompositionLocalProvider(
                androidx.compose.ui.platform.LocalDensity provides androidx.compose.ui.unit.Density(density.density, 2f),
            ) {
                SavedScreen(onBack = {}, viewModel = vm)
            }
        }
        val bytes = gpx(*Array(100) { "Local ${it + 1}" })
        compose.runOnIdle { vm.importFile(bytes) }
        compose.waitUntil(15_000) { vm.ui.value.places.size == 100 }
        val last = vm.ui.value.places.last()
        val tag = "saved-delete-place-${last.id}"
        compose.onNodeWithTag(tag).assertDoesNotExist()
        compose.onNodeWithTag("saved-list").performScrollToNode(hasTestTag(tag))
        compose.onNodeWithTag(tag).assertIsDisplayed().performClick()
        compose.waitUntil(5_000) { vm.ui.value.places.size == 99 }
        assertTrue(runBlocking { store.places(guest) }.none { it.id == last.id })
    }

    /** Keeps every request, like a system window that is still open. */
    private class OpenWindows : ActivityResultRegistry() {
        val requests = mutableListOf<Pair<Int, Any?>>()
        override fun <I, O> onLaunch(requestCode: Int, contract: ActivityResultContract<I, O>, input: I, options: ActivityOptionsCompat?) {
            requests += requestCode to input
        }
    }

    /** The model can know the owner one frame before the button does. */
    private fun waitUntilEnabled(tag: String) = compose.waitUntil(5_000) {
        compose.onAllNodes(hasTestTag(tag) and isEnabled()).fetchSemanticsNodes().isNotEmpty()
    }

    private fun recreatable(windows: OpenWindows): StateRestorationTester {
        val owner = object : ActivityResultRegistryOwner { override val activityResultRegistry = windows }
        return StateRestorationTester(compose).also { tester ->
            tester.setContent {
                CompositionLocalProvider(LocalActivityResultRegistryOwner provides owner) { SavedScreen(onBack = {}, viewModel = vm) }
            }
        }
    }

    @Test fun aFileChosenWhileTheScreenWasRecreatedIsImportedOnlyForWhoeverAsked() {
        val file = java.io.File(context.cacheDir, "synthetic-import.gpx").apply { writeBytes(gpx("Casa")) }
        try {
            val windows = OpenWindows()
            val screen = recreatable(windows)
            waitUntilEnabled("saved-import")
            compose.onNodeWithTag("saved-import").performClick()
            screen.emulateSavedInstanceStateRestore()
            compose.runOnUiThread { windows.dispatchResult(windows.requests.last().first, Uri.fromFile(file)) }
            compose.waitUntil(5_000) { runBlocking { store.places(guest) }.singleOrNull()?.name == "Casa" }

            compose.onNodeWithTag("saved-import").performClick()
            screen.emulateSavedInstanceStateRestore()
            signedIn = "acct-a"
            compose.runOnUiThread { windows.dispatchResult(windows.requests.last().first, Uri.fromFile(file)) }
            compose.waitUntil(5_000) {
                vm.ui.value.owner?.owner == "acct-a" && compose.onAllNodesWithText(text(R.string.map25_msg_error)).fetchSemanticsNodes().isNotEmpty()
            }
            assertTrue(runBlocking { store.places(SavedOwner("acct-a", origin)) }.isEmpty())
        } finally {
            file.delete()
        }
    }

    @Test fun aRefusedPermissionIsExplainedAfterRecreationAndTheButtonWorksAgain() {
        val windows = OpenWindows()
        val screen = recreatable(windows)
        waitUntilEnabled("saved-record-start")
        compose.onNodeWithTag("saved-record-start").performClick()
        compose.onNodeWithTag("saved-record-start").assertIsNotEnabled()
        screen.emulateSavedInstanceStateRestore()
        val refused = mapOf(android.Manifest.permission.ACCESS_FINE_LOCATION to false)
        compose.runOnUiThread { windows.dispatchResult(windows.requests.last().first, refused) }
        compose.waitUntil(5_000) {
            compose.onAllNodesWithText(text(R.string.map25_msg_recording_blocked)).fetchSemanticsNodes().isNotEmpty()
        }
        waitUntilEnabled("saved-record-start")
    }

    @Test fun aRecordingThatNoServiceContinuesIsNamedInterrupted() {
        runBlocking {
            store.startRecording(guest, "00000000-0000-4000-8000-00000000000a", "Passeio", 1)
            store.appendRecording(guest, "00000000-0000-4000-8000-00000000000a", List(3) { TripPoint(GeoPoint(it.toLong(), 1)) })
        }
        compose.setContent { SavedScreen(onBack = {}, viewModel = vm) }
        compose.waitUntil(5_000) {
            compose.onAllNodesWithText(text(R.string.map25_recording_interrupted, 3)).fetchSemanticsNodes().isNotEmpty()
        }
        compose.onNodeWithTag("saved-record-stop").performClick()
        compose.waitUntil(5_000) { runBlocking { store.trips(guest) }.singleOrNull()?.pointCount == 3 }
    }

    @Test fun accountSwitchShowsOnlyThatOwnersItemsAndExportsOnlyTheirs() {
        runBlocking {
            store.savePlace(guest, SavedPlace("00000000-0000-4000-8000-000000000001", SavedPlaceKind.PLACE, "Do visitante", GeoPoint(1, 1), null, SavedSourceKind.MANUAL, null, null, 0))
            store.savePlace(SavedOwner("acct-a", origin), SavedPlace("00000000-0000-4000-8000-000000000002", SavedPlaceKind.PLACE, "Da conta A", GeoPoint(2, 2), null, SavedSourceKind.MANUAL, null, null, 0))
        }
        compose.setContent { SavedScreen(onBack = {}, viewModel = vm) }
        compose.waitUntil(5_000) { vm.ui.value.places.singleOrNull()?.name == "Do visitante" }
        compose.onNodeWithTag("saved-list").performScrollToKey("place-00000000-0000-4000-8000-000000000001")
        compose.onNodeWithTag("saved-place-00000000-0000-4000-8000-000000000001").assertIsDisplayed()
        compose.onNodeWithText("Do visitante").assertIsDisplayed()
        assertEquals(0, compose.onAllNodesWithTag("saved-place-00000000-0000-4000-8000-000000000002").fetchSemanticsNodes().size)
        signedIn = "acct-a"
        compose.runOnIdle { vm.refresh() }
        compose.waitUntil(5_000) { vm.ui.value.places.singleOrNull()?.name == "Da conta A" }
        compose.onNodeWithTag("saved-list").performScrollToKey("place-00000000-0000-4000-8000-000000000002")
        compose.onNodeWithTag("saved-place-00000000-0000-4000-8000-000000000002").assertIsDisplayed()
        compose.onNodeWithText("Da conta A").assertIsDisplayed()
        assertEquals(0, compose.onAllNodesWithTag("saved-place-00000000-0000-4000-8000-000000000001").fetchSemanticsNodes().size)
        compose.runOnIdle { vm.prepareExport(ExchangeFormat.GPX) }
        compose.waitUntil(5_000) { vm.ui.value.export != null }
        val exported = vm.ui.value.export!!.bytes.decodeToString()
        assertTrue(exported.contains("Da conta A"))
        assertFalse(exported.contains("Do visitante"))
    }
}
