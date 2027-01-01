package com.anpfuel.application.enterprise.route

import com.anpfuel.application.enterprise.EnterpriseContextSummary
import com.anpfuel.application.enterprise.EnterpriseSessionFence
import com.anpfuel.application.enterprise.queue.EnterpriseQueueAccountLease
import com.anpfuel.application.enterprise.queue.EnterpriseQueueSource
import com.anpfuel.application.enterprise.tracking.FieldGpsLease
import com.anpfuel.application.enterprise.trip.EnterpriseTripService
import com.anpfuel.application.enterprise.trip.TripFieldReader
import com.anpfuel.domain.enterprise.EnterpriseDataMode
import com.anpfuel.domain.enterprise.route.EnterpriseRoutePlan
import com.anpfuel.domain.enterprise.route.RoutePlanOwnerKind
import com.anpfuel.domain.enterprise.route.RouteHandover
import com.anpfuel.domain.enterprise.route.TripGuideJournal
import com.anpfuel.domain.enterprise.route.routeDeclarations
import com.anpfuel.domain.enterprise.sync.EnterpriseSyncStatus
import com.anpfuel.domain.enterprise.trip.TripLocalState
import com.anpfuel.domain.enterprise.trip.TripLogbookType
import com.anpfuel.domain.enterprise.trip.TripOperationFact
import java.time.Instant
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock

/** A stop issued from a confirmed field reference. Durable events use the existing protected queue. */
class GuidedTripStop(
    private val selected: EnterpriseContextSummary,
    private val tripId: String,
    private val plan: EnterpriseRoutePlan,
    private val sequence: Int,
    private val epoch: Long,
    private val fence: EnterpriseSessionFence,
    private val source: EnterpriseQueueSource,
    private val service: EnterpriseTripService,
    private val reader: TripFieldReader,
    private val lease: FieldGpsLease?,
    private val enabled: () -> Boolean,
) {
    private val gate = Mutex()
    private val background = fence.backgroundEpoch
    @Volatile private var retired = false
    @Volatile private var enrollmentId: String? = null

    private fun ownsSession(): Boolean =
        !retired && enabled() && fence.epoch == epoch && fence.backgroundEpoch == background &&
            selected.dataMode == EnterpriseDataMode.SYNTHETIC && selected.offersNewWork &&
            selected.employeeId != null

    private fun granted() = ownsSession() && (lease == null || lease.remaining() > 0)

    fun current() = enrollmentId != null && granted()

    fun retire() { retired = true }

    fun belongsTo(context: EnterpriseContextSummary, id: String) =
        selected.partition == context.partition && tripId == id && selected.membershipId == context.membershipId

    private suspend fun read(): EnterpriseQueueAccountLease? {
        if (!ownsSession()) return null
        if (lease != null && lease.remaining() < 30_000 && !lease.renew()) return null
        val account = source.account()
        if (account.epoch != epoch || account.background != background) return null
        val attempt = source.attempt(account, selected.partition)
        attempt.assertCurrent()
        val enrollment = attempt.enrollment
        if (attempt.account !== account || attempt.partition != selected.partition ||
            enrollment.target.membershipId != selected.membershipId ||
            (enrollmentId != null && enrollmentId != enrollment.enrollmentId)) return null
        val trip = service.trips(account, selected.partition).singleOrNull { it.trip.tripId == tripId } ?: return null
        val start = trip.start.fact as? TripOperationFact.Start ?: return null
        if (trip.trip.state != TripLocalState.IN_PROGRESS || trip.start.sync != EnterpriseSyncStatus.ACCEPTED ||
            start.driverEmployeeId != selected.employeeId || start.tripId != tripId) return null
        val held = reader.held(selected, tripId, trip.missionId) ?: return null
        if (held != plan || (if (held.ownerKind == RoutePlanOwnerKind.MISSION) held.ownerId != start.missionId
                else held.ownerId != tripId)) return null
        val route = RouteHandover.resolve(held, held, trip.routeDeclarations(), trip.start)
        if (route.next?.sequence != sequence || route.next?.point == null) return null
        attempt.assertCurrent()
        if (!granted()) return null
        enrollmentId = enrollment.enrollmentId
        return account
    }

    private suspend fun use(action: suspend (EnterpriseQueueAccountLease) -> Unit): Boolean = gate.withLock {
        try {
            val account = read() ?: run { retire(); return@withLock false }
            action(account)
            true
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (_: Exception) {
            retire()
            false
        }
    }

    suspend fun verify(): Boolean = use { }

    /** This is the only path to an arrival write. A native arrival only reveals the proposal. */
    suspend fun confirmArrival(): Boolean = use { account ->
        service.log(account, selected.partition, tripId, TripLogbookType.ARRIVAL, RouteHandover.mark(plan, sequence, false))
        retire()
    }

    suspend fun quickStop(): Boolean = use { account ->
        service.log(account, selected.partition, tripId, TripLogbookType.STOP, TripGuideJournal.quickStop)
    }

    suspend fun recalculated(at: Instant, metres: Long, seconds: Int): Boolean = use { account ->
        val estimate = TripGuideJournal.recalculation(plan.id, plan.revision, sequence, at, metres, seconds)
        service.log(account, selected.partition, tripId, TripLogbookType.NOTE, estimate)
    }

    override fun toString() = "GuidedTripStop(redacted)"
}
