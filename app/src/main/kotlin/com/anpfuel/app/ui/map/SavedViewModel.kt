package com.anpfuel.app.ui.map

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.application.usecase.mapsaved.*
import com.anpfuel.domain.map.saved.*
import dagger.hilt.android.lifecycle.HiltViewModel
import java.io.InputStream
import java.io.OutputStream
import javax.inject.Inject
import kotlinx.coroutines.CoroutineDispatcher
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/** Exactly one message code is shown; the UI maps codes to localized text (never raw exception text). */
data class SavedUiState(
    val loading: Boolean = true,
    val owner: SavedOwner? = null,
    val places: List<SavedPlace> = emptyList(),
    val trips: List<TripSummary> = emptyList(),
    val recording: RecordingState? = null,
    /** The recording was read while no service was recording: it waits for save or discard. */
    val interrupted: Boolean = false,
    val favoriteStationIds: Set<String> = emptySet(),
    val message: String? = null,
    val pendingImportOwner: SavedOwner? = null,
    val pendingDeletedImport: ByteArray? = null,
    val export: PendingExport? = null,
)

class PendingExport(val fileName: String, val mime: String, val bytes: ByteArray, val owner: SavedOwner) {
    private val launched = java.util.concurrent.atomic.AtomicBoolean()
    internal fun claimPicker(): Boolean = launched.compareAndSet(false, true)
}

@HiltViewModel
class SavedViewModel @Inject constructor(
    private val list: ListSavedUseCase,
    private val toggle: ToggleStationFavoriteUseCase,
    private val savePlan: SaveRoutePlanUseCase,
    private val delete: DeleteSavedUseCase,
    private val import: ImportExchangeUseCase,
    private val export: ExportExchangeUseCase,
    private val recorder: TrackRecordingUseCase,
    private val owners: SavedOwnerResolver,
) : ViewModel() {
    internal var exchangeDispatcher: CoroutineDispatcher = Dispatchers.IO
    private val refreshLock = Mutex()
    private val _ui = MutableStateFlow(SavedUiState())
    val ui: StateFlow<SavedUiState> = _ui.asStateFlow()

    init {
        // A recording that starts or ends with a reason is newer than the message on the screen.
        viewModelScope.launch {
            TripRecordingServiceState.state.map { it.active to it.error }.distinctUntilChanged()
                .collect { (active, error) -> if (active || error != null) clearMessage() }
        }
    }

    private fun guarded(code: String, work: suspend () -> Unit) {
        viewModelScope.launch(exchangeDispatcher) {
            try {
                work()
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (error: SavedValidationException) {
                if (error.code == "owner-scope-changed") {
                    _ui.value = SavedUiState(loading = false, message = error.code)
                    // Read the list of whoever is signed in now, or the screen stays empty with its actions off.
                    if (code != LOAD_FAILED) refresh()
                } else {
                    _ui.update { it.copy(message = error.code) }
                }
            } catch (_: Exception) {
                _ui.update { it.copy(message = code) }
            }
        }
    }

    fun refresh() = guarded(LOAD_FAILED) {
        refreshLock.withLock {
            val overview = list()
            _ui.update { previous ->
                val current = if (previous.owner != null && previous.owner != overview.owner) SavedUiState() else previous
                current.copy(
                    owner = overview.owner, loading = false, places = overview.places,
                    trips = overview.trips, recording = overview.recording,
                    interrupted = overview.recording != null && !TripRecordingServiceState.state.value.active,
                    favoriteStationIds = overview.places.mapNotNull { it.stationId }.toSet(),
                )
            }
        }
    }

    private fun checkOwner(expected: SavedOwner?) {
        if (expected == null || owners.current() != expected) throw SavedValidationException("owner-scope-changed")
    }

    fun toggleFavorite(marker: com.anpfuel.maps.engine.MapOverlayMarker) = guarded("favorite-failed") {
        val uuid = marker.uuid
        val source = if (marker.charging && !marker.fuel) SavedSourceKind.COMMUNITY else SavedSourceKind.ANP
        val nowFavorite = toggle(uuid, marker.title.take(SavedBounds.MAX_NAME), marker.latitude, marker.longitude, source, uuid)
        refresh()
        _ui.update { it.copy(message = if (nowFavorite) "favorite-saved" else "favorite-removed") }
    }

    fun saveRoutePlan(name: String, points: List<Pair<Double, Double>>, avoid: Set<String>) = guarded("trip-save-failed") {
        savePlan(name, points, avoid)
        refresh()
        _ui.update { it.copy(message = "trip-saved") }
    }

    fun deletePlace(id: String) = guarded("delete-failed") { delete.place(id); refresh() }
    fun deleteTrip(id: String) = guarded("delete-failed") { delete.trip(id); refresh() }

    internal fun readDocument(owner: SavedOwner, open: () -> InputStream?) = guarded("import-failed") {
        checkOwner(owner)
        val bytes = SavedDocument.read(SavedBounds.MAX_FILE_BYTES, open)
            ?: throw SavedValidationException("file-unavailable")
        checkOwner(owner)
        applyImport(bytes, false, owner)
    }

    fun importFile(bytes: ByteArray, confirmDeleted: Boolean = false) = guarded("import-failed") {
        val owner = owners.current()
        if (confirmDeleted) {
            val pending = _ui.value
            checkOwner(pending.pendingImportOwner)
            if (bytes !== pending.pendingDeletedImport) throw SavedValidationException("file-confirmation-invalid")
        }
        applyImport(bytes, confirmDeleted, owner)
    }

    private suspend fun applyImport(bytes: ByteArray, confirmDeleted: Boolean, owner: SavedOwner) {
        try {
            val report = import(bytes, confirmDeleted)
            refresh()
            _ui.update {
                it.copy(
                    pendingDeletedImport = null, pendingImportOwner = null,
                    message = when {
                        report.alreadyImported -> "import-already"
                        report.importedPlaces + report.importedTrips == 0 -> "import-nothing-new"
                        else -> "import-done"
                    },
                )
            }
        } catch (error: SavedValidationException) {
            if (error.code == "deleted-records-present") {
                _ui.update { it.copy(pendingDeletedImport = bytes, pendingImportOwner = owner, message = error.code) }
            } else {
                throw error
            }
        }
    }

    fun dismissDeletedImport() = _ui.update { it.copy(pendingDeletedImport = null, pendingImportOwner = null, message = null) }

    fun prepareExport(format: ExchangeFormat, tripId: String? = null, placeId: String? = null) = guarded("export-failed") {
        val owner = owners.current()
        _ui.value.owner?.let { checkOwner(it) }
        val bytes = export(format, tripId, placeId)
        checkOwner(owner)
        val ext = if (format == ExchangeFormat.GPX) "gpx" else "kml"
        val mime = if (format == ExchangeFormat.GPX) "application/gpx+xml" else "application/vnd.google-earth.kml+xml"
        val pending = PendingExport("abastevo-saved.$ext", mime, bytes, owner)
        _ui.update { if (it.export == null) it.copy(export = pending) else it }
    }

    internal fun writeDocument(pending: PendingExport, open: () -> OutputStream?) = guarded("export-failed") {
        val state = _ui.value
        if (state.export !== pending) return@guarded
        _ui.update { if (it.export === pending) it.copy(export = null) else it }
        checkOwner(pending.owner)
        val done = SavedDocument.write(pending.bytes) {
            if (owners.current() == pending.owner) open() else null
        }
        _ui.update { it.copy(message = if (done) "export-done" else "export-failed") }
    }

    fun exportConsumed(message: String?) = _ui.update { it.copy(export = null, message = message) }

    /** Compares with the stored session, because a screen that was just recreated has not read its list yet. */
    internal fun startRecording(asked: SavedOwner, start: () -> Unit) = guarded("recording-failed") {
        checkOwner(asked)
        withContext(Dispatchers.Main) { start() }
    }

    /** Confirm only the interrupted row that the person was shown. */
    fun finishRecording(owner: SavedOwner, id: String, save: Boolean) = guarded("recording-failed") {
        checkOwner(owner)
        val saved = recorder.finishInterrupted(owner, id, save)
        refresh()
        _ui.update { it.copy(message = if (save && saved != null) "recording-saved" else "recording-discarded") }
    }

    fun clearMessage() = _ui.update { it.copy(message = null) }

    private companion object {
        const val LOAD_FAILED = "load-failed"
    }
}
