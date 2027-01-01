package com.anpfuel.app.ui.enterprise.trip

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.app.ui.enterprise.tracking.TrackingServiceLauncher
import com.anpfuel.application.enterprise.EnterpriseContextSummary
import com.anpfuel.application.enterprise.EnterpriseSessionFence
import com.anpfuel.application.enterprise.attachment.ReceiptDraft
import com.anpfuel.application.enterprise.sync.EnterpriseDeliveryActivity
import com.anpfuel.application.enterprise.trip.TripCapture
import com.anpfuel.application.enterprise.trip.TripFlow
import com.anpfuel.application.enterprise.trip.TripViewState
import com.anpfuel.application.port.NetworkConnectivityGateway
import com.anpfuel.domain.enterprise.attachment.AttachmentTarget
import com.anpfuel.domain.enterprise.fleet.EnterpriseAssetChoice
import com.anpfuel.domain.enterprise.meter.ReadingFlag
import com.anpfuel.domain.enterprise.tracking.TrackingDevice
import com.anpfuel.domain.enterprise.tracking.TrackingSessionState
import com.anpfuel.domain.enterprise.trip.TripAssetLabel
import com.anpfuel.domain.enterprise.trip.TripCommand
import com.anpfuel.domain.enterprise.maintenance.incident.IncidentReport
import com.anpfuel.domain.enterprise.trip.TripLogbookType
import com.anpfuel.domain.enterprise.trip.TripMissionResponse
import com.anpfuel.application.enterprise.trip.TripFieldReader
import com.anpfuel.application.enterprise.trip.TripFieldReference
import com.anpfuel.application.enterprise.management.FieldManagementAdvisory
import com.anpfuel.domain.enterprise.route.RouteHandover
import com.anpfuel.domain.enterprise.route.routeDeclarations
import com.anpfuel.domain.enterprise.route.RoutePlanOwnerKind
import com.anpfuel.domain.enterprise.sync.EnterpriseSyncStatus
import dagger.hilt.android.lifecycle.HiltViewModel
import javax.inject.Inject
import javax.inject.Named
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.collectLatest
import kotlinx.coroutines.flow.combine
import kotlinx.coroutines.flow.distinctUntilChanged
import kotlinx.coroutines.flow.map
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.catch
import kotlinx.coroutines.flow.drop
import kotlinx.coroutines.launch

/** SCR-TRIP-01 presentation owner (EMP-TRIP-005); gestures carry the epoch and generation they rendered. */
@HiltViewModel
class TripViewModel @Inject constructor(
    private val flow: TripFlow,
    @Named("enterpriseConnectivity") private val network: NetworkConnectivityGateway,
    private val fence: EnterpriseSessionFence,
    activity: EnterpriseDeliveryActivity,
    private val tracking: TrackingServiceLauncher,
    private val fieldReader: TripFieldReader,
    private val directions: TripGuideFactory? = null,
) : ViewModel() {
    /** Without the tracking service (screens built outside the Hilt graph): tracking writes still work, nothing listens. */
    constructor(flow: TripFlow, network: NetworkConnectivityGateway, fence: EnterpriseSessionFence, activity: EnterpriseDeliveryActivity,
        tracking: TrackingServiceLauncher = TrackingServiceLauncher.NONE) :
        this(flow, network, fence, activity, tracking, TripFieldReader { _, _ -> null })

    val state = flow.state
    val epochs = fence.epochs
    private val mutableConnected = MutableStateFlow(false)
    val connected = mutableConnected.asStateFlow()
    // A local receipt refresh rotates the gesture generation, never the reference identity.
    private data class FieldRequest(val context: EnterpriseContextSummary, val tripId: String,
        val missionId: String?, val epoch: Long, val journal: Set<String>) {
        override fun toString() = "FieldRequest(redacted)"
    }
    private fun requestFor(view: TripViewState): FieldRequest? {
        val trip = view.openTrip ?: return null
        val context = view.context ?: return null
        val epoch = view.epoch ?: return null
        if (!trip.trip.open || trip.start.sync != EnterpriseSyncStatus.ACCEPTED ||
            view.error != null || view.unlockRequired || view.unrecoverable) return null
        return FieldRequest(context, trip.trip.tripId, trip.missionId, epoch, trip.routeDeclarations())
    }

    data class FieldView(val context: EnterpriseContextSummary, val epoch: Long,
        val missionId: String?, val journal: Set<String>, val value: TripFieldReference) {
        override fun toString() = "FieldView(redacted)"
    }
    private val refresh = MutableStateFlow(0L)
    enum class FieldStatus { IDLE, READING, FAILED }
    private val fieldStatusFlow = MutableStateFlow(FieldStatus.IDLE)
    val fieldStatus = fieldStatusFlow.asStateFlow()

    internal fun stopPermit(
        snapshot: FieldView,
        plan: com.anpfuel.domain.enterprise.route.EnterpriseRoutePlan,
        sequence: Int,
    ): com.anpfuel.application.enterprise.route.GuidedTripStop? {
        val view = state.value
        val open = view.openTrip ?: return null
        if (open.trip.state != com.anpfuel.domain.enterprise.trip.TripLocalState.IN_PROGRESS ||
            !matchesField(snapshot, view) || snapshot.epoch != fence.epoch) return null
        val route = RouteHandover.resolve(snapshot.value.held, snapshot.value.plan ?: return null,
            open.routeDeclarations(), open.start)
        if (route.active != plan || route.next?.sequence != sequence || route.next?.point == null) return null
        return directions?.issue(snapshot.context, open.trip.tripId, snapshot.epoch, plan, sequence)
    }

    private fun endDirectionsIfStopped(tripId: String) {
        val current = state.value
        val selected = current.context ?: return
        if (current.trips.firstOrNull { it.trip.tripId == tripId }?.trip?.state !=
            com.anpfuel.domain.enterprise.trip.TripLocalState.IN_PROGRESS) directions?.end(selected, tripId)
    }

    fun refreshField(renderedEpoch: Long, generation: Long) {
        if (isCurrent(renderedEpoch, generation) && connected.value && requestFor(state.value) != null &&
            fieldStatus.value != FieldStatus.READING) refresh.value += 1L
    }

    fun matchesField(view: FieldView, rendered: TripViewState): Boolean {
        val request = requestFor(rendered) ?: return false
        return view.context == request.context && view.epoch == request.epoch && view.value.tripId == request.tripId &&
            view.missionId == request.missionId && view.journal == request.journal && request.epoch == fence.epoch &&
            view.value.offline != connected.value && field.value === view
    }

    internal class TrackingCheck(val tripId: String, val epoch: Long, val generation: Long, val checking: Boolean)
    private val check = MutableStateFlow<TrackingCheck?>(null)
    internal val trackingCheck = check.asStateFlow()
    private val field = MutableStateFlow<FieldView?>(null)
    val tripField = field.asStateFlow()
    @Volatile private var closed = false

    init {
        viewModelScope.launch {
            network.observeIsConnected().catch { emit(false) }.collect { mutableConnected.value = it }
        }
        viewModelScope.launch { fence.epochs.collect { flow.invalidateIfStale() } }
        viewModelScope.launch {
            val requests = state.map { requestFor(it) }.distinctUntilChanged()
            combine(requests, connected, epochs, refresh) { request, online, epoch, revision ->
                Triple(request?.takeIf { it.epoch == epoch }, online, revision)
            }.distinctUntilChanged().collectLatest { (request, online, revision) ->
                field.value = null
                fieldStatusFlow.value = FieldStatus.IDLE
                if (request == null) return@collectLatest
                fun selected() = !closed && request.epoch == fence.epoch && requestFor(state.value) == request &&
                    connected.value == online && revision == refresh.value
                fieldStatusFlow.value = FieldStatus.READING
                try {
                    val held = fieldReader.held(request.context, request.tripId, request.missionId)
                    val snapshot = if (online) fieldReader.read(request.context, request.tripId) else {
                        held?.let { TripFieldReference(request.tripId, it, FieldManagementAdvisory(0, 0, null, 0, 0),
                            voucher = null, offline = true) }
                    }
                    if (snapshot == null || !selected()) return@collectLatest
                    val plan = snapshot.plan
                    if (snapshot.tripId != request.tripId || plan != null &&
                        (if (plan.ownerKind == RoutePlanOwnerKind.MISSION) plan.ownerId != request.missionId else plan.ownerId != request.tripId))
                        return@collectLatest
                    if (online && plan != null) {
                        val start = state.value.openTrip?.start ?: return@collectLatest
                        val route = RouteHandover.resolve(held, plan, request.journal, start)
                        if (route.active !== held) fieldReader.retain(request.context, route.active)
                    }
                    if (selected()) {
                        field.value = FieldView(request.context, request.epoch, request.missionId, request.journal, snapshot.copy(held = held))
                    }
                } catch (cancelled: CancellationException) {
                    throw cancelled
                } catch (_: Exception) {
                    // A denial online must not fall back to a previous authorization.
                    field.value = null
                } finally {
                    fieldStatusFlow.value = if (selected() && online && field.value == null) FieldStatus.FAILED else FieldStatus.IDLE
                }
            }
        }
        // A finished delivery may have stored new receipts: re-read the protected book (local only).
        viewModelScope.launch {
            activity.changes.drop(1).collect {
                val current = state.value
                if (!closed && current.context != null && !current.busy && current.epoch == fence.epoch) flow.reload(fence.epoch, current.generation)
            }
        }
    }

    fun isCurrent(renderedEpoch: Long, generation: Long): Boolean {
        val current = state.value
        return !closed && renderedEpoch == fence.epoch && generation == current.generation &&
            (current.epoch == null || current.epoch == renderedEpoch)
    }

    private fun action(renderedEpoch: Long, generation: Long, online: Boolean = false, work: suspend () -> Unit) {
        if (!isCurrent(renderedEpoch, generation) || state.value.busy || online && !connected.value) return
        viewModelScope.launch { if (isCurrent(renderedEpoch, generation) && (!online || connected.value)) work() }
    }

    /** Reads the protected trip book of the selected organization; never a network call. */
    fun open(context: EnterpriseContextSummary, renderedEpoch: Long) {
        if (closed || renderedEpoch != fence.epoch) return
        viewModelScope.launch { flow.open(context, renderedEpoch) }
    }
    fun reload(renderedEpoch: Long, generation: Long) = action(renderedEpoch, generation) { flow.reload(renderedEpoch, generation) }
    fun start(choice: EnterpriseAssetChoice, label: TripAssetLabel, departure: TripCapture, renderedEpoch: Long, generation: Long,
        departureRunId: String? = null) =
        action(renderedEpoch, generation) { flow.start(choice, label, departure, renderedEpoch, generation, departureRunId) }
    fun reportIncident(tripId: String, report: IncidentReport, renderedEpoch: Long, generation: Long) =
        action(renderedEpoch, generation) { flow.reportIncident(tripId, report, renderedEpoch, generation) }
    fun log(tripId: String, type: TripLogbookType, text: String?, renderedEpoch: Long, generation: Long) =
        action(renderedEpoch, generation) { flow.log(tripId, type, text, renderedEpoch, generation) }
    fun finish(tripId: String, final: TripCapture, renderedEpoch: Long, generation: Long, returnRunId: String? = null) =
        action(renderedEpoch, generation) {
            flow.finish(tripId, final, renderedEpoch, generation, returnRunId)
            endDirectionsIfStopped(tripId)
            // The session ended with the finish (B-BR-EMP-499): release the listener now instead of at the next watchdog tick.
            state.value.tracking?.session(tripId)?.takeIf { it.state == TrackingSessionState.ENDED }?.let { tracking.release(it.sessionId) }
        }
    /** B-BR-EMP-782: saved on the device like any entry, so it works offline. */
    fun note(tripId: String, text: String, renderedEpoch: Long, generation: Long) =
        action(renderedEpoch, generation) { flow.note(tripId, text, renderedEpoch, generation) }
    fun review(tripId: String, resubmitRevision: Long?, renderedEpoch: Long, generation: Long) =
        action(renderedEpoch, generation, online = true) { flow.review(tripId, resubmitRevision, renderedEpoch, generation) }

    fun markReady(tripId: String, renderedEpoch: Long, generation: Long) =
        action(renderedEpoch, generation) { flow.markReady(tripId, renderedEpoch, generation) }
    /** EMP-TRIP-021: the planned trip of a confirmed mission; offline like every other save (B-BR-EMP-529). */
    fun startMission(missionId: String, choice: EnterpriseAssetChoice, label: TripAssetLabel, departure: TripCapture, renderedEpoch: Long,
        generation: Long, departureRunId: String? = null) =
        action(renderedEpoch, generation) { flow.startMission(missionId, choice, label, departure, renderedEpoch, generation, departureRunId) }
    /** EMP-TRIP-011 pause, resume or cancel; offline (B-BR-EMP-530). */
    fun lifecycle(tripId: String, command: TripCommand, reason: String?, renderedEpoch: Long, generation: Long) =
        action(renderedEpoch, generation) {
            flow.lifecycle(tripId, command, reason, renderedEpoch, generation)
            endDirectionsIfStopped(tripId)
            // EMP-GPS-010: a pause suspended or a cancellation ended the session; release the listener now, not at the next
            // watchdog tick (nothing is recorded meanwhile either way). A resume never restarts it (B-BR-EMP-547).
            if (command != TripCommand.RESUME) state.value.tracking?.session(tripId)?.takeIf { it.state != TrackingSessionState.RECORDING }
                ?.let { tracking.release(it.sessionId) }
        }
    /** Accept or decline offline (B-BR-EMP-528). */
    fun respond(missionId: String, response: TripMissionResponse, reason: String?, renderedEpoch: Long, generation: Long) =
        action(renderedEpoch, generation) { flow.respond(missionId, response, reason, renderedEpoch, generation) }
    /** "Atualizar missões" is an online action: without a connection it does nothing (BR-OFFL-017). */
    fun refreshMissions(renderedEpoch: Long, generation: Long) =
        action(renderedEpoch, generation, online = true) { flow.refreshMissions(renderedEpoch, generation) }
    /** EMP-DOC-004: seals an unsaved photo beside its record; offline like every other save (EDR-293). */
    fun attach(ownerOperationId: String, target: AttachmentTarget, draft: ReceiptDraft, renderedEpoch: Long, generation: Long) =
        action(renderedEpoch, generation) { flow.attach(ownerOperationId, target, draft, renderedEpoch, generation) }
    /** "Enviar agora" exists only with a connection (12-ux-app §6). */
    fun sendNow(renderedEpoch: Long, generation: Long) = action(renderedEpoch, generation, online = true) { flow.sendNow(renderedEpoch, generation) }
    /**
     * EMP-GPS-002 (B-BR-EMP-496): the driver's tap with the permission and notification state observed on this visible
     * screen; only a session that is now recording arms the one-time grant and starts the service.
     */
    fun startTracking(tripId: String, device: TrackingDevice, renderedEpoch: Long, generation: Long) =
        action(renderedEpoch, generation) {
            val selected = state.value.context ?: return@action
            if (selected.dataMode != com.anpfuel.domain.enterprise.EnterpriseDataMode.SYNTHETIC) return@action
            if (check.value?.let { it.checking && it.epoch == renderedEpoch && it.generation == generation } == true) return@action
            val attempt = TrackingCheck(tripId, renderedEpoch, generation, true)
            check.value = attempt
            fun currentOwner() = check.value === attempt && !closed && renderedEpoch == fence.epoch &&
                state.value.epoch == renderedEpoch && state.value.context == selected
            try {
                val launch = tracking.authorized(selected, connected.value)
                if (!currentOwner() || !isCurrent(renderedEpoch, generation)) return@action
                if (launch == null) {
                    check.value = TrackingCheck(tripId, renderedEpoch, generation, false)
                    return@action
                }
                // EMP-GPS-010: with a connection read the current policy before creating the session.
                flow.startTracking(tripId, device, renderedEpoch, generation, connected.value)
                val session = state.value.tracking?.session(tripId)
                // The accepted write itself rotates the gesture generation. Verify the owner and resulting session.
                if (currentOwner() && session != null && session.state == TrackingSessionState.RECORDING && !session.refused) {
                    launch(session.sessionId)
                }
            } finally {
                check.compareAndSet(attempt, null)
            }
        }
    /** "Parar rastreamento" on the trip screen: the interruption is written first, then the listener is released. */
    fun stopTracking(tripId: String, renderedEpoch: Long, generation: Long) =
        action(renderedEpoch, generation) {
            check.value = null
            val session = state.value.tracking?.session(tripId)?.sessionId
            flow.stopTracking(tripId, renderedEpoch, generation)
            session?.let(tracking::release)
        }
    /** Online only: the policy in force for this member (B-BR-EMP-495). */
    fun refreshTrackingPolicy(renderedEpoch: Long, generation: Long) =
        action(renderedEpoch, generation, online = true) { flow.refreshTrackingPolicy(renderedEpoch, generation) }
    fun openTrip(tripId: String?, renderedEpoch: Long, generation: Long) {
        if (isCurrent(renderedEpoch, generation)) {
            if (tripId != state.value.openTripId) check.value = null
            flow.openTrip(tripId, renderedEpoch, generation)
        }
    }
    fun finishWarnings(tripId: String, final: TripCapture): List<ReadingFlag> = if (closed) emptyList() else flow.finishWarnings(tripId, final)
    fun withdraw() { check.value = null; if (!closed) flow.withdraw() }
    fun invalidateIfStale() { if (!closed) flow.invalidateIfStale() }

    override fun onCleared() {
        closed = true
        check.value = null
        flow.close()
        super.onCleared()
    }
}
