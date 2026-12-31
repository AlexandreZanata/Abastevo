package com.anpfuel.domain.enterprise.route

import com.anpfuel.domain.enterprise.TimeDeclaration
import com.anpfuel.domain.enterprise.sync.EnterpriseSyncStatus
import com.anpfuel.domain.enterprise.trip.TripEvidence
import com.anpfuel.domain.enterprise.trip.TripOperationFact
import com.anpfuel.domain.enterprise.trip.TripRecordView
import java.time.Instant
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

class RouteHandoverTest {
    private fun plan(rev: Long, via: String = "Depot") = EnterpriseRoutePlan.create(
        id = "11111111-1111-4111-8111-111111111111", revision = rev, ownerKind = RoutePlanOwnerKind.TRIP,
        ownerId = "22222222-2222-4222-8222-222222222222", updatedAt = Instant.EPOCH,
        waypoints = listOf("Start", via, "Depot").mapIndexed { n, label ->
            RouteWaypoint(n + 1, label, RouteWaypointSource.TEXT_ONLY)
        },
    )

    @Test
    fun `a previous acknowledgement cannot cover a newer dispatch or a different plan`() {
        val old = plan(1)
        val revised = plan(2, "Yard")
        val pending = RouteHandover.resolve(old, revised, setOf(RouteHandover.ack(old)))
        assertSame(old, pending.active)
        assertEquals(listOf(2), pending.changedPositions)
        assertSame(revised, pending.pending)
        assertSame(revised, RouteHandover.resolve(old, revised, setOf(RouteHandover.ack(revised))).active)
        assertSame(revised, RouteHandover.resolve(revised, old, emptySet()).active)
        assertNull(RouteHandover.resolve(revised, old, emptySet()).pending)
    }

    @Test
    fun `same-address stops remain independent across skip arrival and reconnection`() {
        val active = plan(1)
        val journal = setOf(RouteHandover.mark(active, 2, skipped = true), RouteHandover.mark(plan(2), 3, skipped = false))
        val route = RouteHandover.resolve(active, active, journal)
        assertEquals(setOf(2), route.skipped)
        assertTrue(route.arrived.isEmpty())
        assertEquals(3, route.next?.sequence)
        assertNull(RouteHandover.resolve(active, active, journal + RouteHandover.mark(active, 3, false)).next)
        assertThrows(IllegalArgumentException::class.java) { RouteHandover.mark(active, 1, false) }
    }

    @Test
    fun `unknown speed during guidance cannot silently authorize a revision`() {
        assertFalse(DrivingModePolicy.canReview(true, null))
        assertFalse(DrivingModePolicy.canReview(true, 151))
        assertTrue(DrivingModePolicy.canReview(true, 0))
        assertTrue(DrivingModePolicy.canReview(false, null))
    }

    @Test fun `the first trip plan waits for acknowledgment of a revision replacing its own assigned mission`() {
        val replacement = plan(1, "Gate 2")
        val missionId = "33333333-3333-4333-8333-333333333333"
        val mission = EnterpriseRoutePlan.create("44444444-4444-4444-8444-444444444444", 11,
            RoutePlanOwnerKind.MISSION, missionId, plan(11, "Gate 1").waypoints, updatedAt = Instant.EPOCH)
        fun start(trip: String = replacement.ownerId, assigned: String? = missionId, accepted: Boolean = true) = TripRecordView(
            TripOperationFact.Start(replacement.id, TimeDeclaration(Instant.EPOCH, "UTC", 0), emptyList(),
                trip, mission.id, replacement.id, TripEvidence.Absent("Synthetic"), null, missionId = assigned),
            if (accepted) EnterpriseSyncStatus.ACCEPTED else EnterpriseSyncStatus.SAVED_ON_DEVICE, null, Instant.EPOCH)
        val old = setOf(RouteHandover.ack(mission))
        val pending = RouteHandover.resolve(mission, replacement, old, start())
        assertSame(mission, pending.active)
        assertSame(replacement, pending.pending)
        assertEquals(listOf(2), pending.changedPositions)
        val approved = RouteHandover.resolve(mission, replacement, old + RouteHandover.ack(replacement), start())
        assertSame(replacement, approved.active)
        assertNull(approved.pending)
        // A delayed mission response may never roll the route back after the switch.
        val late = RouteHandover.resolve(replacement, mission, old, start())
        assertSame(replacement, late.active)
        assertNull(late.pending)
        // No association proof means the old company's data cannot enter the current trip.
        for (unrelated in listOf(null, start(assigned = null), start(assigned = replacement.id), start(trip = mission.id), start(accepted = false))) {
            val ignored = RouteHandover.resolve(mission, replacement, old, unrelated)
            assertSame(replacement, ignored.active)
            assertNull(ignored.pending)
        }
    }

    @Test fun `a newly opened plan and a rejected receipt both allow the current revision to be confirmed`() {
        for (revision in listOf(1L, 5L)) {
            val current = plan(revision)
            val prior = plan(2)
            assertSame(current, RouteHandover.resolve(null, current, emptySet()).awaitingConfirmation)
            assertSame(current, RouteHandover.resolve(current, current, setOf(RouteHandover.ack(prior))).awaitingConfirmation)
            assertNull(RouteHandover.resolve(current, current, setOf(RouteHandover.ack(current))).awaitingConfirmation)
            val newer = plan(revision + 1)
            assertSame(newer, RouteHandover.resolve(current, newer, emptySet()).awaitingConfirmation)
        }
    }

    @Test fun `late revisions with independent server ids cannot replace or request acceptance over newer dispatch`() {
        val newer = plan(7)
        val older = EnterpriseRoutePlan.create("77777777-7777-4777-8777-777777777777", 6, newer.ownerKind,
            newer.ownerId, plan(6, "Old dock").waypoints, updatedAt = Instant.EPOCH)
        val late = RouteHandover.resolve(newer, older, setOf(RouteHandover.ack(older)))
        assertSame(newer, late.active)
        assertNull(late.pending)
        assertSame(newer, late.awaitingConfirmation)
        val next = RouteHandover.resolve(older, newer, emptySet())
        assertSame(older, next.active)
        assertSame(newer, next.awaitingConfirmation)
    }

    @Test fun `two deliveries at one point have different windows and journal identities`() {
        val source = plan(3)
        val pin = GeoPointE7(150, 230)
        val origin = RouteWaypoint(1, "Origin", RouteWaypointSource.COORDINATES, point = GeoPointE7(500, 700),
            truck = TruckProfile(3500, 14000, TruckCargo.GENERAL))
        fun stop(n: Int, reference: String) = RouteWaypoint(n, "Dock", RouteWaypointSource.COORDINATES, point = pin,
            delivery = DeliveryWindow(reference, Instant.EPOCH, Instant.EPOCH.plusSeconds(7200), 10, 20),
            restriction = RouteRestriction("Source", java.time.LocalDate.of(2026, 12, 1), 5000, null, true))
        fun build(reference: String) = EnterpriseRoutePlan.create(source.id, 3, source.ownerKind, source.ownerId,
            listOf(origin, stop(2, "A"), stop(3, reference)), updatedAt = Instant.EPOCH)
        assertThrows(RouteDomainException::class.java) { build("A") }
        val active = build("B")
        val bytes = EnterpriseRouteBook.empty(source.id, source.ownerId).withPlan(active).canonicalBytes
        val restored = EnterpriseRouteBook.decode(bytes).plans.single()
        assertEquals(active.waypoints, restored.waypoints)
        val first = RouteHandover.mark(active, 2, false)
        assertEquals("B", RouteHandover.resolve(restored, active, setOf(first)).next?.delivery?.reference)
        assertNotEquals(first, RouteHandover.mark(active, 3, false))
    }
}
