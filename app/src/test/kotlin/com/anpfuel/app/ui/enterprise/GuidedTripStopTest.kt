package com.anpfuel.app.ui.enterprise

import com.anpfuel.application.enterprise.EnterpriseContextSummary
import com.anpfuel.application.enterprise.EnterpriseSessionFence
import com.anpfuel.application.enterprise.queue.EnterpriseQueueAccountLease
import com.anpfuel.application.enterprise.queue.EnterpriseQueueAttempt
import com.anpfuel.application.enterprise.queue.EnterpriseQueueSource
import com.anpfuel.application.enterprise.route.GuidedTripStop
import com.anpfuel.application.enterprise.tracking.FieldGpsLease
import com.anpfuel.application.enterprise.trip.EnterpriseTripService
import com.anpfuel.application.enterprise.trip.TripFieldReader
import com.anpfuel.domain.enterprise.EnterpriseDataMode
import com.anpfuel.domain.enterprise.EnterprisePartition
import com.anpfuel.domain.enterprise.TimeDeclaration
import com.anpfuel.domain.enterprise.route.EnterpriseRoutePlan
import com.anpfuel.domain.enterprise.route.GeoPointE7
import com.anpfuel.domain.enterprise.route.RouteAvoidOptions
import com.anpfuel.domain.enterprise.route.RoutePlanOwnerKind
import com.anpfuel.domain.enterprise.route.RouteWaypoint
import com.anpfuel.domain.enterprise.route.RouteWaypointSource
import com.anpfuel.domain.enterprise.route.TripGuideJournal
import com.anpfuel.domain.enterprise.sync.EnterpriseSyncStatus
import com.anpfuel.domain.enterprise.trip.LocalTrip
import com.anpfuel.domain.enterprise.trip.TripAssetLabel
import com.anpfuel.domain.enterprise.trip.TripEvidence
import com.anpfuel.domain.enterprise.trip.TripLocalState
import com.anpfuel.domain.enterprise.trip.TripLogbookType
import com.anpfuel.domain.enterprise.trip.TripOperationFact
import com.anpfuel.domain.enterprise.trip.TripRecordView
import com.anpfuel.domain.enterprise.trip.TripReviewLine
import com.anpfuel.domain.enterprise.trip.TripView
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.every
import io.mockk.mockk
import java.time.Instant
import kotlinx.coroutines.async
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class GuidedTripStopTest {
    private fun id(last: Int) = "00000000-0000-4000-8000-" + last.toString().padStart(12, '0')
    private val trip = id(1)
    private val partition = EnterprisePartition.of(id(2), "https://example.invalid", id(3))
    private val selected = EnterpriseContextSummary(partition, id(4), "Synthetic", id(5))
    private val fence = EnterpriseSessionFence()
    private val account = mockk<EnterpriseQueueAccountLease>(relaxed = true)
    private val attempt = mockk<EnterpriseQueueAttempt>(relaxed = true)
    private val source = mockk<EnterpriseQueueSource>()
    private val service = mockk<EnterpriseTripService>()
    private val reader = mockk<TripFieldReader>()
    private val now = Instant.parse("2026-11-01T00:00:00Z")
    private val plan = EnterpriseRoutePlan.create(
        id = id(6), revision = 2, ownerKind = RoutePlanOwnerKind.TRIP, ownerId = trip,
        waypoints = listOf(
            RouteWaypoint(1, "Start", RouteWaypointSource.COORDINATES, point = GeoPointE7(0, 0)),
            RouteWaypoint(2, "End", RouteWaypointSource.COORDINATES, point = GeoPointE7(100000, 100000)),
        ),
        options = RouteAvoidOptions(avoidToll = true), updatedAt = now,
    )
    private val departure = TripOperationFact.Start(
        id(7), TimeDeclaration(now, "UTC", 0), emptyList(), trip, id(8), id(5), TripEvidence.Absent("Fixture"), null,
    )
    private val view = TripView(
        LocalTrip(trip, departure.assetId, TripAssetLabel("Van", "F1", ""), false, departure.operationId, now),
        TripRecordView(departure, EnterpriseSyncStatus.ACCEPTED, null, now),
        emptyList(), null, null, TripReviewLine.NOT_READY, false,
    )

    init {
        every { account.epoch } returns 0L
        every { account.background } returns 0L
        every { attempt.account } returns account
        every { attempt.partition } returns partition
        every { attempt.enrollment.target.membershipId } returns selected.membershipId
        every { attempt.enrollment.enrollmentId } returns id(9)
        coEvery { source.account() } returns account
        coEvery { source.attempt(account, partition) } returns attempt
        coEvery { service.trips(account, partition) } returns listOf(view)
        coEvery { reader.held(selected, trip, null) } returns plan
        coEvery { service.log(account, partition, trip, any(), any()) } returns id(10)
    }

    private fun guide(
        context: EnterpriseContextSummary = selected,
        lease: FieldGpsLease? = null,
        enabled: Boolean = true,
    ) = GuidedTripStop(context, trip, plan, 2, 0L, fence, source, service, reader, lease) { enabled }

    @Test fun guidanceNeverLogsAnArrivalUntilTheDriverConfirmsAndDoubleTapsAreSerialized() = runTest {
        val leg = guide()
        assertFalse(leg.current())
        assertTrue(leg.verify())
        assertTrue(leg.current())
        coVerify(exactly = 0) { service.log(any(), any(), any(), any(), any()) }
        assertTrue(leg.quickStop())
        assertTrue(leg.recalculated(now, 1050, 90))
        val one = async { leg.confirmArrival() }
        val two = async { leg.confirmArrival() }
        assertEquals(1, listOf(one.await(), two.await()).count { it })
        coVerify(exactly = 1) { service.log(account, partition, trip, TripLogbookType.STOP, TripGuideJournal.quickStop) }
        coVerify(exactly = 1) {
            service.log(account, partition, trip, TripLogbookType.NOTE, TripGuideJournal.recalculation(plan.id, 2, 2, now, 1050, 90))
        }
        coVerify(exactly = 1) { service.log(account, partition, trip, TripLogbookType.ARRIVAL, "ROUTE/" + plan.id + "/2/ARRIVAL/2/MANUAL") }
        assertFalse(leg.current())
    }

    @Test fun theDisabledFeaturePilotAndExpiredGrantCannotOpenEvenTheProtectedBook() = runTest {
        assertFalse(guide(enabled = false).verify())
        assertFalse(guide(selected.copy(dataMode = EnterpriseDataMode.PILOT)).verify())
        val expired = mockk<FieldGpsLease>()
        every { expired.remaining() } returns 0L
        coEvery { expired.renew() } returns false
        assertFalse(guide(lease = expired).verify())
        coVerify(exactly = 0) { source.account() }
    }

    @Test fun replacedEnrollmentPausedTripForeignDriverOrLostPlanCannotCreateAnEvent() = runTest {
        val leg = guide()
        assertTrue(leg.verify())
        every { attempt.enrollment.enrollmentId } returns id(99)
        assertFalse(leg.confirmArrival())
        assertFalse(guide(selected.copy(employeeId = id(12))).verify())
        coEvery { reader.held(selected, trip, null) } returns null
        assertFalse(guide().quickStop())
        coEvery { reader.held(selected, trip, null) } returns plan
        val paused = mockk<TripView>()
        every { paused.trip.tripId } returns trip
        every { paused.trip.state } returns TripLocalState.PAUSED
        every { paused.start } returns view.start
        coEvery { service.trips(account, partition) } returns listOf(paused)
        assertFalse(guide().recalculated(now, 1200, 70))
        coVerify(exactly = 0) { service.log(any(), any(), any(), any(), any()) }
    }

    @Test fun aLockedOrFailingOwnerDoesNotResumeWithoutAnotherTap() = runTest {
        val leg = guide()
        assertTrue(leg.verify())
        coEvery { service.log(account, partition, trip, any(), any()) } throws IllegalStateException()
        assertFalse(leg.quickStop())
        assertFalse(leg.verify())
        val current = guide()
        assertTrue(current.verify())
        fence.lock()
        assertFalse(current.current())
        assertFalse(current.quickStop())
        coVerify(exactly = 1) { service.log(any(), any(), any(), any(), any()) }
    }
}
