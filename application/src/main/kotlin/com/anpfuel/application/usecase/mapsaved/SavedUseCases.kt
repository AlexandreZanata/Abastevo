package com.anpfuel.application.usecase.mapsaved

import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.domain.map.saved.*
import com.anpfuel.domain.routing.NavigationFix
import java.util.UUID
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

/** Resolves the current owner at call time; a file or caller never chooses it (B-BR-MAP25-01). */
class SavedOwnerResolver(private val sessions: AuthSessionStore, private val origin: String) {
    fun current(): SavedOwner = SavedOwner(sessions.load()?.accountId ?: SavedOwner.GUEST, origin)
}

private suspend fun <T> SavedOwnerResolver.scoped(work: suspend (SavedOwner) -> T): T {
    val owner = current()
    val result = work(owner)
    // An account switch during the call must not expose the result to the new owner.
    if (current() != owner) throw SavedValidationException("owner-scope-changed")
    return result
}

data class SavedOverview(val owner: SavedOwner, val places: List<SavedPlace>, val trips: List<TripSummary>, val recording: RecordingState?)

class ListSavedUseCase(private val store: SavedPrivateStore, private val owners: SavedOwnerResolver) {
    suspend operator fun invoke(): SavedOverview = owners.scoped { o ->
        SavedOverview(o, store.places(o), store.trips(o), store.recording(o))
    }
}

class IsStationFavoriteUseCase(private val store: SavedPrivateStore, private val owners: SavedOwnerResolver) {
    suspend operator fun invoke(stationId: String): Boolean = owners.scoped { store.stationFavorite(it, stationId) != null }
}

/** Toggles a station favorite; returns true when the station is a favorite afterwards. */
class ToggleStationFavoriteUseCase(
    private val store: SavedPrivateStore,
    private val owners: SavedOwnerResolver,
    private val nowMillis: () -> Long = System::currentTimeMillis,
    private val newId: () -> String = { UUID.randomUUID().toString() },
) {
    suspend operator fun invoke(
        stationId: String, name: String, latitude: Double, longitude: Double,
        source: SavedSourceKind, sourceId: String?,
    ): Boolean = owners.scoped { o ->
        val existing = store.stationFavorite(o, stationId)
        if (existing != null) {
            store.removePlace(o, existing.id)
            false
        } else {
            store.savePlace(
                o,
                SavedPlace(newId(), SavedPlaceKind.STATION, name, GeoPoint.fromDouble(latitude, longitude), stationId, source, sourceId, null, nowMillis()),
            )
            true
        }
    }
}

class SaveRoutePlanUseCase(
    private val store: SavedPrivateStore,
    private val owners: SavedOwnerResolver,
    private val nowMillis: () -> Long = System::currentTimeMillis,
    private val newId: () -> String = { UUID.randomUUID().toString() },
) {
    /** Stores only the plan (origin, stops, destination, avoid options), never computed geometry. */
    suspend operator fun invoke(name: String, points: List<Pair<Double, Double>>, avoid: Set<String>): String = owners.scoped { o ->
        val trip = SavedTrip(
            newId(), SavedTripKind.ROUTE_PLAN, name,
            points.map { TripPoint(GeoPoint.fromDouble(it.first, it.second)) }, avoid, null, null, nowMillis(),
        )
        store.saveTrip(o, trip)
        trip.id
    }
}

class DeleteSavedUseCase(private val store: SavedPrivateStore, private val owners: SavedOwnerResolver) {
    suspend fun place(id: String): Boolean = owners.scoped { store.removePlace(it, id) }
    suspend fun trip(id: String): Boolean = owners.scoped { store.removeTrip(it, id) }
}

class GetSavedTripUseCase(private val store: SavedPrivateStore, private val owners: SavedOwnerResolver) {
    suspend operator fun invoke(id: String): SavedTrip? = owners.scoped { store.trip(it, id) }
}

enum class ExchangeFormat { GPX, KML }

class ImportExchangeUseCase(
    private val store: SavedPrivateStore,
    private val owners: SavedOwnerResolver,
    private val nowMillis: () -> Long = System::currentTimeMillis,
    private val newId: () -> String = { UUID.randomUUID().toString() },
) {
    /** Parsing is pure and finishes (or refuses) before any storage; the whole file lands in the current owner only. */
    suspend operator fun invoke(bytes: ByteArray, confirmDeleted: Boolean = false): ImportReport {
        return owners.scoped { owner ->
            val content = GeoExchange.parse(bytes, nowMillis(), newId)
            val importedAt = nowMillis()
            if (owners.current() != owner) throw SavedValidationException("owner-scope-changed")
            store.importContent(owner, content, confirmDeleted, importedAt)
        }
    }
}

class ExportExchangeUseCase(private val store: SavedPrivateStore, private val owners: SavedOwnerResolver) {
    suspend operator fun invoke(format: ExchangeFormat, tripId: String? = null, placeId: String? = null): ByteArray = owners.scoped { o ->
        val places = if (tripId != null) emptyList() else store.places(o).filter { placeId == null || it.id == placeId }
        val trips = when {
            placeId != null -> emptyList()
            tripId != null -> listOfNotNull(store.trip(o, tripId))
            else -> store.trips(o).mapNotNull { store.trip(o, it.id) }
        }
        if (places.isEmpty() && trips.isEmpty()) throw SavedValidationException("nothing-to-export")
        when (format) {
            ExchangeFormat.GPX -> GeoExchange.writeGpx(places, trips)
            ExchangeFormat.KML -> GeoExchange.writeKml(places, trips)
        }.also(::requireImportable)
    }

    /** A file that this app would refuse later must not look like a copy of the data now. */
    private fun requireImportable(file: ByteArray) {
        try {
            GeoExchange.parse(file, 0) { UUID.randomUUID().toString() }
        } catch (refused: SavedValidationException) {
            throw SavedValidationException(if (refused.code in TOO_LARGE) "export-too-large" else "export-failed")
        }
    }

    private companion object {
        val TOO_LARGE = setOf("file-too-large", "xml-too-large", "too-many-records")
    }
}

/**
 * Explicit recorder (B-BR-MAP25-05). start/stop are user actions; [onFix] only appends
 * quality-gated, spaced points to the owner's recording; nothing starts it implicitly.
 */
class TrackRecordingUseCase(
    private val store: SavedPrivateStore,
    private val owners: SavedOwnerResolver,
    private val nowMillis: () -> Long = System::currentTimeMillis,
    private val newId: () -> String = { UUID.randomUUID().toString() },
) {
    private class Active(val owner: SavedOwner, val id: String, var last: TripPoint? = null)

    private val mutex = Mutex()
    private var active: Active? = null

    private fun checkOwner(expected: SavedOwner) {
        if (owners.current() != expected) throw SavedValidationException("owner-scope-changed")
    }

    suspend fun start(name: String, expected: SavedOwner = owners.current()): Boolean = mutex.withLock {
        if (active != null) return@withLock false
        val id = newId()
        val startedAt = nowMillis()
        checkOwner(expected)
        val started = store.startRecording(expected, id, name.trim().ifEmpty { "Track" }.take(SavedBounds.MAX_NAME), startedAt)
        checkOwner(expected)
        if (started) active = Active(expected, id)
        started
    }

    suspend fun state(): RecordingState? = owners.scoped { store.recording(it) }

    private suspend fun checkRecording(owner: SavedOwner, id: String) {
        checkOwner(owner)
        val recording = store.recording(owner)
        checkOwner(owner)
        if (recording?.id != id) throw SavedValidationException("recording-missing")
    }

    /** A fresh service never acquires an interrupted row. A change retires this acquisition. */
    private suspend fun <T> withActive(work: suspend (Active) -> T): T? = mutex.withLock {
        val session = active ?: return@withLock null
        try {
            checkRecording(session.owner, session.id)
            work(session).also { checkOwner(session.owner) }
        } catch (error: Exception) {
            active = null
            throw error
        }
    }

    suspend fun isCurrent(): Boolean = withActive { true } == true

    /** Returns the stored point count, or null when the fix was rejected or nothing is recording. */
    suspend fun onFix(fix: NavigationFix, nowNanos: Long): Int? = withActive { session ->
        val point = TrackRecordingPolicy.accept(fix, nowNanos, session.last) ?: return@withActive null
        val count = try {
            store.appendRecording(session.owner, session.id, listOf(point))
        } catch (e: SavedValidationException) {
            if (e.code == "track-points-invalid") return@withActive null else throw e
        }
        session.last = point
        count
    }

    suspend fun stop(save: Boolean, expectedId: String? = null): SavedTrip? = withActive { session ->
        if (expectedId != null && session.id != expectedId) throw SavedValidationException("recording-missing")
        active = null
        finish(session.owner, session.id, save)
    }

    /** Recovery is an explicit action on the row shown to its owner, independent of live GPS. */
    suspend fun finishInterrupted(owner: SavedOwner, id: String, save: Boolean): SavedTrip? = mutex.withLock {
        checkRecording(owner, id)
        finish(owner, id, save).also { checkOwner(owner) }
    }

    private suspend fun finish(owner: SavedOwner, id: String, save: Boolean): SavedTrip? {
        val finishedAt = nowMillis()
        checkOwner(owner)
        return store.finishRecording(owner, id, save, finishedAt)
    }
}
