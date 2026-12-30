package com.anpfuel.domain.enterprise.route

import com.anpfuel.domain.enterprise.sync.EnterpriseSyncStatus
import com.anpfuel.domain.enterprise.trip.TripLogbookType
import com.anpfuel.domain.enterprise.trip.TripOperationFact
import com.anpfuel.domain.enterprise.trip.TripRecordView
import com.anpfuel.domain.enterprise.trip.TripView

/** A declaration belongs to the signed trip, plan ID, revision and 1-based occurrence, never to an address. */
class RouteHandover private constructor(
    val active: EnterpriseRoutePlan,
    val pending: EnterpriseRoutePlan?,
    val arrived: Set<Int>,
    val skipped: Set<Int>,
    val awaitingConfirmation: EnterpriseRoutePlan?,
) {
    val next = active.waypoints.drop(1).firstOrNull { it.sequence !in arrived && it.sequence !in skipped }

    val changedPositions: List<Int> = pending?.let { other ->
        (1..maxOf(active.waypoints.size, other.waypoints.size)).filter {
            active.waypoints.getOrNull(it - 1) != other.waypoints.getOrNull(it - 1)
        }
    }.orEmpty()

    override fun toString() = "RouteHandover(redacted)"

    companion object {
        private fun prefix(plan: EnterpriseRoutePlan) = "ROUTE/${plan.id}/${plan.revision}/"
        fun ack(plan: EnterpriseRoutePlan) = prefix(plan) + "ACK"

        fun mark(plan: EnterpriseRoutePlan, sequence: Int, skipped: Boolean): String {
            require(sequence in 2..plan.waypoints.size)
            val kind = if (skipped) "SKIP" else "ARRIVAL"
            return prefix(plan) + "$kind/$sequence/MANUAL"
        }

        /** A trip-specific dispatch can replace its assigned mission only through an accepted start.
         * Revisions from different plans are independent. A late mission read cannot undo the switch. */
        fun resolve(held: EnterpriseRoutePlan?, incoming: EnterpriseRoutePlan, journal: Set<String>,
            start: TripRecordView? = null): RouteHandover {
            val proof = start?.takeIf { it.sync == EnterpriseSyncStatus.ACCEPTED }?.fact as? TripOperationFact.Start
            fun linked(mission: EnterpriseRoutePlan, trip: EnterpriseRoutePlan): Boolean =
                proof != null && mission.ownerKind == RoutePlanOwnerKind.MISSION && mission.ownerId == proof.missionId &&
                    trip.ownerKind == RoutePlanOwnerKind.TRIP && trip.ownerId == proof.tripId
            val previous = held?.takeIf {
                (it.ownerKind == incoming.ownerKind && it.ownerId == incoming.ownerId) ||
                    linked(it, incoming) || linked(incoming, it)
            }
            val active = when {
                previous == null -> incoming
                linked(incoming, previous) -> previous
                previous.ownerKind == incoming.ownerKind && previous.ownerId == incoming.ownerId &&
                    previous.revision >= incoming.revision -> previous
                ack(incoming) in journal -> incoming
                else -> previous
            }
            val pending = incoming.takeIf {
                linked(active, it) || (it.ownerKind == active.ownerKind && it.ownerId == active.ownerId &&
                    it.revision > active.revision)
            }
            val stops = active.waypoints.drop(1).map { it.sequence }
            return RouteHandover(active, pending,
                stops.filter { mark(active, it, false) in journal }.toSet(),
                stops.filter { mark(active, it, true) in journal }.toSet(),
                pending ?: active.takeUnless { ack(it) in journal })
        }
    }
}

fun TripView.routeDeclarations(): Set<String> = events.mapNotNull { row ->
    val entry = row.fact as? TripOperationFact.Event ?: return@mapNotNull null
    val text = entry.text ?: return@mapNotNull null
    if (entry.tripId != trip.tripId || row.sync == EnterpriseSyncStatus.REJECTED || !text.startsWith("ROUTE/")) null
    else when (entry.type) {
        TripLogbookType.NOTE -> text.takeIf { it.endsWith("/ACK") }
        TripLogbookType.ARRIVAL -> text.takeIf { "/ARRIVAL/" in it }
        TripLogbookType.STOP -> text.takeIf { "/SKIP/" in it }
        else -> null
    }
}.toSet()
