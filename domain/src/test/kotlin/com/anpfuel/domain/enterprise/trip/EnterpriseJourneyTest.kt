package com.anpfuel.domain.enterprise.trip

import com.anpfuel.domain.enterprise.TimeDeclaration
import com.anpfuel.domain.enterprise.maintenance.checklist.ChecklistAnswer
import com.anpfuel.domain.enterprise.maintenance.checklist.ChecklistItem
import com.anpfuel.domain.enterprise.maintenance.checklist.ChecklistSavedAnswer
import com.anpfuel.domain.enterprise.maintenance.checklist.inspectAnswers
import com.anpfuel.domain.enterprise.meter.MeterKind
import com.anpfuel.domain.enterprise.meter.MeterValue
import com.anpfuel.domain.enterprise.sync.EnterpriseSyncStatus
import java.time.Duration
import java.time.Instant
import java.time.ZoneId
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

/** Device-only journey review never creates an operation or infers a company decision. */
class EnterpriseJourneyTest {
    private fun id(n: Int) = "00000000-0000-4000-8000-" + n.toString().padStart(12, '0')
    private fun at(n: Int) = Instant.parse("2026-01-03T01:00:00Z").plusSeconds(n.toLong())
    private fun time(n: Int) = TimeDeclaration(at(n), "UTC", 0)
    private fun reading(n: Long, segment: Int = 4, kind: MeterKind = MeterKind.ODOMETER, meter: Int = 9) =
        TripEvidence.Reading(id(meter), id(segment), id(6), MeterValue.of(kind, n))
    private fun mission(n: Int, a: Int, b: Int, state: TripMissionState = TripMissionState.ASSIGNED,
        answer: MissionAnswerState = MissionAnswerState.NONE, driver: Int = 33): MissionView {
        val item = MissionInboxItem(id(n), id(90), null, "Entrega $n", at(a), at(b), state, 1, id(driver),
            if (state == TripMissionState.ACCEPTED) TripMissionResponse.ACCEPT else null, null, null, at(-100), at(-100))
        return MissionView(id(n), item, state, answer, null, null,
            if (answer == MissionAnswerState.NONE && state == TripMissionState.ASSIGNED) setOf(MissionAction.ACCEPT) else emptySet(), null, null)
    }
    private fun trip(
        n: Int = 10, from: Int = 0, to: Int? = 600, asset: Int = 20,
        first: TripEvidence = reading(500), last: TripEvidence = reading(2500),
        life: List<Pair<TripCommand, Int>> = emptyList(), stops: List<Pair<TripLogbookType, Int>> = emptyList(),
        a: TripRunClock? = null, b: TripRunClock? = null, sync: EnterpriseSyncStatus = EnterpriseSyncStatus.ACCEPTED,
        startRefused: Boolean = false, sent: Boolean = false, refused: Map<String, Boolean> = emptyMap(),
    ): TripView {
        val tid = id(n)
        // [refused] names a refused record and whether the driver hid it.
        fun record(fact: TripOperationFact) = refused[fact.operationId].let { hidden ->
            TripRecordView(fact, if (hidden == null) sync else EnterpriseSyncStatus.REJECTED, null, null, hidden == true)
        }
        val start = record(TripOperationFact.Start(id(101), time(from), emptyList(), tid, id(asset), id(99), first, a))
        val finish = to?.let { record(TripOperationFact.Finish(id(102), time(it), emptyList(), tid, last, b)) }
        val commands = life.mapIndexed { index, pair -> TripLifecycleEntry(pair.first, id(200 + index)) }
        val lifecycle = life.mapIndexed { index, pair ->
            record(TripOperationFact.Lifecycle(id(200 + index), time(pair.second), emptyList(), pair.first, tid, index + 1L, null))
        }
        val events = stops.mapIndexed { index, pair ->
            record(TripOperationFact.Event(id(300 + index), time(pair.second), emptyList(), id(400 + index), tid, pair.first, null))
        }
        val submit = if (sent) record(TripOperationFact.Submit(id(103), time(requireNotNull(to)), emptyList(), tid, 1)) else null
        val local = LocalTrip(tid, id(asset), TripAssetLabel("Caminhão", "F-093", "XYZ-0001"), false, id(101), at(from),
            events.map { it.fact.operationId }, finish?.fact?.operationId, to?.let(::at), submit?.fact?.operationId, startRefused, lifecycle = commands)
        return TripView(local, start, events, finish, submit, if (sent) TripReviewLine.AWAITING_APPROVAL else TripReviewLine.NOT_READY, false, lifecycle)
    }

    @Test fun `day plan retains urgent windows first and identifies actual reply actions`() {
        val current = mission(1, 0, 90)
        val later = mission(2, 100, 130, TripMissionState.ACCEPTED)
        val ended = mission(3, -50, 0)
        val cancelled = mission(4, 0, 90, TripMissionState.CANCELLED)
        val saved = mission(5, 0, 80, answer = MissionAnswerState.SAVED)
        val rows = Journey.agenda(listOf(later, current, ended, saved, cancelled), at(0), offersNewWork = true)
        assertEquals(listOf(saved, current, later, ended), rows.map { it.mission })
        assertEquals(listOf(Window.NOW, Window.NOW, Window.NEXT, Window.PAST), rows.map { it.window })
        assertEquals(listOf(false, true, false, true), rows.map { it.needsReply })
    }

    @Test fun `a company that offers no new work keeps its plan but asks for no reply`() {
        val a = mission(1, 0, 90)
        val b = mission(2, 60, 130)
        val rows = Journey.agenda(listOf(a, b), at(0), offersNewWork = false)
        assertEquals(listOf(a, b), rows.map { it.mission })
        assertEquals(listOf(listOf(b), listOf(a)), rows.map { it.conflicts })
        assertEquals(listOf(false, false), rows.map { it.needsReply })
    }

    @Test fun `collisions use half open intervals and never count a different assignee or a cancelled mission`() {
        val a = mission(1, -30, 30)
        val b = mission(2, 0, 40, TripMissionState.ACCEPTED)
        val c = mission(3, 30, 50)
        val rows = Journey.agenda(listOf(a, b, c, mission(4, -10, 30, driver = 34), mission(5, -20, 60, TripMissionState.CANCELLED)), at(0),
            offersNewWork = true)
        assertEquals(listOf(b), rows.single { it.mission == a }.conflicts)
        assertEquals(listOf(a, c), rows.single { it.mission == b }.conflicts)
        assertEquals(listOf(b), rows.single { it.mission == c }.conflicts)
    }

    @Test fun `vehicle history tolerates accents and plate separators and uses the displayed start date`() {
        val records = listOf(trip(), trip(11, 86400, null))
        fun lookup(query: String, filter: HistoryFilter = HistoryFilter.ALL) =
            Journey.history(records, query, filter, ZoneId.of("America/Sao_Paulo"))
        for (term in listOf("caminhao", "xyz 0001", "f093")) assertEquals(records, lookup(term))
        assertEquals(records.take(1), lookup("02/01/2026"))
        assertEquals(records.takeLast(1), lookup("2026-01-03"))
        assertEquals(records.takeLast(1), lookup("", HistoryFilter.OPEN))
        assertEquals(records.take(1), lookup("Caminhão", HistoryFilter.FINISHED))
        assertTrue(lookup("00000000-0000").isEmpty())
        assertEquals(records.take(1), lookup("02012026"))
        assertEquals(records, lookup("01/2026"))
        for (partial in listOf("02.01", "02-01", "02/01/")) assertEquals(records.take(1), lookup(partial), partial)
        for (other in listOf("0-2", "1-2", "2/0")) assertTrue(lookup(other).isEmpty(), other)
        // The digits of a date are not a fleet number.
        for (number in listOf("20", "26", "02", "2026")) assertTrue(lookup(number).isEmpty(), number)
    }

    @Test fun `local work queue distinguishes review, refusal, unsent entries and closure from approved delivery`() {
        val waiting = trip(1, sync = EnterpriseSyncStatus.SAVED_ON_DEVICE, to = null)
        val refused = trip(2, startRefused = true)
        val check = trip(3, sync = EnterpriseSyncStatus.NEEDS_REVIEW)
        val close = trip(4)
        val clean = trip(5, sent = true)
        val rows = Journey.tasks(listOf(waiting, clean, check, close, refused))
        assertEquals(listOf(refused, check, close, waiting), rows.map { it.view })
        assertEquals(listOf(JourneyTask.REFUSAL, JourneyTask.REVIEW, JourneyTask.CLOSE, JourneyTask.SEND), rows.map { it.reason })
        assertNull(Journey.tasks(listOf(clean)).firstOrNull())
    }

    @Test fun `a refusal that the driver hid no longer asks for a check but the rest of the trip still does`() {
        fun reason(view: TripView) = Journey.tasks(listOf(view)).singleOrNull()?.reason
        val notes = listOf(TripLogbookType.NOTE to 60, TripLogbookType.NOTE to 70)
        val shown = mapOf(id(300) to false)
        val hidden = mapOf(id(300) to true)
        assertEquals(JourneyTask.REFUSAL, reason(trip(stops = notes, sent = true, refused = shown)))
        assertNull(reason(trip(stops = notes, sent = true, refused = hidden)))
        assertEquals(JourneyTask.REFUSAL, reason(trip(stops = notes, sent = true, refused = hidden + (id(301) to false))))
        assertEquals(JourneyTask.CLOSE, reason(trip(stops = notes, refused = hidden)))
        assertEquals(JourneyTask.REVIEW, reason(trip(stops = notes, refused = hidden, sync = EnterpriseSyncStatus.NEEDS_REVIEW)))
        assertEquals(JourneyTask.SEND, reason(trip(to = null, stops = notes, refused = hidden, sync = EnterpriseSyncStatus.SAVED_ON_DEVICE)))
        // A refused start also marks the whole trip. Hiding it answers both.
        assertEquals(JourneyTask.REFUSAL, reason(trip(to = null, startRefused = true, refused = mapOf(id(101) to false))))
        assertNull(reason(trip(to = null, startRefused = true, refused = mapOf(id(101) to true))))
    }

    @Test fun `after a hidden refusal of the start its other records ask for nothing because they stay on the phone`() {
        fun reason(view: TripView) = Journey.tasks(listOf(view)).singleOrNull()?.reason
        val start = id(101)
        val waiting = EnterpriseSyncStatus.SAVED_ON_DEVICE
        val notes = listOf(TripLogbookType.NOTE to 60)
        // The receipt refused the start, or the company refused it later in its review.
        for (startRefused in listOf(true, false)) for (sent in listOf(true, false)) {
            assertEquals(JourneyTask.REFUSAL, reason(trip(stops = notes, sent = sent, sync = waiting, startRefused = startRefused, refused = mapOf(start to false))))
            assertNull(reason(trip(stops = notes, sent = sent, sync = waiting, startRefused = startRefused, refused = mapOf(start to true))))
        }
        // Another refusal that is still shown keeps the trip in the list.
        assertEquals(JourneyTask.REFUSAL, reason(trip(stops = notes, sync = waiting, startRefused = true, refused = mapOf(start to true, id(300) to false))))
    }

    @Test fun `after a hidden refusal of the finish the submission asks for nothing because it waits for that finish`() {
        fun reason(view: TripView) = Journey.tasks(listOf(view)).singleOrNull()?.reason
        val finish = id(102)
        val waiting = EnterpriseSyncStatus.SAVED_ON_DEVICE
        val notes = listOf(TripLogbookType.NOTE to 60)
        for (sent in listOf(true, false)) {
            assertEquals(JourneyTask.REFUSAL, reason(trip(sent = sent, refused = mapOf(finish to false))))
            assertNull(reason(trip(sent = sent, refused = mapOf(finish to true))))
            // The start and the note do not wait for the finish, so they can still be sent.
            assertEquals(JourneyTask.SEND, reason(trip(stops = notes, sent = sent, sync = waiting, refused = mapOf(finish to true))))
        }
        val submission = trip(sent = true, sync = waiting).submission!!
        val stranded = trip(refused = mapOf(finish to true)).let {
            TripView(it.trip, it.start, it.events, it.finish, submission, TripReviewLine.READY_TO_SEND, false, it.lifecycle)
        }
        assertNull(reason(stranded))
    }

    @Test fun `usage compares only a nondecreasing pair of the same kind meter and segment`() {
        assertEquals(2000L, Journey.usage(trip()).delta)
        assertEquals(0L, Journey.usage(trip(first = reading(2500))).delta)
        val hours = Journey.usage(trip(first = reading(400, kind = MeterKind.HOUR_METER), last = reading(401, kind = MeterKind.HOUR_METER)))
        assertEquals(MeterKind.HOUR_METER, hours.kind)
        assertEquals(1L, hours.delta)
        for (reading in listOf(reading(2499, segment = 5), reading(2500, meter = 6), reading(100, kind = MeterKind.HOUR_METER))) {
            assertEquals(TripUsageReason.DIFFERENT_SEGMENT, Journey.usage(trip(first = reading)).reason)
        }
        assertEquals(TripUsageReason.DECREASING, Journey.usage(trip(last = reading(300))).reason)
        assertEquals(TripUsageReason.READING_ABSENT, Journey.usage(trip(first = TripEvidence.Absent("OFF"))).reason)
        assertNull(Journey.usage(trip(to = null)).delta)
        assertNull(Journey.usage(trip(to = null, life = listOf(TripCommand.CANCEL to 20))).delta)
    }

    @Test fun `handoff compares the last eligible local close for this asset only and never leaps over missing evidence`() {
        val current = trip()
        val old = trip(2, -900, -70, last = reading(300))
        val latest = trip(3, -60, 0, last = reading(480))
        val future = trip(4, 1000, 2000)
        val other = trip(5, -50, 0, 55)
        val gap = Journey.continuity(current, listOf(old, latest, future, other, current))!!
        assertEquals(latest, gap.previous)
        assertEquals(20L, gap.change.delta)
        assertNull(Journey.continuity(current, listOf(current, other, future)))
        val absent = trip(6, -60, -20, last = TripEvidence.Absent("OFF"))
        assertEquals(TripUsageReason.READING_ABSENT, Journey.continuity(current, listOf(old, absent))!!.change.reason)
        assertNull(Journey.continuity(current, listOf(latest, trip(7, -30, 0))))
    }

    @Test fun `elapsed splits pauses across midnight and closes a pause at finish without inventing driving time`() {
        val row = trip(from = -7200, to = 3600, life = listOf(TripCommand.PAUSE to -600, TripCommand.RESUME to -500, TripCommand.PAUSE to 3585))
        val result = Journey.timing(row)
        assertEquals(Duration.ofSeconds(115), result?.paused)
        assertEquals(Duration.ofSeconds(10685), result?.unpaused)
        assertEquals(TripElapsedStatus.DECLARED, result?.elapsed?.status)
        assertNull(Journey.timing(trip(to = null)))
        assertNull(Journey.timing(trip(life = listOf(TripCommand.PAUSE to 55, TripCommand.RESUME to 30))))
    }

    @Test fun `unreliable clocks do not produce a duration`() {
        val start = TripRunClock("first", 0)
        val good = Journey.timing(trip(a = start, b = TripRunClock("first", 600000)))
        assertEquals(TripElapsedStatus.CONFIRMED, good?.elapsed?.status)
        assertNull(Journey.timing(trip(a = start, b = TripRunClock("second", 600000))))
        assertNull(Journey.timing(trip(a = start, b = TripRunClock("first", 200))))
    }

    @Test fun `declared stops preserve orphans, open stops and entries after the end`() {
        val row = trip(stops = listOf(TripLogbookType.DEPARTURE to 5, TripLogbookType.STOP to 8, TripLogbookType.DEPARTURE to 18,
            TripLogbookType.ARRIVAL to 40, TripLogbookType.NOTE to 500, TripLogbookType.DEPARTURE to 620))
        val result = Journey.stops(row)!!
        assertEquals(3, result.stops.size)
        assertEquals(TripStopIssue.ARRIVAL_MISSING, result.stops.first().issue)
        assertEquals(Duration.ofSeconds(10), result.duration(result.stops[1]))
        assertNull(result.duration(result.stops[2]))
        assertEquals(1, result.afterEnd)
        assertNull(Journey.stops(trip(stops = listOf(TripLogbookType.STOP to -1))))
    }

    @Test fun `closing triage separates missing readings from missing proof and does not hide unreadable indexes`() {
        val row = trip(first = TripEvidence.Absent("OFF"))
        val known = Journey.closing(row, TripClosings.of(row, emptyMap(), emptyList(), emptyList()))
        assertEquals(listOf(ClosingItemKind.DEPARTURE_READING), known.absentReadings)
        assertEquals(listOf(ClosingItemKind.FINAL_READING), known.missing.map { it.kind })
        val partial = Journey.closing(row, TripClosings.of(row, null, null, null))
        assertTrue(partial.incomplete)
        assertTrue(partial.missing.isEmpty())
    }

    @Test fun `checklist navigator prioritizes critical failures then other issues without losing original item positions`() {
        val guide = inspectAnswers(
            listOf(ChecklistItem("One"), ChecklistItem("Two"), ChecklistItem("Three", critical = true, photoOnNotOk = true), ChecklistItem("Four", optional = true)),
            listOf(null, ChecklistAnswer.NOT_OK, ChecklistAnswer.NOT_OK, ChecklistAnswer.NOT_APPLICABLE).map { ChecklistSavedAnswer(it, null) },
        )
        assertEquals(listOf(1), guide.unanswered)
        assertEquals(listOf(3, 2), guide.issues)
        assertEquals(listOf(3), guide.photos)
        assertThrows(IllegalArgumentException::class.java) { inspectAnswers(listOf(ChecklistItem("One")), emptyList()) }
    }
}
