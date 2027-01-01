package com.anpfuel.app.ui.map

import com.anpfuel.application.usecase.map.PrivateGuidancePermit
import com.anpfuel.domain.routing.NativeRouteRequest
import com.anpfuel.domain.routing.NavigationProgress
import com.anpfuel.domain.routing.RoutePoint
import java.time.Instant
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNotNull
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Test

class PrivateRouteLegTest {
    private class Grant : PrivateGuidancePermit {
        var valid = true
        var arrivals = 0
        val estimates = mutableListOf<Triple<Instant, Long, Int>>()
        override fun current() = valid
        override suspend fun verify() = valid
        override suspend fun confirmArrival(): Boolean { arrivals++; return true }
        override suspend fun quickStop() = true
        override suspend fun recalculated(at: Instant, metres: Long, seconds: Int): Boolean {
            estimates += Triple(at, metres, seconds)
            return true
        }
    }

    private val stop = RoutePoint(-11.0, -47.0, "Synthetic stop")
    private val request = NativeRouteRequest(listOf(RoutePoint(-10.0, -47.0, "Start"), stop))
    private val grant = Grant()
    private val leg = PrivateRouteLeg(grant, stop, emptySet())

    @Test fun mapReceivesOnlyTheChosenStopsActionsAndNeverPersistsTheGrant() = runTest {
        val target = MapRouteTarget.guidedStop(stop, emptySet(), grant::current, grant::verify,
            grant::confirmArrival, grant::quickStop, grant::recalculated)
        val active = checkNotNull(target.leg)
        assertEquals("TripStop(redacted)", target.toString())
        assertEquals(true, target.isPrivate)
        val scope = object : androidx.compose.runtime.saveable.SaverScope {
            override fun canBeSaved(value: Any) = true
        }
        with(pendingStationSaver) { assertNull(scope.save(target)) }
        assertEquals(true, active.matches(request))
        assertEquals(false, active.matches(request.copy(points = request.points.reversed())))
        assertEquals(true, active.permit.verify())
        assertEquals(true, active.permit.quickStop())
        assertEquals(0, grant.arrivals)
        val now = Instant.parse("2026-11-15T12:00:00Z")
        active.permit.recalculated(now, 55, 8)
        assertEquals(listOf(Triple(now, 55L, 8)), grant.estimates)
        active.permit.confirmArrival()
        assertEquals(1, grant.arrivals)
        grant.valid = false
        assertEquals(false, active.permit.current())
        assertEquals(false, active.permit.verify())
    }

    @Test fun privateHandoffIsSingleUseOwnerScopedTimeBoundAndDestinationBound() {
        var now = 100L
        val passes = PendingDirections { now }
        val wrongOwner = passes.issue("one", request, leg)
        assertNull(passes.consume(wrongOwner, "other"))
        val expired = passes.issue("one", request, leg)
        now += 15_001L
        assertNull(passes.consume(expired, "one"))
        val consumed = passes.issue("one", request, leg)
        assertNotNull(passes.consume(consumed, "one"))
        assertNull(passes.consume(consumed, "one"))
        assertThrows(IllegalArgumentException::class.java) {
            passes.issue("one", request.copy(points = request.points.reversed()), leg)
        }
        val revoked = passes.issue("one", request, leg)
        grant.valid = false
        assertNull(passes.consume(revoked, "one"))
        assertThrows(IllegalArgumentException::class.java) { passes.issue("one", request, leg) }
    }

    @Test fun onlyACompletedRecalculationOnTheRightLegIsRecordedAndArrivalIsNeverAutomatic() = runTest {
        val start = Instant.parse("2026-11-15T12:00:00Z")
        val progress = NavigationProgress(450.0, 55, 50.0, 0.5, "", "", "OnRoute", emptyList())
        val state = GuidanceUiState(active = true, routeRevision = 4, privateLegId = leg.id, progress = progress)
        leg.observe(state, start)
        leg.observe(state.copy(recalculating = true), start)
        leg.observe(state.copy(rerouteFailed = true), start)
        leg.observe(state, start.plusSeconds(1))
        assertEquals(0, grant.estimates.size)
        leg.observe(state.copy(privateLegId = "other", routeRevision = 5), start)
        leg.observe(state.copy(routeRevision = 5, recalculating = true), start)
        leg.observe(state.copy(routeRevision = 5, gpsLost = true), start)
        assertEquals(0, grant.estimates.size)
        leg.observe(state.copy(routeRevision = 5), start.plusSeconds(3))
        leg.observe(state.copy(routeRevision = 5), start.plusSeconds(4))
        assertEquals(listOf(Triple(start.plusSeconds(3), 450L, 55)), grant.estimates)
        leg.observe(state.copy(active = false, arrived = true), start.plusSeconds(8))
        assertEquals(0, grant.arrivals)
    }
}
