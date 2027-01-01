package com.anpfuel.domain.enterprise.route

import com.anpfuel.domain.enterprise.TimeDeclaration
import com.anpfuel.domain.enterprise.sync.EnterpriseSyncStatus
import com.anpfuel.domain.enterprise.trip.TripLogbookType
import com.anpfuel.domain.enterprise.trip.TripOperationFact
import com.anpfuel.domain.enterprise.trip.TripRecordView
import java.time.Instant
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Test

class TripGuideJournalTest {
    private val trip = "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee"
    private val id = "eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeef"
    private val now = Instant.ofEpochMilli(1_800_000_000_000)
    private fun row(type: TripLogbookType, message: String, scope: String = trip,
                    status: EnterpriseSyncStatus = EnterpriseSyncStatus.SAVED_ON_DEVICE) = TripRecordView(
        TripOperationFact.Event(id, TimeDeclaration(now, "UTC", 0), emptyList(), id, scope, type, message),
        status, null, null,
    )

    @Test fun aQuickStopStaysOpenUnlessAnUnrefusedCompletionBelongsToThisTripAndThisEvent() {
        val stop = row(TripLogbookType.STOP, TripGuideJournal.quickStop)
        val note = TripGuideJournal.complete(id, "checked cargo")
        val unrelated = listOf(row(TripLogbookType.NOTE, note, scope = id),
            row(TripLogbookType.NOTE, note, status = EnterpriseSyncStatus.REJECTED),
            row(TripLogbookType.NOTE, note.replace(id, trip)), row(TripLogbookType.NOTE, note.substringBeforeLast('/') + "/"))
        val pending = TripGuideJournal.pending(trip, unrelated + stop)
        assertEquals(listOf(id), pending.map { it.eventId })
        assertEquals(now, pending.single().declared.occurredAt)
        assertEquals(emptyList<TripOperationFact.Event>(), TripGuideJournal.pending(trip, listOf(stop, row(TripLogbookType.NOTE, note))))
        assertThrows(IllegalArgumentException::class.java) { TripGuideJournal.complete(id, "  ") }
        assertThrows(IllegalArgumentException::class.java) { TripGuideJournal.complete(id, "x".repeat(281)) }
    }

    @Test fun recalculationIncludesOnlyPlanStopTimeAndEstimates() {
        val text = TripGuideJournal.recalculation(id, 5, 3, now, 1200, 90)
        val event = TripGuideJournal.estimate(text)!!
        assertEquals(now, event.at)
        assertEquals(3, event.sequence)
        assertEquals(5L, event.revision)
        assertEquals(1200L, event.metres)
        assertEquals(90, event.seconds)
        assertNull(TripGuideJournal.estimate("$text/extra"))
        assertNull(TripGuideJournal.estimate(text.replace("/1200/", "/-1/")))
        assertThrows(IllegalArgumentException::class.java) {
            TripGuideJournal.recalculation(id, 5, 1, now, 0, 0)
        }
    }
}
