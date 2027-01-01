package com.anpfuel.domain.enterprise.route

import com.anpfuel.domain.enterprise.EnterprisePartition
import com.anpfuel.domain.enterprise.meter.MeterPresence
import com.anpfuel.domain.enterprise.sync.EnterpriseSyncStatus
import com.anpfuel.domain.enterprise.trip.TripLogbookType
import com.anpfuel.domain.enterprise.trip.TripOperationFact
import com.anpfuel.domain.enterprise.trip.TripRecordView
import java.time.Instant

/** Signed logbook declarations. A marker affects presentation only; it never grants access. */
object TripGuideJournal {
    const val quickStop = "ROUTE/QUICK/STOP/1"
    private const val completed = "ROUTE/QUICK/DONE/"
    private const val uuid = "[0-9a-f]{8}-(?:[0-9a-f]{4}-){3}[0-9a-f]{12}"
    private val completion = Regex(completed + "($uuid)/(.+)")
    private val recalculated = Regex("ROUTE/$uuid/([1-9][0-9]*)/ESTIMATE/([1-9][0-9]*)/([0-9]+)/([0-9]+)/([0-9]+)")

    fun complete(eventId: String, detail: String): String {
        EnterprisePartition.requireId(eventId)
        require(detail.isNotBlank() && detail.length <= 220)
        return "$completed$eventId/" + detail.trim().also { MeterPresence.missing(it) }
    }

    fun completedDetail(text: String?): String? =
        text?.let(completion::matchEntire)?.groupValues?.get(2)?.takeIf { it.isNotBlank() && it.length <= 220 }

    fun pending(tripId: String, rows: List<TripRecordView>): List<TripOperationFact.Event> {
        val events = rows.mapNotNull { row ->
            (row.fact as? TripOperationFact.Event)?.takeIf {
                it.tripId == tripId && row.sync != EnterpriseSyncStatus.REJECTED
            }
        }
        val done = events.mapNotNull { event ->
            if (event.type != TripLogbookType.NOTE || completedDetail(event.text) == null) null
            else completion.matchEntire(requireNotNull(event.text))?.groupValues?.get(1)
        }.toSet()
        return events.filter { it.type == TripLogbookType.STOP && it.text == quickStop && it.eventId !in done }
    }

    /** No position, speed, inferred offence or driver score. */
    fun recalculation(planId: String, revision: Long, sequence: Int, at: Instant, metres: Long, seconds: Int): String {
        EnterprisePartition.requireId(planId)
        require(revision > 0 && sequence in 2..102 && at.toEpochMilli() > 0 && metres >= 0 && seconds >= 0)
        return "ROUTE/$planId/$revision/ESTIMATE/$sequence/" + at.toEpochMilli() + "/$metres/$seconds"
    }

    class Estimate(val revision: Long, val sequence: Int, val at: Instant, val metres: Long, val seconds: Int)

    fun estimate(text: String?): Estimate? {
        val parts = text?.let(recalculated::matchEntire)?.groupValues ?: return null
        return Estimate(
            parts[1].toLongOrNull() ?: return null,
            parts[2].toIntOrNull()?.takeIf { it in 2..102 } ?: return null,
            Instant.ofEpochMilli(parts[3].toLongOrNull()?.takeIf { it > 0 } ?: return null),
            parts[4].toLongOrNull() ?: return null,
            parts[5].toIntOrNull() ?: return null,
        )
    }
}
