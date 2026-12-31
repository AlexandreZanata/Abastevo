package com.anpfuel.domain.contract

import com.anpfuel.domain.enterprise.TimeDeclaration
import com.anpfuel.domain.enterprise.expense.OwnReimbursement
import com.anpfuel.domain.enterprise.expense.OwnReimbursementPage
import com.anpfuel.domain.enterprise.sync.EnterpriseSyncStatus
import com.anpfuel.domain.enterprise.trip.LocalTrip
import com.anpfuel.domain.enterprise.trip.TripAssetLabel
import com.anpfuel.domain.enterprise.trip.TripBook
import com.anpfuel.domain.enterprise.trip.TripLocalException
import com.anpfuel.domain.enterprise.trip.TripLogbookType
import com.anpfuel.domain.enterprise.trip.TripOperationFact
import com.anpfuel.domain.enterprise.trip.TripRecordView
import com.anpfuel.domain.enterprise.trip.TripReviewLine
import com.anpfuel.domain.enterprise.trip.TripView
import java.time.Instant
import java.time.LocalDate
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Test

/** The models of contracts/lean/Abastevo/Rules/Emp7Member.lean. */
class LeanEmp7ContractTest {
    private fun id(n: Long) = "7b0e2a54-0000-4000-8000-" + n.toString().padStart(12, '0')
    private fun number(id: String): Long = id.takeLast(12).toLong()
    private fun Map<String, Any?>.long(key: String): Long = this[key] as Long
    private fun cost(id: Long, due: Long = 1, paid: Long = 0) =
        OwnReimbursement(id(id), OwnReimbursement.FUEL, LocalDate.of(2026, 12, 1), 1, due, paid)

    /** B-BR-EMP-780: the state and the rest follow from the two amounts. */
    @Test
    fun theStateOfOneReimbursement() = LeanContract.replay("emp7/own-reimbursement") { input ->
        val value = cost(1, input.long("due"), input.long("paid"))
        mapOf("state" to value.state.name, "remaining" to value.remaining, "toReturn" to value.toReturn)
    }

    /** B-BR-EMP-780: a cost is in the list once, and the total is the one of the last answer. */
    @Test
    fun thePagesOfMyReimbursements() = LeanContract.replay("emp7/own-reimbursement-pages") { input ->
        fun page(raw: Any?): OwnReimbursementPage {
            val fields = raw as Map<*, *>
            val costs = (fields["costs"] as List<*>).map { cost(it as Long) }
            return OwnReimbursementPage(costs, costs.size.toLong(), (fields["total"] as Long).toBigInteger(), fields["next"]?.toString())
        }
        try {
            val all = page(input["page"]).followedBy(page(input["following"]))
            mapOf("costs" to all.items.map { number(it.expenseId) }, "total" to all.openTotal.toLong(), "next" to all.next?.toLong())
        } catch (_: IllegalArgumentException) {
            null
        }
    }

    private val start = Instant.ofEpochSecond(1_800_000_000)
    private val finish = start.plusSeconds(3600)

    /** The trip of number 10 at one stage, with [entries] in its logbook. */
    private fun book(stage: String, entries: Long): TripBook {
        val trip = id(10)
        var book = TripBook.empty(id(1), id(2))
        if (stage == "UNKNOWN") return book
        book = book.withStart(LocalTrip(trip, id(20), TripAssetLabel("Truck", "F-1", ""), false, id(100), start))
        for (n in 0 until entries) book = book.withEvent(trip, id(1000 + n), start)
        return when (stage) {
            "RUNNING" -> book
            "PAUSED" -> book.withPause(trip, id(101), start)
            "CANCELLED" -> book.withCancel(trip, id(101), start)
            "FINISHED" -> book.withFinish(trip, id(102), finish)
            "SENT" -> book.withFinish(trip, id(102), finish).withSubmission(trip, id(103))
            "SENT_AGAIN" -> book.withFinish(trip, id(102), finish).withSubmission(trip, id(103)).withResubmission(trip, id(104), 1)
            "REFUSED_START" -> book.withFinish(trip, id(102), finish).withSubmission(trip, id(103)).withStartRefused(trip, id(100))
            else -> error("unknown stage $stage")
        }
    }

    /** B-BR-EMP-782: a note enters only a trip that was sent, at the instant of its finish. */
    @Test
    fun theNoteOfAReturnedTrip() = LeanContract.replay("emp7/returned-note") { input ->
        val before = book(input["stage"] as String, input.long("entries"))
        // The start is an operation of every known trip.
        val operation = if (input["fresh"] as Boolean) id(9000) else id(100)
        try {
            val after = before.withReturnedNote(id(10), operation, finish.plusMillis(input.long("after")))
            assertEquals(before.trip(id(10))!!.eventOperationIds + operation, after.trip(id(10))!!.eventOperationIds)
            "NOTED"
        } catch (refused: TripLocalException) {
            refused.failure.name
        }
    }

    /** B-BR-EMP-782: the trip goes back only when every entry has a final receipt. */
    @Test
    fun theTripThatWaitsForItsEntries() = LeanContract.replay("emp7/returned-trip-waits") { input ->
        val declared = TimeDeclaration(start, "America/Cuiaba", -14_400)
        val entries = (input["entries"] as List<*>).mapIndexed { index, sync ->
            val operation = id(1000L + index)
            TripRecordView(TripOperationFact.Event(operation, declared, emptyList(), id(2000L + index), id(10), TripLogbookType.NOTE, "synthetic"),
                EnterpriseSyncStatus.valueOf(sync as String), null, null)
        }
        val trip = book("SENT", 0).trip(id(10))!!
        TripView(trip, entries.firstOrNull() ?: TripRecordView(TripOperationFact.Submit(id(103), declared, emptyList(), id(10), 1),
            EnterpriseSyncStatus.ACCEPTED, null, null), entries, null, null, TripReviewLine.AWAITING_APPROVAL, false).entriesUnconfirmed
    }
}
