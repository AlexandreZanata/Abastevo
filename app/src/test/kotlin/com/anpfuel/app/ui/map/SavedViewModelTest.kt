package com.anpfuel.app.ui.map

import com.anpfuel.application.usecase.mapsaved.*
import com.anpfuel.domain.map.saved.*
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.mockk
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.*
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

@OptIn(ExperimentalCoroutinesApi::class)
class SavedViewModelTest {
    private val dispatcher = UnconfinedTestDispatcher()
    private val list = mockk<ListSavedUseCase>()
    private val toggle = mockk<ToggleStationFavoriteUseCase>()
    private val plan = mockk<SaveRoutePlanUseCase>()
    private val delete = mockk<DeleteSavedUseCase>()
    private val import = mockk<ImportExchangeUseCase>()
    private val export = mockk<ExportExchangeUseCase>()
    private val recorder = mockk<TrackRecordingUseCase>()
    private val owner = SavedOwner("guest", "o")
    private val owners = mockk<SavedOwnerResolver>()
    private lateinit var vm: SavedViewModel

    @BeforeEach fun setUp() {
        Dispatchers.setMain(dispatcher)
        coEvery { list() } returns SavedOverview(owner, emptyList(), emptyList(), null)
        coEvery { owners.current() } returns owner
        vm = SavedViewModel(list, toggle, plan, delete, import, export, recorder, owners)
        vm.exchangeDispatcher = dispatcher
    }
    @AfterEach fun tearDown() { Dispatchers.resetMain() }

    @Test fun `domain refusals surface their code and generic failures never leak exception text`() {
        coEvery { import(any(), any()) } throws SavedValidationException("xml-doctype-refused")
        vm.importFile(ByteArray(3))
        assertEquals("xml-doctype-refused", vm.ui.value.message)
        coEvery { export(any(), any(), any()) } throws IllegalStateException("secret path /data/user/0/x")
        vm.prepareExport(ExchangeFormat.GPX)
        assertEquals("export-failed", vm.ui.value.message)
        assertNull(vm.ui.value.export)
    }

    @Test fun `deleted records pause the import and keep the bytes only until confirmed or dismissed`() {
        val bytes = byteArrayOf(1, 2, 3)
        coEvery { import(bytes, false) } throws SavedValidationException("deleted-records-present")
        coEvery { import(bytes, true) } returns ImportReport(1, 0, 0, false)
        vm.importFile(bytes)
        assertSame(bytes, vm.ui.value.pendingDeletedImport)
        vm.dismissDeletedImport()
        assertNull(vm.ui.value.pendingDeletedImport)
        coVerify(exactly = 0) { import(bytes, true) }
        vm.importFile(bytes)
        vm.importFile(bytes, confirmDeleted = true)
        assertNull(vm.ui.value.pendingDeletedImport)
        assertEquals("import-done", vm.ui.value.message)
    }

    @Test fun `import outcomes map to distinct messages`() {
        coEvery { import(any(), any()) } returns ImportReport(0, 0, 0, true)
        vm.importFile(ByteArray(1)); assertEquals("import-already", vm.ui.value.message)
        coEvery { import(any(), any()) } returns ImportReport(0, 0, 4, false)
        vm.importFile(ByteArray(1)); assertEquals("import-nothing-new", vm.ui.value.message)
    }

    @Test fun `favorite ids come from the stored places of the current owner`() {
        val place = SavedPlace("11111111-1111-4111-8111-111111111111", SavedPlaceKind.STATION, "P", GeoPoint(1, 1), "33333333-3333-4333-8333-333333333333", SavedSourceKind.ANP, null, null, 0)
        coEvery { list() } returns SavedOverview(owner, listOf(place), emptyList(), null)
        vm.refresh()
        assertEquals(setOf("33333333-3333-4333-8333-333333333333"), vm.ui.value.favoriteStationIds)
    }

    @Test fun `finishing a recording reports saved only when a track was stored`() {
        val interrupted = RecordingState("track", "Guest", 1, 0)
        coEvery { list() } returns SavedOverview(owner, emptyList(), emptyList(), interrupted)
        vm.refresh()
        coEvery { recorder.finishInterrupted(owner, interrupted.id, true) } returns null
        vm.finishRecording(owner, interrupted.id, save = true)
        coVerify(exactly = 1) { recorder.finishInterrupted(owner, interrupted.id, true) }
        assertEquals("recording-discarded", vm.ui.value.message)
    }

    @Test fun `a document selected after a session change cannot export the previous account`() {
        coEvery { export(any(), any(), any()) } returns byteArrayOf(1, 2)
        vm.prepareExport(ExchangeFormat.GPX)
        val pending = requireNotNull(vm.ui.value.export)
        coEvery { owners.current() } returns SavedOwner("other", "o")
        var opened = false
        vm.writeDocument(pending) { opened = true; java.io.ByteArrayOutputStream() }
        assertFalse(opened)
        assertNull(vm.ui.value.export)
        assertEquals("owner-scope-changed", vm.ui.value.message)
    }

    @Test fun `a document picked while the screen was recreated is imported before the list is read again`() {
        val file = byteArrayOf(5, 6)
        coEvery { import(any(), any()) } returns ImportReport(1, 0, 0, false)
        assertNull(vm.ui.value.owner)
        vm.readDocument(owner) { file.inputStream() }
        coVerify(exactly = 1) { import(match { it.contentEquals(file) }, false) }
        assertEquals("import-done", vm.ui.value.message)

        coEvery { owners.current() } returns SavedOwner("other", "o")
        var opened = false
        vm.readDocument(owner) { opened = true; file.inputStream() }
        assertFalse(opened)
        coVerify(exactly = 1) { import(any(), any()) }
    }

    @Test fun `the permission answer starts the recording only for the account that asked`() {
        assertNull(vm.ui.value.owner)
        var started = 0
        vm.startRecording(owner) { started++ }
        assertEquals(1, started)

        val other = SavedOwner("other", "o")
        coEvery { owners.current() } returns other
        coEvery { list() } returns SavedOverview(other, emptyList(), emptyList(), null)
        vm.startRecording(owner) { started++ }
        assertEquals(1, started)
        assertEquals("owner-scope-changed", vm.ui.value.message)
        assertEquals(other, vm.ui.value.owner)
    }

    @Test fun `a recording that no service continues is shown as interrupted`() {
        coEvery { list() } returns SavedOverview(owner, emptyList(), emptyList(), RecordingState("track", "Guest", 1, 40))
        try {
            TripRecordingServiceState.update { TripRecordingUiState(active = true, points = 40) }
            vm.refresh()
            assertFalse(vm.ui.value.interrupted)
            TripRecordingServiceState.update { TripRecordingUiState() }
            vm.refresh()
            assertTrue(vm.ui.value.interrupted)
            coEvery { list() } returns SavedOverview(owner, emptyList(), emptyList(), null)
            vm.refresh()
            assertFalse(vm.ui.value.interrupted)
        } finally {
            TripRecordingServiceState.update { TripRecordingUiState() }
        }
    }

    @Test fun `an older message never hides why the recorder ended`() {
        try {
            vm.exportConsumed("no-permission")
            TripRecordingServiceState.update { TripRecordingUiState(active = true) }
            assertNull(vm.ui.value.message)

            vm.exportConsumed("export-done")
            TripRecordingServiceState.update { TripRecordingUiState(active = true, points = 10) }
            assertEquals("export-done", vm.ui.value.message)
            TripRecordingServiceState.update { TripRecordingUiState(error = TripRecordingService.FULL) }
            assertNull(vm.ui.value.message)

            vm.exportConsumed("export-done")
            assertEquals("export-done", vm.ui.value.message)
        } finally {
            TripRecordingServiceState.update { TripRecordingUiState() }
        }
    }

    @Test fun `confirmation of a deleted import never crosses accounts`() {
        val bytes = byteArrayOf(3)
        coEvery { import(bytes, false) } throws SavedValidationException("deleted-records-present")
        vm.importFile(bytes)
        coEvery { owners.current() } returns SavedOwner("other", "o")
        vm.importFile(bytes, confirmDeleted = true)
        coVerify(exactly = 0) { import(any(), true) }
        assertNull(vm.ui.value.pendingDeletedImport)
        assertEquals("owner-scope-changed", vm.ui.value.message)
    }

    @Test fun `a delayed recovery uses the owner displayed before the dispatcher resumed`() = runTest {
        val interrupted = RecordingState("track", "Guest", 1, 3)
        coEvery { list() } returns SavedOverview(owner, emptyList(), emptyList(), interrupted)
        vm.refresh()
        vm.exchangeDispatcher = StandardTestDispatcher(testScheduler)
        vm.finishRecording(owner, interrupted.id, save = false)
        coEvery { owners.current() } returns SavedOwner("other", "o")
        runCurrent()
        coVerify(exactly = 0) { recorder.stop(any(), any()) }
        coVerify(exactly = 0) { recorder.finishInterrupted(any(), any(), any()) }
        assertEquals("owner-scope-changed", vm.ui.value.message)
    }
}
