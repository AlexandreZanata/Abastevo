package com.anpfuel.domain.enterprise.trip

import com.anpfuel.domain.enterprise.sync.EnterpriseSyncStatus
import java.text.Normalizer
import java.time.Duration
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter

enum class Window { NOW, NEXT, PAST }
enum class HistoryFilter { ALL, OPEN, FINISHED }
enum class JourneyTask { REFUSAL, REVIEW, CLOSE, SEND }

class MissionSlot internal constructor(val mission: MissionView, val window: Window, val conflicts: List<MissionView>,
    private val offersNewWork: Boolean) {
    /** The mission screen shows the answer buttons only while the company offers new work. */
    val needsReply: Boolean get() = offersNewWork && MissionAction.ACCEPT in mission.actions
}

class TripTask internal constructor(val view: TripView, val reason: JourneyTask)
class PriorReading internal constructor(val previous: TripView, val change: TripMeterUsage)
class TripBreakdown internal constructor(val elapsed: TripElapsed, val paused: Duration, val unpaused: Duration)

class StopReview internal constructor(val stops: List<TripObservedStop>, val afterEnd: Int, private val clockGap: Boolean) {
    fun duration(stop: TripObservedStop): Duration? {
        val arrival = stop.arrival ?: return null
        val departure = stop.departure ?: return null
        return if (clockGap || stop.issue != null) null else Duration.between(arrival.at, departure.at)
    }
}

class ClosingReview internal constructor(
    val absentReadings: List<ClosingItemKind>,
    val missing: List<ClosingItem>,
    val pending: List<ClosingItem>,
    val incomplete: Boolean,
)

/**
 * One open protected partition's local records. No cross-company cache, new decision, GPS inference or cost total.
 * Navigation uses the original records so every action is still checked by the authoritative detail screen.
 */
object Journey {
    private val windows = setOf(TripMissionState.ASSIGNED, TripMissionState.ACCEPTED, TripMissionState.IN_PROGRESS)
    private val day = DateTimeFormatter.ofPattern("dd/MM/uuuu")
    // A device-only check at the two-second tolerance exercised by the trip clock vectors.
    private const val CLOCK_TOLERANCE_MS = 2_000L

    /** The bounded own inbox is a snapshot. Half-open windows that only meet do not overlap. */
    fun agenda(missions: List<MissionView>, at: Instant, offersNewWork: Boolean): List<MissionSlot> {
        val slots = missions.filter { it.item != null && it.state in windows }.sortedBy { it.item!!.startsAt }
        return slots.map { row ->
            val item = checkNotNull(row.item)
            val period = when {
                item.endsAt <= at -> Window.PAST
                item.startsAt > at -> Window.NEXT
                else -> Window.NOW
            }
            val conflicts = slots.filter { other ->
                val next = checkNotNull(other.item)
                next.missionId != item.missionId && next.assigneeEmployeeId == item.assigneeEmployeeId &&
                    next.startsAt < item.endsAt && next.endsAt > item.startsAt
            }
            MissionSlot(row, period, conflicts, offersNewWork)
        }.sortedWith(compareBy<MissionSlot> { it.window }.thenBy {
            val item = checkNotNull(it.mission.item)
            if (it.window == Window.NOW) item.endsAt else item.startsAt
        })
    }

    private fun fold(raw: String): String = Normalizer.normalize(raw.lowercase(), Normalizer.Form.NFD).filter { it.isLetterOrDigit() }

    fun history(trips: List<TripView>, query: String, filter: HistoryFilter, zone: ZoneId): List<TripView> {
        val needle = fold(query)
        // A short number is a fleet number: its digits also occur in every date.
        // Only one written with separators, or whole, is part of a date.
        val written = query.trim().replace('-', '/').replace('.', '/')
        val whole = needle.length == 8 && needle.all(Char::isDigit)
        return trips.filter { view ->
            val trip = view.trip
            when (filter) {
                HistoryFilter.OPEN -> trip.open
                HistoryFilter.FINISHED -> trip.state == TripLocalState.FINISHED
                HistoryFilter.ALL -> true
            } && (query.isBlank() || needle.isNotEmpty() && run {
                val date = trip.startedAt.atZone(zone).toLocalDate()
                listOf(trip.label.name, trip.label.fleetNumber, trip.label.plate).any { needle in fold(it) } ||
                    listOf(date.toString().replace('-', '/'), day.format(date)).any { '/' in written && "/$written" in "/$it" || whole && needle == fold(it) }
            })
        }
    }

    /**
     * A single most urgent action per trip. A refusal that the driver hid asks for nothing more.
     * An accepted submission is not a company approval.
     */
    fun tasks(trips: List<TripView>): List<TripTask> = trips.mapNotNull { view ->
        val startRefused = view.trip.startRefused || view.start.sync == EnterpriseSyncStatus.REJECTED
        val finishRefused = view.finish?.sync == EnterpriseSyncStatus.REJECTED
        // The submission waits for its finish, so after a refused finish it is never delivered.
        val submission = view.submission.takeUnless { finishRefused && it?.sync in TripPresentation.UNSENT }
        val states = (listOfNotNull(view.start, view.finish, submission) + view.lifecycle + view.events)
            .filterNot { it.dismissed }.map { it.sync }
        val reason = when {
            startRefused && !view.start.dismissed || EnterpriseSyncStatus.REJECTED in states -> JourneyTask.REFUSAL
            EnterpriseSyncStatus.NEEDS_REVIEW in states -> JourneyTask.REVIEW
            // The other records of a refused start stay on this phone, so there is nothing to submit or send.
            startRefused -> null
            view.trip.state == TripLocalState.FINISHED && view.submission == null && !finishRefused -> JourneyTask.CLOSE
            states.any { it in TripPresentation.UNSENT } -> JourneyTask.SEND
            else -> null
        }
        reason?.let { TripTask(view, it) }
    }.sortedBy { it.reason }

    private fun compare(from: TripEvidence?, to: TripEvidence?): TripMeterUsage = when {
        from !is TripEvidence.Reading || to !is TripEvidence.Reading -> unknown(TripUsageReason.READING_ABSENT)
        from.segmentId != to.segmentId || from.meterId != to.meterId || from.value.kind != to.value.kind ->
            unknown(TripUsageReason.DIFFERENT_SEGMENT)
        from.value.units > to.value.units -> unknown(TripUsageReason.DECREASING)
        else -> TripMeterUsage(TripUsageStatus.MEASURED, null, from.value.kind, to.value.units - from.value.units)
    }

    private fun unknown(reason: TripUsageReason) = TripMeterUsage(TripUsageStatus.NOT_MEASURED, reason, null, null)

    fun usage(view: TripView): TripMeterUsage = when (view.trip.state) {
        TripLocalState.CANCELLED -> unknown(TripUsageReason.CANCELLED)
        TripLocalState.FINISHED -> compare((view.start.fact as? TripOperationFact.Start)?.evidence,
            (view.finish?.fact as? TripOperationFact.Finish)?.evidence)
        else -> unknown(TripUsageReason.NOT_FINISHED)
    }

    /** Compare only the last unambiguous earlier close in this device book, even if it has no reading. */
    fun continuity(view: TripView, trips: List<TripView>): PriorReading? {
        if (view.trip.startRefused) return null
        val candidates = trips.filter { candidate ->
            val trip = candidate.trip
            trip.tripId != view.trip.tripId && trip.assetId == view.trip.assetId && trip.state == TripLocalState.FINISHED &&
                trip.finishedAt?.let { it <= view.trip.startedAt } == true
        }
        val end = candidates.maxOfOrNull { checkNotNull(it.trip.finishedAt) } ?: return null
        val previous = candidates.singleOrNull { it.trip.finishedAt == end } ?: return null
        return PriorReading(previous, compare((previous.finish?.fact as? TripOperationFact.Finish)?.evidence,
            (view.start.fact as? TripOperationFact.Start)?.evidence))
    }

    /** Pauses are subtracted from declared elapsed time, never presented as hours worked or spent driving. */
    fun timing(view: TripView): TripBreakdown? {
        if (view.trip.state != TripLocalState.FINISHED) return null
        val begin = view.start.fact as? TripOperationFact.Start ?: return null
        val end = view.finish?.fact as? TripOperationFact.Finish ?: return null
        val start = begin.declared.occurredAt
        val finish = end.declared.occurredAt
        if (finish < start) return null
        val total = Duration.between(start, finish)
        val elapsed = checkedElapsed(total, begin.clock, end.clock, CLOCK_TOLERANCE_MS)
        if (elapsed.status == TripElapsedStatus.GAP) return null
        var paused = Duration.ZERO
        var cursor = start
        var onPause = false
        for (entry in view.lifecycle) {
            val command = entry.fact as? TripOperationFact.Lifecycle ?: return null
            val time = command.declared.occurredAt
            if (time < cursor || time > finish || command.command != (if (onPause) TripCommand.RESUME else TripCommand.PAUSE)) return null
            if (onPause) paused += Duration.between(cursor, time)
            cursor = time
            onPause = !onPause
        }
        if (onPause) paused += Duration.between(cursor, finish)
        return TripBreakdown(elapsed, paused, total - paused)
    }

    fun stops(view: TripView): StopReview? {
        val events = view.events.mapNotNull { row ->
            val event = row.fact as? TripOperationFact.Event ?: return null
            val mark = when (event.type) {
                TripLogbookType.ARRIVAL -> TripStopMark.ARRIVAL
                TripLogbookType.STOP -> TripStopMark.STOP
                TripLogbookType.DEPARTURE -> TripStopMark.DEPARTURE
                else -> return@mapNotNull null
            }
            TripStopFact(mark, event.eventId, event.declared.occurredAt)
        }
        val start = TripStopFact(TripStopMark.START, view.start.fact.operationId, view.trip.startedAt)
        val end = view.finish?.fact?.let { TripStopFact(TripStopMark.FINISH, it.operationId, it.declared.occurredAt) }
            ?: view.lifecycle.lastOrNull()?.fact?.let { it as? TripOperationFact.Lifecycle }
                ?.takeIf { it.command == TripCommand.CANCEL }?.let { TripStopFact(TripStopMark.CANCEL, it.operationId, it.declared.occurredAt) }
        val observed = try { TripStops.observe(start, end, events) } catch (_: TripStopsException) { return null }
        return StopReview(observed.stops, observed.afterEnd.size, view.finish != null && timing(view) == null)
    }

    fun closing(view: TripView, closing: TripClosing): ClosingReview {
        require(view.trip.tripId == closing.tripId)
        val absent = buildList {
            if ((view.start.fact as? TripOperationFact.Start)?.evidence is TripEvidence.Absent) add(ClosingItemKind.DEPARTURE_READING)
            if ((view.finish?.fact as? TripOperationFact.Finish)?.evidence is TripEvidence.Absent) add(ClosingItemKind.FINAL_READING)
        }
        val entries = closing.items.filterNot { it.kind in absent }
        return ClosingReview(absent, entries.filter { it.evidence == ClosingEvidenceState.MISSING },
            entries.filter { it.evidence == ClosingEvidenceState.PENDING },
            closing.relatedUnavailable || entries.any { it.evidence == ClosingEvidenceState.UNREADABLE })
    }
}
