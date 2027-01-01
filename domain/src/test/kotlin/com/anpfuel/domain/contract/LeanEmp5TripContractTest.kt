package com.anpfuel.domain.contract

import com.anpfuel.domain.enterprise.EnterpriseDeviceClock
import com.anpfuel.domain.enterprise.TimeDeclaration
import com.anpfuel.domain.enterprise.attachment.AttachmentLabel
import com.anpfuel.domain.enterprise.attachment.AttachmentTarget
import com.anpfuel.domain.enterprise.attachment.AttachmentView
import com.anpfuel.domain.enterprise.attachment.EnterpriseAttachment
import com.anpfuel.domain.enterprise.document.DocumentTargetKind
import com.anpfuel.domain.enterprise.expense.ExpenseReviewLine
import com.anpfuel.domain.enterprise.expense.ExpenseSubmitFact
import com.anpfuel.domain.enterprise.expense.ExpenseView
import com.anpfuel.domain.enterprise.fueling.FillLevel
import com.anpfuel.domain.enterprise.fueling.FuelingEvidence
import com.anpfuel.domain.enterprise.fueling.FuelingFact
import com.anpfuel.domain.enterprise.fueling.FuelingReviewLine
import com.anpfuel.domain.enterprise.fueling.FuelingView
import com.anpfuel.domain.enterprise.fueling.Payer
import com.anpfuel.domain.enterprise.fueling.PaymentMethod
import com.anpfuel.domain.enterprise.fueling.ProductQuantity
import com.anpfuel.domain.enterprise.fueling.RecordedAmounts
import com.anpfuel.domain.enterprise.meter.MeterEntryForm
import com.anpfuel.domain.enterprise.meter.MeterKind
import com.anpfuel.domain.enterprise.meter.MeterValues
import com.anpfuel.domain.enterprise.sync.EnterpriseOperation
import com.anpfuel.domain.enterprise.sync.EnterpriseQueueEntry
import com.anpfuel.domain.enterprise.sync.EnterpriseSyncStatus
import com.anpfuel.domain.enterprise.sync.OperationAcknowledgement
import com.anpfuel.domain.enterprise.sync.SyncBinding
import com.anpfuel.domain.enterprise.trip.LocalTrip
import com.anpfuel.domain.enterprise.trip.MissionInbox
import com.anpfuel.domain.enterprise.trip.MissionInboxAge
import com.anpfuel.domain.enterprise.trip.MissionInboxItem
import com.anpfuel.domain.enterprise.trip.MissionInboxPage
import com.anpfuel.domain.enterprise.trip.MissionInboxPresentation
import com.anpfuel.domain.enterprise.trip.MissionInboxView
import com.anpfuel.domain.enterprise.trip.MissionLocalException
import com.anpfuel.domain.enterprise.trip.MissionPlanView
import com.anpfuel.domain.enterprise.trip.MissionResponseLine
import com.anpfuel.domain.enterprise.trip.TripAssetLabel
import com.anpfuel.domain.enterprise.trip.TripBook
import com.anpfuel.domain.enterprise.trip.TripClosings
import com.anpfuel.domain.enterprise.trip.TripEvidence
import com.anpfuel.domain.enterprise.trip.TripLocalException
import com.anpfuel.domain.enterprise.trip.TripMissionLoad
import com.anpfuel.domain.enterprise.trip.TripMissionResponse
import com.anpfuel.domain.enterprise.trip.TripMissionState
import com.anpfuel.domain.enterprise.trip.TripNavigation
import com.anpfuel.domain.enterprise.trip.TripNavigationTarget
import com.anpfuel.domain.enterprise.trip.TripOperationFact
import com.anpfuel.domain.enterprise.trip.TripRecordView
import com.anpfuel.domain.enterprise.trip.TripReviewLine
import com.anpfuel.domain.enterprise.trip.TripView
import java.time.Instant
import org.junit.jupiter.api.Test

/** The missions and the trips of a driver,
    against contracts/lean/Abastevo/Rules/Emp5Mission.lean and Emp5Closing.lean. */
class LeanEmp5TripContractTest {
    private val origin = "https://sync.example.invalid"
    private val start: Instant = Instant.parse("2026-11-13T00:00:00Z")
    private val clock = EnterpriseDeviceClock("boot-1", 1_000, 5_000)
    private val label = TripAssetLabel("Truck", "F-1", "")

    private fun id(n: Long): String = "7b0e2a54-0000-4000-8000-" + n.toString().padStart(12, '0')
    private fun number(id: String): Long = id.takeLast(12).toLong()
    private fun Map<String, Any?>.long(key: String): Long = this[key] as Long

    @Suppress("UNCHECKED_CAST")
    private fun row(raw: Any?): Map<String, Any?> = raw as Map<String, Any?>
    private fun rows(raw: Any?): List<Map<String, Any?>> = (raw as List<*>).map(::row)

    /** Mission n is 1000 + n, a person 2000 + n, an operation 3000 + n and a trip 4000 + n. */
    private fun item(row: Map<String, Any?>): MissionInboxItem {
        val state = TripMissionState.parse(row["state"] as String)
        val answer = when (state) {
            TripMissionState.ACCEPTED -> TripMissionResponse.ACCEPT
            TripMissionState.DECLINED -> TripMissionResponse.DECLINE
            else -> null
        }
        val plan = row["plan"]?.let { plan ->
            MissionPlanView(2, (plan as? Long)?.let { "Destination $it" }, if (plan == "UNIT") id(80) else null,
                "Synthetic reason", null,
                TripMissionLoad.NONE, null, null, start)
        }
        return MissionInboxItem(id(1000 + row.long("mission")), id(81), id(82), "Synthetic mission", start,
            start.plusSeconds(3600), state,
            row.long("revision"), id(2000 + row.long("assignee")), answer, null, plan, start, start)
    }

    private fun line(row: Map<String, Any?>) = MissionResponseLine(id(1000 + row.long("mission")),
        id(3000 + row.long("operation")),
        row.long("revision"), if (row["accept"] as Boolean) TripMissionResponse.ACCEPT else TripMissionResponse.DECLINE)

    private fun page(inbox: MissionInbox, employee: Long, items: List<MissionInboxItem>) =
        inbox.withPage(id(2000 + employee), MissionInboxPage(items, false), clock)

    /** B-BR-EMP-527 and 528: the copy of the own list and the answers that it admits. */
    @Test
    fun theCopyOfTheMissions() = LeanContract.replay("emp5/mission-copy") { input ->
        var inbox = MissionInbox.empty(id(903), id(904))
        val answers = rows(input["orders"]).map { order ->
            try {
                inbox = if (order["kind"] == "PAGE") page(inbox, order.long("employee"),
                    rows(order["items"]).map(::item))
                    else inbox.withResponse(line(row(order["line"])))
                ""
            } catch (refused: MissionLocalException) {
                refused.failure.name
            }
        }
        // What the phone keeps after a restart is what it had.
        val kept = MissionInbox.decode(inbox.canonicalBytes)
        mapOf("answers" to answers, "employee" to kept.employeeId?.let { number(it) - 2000 },
            "items" to kept.items.map { listOf(number(it.missionId) - 1000, it.revision) },
            "lines" to kept.responses.map { listOf(number(it.missionId) - 1000, number(it.operationId) - 3000,
                it.revision) })
    }

    /** B-BR-EMP-527: how old the copy is, and from when the screen warns. */
    @Test
    fun theAgeOfTheCopy() = LeanContract.replay("emp5/mission-age") { input ->
        val now = EnterpriseDeviceClock("boot-${input["boot"]}", input.long("elapsed"), input.long("wall"))
        val inbox = page(MissionInbox.empty(id(903), id(904)), 1, emptyList())
        mapOf("age" to MissionInboxAge.ageMillis(clock, now),
            "stale" to MissionInboxPresentation.view(inbox, emptyMap(), null, now).stale)
    }

    private fun entry(n: Long, receipt: Any?): EnterpriseQueueEntry {
        val raw = """{"schema_version":1,"operation_id":"${id(n)}","owner_account_id":"${id(901)}",""" +
            """"api_origin":"$origin",""" +
            """"org_id":"${id(902)}","membership_id":"${id(903)}","enrollment_id":"${id(904)}",""" +
            """"type":"validation.queue",""" +
            """"operation_schema":1,"entity":{"type":"record","id":"${id(905)}","expected_revision":null},""" +
            """"occurred_at":"$start",""" +
            """"entry_zone":"UTC","device_offset_seconds":0,"depends_on":[],"soft_references":[],"attachments":[],""" +
            """"payload":{"value":"synthetic"}}"""
        val operation = EnterpriseOperation.seal(raw.toByteArray(), SyncBinding.of(id(901), origin, id(902)))
        if (receipt == null) return EnterpriseQueueEntry(operation)
        val (result, code, tail) = when (receipt) {
            is Long -> Triple("ACCEPTED", "null", """"entity_revision":$receipt,"review_item_id":null""")
            "REJECTED" -> Triple("REJECTED", "\"MALFORMED\"", """"entity_revision":null,"review_item_id":null""")
            else -> Triple("ACCEPTED_FOR_REVIEW", "\"PERMISSION_CHANGED\"",
                """"entity_revision":null,"review_item_id":"${id(906)}"""")
        }
        val answer = """{"schema_version":1,"operation_id":"${operation.operationId}",""" +
            """"payload_digest":"${operation.payloadDigest}",""" +
            """"result":"$result","code":$code,$tail,"warnings":[],"received_at":"$start"}"""
        return EnterpriseQueueEntry(operation, acknowledgement = OperationAcknowledgement.parse(answer.toByteArray(),
            operation))
    }

    /** A copy that answered its missions while they waited, and that then received the items of today. */
    private fun view(items: List<MissionInboxItem>, lines: List<MissionResponseLine>, receipts: List<Any?>,
        trips: TripBook?): MissionInboxView {
        var inbox = MissionInbox.empty(id(903), id(904))
        for (line in lines) {
            val waiting = item(mapOf("mission" to number(line.missionId) - 1000, "revision" to line.revision,
                "state" to "ASSIGNED",
                "assignee" to 1L, "plan" to null))
            inbox = page(inbox, 1, listOf(waiting)).withResponse(line)
        }
        inbox = page(inbox, 1, items)
        val entries = lines.zip(receipts).associate { (line,
            receipt) -> line.operationId to entry(number(line.operationId), receipt) }
        return MissionInboxPresentation.view(inbox, entries, trips, clock)
    }

    /** B-BR-EMP-528, 529 and 531: what the screen says about a mission and offers for it. */
    @Test
    fun theMissionOnTheScreen() = LeanContract.replay("emp5/mission-view") { input ->
        val trips = TripBook.empty(id(903), id(904)).let {
            if (input["trip"] as Boolean) it.withStart(LocalTrip(id(4001), id(82), label, false, id(3099), start,
                missionId = id(1001))) else it
        }
        val view = view(listOfNotNull(input["item"]).map { item(row(it)) },
            listOfNotNull(input["line"]).map { line(row(it)) },
            listOf(input["receipt"]), trips)
        view.missions.singleOrNull()?.let { mission ->
            mapOf("said" to mission.answer.name, "state" to mission.state?.name,
                "actions" to mission.actions.map { it.name },
                "blocked" to mission.startBlocked?.name)
        }
    }

    private fun name(target: TripNavigationTarget): Any = when (target) {
        is TripNavigationTarget.Search -> target.query.removePrefix("Destination ").toLong()
        is TripNavigationTarget.Unsupported -> target.reason.name
    }

    private fun tripFact(trip: Long, mission: Long?) = TripOperationFact.Start(id(3000 + trip),
        TimeDeclaration(start, "UTC", 0), emptyList(),
        id(4000 + trip), id(82), id(2001), TripEvidence.Absent("NOT_READABLE"), null,
            missionId = mission?.let { id(1000 + it) })

    /** B-BR-EMP-532 and 533: the destination that is handed to the map, or why there is none. */
    @Test
    fun theDestinationOfATrip() = LeanContract.replay("emp5/mission-navigation") { input ->
        val gone = (input["gone"] as List<*>).mapIndexed { n, mission ->
            line(mapOf("mission" to mission, "operation" to 50L + n, "revision" to 3L, "accept" to true))
        }
        val inbox = view(rows(input["items"]).map(::item), gone, gone.map { null }, null)
        val trips = rows(input["trips"]).map { row ->
            // The label and the book of a trip never decide: only the reference that its start carries.
            val fact = tripFact(row.long("trip"), row["mission"] as Long?)
            TripView(LocalTrip(fact.tripId, fact.assetId, label, false, fact.operationId, start), TripRecordView(fact,
                EnterpriseSyncStatus.ACCEPTED, null, null), emptyList(), null, null, TripReviewLine.NOT_READY, false)
        }
        val asked = input.long("asked")
        mapOf("mission" to name(TripNavigation.forMission(inbox, id(1000 + asked))),
            "trip" to name(TripNavigation.forTrip(trips, inbox, id(4000 + asked))))
    }

    /** B-BR-EMP-529 and 530: one trip for a mission, and the orders of a trip in a row. */
    @Test
    fun theTripOfAMission() = LeanContract.replay("emp5/mission-trips") { input ->
        var book = TripBook.empty(id(903), id(904))
        val answers = rows(input["orders"]).mapIndexed { n, order ->
            val trip = id(4000 + order.long("trip"))
            val operation = id(3000L + n)
            try {
                book = when (order["kind"]) {
                    "START" -> book.withStart(LocalTrip(trip, id(80 + order.long("asset")), label, false, operation,
                        start,
                        missionId = (order["mission"] as Long?)?.let { id(1000 + it) }))
                    "PAUSE" -> book.withPause(trip, operation, start)
                    "RESUME" -> book.withResume(trip, operation, start)
                    "CANCEL" -> book.withCancel(trip, operation, start)
                    "EVENT" -> book.withEvent(trip, operation, start)
                    "FINISH" -> book.withFinish(trip, operation, start)
                    "REFUSE" -> book.withStartRefused(trip, book.trip(trip)?.startOperationId ?: operation)
                    else -> error("unknown order ${order["kind"]}")
                }
                ""
            } catch (refused: TripLocalException) {
                refused.failure.name
            }
        }
        val kept = TripBook.decode(book.canonicalBytes)
        mapOf("answers" to answers, "trips" to kept.trips.map { trip ->
            mapOf("trip" to number(trip.tripId) - 4000, "state" to trip.state.name, "next" to trip.nextRevision,
                "events" to trip.eventOperationIds.size.toLong())
        })
    }

    private fun sync(receipt: Any?) = when (receipt) {
        null -> EnterpriseSyncStatus.SAVED_ON_DEVICE
        "ACCEPTED" -> EnterpriseSyncStatus.ACCEPTED
        "REJECTED" -> EnterpriseSyncStatus.REJECTED
        else -> EnterpriseSyncStatus.NEEDS_REVIEW
    }

    private fun declared(row: Map<String, Any?>) = TimeDeclaration(start.plusSeconds(row.long("second")), "UTC", 0)

    private fun photos(row: Map<String, Any?>, kind: DocumentTargetKind, owner: Long): List<AttachmentView> =
        (row["photos"] as List<*>).mapIndexed { n, photo ->
            val (target, label) = photo as List<*>
            val base = 100_000 + owner * 100 + 3L * n
            AttachmentView(EnterpriseAttachment(id(base), id(base + 1), id(base + 2), id(owner),
                AttachmentTarget(kind, id(target as Long)),
                "0".repeat(64), 10, start), AttachmentLabel.valueOf(label as String), null)
        }

    private fun reading(row: Map<String, Any?>) = TripEvidence.Reading(id(83), id(84), id(row.long("id")),
        MeterValues.parse(MeterKind.ODOMETER, MeterEntryForm.BASE, "1000"))

    /** B-BR-EMP-522 to 526: the list that the driver checks before a finished trip is sent. */
    @Test
    fun theConferenceOfATrip() = LeanContract.replay("emp5/closing") { input ->
        val attachments = mutableMapOf<String, List<AttachmentView>>()
        val departure = row(input["start"])
        val end = input["finish"]?.let(::row)
        attachments[id(3001)] = photos(departure, DocumentTargetKind.METER_READING, 3001)
        end?.let { attachments[id(3002)] = photos(it, DocumentTargetKind.METER_READING, 3002) }
        val local = LocalTrip(id(4001), id(5001), label, false, id(3001), declared(departure).occurredAt,
            finishOperationId = end?.let { id(3002) }, finishedAt = end?.let { declared(it).occurredAt },
            submitOperationId = if (input["submitted"] as Boolean) id(3003) else null)
        val trip = TripView(local, TripRecordView(TripOperationFact.Start(id(3001), declared(departure), emptyList(),
            id(4001), id(5001), id(2001),
            reading(departure), null), sync(departure["receipt"]), null, null), emptyList(),
            end?.let { TripRecordView(TripOperationFact.Finish(id(3002), declared(it), emptyList(), id(4001),
                reading(it), null),
                sync(it["receipt"]), null, null) }, null, TripReviewLine.NOT_READY, false)
        fun link(row: Map<String, Any?>) = (row["trip"] as Long?)?.let { id(4000 + it) }
        val fuelings = input["fuelings"]?.let(::rows)?.mapIndexed { n, row ->
            val owner = 6001L + n
            attachments[id(owner)] = photos(row, DocumentTargetKind.FUELING, owner)
            FuelingView(FuelingFact(id(owner), declared(row), id(row.long("id")), id(5000 + row.long("asset")),
                id(2001),
                ProductQuantity.parse("DIESEL_S10", "L", "1000"), RecordedAmounts.parse(row.long("paid").toString()),
                    FillLevel.FULL, Payer.COMPANY,
                PaymentMethod.CASH, FuelingEvidence.Absent("NOT_READABLE"), null, link(row)), sync(row["receipt"]),
                    null, null,
                FuelingReviewLine.NOT_SENT)
        }
        val expenses = input["expenses"]?.let(::rows)?.mapIndexed { n, row ->
            val owner = 7001L + n
            attachments[id(owner)] = photos(row, DocumentTargetKind.EXPENSE, owner)
            ExpenseView(ExpenseSubmitFact(id(owner), declared(row), id(row.long("id")), id(5000 + row.long("asset")),
                "TOLL", row.long("paid"),
                row.long("paid"), "COMPANY", link(row)), sync(row["receipt"]), null, null, ExpenseReviewLine.NOT_SENT)
        }
        val closing = TripClosings.of(trip, attachments.takeIf { input["readable"] as Boolean }, fuelings, expenses)
        mapOf(
            "items" to closing.items.map { item ->
                mapOf("kind" to item.kind.name, "id" to number(item.recordId),
                    "second" to item.occurredAt.epochSecond - start.epochSecond,
                    "record" to item.record.name, "evidence" to item.evidence.name, "photos" to item.photos.toLong(),
                        "paid" to item.paidCentavos)
            },
            "submission" to closing.submission.name, "revision" to closing.revision,
                "incomplete" to closing.relatedUnavailable,
        )
    }
}
