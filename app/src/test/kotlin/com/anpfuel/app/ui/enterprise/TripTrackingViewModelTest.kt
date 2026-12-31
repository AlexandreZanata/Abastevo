package com.anpfuel.app.ui.enterprise

import androidx.lifecycle.ViewModelStore
import com.anpfuel.app.ui.enterprise.trip.TripViewModel
import com.anpfuel.app.ui.enterprise.tracking.TrackingServiceLauncher
import com.anpfuel.application.enterprise.*
import com.anpfuel.application.enterprise.sync.EnterpriseDeliveryActivity
import com.anpfuel.application.enterprise.tracking.TrackingScreen
import com.anpfuel.application.enterprise.tracking.TrackingSessionView
import com.anpfuel.application.enterprise.management.FieldManagementAdvisory
import com.anpfuel.application.enterprise.trip.TripFieldReader
import com.anpfuel.application.enterprise.trip.TripFieldReference
import com.anpfuel.application.enterprise.trip.TripCapture
import com.anpfuel.application.enterprise.trip.TripFlow
import com.anpfuel.application.enterprise.trip.TripViewState
import com.anpfuel.application.port.NetworkConnectivityGateway
import com.anpfuel.domain.enterprise.EnterprisePartition
import com.anpfuel.domain.enterprise.TimeDeclaration
import com.anpfuel.domain.enterprise.route.*
import com.anpfuel.domain.enterprise.sync.EnterpriseSyncStatus
import com.anpfuel.domain.enterprise.trip.*
import com.anpfuel.domain.enterprise.tracking.LocationPermission
import com.anpfuel.domain.enterprise.tracking.TrackingDevice
import com.anpfuel.domain.enterprise.tracking.TrackingPolicy
import com.anpfuel.domain.enterprise.tracking.TrackingSessionState
import io.mockk.*
import java.time.Instant
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.test.*
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

/** EMP-GPS-002 (B-BR-EMP-496/499): the trip owner starts the service only for a session that is now recording. */
@OptIn(ExperimentalCoroutinesApi::class)
class TripTrackingViewModelTest {
    private val dispatcher = StandardTestDispatcher()
    private val holder = ViewModelStore()
    private val flow = mockk<TripFlow>(relaxed = true)
    private val fence = EnterpriseSessionFence()
    private val online = MutableStateFlow(false)
    private val context = EnterpriseContextSummary(EnterprisePartition.of(
        "10000000-0000-4000-8000-000000000001", "https://example.invalid", "10000000-0000-4000-8000-000000000002"),
        "10000000-0000-4000-8000-000000000003", "Synthetic company", "10000000-0000-4000-8000-000000000005")
    private val states = MutableStateFlow(TripViewState(generation = 7, epoch = 0, context = context, loaded = true))
    private val trip = "10000000-0000-4000-8000-000000000040"
    private val session = "10000000-0000-4000-8000-000000000041"
    private val launched = mutableListOf<Pair<EnterprisePartition, String>>()
    private val released = mutableListOf<String>()
    private val launcher = object : TrackingServiceLauncher {
        override fun launch(partition: EnterprisePartition, sessionId: String, organizationName: String) { launched += partition to sessionId }
        override fun release(sessionId: String) { released += sessionId }
    }
    private fun view(state: TrackingSessionState, refused: Boolean = false) = TrackingSessionView(session, trip, TrackingPolicy.EXPECTED, state,
        null, Instant.parse("2026-11-15T12:00:00Z"), if (state == TrackingSessionState.RECORDING) LocationPermission.PRECISE else null,
        refused, if (refused) "FORBIDDEN" else null, null, emptyList())
    private fun tracked(state: TrackingSessionState, refused: Boolean = false) =
        states.value.copy(tracking = TrackingScreen(null, listOf(view(state, refused))))

    @BeforeEach fun setup() { Dispatchers.setMain(dispatcher); every { flow.state } returns states }
    @AfterEach fun cleanup() { holder.clear(); Dispatchers.resetMain() }
    private fun model(service: TrackingServiceLauncher = launcher) = TripViewModel(flow, object : NetworkConnectivityGateway { override fun observeIsConnected() = online },
        fence, EnterpriseDeliveryActivity(), service).also { holder.put("tracking", it) }

    @Test fun `a trip override arriving on reconnection leaves the mission in the offline cache until its exact acknowledgement`(): Unit = runTest(dispatcher) {
        fun id(n: Int) = "10000000-0000-4000-8000-" + n.toString().padStart(12, '0')
        val at = Instant.parse("2030-01-10T12:00:00Z")
        val time = TimeDeclaration(at, "UTC", 0)
        fun plan(n: Int, rev: Long, kind: RoutePlanOwnerKind, owner: String) =
            EnterpriseRoutePlan.create(id(n), rev, kind, owner,
                listOf(RouteWaypoint(1, "Base", RouteWaypointSource.TEXT_ONLY),
                    RouteWaypoint(2, "Dock $n", RouteWaypointSource.TEXT_ONLY)), updatedAt = at)
        val mission = plan(91, 7, RoutePlanOwnerKind.MISSION, id(90))
        val replacement = plan(92, 1, RoutePlanOwnerKind.TRIP, trip)
        val retained = mutableListOf(mission)
        var reads = 0
        val reader = object : TripFieldReader {
            override suspend fun held(context: EnterpriseContextSummary, tripId: String, missionId: String?) = retained.last()
            override suspend fun read(context: EnterpriseContextSummary, tripId: String): TripFieldReference {
                reads++
                kotlinx.coroutines.delay(10_000)
                return TripFieldReference(tripId, replacement, FieldManagementAdvisory(0, 0, null, 0, 0), null)
            }
            override suspend fun retain(context: EnterpriseContextSummary, plan: EnterpriseRoutePlan) { retained += plan }
        }
        val start = TripOperationFact.Start(id(81), time, emptyList(), trip, id(80), id(5), TripEvidence.Absent("Synthetic"), null, missionId = id(90))
        val departure = TripRecordView(start, EnterpriseSyncStatus.ACCEPTED, null, at)
        fun open(ack: String? = null) {
            val events = if (ack == null) emptyList() else listOf(TripRecordView(
                TripOperationFact.Event(id(83), time, listOf(id(81)), id(82), trip, TripLogbookType.NOTE, ack),
                EnterpriseSyncStatus.SAVED_ON_DEVICE, null, null))
            val local = LocalTrip(trip, id(80), TripAssetLabel("Van", "F1", ""), false, id(81), at,
                eventOperationIds = events.map { it.fact.operationId }, missionId = id(90))
            val item = TripView(local, departure, events, null, null, TripReviewLine.NOT_READY, false)
            states.value = states.value.copy(openTripId = trip, trips = listOf(item))
        }
        open()
        val model = TripViewModel(flow, object : NetworkConnectivityGateway { override fun observeIsConnected() = online },
            fence, EnterpriseDeliveryActivity(), launcher, reader).also { holder.put("tracking", it) }
        advanceUntilIdle()
        assertEquals(true, model.tripField.value?.value?.offline)
        assertSame(mission, model.tripField.value?.value?.plan)
        online.value = true
        runCurrent()
        // Each local delivery can change gesture generation before a slower revision read returns.
        repeat(4) {
            advanceTimeBy(3_000)
            states.value = states.value.copy(generation = states.value.generation + 1)
            runCurrent()
        }
        assertEquals(1, reads)
        assertSame(replacement, model.tripField.value?.value?.plan)
        val rendered = model.tripField.value
        states.value = states.value.copy(generation = states.value.generation + 1)
        runCurrent()
        assertSame(rendered, model.tripField.value)
        model.refreshField(0, states.value.generation - 1)
        advanceUntilIdle()
        assertEquals(1, reads)
        model.refreshField(0, states.value.generation)
        advanceUntilIdle()
        assertEquals(2, reads)
        assertSame(replacement, model.tripField.value?.value?.plan)
        assertSame(mission, model.tripField.value?.value?.held)
        open(RouteHandover.ack(mission))
        advanceUntilIdle()
        assertEquals(listOf(mission), retained)
        open(RouteHandover.ack(replacement))
        advanceUntilIdle()
        assertEquals(listOf(mission, replacement), retained)
        online.value = false
        advanceUntilIdle()
        assertSame(replacement, model.tripField.value?.value?.plan)
    }

    @Test fun `a pending GPS check is single flight and denial never starts a session`(): Unit = runTest(dispatcher) {
        val service = mockk<TrackingServiceLauncher>()
        val answer = kotlinx.coroutines.CompletableDeferred<((String) -> Unit)?>()
        coEvery { service.authorized(context, true) } coAnswers { answer.await() }
        online.value = true
        val model = model(service)
        advanceUntilIdle()
        repeat(2) { model.startTracking(trip, TrackingDevice(LocationPermission.PRECISE, true), 0, 7) }
        runCurrent()
        assertEquals(true, model.trackingCheck.value?.checking)
        coVerify(exactly = 1) { service.authorized(context, true) }
        answer.complete(null)
        advanceUntilIdle()
        assertEquals(false, model.trackingCheck.value?.checking)
        coVerify(exactly = 0) { flow.startTracking(any(), any(), any(), any(), any()) }
    }

    @Test fun `a GPS confirmation after leaving the company does not start a session`(): Unit = runTest(dispatcher) {
        val service = mockk<TrackingServiceLauncher>()
        val answer = kotlinx.coroutines.CompletableDeferred<((String) -> Unit)?>()
        coEvery { service.authorized(context, true) } coAnswers { answer.await() }
        online.value = true
        val model = model(service)
        advanceUntilIdle()
        model.startTracking(trip, TrackingDevice(LocationPermission.PRECISE, true), 0, 7)
        runCurrent()
        model.withdraw()
        answer.complete { fail<Unit>("Stale lease") }
        advanceUntilIdle()
        assertNull(model.trackingCheck.value)
        coVerify(exactly = 0) { flow.startTracking(any(), any(), any(), any(), any()) }
    }

    @Test fun `a stale tracking gesture cannot start recording against a pilot membership`(): Unit = runTest(dispatcher) {
        val model = model()
        advanceUntilIdle()
        states.value = states.value.copy(context = context.copy(dataMode = com.anpfuel.domain.enterprise.EnterpriseDataMode.PILOT))
        model.startTracking(trip, TrackingDevice(LocationPermission.PRECISE, true), 0, 7)
        advanceUntilIdle()
        coVerify(exactly = 0) { flow.startTracking(any(), any(), any(), any(), any()) }
        assertTrue(launched.isEmpty())
    }

    @Test fun `the accepted tracking write rotates its gesture generation before launching the same authorized session`(): Unit = runTest(dispatcher) {
        val model = model()
        advanceUntilIdle()
        val granted = TrackingDevice(LocationPermission.PRECISE, true)
        coEvery { flow.startTracking(trip, granted, 0, 7) } answers {
            states.value = tracked(TrackingSessionState.RECORDING).copy(generation = 8, lastSaved = session)
        }
        model.startTracking(trip, granted, 0, 7)
        advanceUntilIdle()
        assertEquals(listOf(context.partition to session), launched)
        assertNull(model.trackingCheck.value)
    }

    @Test fun `only a session recording after the tap launches the service, and an attempt launches nothing`(): Unit = runTest(dispatcher) {
        val model = model(); advanceUntilIdle()
        val device = TrackingDevice(LocationPermission.NONE, true)
        coEvery { flow.startTracking(trip, device, 0, 7) } answers { states.value = tracked(TrackingSessionState.NOT_STARTED) }
        model.startTracking(trip, device, 0, 7); advanceUntilIdle()
        coVerify(exactly = 1) { flow.startTracking(trip, device, 0, 7) }
        assertTrue(launched.isEmpty(), "a denied attempt starts no service")
        val granted = TrackingDevice(LocationPermission.PRECISE, true)
        coEvery { flow.startTracking(trip, granted, 0, 7) } answers { states.value = tracked(TrackingSessionState.RECORDING) }
        model.startTracking(trip, granted, 0, 7); advanceUntilIdle()
        assertEquals(listOf(context.partition to session), launched)
        coEvery { flow.startTracking(trip, granted, 0, 7) } answers { states.value = tracked(TrackingSessionState.RECORDING, refused = true) }
        model.startTracking(trip, granted, 0, 7); advanceUntilIdle()
        assertEquals(1, launched.size, "a refused session never listens")
    }

    /** EMP-GPS-010 (B-BR-EMP-547): with a connection the tap reads the policy in force first, in the same flow gesture. */
    @Test fun `a tap with a connection asks for the policy in force first and offline uses the cached one`(): Unit = runTest(dispatcher) {
        val model = model(); advanceUntilIdle()
        val device = TrackingDevice(LocationPermission.PRECISE, true)
        model.startTracking(trip, device, 0, 7); advanceUntilIdle()
        coVerify(exactly = 1) { flow.startTracking(trip, device, 0, 7, false) }
        online.value = true; advanceUntilIdle()
        model.startTracking(trip, device, 0, 7); advanceUntilIdle()
        coVerify(exactly = 1) { flow.startTracking(trip, device, 0, 7, true) }
        assertTrue(launched.isEmpty(), "nothing recording, nothing launched")
    }

    /** EMP-GPS-010 with EMP-TRIP-021: a pause or a cancellation releases the listener at once; a resume never restarts it. */
    @Test fun `a pause or a cancellation releases the listener and a resume launches nothing`(): Unit = runTest(dispatcher) {
        val model = model(); advanceUntilIdle()
        states.value = tracked(TrackingSessionState.RECORDING)
        coEvery { flow.lifecycle(trip, com.anpfuel.domain.enterprise.trip.TripCommand.PAUSE, null, 0, 7) } answers {
            states.value = tracked(TrackingSessionState.SUSPENDED) }
        model.lifecycle(trip, com.anpfuel.domain.enterprise.trip.TripCommand.PAUSE, null, 0, 7); advanceUntilIdle()
        assertEquals(listOf(session), released)
        model.lifecycle(trip, com.anpfuel.domain.enterprise.trip.TripCommand.RESUME, null, 0, 7); advanceUntilIdle()
        assertEquals(listOf(session), released); assertTrue(launched.isEmpty(), "a resumed trip does not restart tracking")
        coEvery { flow.lifecycle(trip, com.anpfuel.domain.enterprise.trip.TripCommand.CANCEL, "Cliente cancelou", 0, 7) } answers {
            states.value = tracked(TrackingSessionState.ENDED) }
        model.lifecycle(trip, com.anpfuel.domain.enterprise.trip.TripCommand.CANCEL, "Cliente cancelou", 0, 7); advanceUntilIdle()
        assertEquals(listOf(session, session), released)
    }

    @Test fun `stop and finish release the listener after the write and old gestures do nothing`(): Unit = runTest(dispatcher) {
        val model = model(); advanceUntilIdle()
        states.value = tracked(TrackingSessionState.RECORDING)
        model.stopTracking(trip, 0, 7); advanceUntilIdle()
        coVerify(exactly = 1) { flow.stopTracking(trip, 0, 7) }
        assertEquals(listOf(session), released)
        coEvery { flow.finish(trip, any(), 0, 7) } answers { states.value = tracked(TrackingSessionState.ENDED) }
        model.finish(trip, TripCapture.Absent("Painel apagado"), 0, 7); advanceUntilIdle()
        assertEquals(listOf(session, session), released)
        model.startTracking(trip, TrackingDevice(LocationPermission.PRECISE, true), 1, 7); model.stopTracking(trip, 0, 6); advanceUntilIdle()
        coVerify(exactly = 0) { flow.startTracking(any(), any(), any(), any()) }
        coVerify(exactly = 1) { flow.stopTracking(any(), any(), any()) }
        model.refreshTrackingPolicy(0, 7); advanceUntilIdle()
        coVerify(exactly = 0) { flow.refreshTrackingPolicy(any(), any()) }
        online.value = true; advanceUntilIdle()
        model.refreshTrackingPolicy(0, 7); advanceUntilIdle()
        coVerify(exactly = 1) { flow.refreshTrackingPolicy(0, 7) }
    }
}
