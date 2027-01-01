package com.anpfuel.app.ui.enterprise.trip

import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import com.anpfuel.app.ui.map.MapRouteTarget
import com.anpfuel.application.enterprise.route.TripNavigationSessionState
import com.anpfuel.application.enterprise.trip.TripFieldReference
import com.anpfuel.domain.enterprise.route.HeavyVehicleWarning
import com.anpfuel.domain.enterprise.route.RouteHandover
import com.anpfuel.domain.enterprise.route.routeDeclarations
import com.anpfuel.domain.enterprise.trip.TripView
import com.anpfuel.domain.enterprise.trip.TripLogbookType
import com.anpfuel.domain.enterprise.trip.TripLocalState
import com.anpfuel.domain.routing.RoadAvoidance
import com.anpfuel.domain.routing.RoutePoint
import java.time.Instant
import kotlinx.coroutines.delay

@Composable
internal fun TripFieldCards(
    reference: TripFieldReference,
    trip: TripView,
    speedCmPerSecond: Int?,
    canReview: Boolean,
    onLog: ((TripLogbookType, String) -> Unit)?,
    busy: Boolean = false,
    permit: (com.anpfuel.domain.enterprise.route.EnterpriseRoutePlan, Int) ->
        com.anpfuel.application.enterprise.route.GuidedTripStop? = { _, _ -> null },
    onNavigate: (MapRouteTarget) -> Unit,
) {
    reference.plan?.let { incoming ->
        val route = remember(reference, trip) { RouteHandover.resolve(reference.held, incoming, trip.routeDeclarations(), trip.start) }
        val plan = route.active
        val tripState = trip.trip.state
        val next = route.next
        val pending = route.pending
        val awaiting = route.awaitingConfirmation
        val avoid = remember(plan.options) {
            buildSet {
                if (plan.options.avoidToll) add(RoadAvoidance.TOLL)
                if (plan.options.avoidMotorway) add(RoadAvoidance.MOTORWAY)
                if (plan.options.avoidFerry) add(RoadAvoidance.FERRY)
                if (plan.options.avoidUnpaved) add(RoadAvoidance.UNPAVED)
            }
        }
        TripRouteCard(
            state = TripNavigationSessionState(
                tripId = reference.tripId,
                tripState = tripState,
                activePlan = plan,
                pendingPlanRevision = pending,
                currentWaypointIndex = (next?.sequence ?: plan.waypoints.size) - 1,
                completedStopSequences = route.arrived + route.skipped,
                heavyVehicleWarning = HeavyVehicleWarning(required = plan.heavyAssetNotice),
            ),
            speedCmPerSecond = speedCmPerSecond,
            handover = route,
            busy = busy,
            offline = reference.offline,
            canReview = canReview,
            onApplyPendingRevision = if (awaiting != null && onLog != null && canReview) ({
                onLog(TripLogbookType.NOTE, RouteHandover.ack(awaiting))
            }) else null,
            onConfirmArrival = if (next != null && onLog != null && tripState == TripLocalState.IN_PROGRESS) ({
                onLog(TripLogbookType.ARRIVAL, RouteHandover.mark(plan, next.sequence, false))
            }) else null,
            onSkip = if (next != null && onLog != null && canReview && tripState == TripLocalState.IN_PROGRESS) ({
                onLog(TripLogbookType.STOP, RouteHandover.mark(plan, next.sequence, true))
            }) else null,
            onNavigateStop = { stop ->
                stop.point?.let { point ->
                    val destination = RoutePoint(
                        point.latE7 / 10_000_000.0, point.lonE7 / 10_000_000.0, stop.label,
                        approximateEntrance = false,
                    )
                    val grant = if (stop.sequence == next?.sequence && tripState == TripLocalState.IN_PROGRESS)
                        permit(plan, stop.sequence)
                    else null
                    onNavigate(if (grant == null) MapRouteTarget.TripStop(destination, avoid)
                    else MapRouteTarget.guidedStop(destination, avoid, grant::current, grant::verify,
                        grant::confirmArrival, grant::quickStop, grant::recalculated))
                }
            },
        )
    }
    if (reference.offline || !canReview) return
    TripFieldManagementCard(reference.management, speedCmPerSecond = speedCmPerSecond)
    val voucher = reference.voucher
    var now by remember(voucher) { mutableLongStateOf(Instant.now().epochSecond) }
    LaunchedEffect(voucher) {
        val until = voucher?.validUntilEpochSeconds ?: return@LaunchedEffect
        while (now < until) {
            delay((until - now).coerceAtMost(60L) * 1_000L)
            now = Instant.now().epochSecond
        }
    }
    StationAgreementCard(voucher, now)
}
