package com.anpfuel.app.ui.enterprise.trip

import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.heightIn
import com.anpfuel.app.ui.designsystem.Button
import androidx.compose.material3.MaterialTheme
import com.anpfuel.app.ui.designsystem.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.heading
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.application.enterprise.route.TripNavigationSessionState
import com.anpfuel.domain.enterprise.route.DrivingModePolicy
import com.anpfuel.domain.enterprise.route.GuidanceDegradedState
import com.anpfuel.domain.enterprise.route.RouteWaypoint
import com.anpfuel.domain.enterprise.route.RouteHandover
import com.anpfuel.domain.enterprise.route.TruckCargo
import com.anpfuel.app.ui.enterprise.fleet.formatted

/**
 * EMP-ROUTE-006..009: trip-aware operational route card inside the open
 * enterprise trip without exposing coordinates in accessibility logs or touching
 * personal/tutorial navigation files.
 */
@Composable
internal fun TripRouteCard(
    state: TripNavigationSessionState,
    speedCmPerSecond: Int?,
    onConfirmArrival: (() -> Unit)? = null,
    onApplyPendingRevision: (() -> Unit)? = null,
    modifier: Modifier = Modifier,
    onNavigateStop: ((RouteWaypoint) -> Unit)? = null,
    handover: RouteHandover? = null,
    canReview: Boolean = true,
    offline: Boolean = false,
    onSkip: (() -> Unit)? = null,
    busy: Boolean = false,
) {
    val isDriving = DrivingModePolicy.isDriving(speedCmPerSecond)
    TripCard(modifier.testTag("enterprise-trip-route-card")) {
        Text(
            text = stringResource(R.string.enterprise_route_card_title),
            style = MaterialTheme.typography.titleMedium,
            modifier = Modifier.semantics { heading() },
        )
        val total = state.activePlan.waypoints.size.coerceAtLeast(1)
        val stopOrdinal = (state.currentWaypointIndex + 1).coerceIn(1, total)
        Text(
            text = stringResource(R.string.enterprise_route_waypoints_summary, stopOrdinal, total),
            modifier = Modifier.testTag("enterprise-trip-route-progress"),
        )

        if (offline) Notice(stringResource(R.string.enterprise_work_route_offline))
        if (!canReview && !isDriving) Notice(stringResource(R.string.enterprise_work_speed_missing))
        handover?.next?.let { stop ->
            stop.delivery?.let { delivery ->
                Text(stringResource(R.string.enterprise_work_delivery, delivery.reference, formatted(delivery.start), formatted(delivery.end)))
            }
            if (onConfirmArrival != null) {
                Text(stringResource(R.string.enterprise_work_manual), style = MaterialTheme.typography.bodySmall)
                Button(onClick = onConfirmArrival, enabled = !busy, modifier = Modifier.fillMaxWidth().heightIn(min = 64.dp)
                    .testTag("enterprise-stop-arrive-${stop.sequence}")) {
                    Text(stringResource(R.string.enterprise_work_arrive, stop.sequence, stop.label))
                }
                if (onSkip != null && canReview && !isDriving) OutlinedButton(onClick = onSkip, enabled = !busy,
                    modifier = Modifier.fillMaxWidth().heightIn(min = 56.dp).testTag("enterprise-stop-skip-${stop.sequence}")) {
                    Text(stringResource(R.string.enterprise_work_skip, stop.sequence))
                }
            }
        }

        if (state.heavyVehicleWarning.required || state.activePlan.waypoints.first().truck != null) {
            Notice(
                message = stringResource(R.string.enterprise_route_heavy_vehicle_warning),
                modifier = Modifier.testTag("enterprise-trip-route-heavy-warning"),
            )
        }

        if (isDriving) {
            Notice(
                message = stringResource(R.string.enterprise_route_driving_locked),
                modifier = Modifier.testTag("enterprise-trip-route-driving-lock"),
            )
        }

        if (state.recalculationCount > 0) {
            Text(
                text = stringResource(R.string.enterprise_route_recalculations, state.recalculationCount),
                style = MaterialTheme.typography.bodySmall,
                modifier = Modifier.testTag("enterprise-trip-route-recalc-count"),
            )
        }

        state.textStopPrompt?.let { prompt ->
            Notice(
                message = stringResource(R.string.enterprise_route_text_stop_prompt, prompt.label),
                modifier = Modifier.testTag("enterprise-trip-route-text-stop"),
            )
        }

        state.degradedState?.let { degraded ->
            val msgRes = when (degraded) {
                GuidanceDegradedState.MAP_REGION_MISSING -> R.string.enterprise_route_degraded_map_missing
                GuidanceDegradedState.ROUTE_NOT_FOUND -> R.string.enterprise_route_degraded_no_route
                GuidanceDegradedState.NO_USABLE_FIX -> R.string.enterprise_route_degraded_no_fix
                GuidanceDegradedState.VOICE_UNAVAILABLE_VISUAL_ONLY -> R.string.enterprise_route_degraded_voice_unavailable
            }
            Notice(
                message = stringResource(msgRes),
                modifier = Modifier.testTag("enterprise-trip-route-degraded"),
            )
        }

        state.arrivalProposal?.takeIf { onConfirmArrival != null }?.let { proposal ->
            Notice(
                message = stringResource(R.string.enterprise_route_arrival_prompt, proposal.waypointLabel),
                modifier = Modifier.testTag("enterprise-trip-route-arrival-prompt"),
            )
            Button(
                onClick = { onConfirmArrival?.invoke() },
                modifier = Modifier
                    .fillMaxWidth()
                    .heightIn(min = 56.dp)
                    .testTag("enterprise-trip-route-arrival-confirm"),
            ) {
                Text(stringResource(R.string.enterprise_route_arrival_confirm))
            }
        }

        if (!isDriving && canReview && state.pendingPlanRevision == null && handover?.awaitingConfirmation != null &&
            onApplyPendingRevision != null) {
            OutlinedButton(onClick = onApplyPendingRevision, enabled = !busy,
                modifier = Modifier.fillMaxWidth().heightIn(min = 56.dp).testTag("enterprise-trip-route-confirm-current")) {
                Text(stringResource(R.string.enterprise_work_route_ack, state.activePlan.revision))
            }
        }

        state.pendingPlanRevision?.let { pending ->
            Notice(
                message = stringResource(R.string.enterprise_route_pending_revision, pending.revision),
                modifier = Modifier.testTag("enterprise-trip-route-pending-revision"),
            )
            if (!isDriving && canReview && onApplyPendingRevision != null) {
                handover?.changedPositions?.forEach { position ->
                    val old = handover.active.waypoints.getOrNull(position - 1)
                    val new = pending.waypoints.getOrNull(position - 1)
                    Text(stringResource(R.string.enterprise_work_route_diff, position, old?.label ?: "—", new?.label ?: "—"))
                    if (old?.label == new?.label) Text(stringResource(R.string.enterprise_work_route_detail))
                    new?.note?.let { Text(it) }
                    if (old?.delivery != new?.delivery || old?.restriction != new?.restriction || old?.truck != new?.truck) {
                        old?.let { WaypointDetails(it) }
                        new?.let { WaypointDetails(it) }
                    }
                }
                if (state.activePlan.options != pending.options || state.activePlan.heavyAssetNotice != pending.heavyAssetNotice ||
                    state.activePlan.plannedDistanceMetres != pending.plannedDistanceMetres)
                    Text(stringResource(R.string.enterprise_work_route_options))
                OutlinedButton(
                    onClick = onApplyPendingRevision,
                    enabled = !busy,
                    modifier = Modifier
                        .fillMaxWidth()
                        .heightIn(min = 48.dp)
                        .testTag("enterprise-trip-route-apply-revision"),
                ) {
                    Text(stringResource(R.string.enterprise_route_apply_revision))
                }
            }
        }

        if (!isDriving && canReview) {
            WaypointDetails(state.activePlan.waypoints.first())
            state.activePlan.waypoints.drop(1).forEach { waypoint ->
                WaypointDetails(waypoint)
                if (waypoint.resolvable && onNavigateStop != null) {
                    OutlinedButton(
                        onClick = { onNavigateStop(waypoint) },
                        modifier = Modifier.fillMaxWidth().heightIn(min = 48.dp)
                            .testTag("enterprise-route-stop-${waypoint.sequence}"),
                    ) {
                        Text(waypoint.label)
                    }
                } else {
                    Text(if (waypoint.resolvable) waypoint.label else stringResource(R.string.enterprise_route_text_stop_prompt, waypoint.label))
                }
            }
        }

        Text(
            text = stringResource(R.string.enterprise_route_attribution),
            style = MaterialTheme.typography.bodySmall,
            modifier = Modifier.testTag("enterprise-trip-route-attribution"),
        )
    }
}

@Composable
private fun WaypointDetails(waypoint: RouteWaypoint) {
    waypoint.truck?.let { vehicle ->
        val cargo = stringResource(when (vehicle.cargo) {
            TruckCargo.GENERAL -> R.string.enterprise_work_cargo
            TruckCargo.HAZARDOUS -> R.string.enterprise_work_hazard
            TruckCargo.OVERSIZE -> R.string.enterprise_work_oversize
        })
        Text("$cargo · ${vehicle.heightMm} mm · ${vehicle.grossKg} kg")
        Notice(stringResource(R.string.enterprise_work_cargo_check))
    }
    waypoint.delivery?.let { delivery ->
        Text(stringResource(R.string.enterprise_work_delivery, delivery.reference, formatted(delivery.start), formatted(delivery.end)),
            style = MaterialTheme.typography.titleSmall)
        Text(stringResource(R.string.enterprise_work_duration, delivery.travelMinutes, delivery.serviceMinutes))
    }
    waypoint.restriction?.let { limit ->
        Text(stringResource(R.string.enterprise_work_limits, limit.source, limit.verifiedDay))
        val constraints = listOfNotNull(limit.maxHeightMm?.let { "$it mm" }, limit.maxWeightKg?.let { "$it kg" })
        if (constraints.isNotEmpty()) Text(constraints.joinToString(" · "))
        if (limit.cargoAllowed != true) Notice(stringResource(R.string.enterprise_work_cargo_check))
    }
}
