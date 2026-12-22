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
) : ViewModel() {
    /** Without the tracking service (screens built outside the Hilt graph): tracking writes still work, nothing listens. */
    constructor(flow: TripFlow, network: NetworkConnectivityGateway, fence: EnterpriseSessionFence, activity: EnterpriseDeliveryActivity,
        tracking: TrackingServiceLauncher = TrackingServiceLauncher.NONE) :
        this(flow, network, fence, activity, tracking, TripFieldReader { _, _ -> null })

    val state = flow.state
    val epochs = fence.epochs
    private val mutableConnected = MutableStateFlow(false)
    val connected = mutableConnected.asStateFlow()
    private data class FieldRequest(val context: EnterpriseContextSummary,
        val tripId: String, val missionId: String?, val epoch: Long, val generation: Long)
    data class FieldView(val context: EnterpriseContextSummary, val epoch: Long, val generation: Long,
        val value: TripFieldReference)

    private val field = MutableStateFlow<FieldView?>(null)
    val tripField = field.asStateFlow()
    @Volatile private var closed = false

    init {
        viewModelScope.launch {
            network.observeIsConnected().catch { emit(false) }.collect { mutableConnected.value = it }
        }
        viewModelScope.launch { fence.epochs.collect { flow.invalidateIfStale() } }
        viewModelScope.launch {
            val requests = state.map { view ->
                val trip = view.openTrip
                val context = view.context
                val epoch = view.epoch
                if (epoch == null || context == null || trip == null || !trip.trip.open ||
                    trip.start.sync != EnterpriseSyncStatus.ACCEPTED ||
                    view.error != null || view.unlockRequired || view.unrecoverable) null
                else FieldRequest(context, trip.trip.tripId, trip.missionId, epoch, view.generation)
            }.distinctUntilChanged()
            combine(requests, connected, epochs) { request, online, epoch -> request?.takeIf { online && it.epoch == epoch } }
                .distinctUntilChanged().collectLatest { request ->
                    field.value = null
                    if (request == null) return@collectLatest
                    val snapshot = try {
                        fieldReader.read(request.context, request.tripId)
                    } catch (cancelled: CancellationException) {
                        throw cancelled
                    } catch (_: Exception) {
                        null
                    } ?: return@collectLatest
                    if (snapshot.tripId == request.tripId &&
                        (snapshot.plan?.ownerKind != RoutePlanOwnerKind.MISSION ||
                            snapshot.plan?.ownerId == request.missionId) &&
                        isCurrent(request.epoch, request.generation) && state.value.openTripId == request.tripId &&
                        state.value.context == request.context && connected.value) {
                        field.value = FieldView(request.context, request.epoch, request.generation, snapshot)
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
    fun finish(tripId: String, final: TripCapture, renderedEpoch: Long, generation: Long) =
        action(renderedEpoch, generation) {
            flow.finish(tripId, final, renderedEpoch, generation)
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
            if (state.value.context?.dataMode != com.anpfuel.domain.enterprise.EnterpriseDataMode.SYNTHETIC) return@action
            // EMP-GPS-010 (B-BR-EMP-547): with a connection the policy in force is read first, in the same gesture.
            flow.startTracking(tripId, device, renderedEpoch, generation, connected.value)
            val current = state.value
            val session = current.tracking?.session(tripId)
            val context = current.context
            if (!closed && context != null && session != null && session.state == TrackingSessionState.RECORDING && !session.refused) {
                tracking.launch(context.partition, session.sessionId, context.organizationName)
            }
        }
    /** "Parar rastreamento" on the trip screen: the interruption is written first, then the listener is released. */
    fun stopTracking(tripId: String, renderedEpoch: Long, generation: Long) =
        action(renderedEpoch, generation) {
            val session = state.value.tracking?.session(tripId)?.sessionId
            flow.stopTracking(tripId, renderedEpoch, generation)
            session?.let(tracking::release)
        }
    /** Online only: the policy in force for this member (B-BR-EMP-495). */
    fun refreshTrackingPolicy(renderedEpoch: Long, generation: Long) =
        action(renderedEpoch, generation, online = true) { flow.refreshTrackingPolicy(renderedEpoch, generation) }
    fun openTrip(tripId: String?, renderedEpoch: Long, generation: Long) {
        if (isCurrent(renderedEpoch, generation)) flow.openTrip(tripId, renderedEpoch, generation)
    }
    fun finishWarnings(tripId: String, final: TripCapture): List<ReadingFlag> = if (closed) emptyList() else flow.finishWarnings(tripId, final)
    fun withdraw() { if (!closed) flow.withdraw() }
    fun invalidateIfStale() { if (!closed) flow.invalidateIfStale() }

    override fun onCleared() {
        closed = true
        flow.close()
        super.onCleared()
    }
}
