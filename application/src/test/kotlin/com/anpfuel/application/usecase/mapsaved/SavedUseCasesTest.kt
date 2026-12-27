package com.anpfuel.application.usecase.mapsaved

import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.domain.portable.PortableAuth
import com.anpfuel.domain.map.saved.*
import com.anpfuel.domain.routing.NavigationFix
import io.mockk.every
import io.mockk.mockk
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

class SavedUseCasesTest {
    private var account: String? = null
    private val sessions = mockk<AuthSessionStore>().also {
        every { it.load() } answers { account?.let { id -> mockk<PortableAuth.Session>().also { s -> every { s.accountId } returns id } } }
    }
    private val owners = SavedOwnerResolver(sessions, "https://api.example.test")
    private var seq = 0
    private fun id() = String.format("00000000-0000-4000-8000-%012d", ++seq)
    private val station = "33333333-3333-4333-8333-333333333333"

    /** Small faithful in-memory store; the real one is proven on Room in the instrumented suite. */
    private class FakeStore : SavedPrivateStore {
        val places = LinkedHashMap<Pair<SavedOwner, String>, SavedPlace>()
        val trips = LinkedHashMap<Pair<SavedOwner, String>, SavedTrip>()
        val recordings = HashMap<SavedOwner, Triple<String, String, MutableList<TripPoint>>>()
        var imports = 0
        var onAccess: () -> Unit = {}
        var onRecordingRead: () -> Unit = {}
        var onStarted: () -> Unit = {}
        override suspend fun places(owner: SavedOwner) = places.filterKeys { it.first == owner }.values.toList().also { onAccess() }
        override suspend fun stationFavorite(owner: SavedOwner, stationId: String) = places(owner).firstOrNull { it.stationId == stationId }
        override suspend fun savePlace(owner: SavedOwner, place: SavedPlace): SavedPlace { places[owner to place.id] = place; return place }
        override suspend fun removePlace(owner: SavedOwner, id: String) = places.remove(owner to id) != null
        override suspend fun trips(owner: SavedOwner) = trips.filterKeys { it.first == owner }.values.map { TripSummary(it.id, it.kind, it.name, it.points.size, it.avoid, it.createdAtMillis) }
        override suspend fun trip(owner: SavedOwner, id: String) = trips[owner to id]
        override suspend fun saveTrip(owner: SavedOwner, trip: SavedTrip) { trips[owner to trip.id] = trip }
        override suspend fun removeTrip(owner: SavedOwner, id: String) = trips.remove(owner to id) != null
        override suspend fun importContent(owner: SavedOwner, content: ExchangeContent, allowDeleted: Boolean, nowMillis: Long): ImportReport {
            imports++
            content.places.forEach { places[owner to it.id] = it }
            content.trips.forEach { trips[owner to it.id] = it }
            return ImportReport(content.places.size, content.trips.size, 0, false)
        }
        override suspend fun startRecording(owner: SavedOwner, id: String, name: String, nowMillis: Long): Boolean {
            if (recordings.containsKey(owner)) return false
            recordings[owner] = Triple(id, name, mutableListOf())
            onStarted()
            return true
        }
        override suspend fun recording(owner: SavedOwner) = recordings[owner]?.let { RecordingState(it.first, it.second, 0, it.third.size) }.also { onRecordingRead() }
        override suspend fun appendRecording(owner: SavedOwner, id: String, points: List<TripPoint>): Int {
            val r = recordings[owner]?.takeIf { it.first == id } ?: throw SavedValidationException("recording-missing")
            if (r.third.size + points.size > SavedBounds.MAX_POINTS_PER_TRIP) throw SavedValidationException("track-points-invalid")
            r.third += points; return r.third.size
        }
        override suspend fun finishRecording(owner: SavedOwner, id: String, save: Boolean, nowMillis: Long): SavedTrip? {
            val r = recordings.remove(owner) ?: return null
            if (!save || r.third.isEmpty()) return null
            return SavedTrip(id, SavedTripKind.RECORDED_TRACK, r.second, r.third, createdAtMillis = nowMillis).also { trips[owner to id] = it }
        }
        override suspend fun clearOwner(owner: SavedOwner) = Unit
    }

    private val store = FakeStore()

    @Test fun `favorite toggles on and off and belongs to the current owner only`() = runTest {
        val toggle = ToggleStationFavoriteUseCase(store, owners, { 5 }, ::id)
        assertTrue(toggle(station, "Posto", -25.4295, -49.2719, SavedSourceKind.ANP, "ANP-9"))
        assertTrue(IsStationFavoriteUseCase(store, owners)(station))
        account = "acct-b"
        assertFalse(IsStationFavoriteUseCase(store, owners)(station))
        assertTrue(ListSavedUseCase(store, owners)().places.isEmpty())
        account = null
        assertEquals(1, ListSavedUseCase(store, owners)().places.size)
        assertFalse(toggle(station, "Posto", -25.4295, -49.2719, SavedSourceKind.ANP, "ANP-9"))
        assertTrue(ListSavedUseCase(store, owners)().places.isEmpty())
    }

    @Test fun `an account switch during a call refuses to hand the result to the new owner`() = runTest {
        account = "acct-a"
        store.savePlace(owners.current(), SavedPlace(id(), SavedPlaceKind.PLACE, "Casa", GeoPoint(1, 1), null, SavedSourceKind.MANUAL, null, null, 0))
        store.onAccess = { account = "acct-b" }
        try { ListSavedUseCase(store, owners)(); fail("owner changed") } catch (e: SavedValidationException) { assertEquals("owner-scope-changed", e.code) }
    }

    @Test fun `route plans save only the plan and validate points`() = runTest {
        val saved = SaveRoutePlanUseCase(store, owners, { 7 }, ::id)("Casa → Trabalho", listOf(-25.4295 to -49.2719, -25.4222 to -49.264), setOf("TOLL"))
        val trip = store.trips.values.single()
        assertEquals(saved, trip.id)
        assertEquals(SavedTripKind.ROUTE_PLAN, trip.kind)
        assertEquals(setOf("TOLL"), trip.avoid)
        assertTrue(trip.points.all { it.timeMillis == null && it.elevationCm == null })
        try { SaveRoutePlanUseCase(store, owners)("x", listOf(-25.0 to -49.0), emptySet()); fail() } catch (e: SavedValidationException) { assertEquals("route-plan-points-invalid", e.code) }
    }

    @Test fun `a malicious file is refused before storage is touched`() = runTest {
        val import = ImportExchangeUseCase(store, owners, { 1 }, ::id)
        val xxe = """<?xml version="1.0"?><!DOCTYPE a [<!ENTITY x SYSTEM "file:///etc/passwd">]><gpx><wpt lat="1" lon="1"><name>&x;</name></wpt></gpx>"""
        try { import(xxe.toByteArray()); fail() } catch (e: SavedValidationException) { assertEquals("xml-doctype-refused", e.code) }
        assertEquals(0, store.imports)
        val ok = GeoExchange.writeGpx(listOf(SavedPlace(id(), SavedPlaceKind.PLACE, "Casa", GeoPoint(1, 1), null, SavedSourceKind.MANUAL, null, null, 0)), emptyList())
        assertEquals(1, import(ok).importedPlaces)
        assertEquals(1, store.imports)
    }

    @Test fun `a switch during parsing cannot redirect an import into the new account`() = runTest {
        account = "acct-a"
        val bytes = """<gpx><wpt lat="1" lon="1"><name>Synthetic</name></wpt></gpx>""".toByteArray()
        val import = ImportExchangeUseCase(store, owners, { account = "acct-b"; 1L }, ::id)
        try {
            import(bytes)
            fail("expected scope change")
        } catch (error: SavedValidationException) {
            assertEquals("owner-scope-changed", error.code)
        }
        assertEquals(0, store.imports)
    }

    @Test fun `import ignores any owner claim in the file and lands in the current owner`() = runTest {
        account = "acct-a"
        val file = """<gpx><wpt lat="1" lon="1"><name>x</name><extensions><abv:owner>acct-b</abv:owner><abv:id>${id()}</abv:id></extensions></wpt></gpx>"""
        ImportExchangeUseCase(store, owners, { 1 }, ::id)(file.toByteArray())
        assertTrue(store.places.keys.all { it.first.owner == "acct-a" })
    }

    @Test fun `export covers only the current owner and refuses when empty`() = runTest {
        account = "acct-a"
        val toggle = ToggleStationFavoriteUseCase(store, owners, { 5 }, ::id)
        toggle(station, "Posto A", -25.4295, -49.2719, SavedSourceKind.ANP, null)
        account = "acct-b"
        toggle(station, "Posto B", -25.0, -49.0, SavedSourceKind.COMMUNITY, null)
        val export = ExportExchangeUseCase(store, owners)
        val gpxB = export(ExchangeFormat.GPX).decodeToString()
        assertTrue(gpxB.contains("Posto B"))
        assertFalse(gpxB.contains("Posto A"))
        account = "acct-c"
        try { export(ExchangeFormat.KML); fail() } catch (e: SavedValidationException) { assertEquals("nothing-to-export", e.code) }
    }

    private fun longTrip(name: String) = SavedTrip(
        id(), SavedTripKind.RECORDED_TRACK, name,
        List(SavedBounds.MAX_POINTS_PER_TRIP) { TripPoint(GeoPoint(-25_000_000L - it * 100, -49_000_000L), 90_000, 1_790_000_000_000 + it * 2_000L) },
        createdAtMillis = 0,
    )

    @Test fun `an export that this app could not import again is refused and each trip still goes alone`() = runTest {
        val trips = List(6) { longTrip("Trip $it") }
        trips.forEach { store.saveTrip(owners.current(), it) }
        val export = ExportExchangeUseCase(store, owners)
        val refusal = runCatching { export(ExchangeFormat.GPX) }.exceptionOrNull()
        assertEquals("export-too-large", (refusal as? SavedValidationException)?.code)
        // Whatever the export hands out comes back complete.
        val all = GeoExchange.parse(export(ExchangeFormat.KML), 0, ::id)
        assertEquals(trips.map { it.id }, all.trips.map { it.id })
        assertTrue(all.trips.all { it.points.size == SavedBounds.MAX_POINTS_PER_TRIP })
        for (format in ExchangeFormat.entries) {
            val one = GeoExchange.parse(export(format, tripId = trips.first().id), 0, ::id).trips.single()
            assertEquals(trips.first().points.map { it.point }, one.points.map { it.point })
        }
    }

    private fun fix(lat: Double, acc: Float = 5f, now: Long = 10_000_000_000L) = NavigationFix(lat, -49.27, acc, 1_790_000_000_000, now)

    @Test fun `recording needs an explicit start gates fixes and saves or discards on stop`() = runTest {
        val recorder = TrackRecordingUseCase(store, owners, { 9 }, ::id)
        val now = 10_000_000_000L
        assertNull(recorder.onFix(fix(-25.0), now)) // not started: nothing is recorded
        assertTrue(recorder.start("  Passeio  "))
        assertFalse(recorder.start("again"))
        assertEquals(1, recorder.onFix(fix(-25.0), now))
        assertNull(recorder.onFix(fix(-25.00001), now)) // under 10 m
        assertNull(recorder.onFix(fix(-25.0001, acc = 80f), now)) // poor accuracy
        assertEquals(2, recorder.onFix(fix(-25.0001), now))
        val saved = recorder.stop(save = true)!!
        assertEquals("Passeio", saved.name)
        assertEquals(2, saved.points.size)
        assertNull(recorder.state())
        assertTrue(recorder.start("x"))
        recorder.onFix(fix(-26.0), now)
        assertNull(recorder.stop(save = false))
        assertEquals(1, store.trips.size)
    }

    @Test fun `the recording reports its last possible point and can then be saved whole`() = runTest {
        val recorder = TrackRecordingUseCase(store, owners, { 9 }, ::id)
        assertTrue(recorder.start("Long"))
        val recording = requireNotNull(recorder.state())
        val before = SavedBounds.MAX_POINTS_PER_TRIP - 1
        store.appendRecording(owners.current(), recording.id, List(before) { TripPoint(GeoPoint(it.toLong(), 1)) })
        assertEquals(SavedBounds.MAX_POINTS_PER_TRIP, recorder.onFix(fix(-25.0), 10_000_000_000L))
        assertNull(recorder.onFix(fix(-25.001), 10_000_000_000L))
        val saved = requireNotNull(recorder.stop(save = true))
        assertEquals(SavedBounds.MAX_POINTS_PER_TRIP, saved.points.size)
        assertNull(recorder.state())
    }

    @Test fun `a recording follows its initial owner during fixes and stop`() = runTest {
        val guest = owners.current()
        val interrupted = id()
        store.startRecording(guest, interrupted, "Guest", 0)
        account = "acct-a"
        val user = owners.current()
        val recorder = TrackRecordingUseCase(store, owners, { 9 }, ::id)
        assertTrue(recorder.start("Active"))
        assertEquals(1, recorder.onFix(fix(-25.0), 10_000_000_000L))
        account = null
        val update = runCatching { recorder.onFix(fix(-25.001), 10_000_000_000L) }
        runCatching { recorder.stop(false) }
        assertEquals(interrupted, store.recording(guest)?.id)
        assertEquals(0, store.recording(guest)?.pointCount)
        assertEquals(1, store.recording(user)?.pointCount)
        assertEquals("owner-scope-changed", (update.exceptionOrNull() as? SavedValidationException)?.code)
    }

    @Test fun `a stop before the next fix can finish only the original recording`() = runTest {
        val guest = owners.current()
        val interrupted = id()
        store.startRecording(guest, interrupted, "Guest", 0)
        account = "acct-a"
        val recorder = TrackRecordingUseCase(store, owners, { 9 }, ::id)
        assertTrue(recorder.start("Active"))
        account = null
        val stop = runCatching { recorder.stop(true) }
        assertEquals(interrupted, store.recording(guest)?.id)
        assertEquals("owner-scope-changed", (stop.exceptionOrNull() as? SavedValidationException)?.code)
    }

    @Test fun `an owner change during a recording read leaves its point count intact`() = runTest {
        val recorder = TrackRecordingUseCase(store, owners, { 9 }, ::id)
        val guest = owners.current()
        assertTrue(recorder.start("Guest"))
        store.onRecordingRead = { account = "acct-a" }
        val update = runCatching { recorder.onFix(fix(-25.0), 10_000_000_000L) }
        assertEquals("owner-scope-changed", (update.exceptionOrNull() as? SavedValidationException)?.code)
        assertEquals(0, store.recording(guest)?.pointCount)
        assertNull(store.recording(owners.current()))
    }

    @Test fun `owner change without a pending track also ends acquisition`() = runTest {
        val recorder = TrackRecordingUseCase(store, owners, { 9 }, ::id)
        assertTrue(recorder.start("Guest"))
        account = "acct-a"
        val update = runCatching { recorder.onFix(fix(-25.0), 10_000_000_000L) }
        assertEquals("owner-scope-changed", (update.exceptionOrNull() as? SavedValidationException)?.code)
        account = null
        assertNull(recorder.onFix(fix(-25.001), 10_000_000_000L))
        assertEquals(0, recorder.state()?.pointCount)
    }

    @Test fun `a restarted service needs an explicit start before accepting fixes or a stop`() = runTest {
        val recorder = TrackRecordingUseCase(store, owners, { 9 }, ::id)
        assertTrue(recorder.start("Guest"))
        assertEquals(1, recorder.onFix(fix(-25.0), 10_000_000_000L))
        val interrupted = recorder.state()
        val restarted = TrackRecordingUseCase(store, owners, { 9 }, ::id)
        assertNull(restarted.onFix(fix(-25.001), 10_000_000_000L))
        assertNull(restarted.stop(false))
        assertEquals(interrupted, restarted.state())
    }

    @Test fun `a new recording under the same owner requires its own explicit start`() = runTest {
        val recorder = TrackRecordingUseCase(store, owners, { 9 }, ::id)
        val guest = owners.current()
        assertTrue(recorder.start("First"))
        val before = requireNotNull(recorder.state())
        store.finishRecording(guest, before.id, false, 1)
        val next = id()
        store.startRecording(guest, next, "Next", 2)
        val update = runCatching { recorder.onFix(fix(-25.0), 10_000_000_000L) }
        assertTrue(update.exceptionOrNull() is SavedValidationException)
        assertEquals(0, store.recording(guest)?.pointCount)
        assertEquals(next, store.recording(guest)?.id)
    }

    @Test fun `starting after permission requires the owner who requested it`() = runTest {
        val recorder = TrackRecordingUseCase(store, owners, { 9 }, ::id)
        val guest = owners.current()
        account = "acct-a"
        val start = runCatching { recorder.start("Guest", guest) }
        assertEquals("owner-scope-changed", (start.exceptionOrNull() as? SavedValidationException)?.code)
        assertTrue(store.recordings.isEmpty())
        assertFalse(recorder.isCurrent())
    }

    @Test fun `owner notification retires the active acquisition before another fix arrives`() = runTest {
        val recorder = TrackRecordingUseCase(store, owners, { 9 }, ::id)
        assertTrue(recorder.start("Guest"))
        assertTrue(recorder.isCurrent())
        account = "acct-a"
        val signal = runCatching { recorder.isCurrent() }
        assertEquals("owner-scope-changed", (signal.exceptionOrNull() as? SavedValidationException)?.code)
        account = null
        assertFalse(recorder.isCurrent())
        assertNull(recorder.onFix(fix(-25.0), 10_000_000_000L))
        assertEquals(0, recorder.state()?.pointCount)
    }

    @Test fun `after restart only the matching owner and recording can recover the saved points`() = runTest {
        val recorder = TrackRecordingUseCase(store, owners, { 9 }, ::id)
        val guest = owners.current()
        assertTrue(recorder.start("Guest"))
        assertEquals(1, recorder.onFix(fix(-25.0), 10_000_000_000L))
        val interrupted = requireNotNull(recorder.state())
        val restarted = TrackRecordingUseCase(store, owners, { 9 }, ::id)
        account = "acct-a"
        val staleOwner = runCatching { restarted.finishInterrupted(guest, interrupted.id, false) }
        assertEquals("owner-scope-changed", (staleOwner.exceptionOrNull() as? SavedValidationException)?.code)
        account = null
        val staleId = runCatching { restarted.finishInterrupted(guest, id(), false) }
        assertEquals("recording-missing", (staleId.exceptionOrNull() as? SavedValidationException)?.code)
        assertEquals(interrupted, restarted.state())
        val saved = requireNotNull(restarted.finishInterrupted(guest, interrupted.id, true))
        assertEquals(1, saved.points.size)
        assertEquals(interrupted.id, saved.id)
        assertNull(restarted.state())
    }

    @Test fun `changing owner during acquisition leaves the initial row interrupted`() = runTest {
        val recorder = TrackRecordingUseCase(store, owners, { 9 }, ::id)
        val guest = owners.current()
        store.onStarted = { account = "acct-a" }
        val result = runCatching { recorder.start("Guest", guest) }
        assertEquals("owner-scope-changed", (result.exceptionOrNull() as? SavedValidationException)?.code)
        assertFalse(recorder.isCurrent())
        assertNull(recorder.state())
        account = null
        assertNull(recorder.onFix(fix(-25.0), 10_000_000_000L))
        assertEquals(0, recorder.state()?.pointCount)
    }

    @Test fun `a delayed discard applies only to the displayed recording`() = runTest {
        val recorder = TrackRecordingUseCase(store, owners, { 9 }, ::id)
        val previous = id()
        assertTrue(recorder.start("Guest"))
        assertEquals(1, recorder.onFix(fix(-25.0), 10_000_000_000L))
        val active = recorder.state()
        val result = runCatching { recorder.stop(false, previous) }
        assertEquals("recording-missing", (result.exceptionOrNull() as? SavedValidationException)?.code)
        assertEquals(active, recorder.state())
    }
}
