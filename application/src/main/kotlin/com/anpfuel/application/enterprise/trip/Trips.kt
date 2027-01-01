package com.anpfuel.application.enterprise.trip

import com.anpfuel.application.enterprise.*
import com.anpfuel.application.enterprise.attachment.EnterpriseReceipts
import com.anpfuel.application.enterprise.attachment.ReceiptDraft
import com.anpfuel.application.enterprise.attachment.ReceiptSaveRefused
import com.anpfuel.application.enterprise.queue.EnterpriseQueueAccountLease
import com.anpfuel.application.enterprise.queue.EnterpriseQueueAttempt
import com.anpfuel.application.enterprise.queue.EnterpriseQueueProducer
import com.anpfuel.application.enterprise.queue.EnterpriseQueueProducerDescriptor
import com.anpfuel.application.enterprise.queue.EnterpriseQueueSource
import com.anpfuel.application.enterprise.queue.EnterpriseQueueTransaction
import com.anpfuel.application.enterprise.tracking.EnterpriseTrackingService
import com.anpfuel.application.enterprise.tracking.TrackingLocalException
import com.anpfuel.application.enterprise.tracking.TrackingLocalFailure
import com.anpfuel.application.enterprise.tracking.TrackingScreen
import com.anpfuel.domain.enterprise.EnterpriseDeviceClock
import com.anpfuel.domain.enterprise.EnterpriseLocalRecord
import com.anpfuel.domain.enterprise.EnterprisePartition
import com.anpfuel.domain.enterprise.TimeDeclaration
import com.anpfuel.domain.enterprise.attachment.AttachmentLocalFailure
import com.anpfuel.domain.enterprise.attachment.AttachmentTarget
import com.anpfuel.domain.enterprise.attachment.AttachmentView
import com.anpfuel.domain.enterprise.expense.ExpenseView
import com.anpfuel.domain.enterprise.fueling.FuelingView
import com.anpfuel.domain.enterprise.fleet.EnterpriseAssetChoice
import com.anpfuel.domain.enterprise.maintenance.incident.IncidentOperations
import com.anpfuel.domain.enterprise.maintenance.incident.IncidentReport
import com.anpfuel.domain.enterprise.maintenance.incident.IncidentView
import com.anpfuel.domain.enterprise.meter.MeterDomainException
import com.anpfuel.domain.enterprise.meter.MeterEntryForm
import com.anpfuel.domain.enterprise.meter.MeterKind
import com.anpfuel.domain.enterprise.meter.MeterPlausibility
import com.anpfuel.domain.enterprise.meter.MeterPoint
import com.anpfuel.domain.enterprise.meter.MeterPresence
import com.anpfuel.domain.enterprise.meter.MeterSeriesEntry
import com.anpfuel.domain.enterprise.meter.MeterValidation
import com.anpfuel.domain.enterprise.meter.MeterValue
import com.anpfuel.domain.enterprise.meter.MeterValues
import com.anpfuel.domain.enterprise.meter.ReadingFlag
import com.anpfuel.domain.enterprise.meter.ReadingState
import com.anpfuel.domain.enterprise.sync.EnterpriseOperation
import com.anpfuel.domain.enterprise.sync.EnterpriseQueueEntry
import com.anpfuel.domain.enterprise.sync.OperationAcknowledgement
import com.anpfuel.domain.enterprise.sync.SyncBinding
import com.anpfuel.domain.enterprise.sync.SyncResult
import com.anpfuel.domain.enterprise.tracking.TrackingDevice
import com.anpfuel.domain.enterprise.trip.*
import java.time.Instant
import java.time.ZoneId
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow

/*
 * EMP-TRIP-005 — the offline trip producer (B-BR-EMP-375..380, EDR-242..245). The operations are the facts; the
 * sealed trip book is their local index; acceptance is only ever read from each record's own retained receipt.
 */

/** One protected snapshot of the partition's trip book and the retained queue entries it names (EDR-242). */
class EnterpriseTripSnapshot(val book: TripBook?, entries: Map<String, EnterpriseQueueEntry>) {
    private val values = entries.toMap()
    val entries: Map<String, EnterpriseQueueEntry> get() = values.toMap()
    override fun toString(): String = "EnterpriseTripSnapshot(redacted)"
}

/** The protected trip read port of the creation partition. */
fun interface EnterpriseTripStore {
    /** The book bound to the attempt's exact membership and enrollment, with every entry it names, in one snapshot. */
    suspend fun read(attempt: EnterpriseQueueAttempt): EnterpriseTripSnapshot
}

/** Display hints of a start for its producer; memory only, never authority (EDR-242). */
class EnterpriseTripStartHints {
    private val values = java.util.concurrent.ConcurrentHashMap<String, Pair<TripAssetLabel, Boolean>>()
    fun put(operationId: String, label: TripAssetLabel, reviewWarningAccepted: Boolean) {
        EnterprisePartition.requireId(operationId)
        require(values.size < 64) { "Too many pending trip starts" }
        values[operationId] = label to reviewWarningAccepted
    }
    fun peek(operationId: String): Pair<TripAssetLabel, Boolean>? = values[operationId]
    fun remove(operationId: String) { values.remove(operationId) }
    override fun toString(): String = "EnterpriseTripStartHints(redacted)"
}

/** EDR-402: an own trip of one vehicle a cost may name, either open ([finishedAt] is null) or finished on this device. */
class TripCostOption(val tripId: String, val assetId: String, val startedAt: Instant, val finishedAt: Instant? = null) {
    override fun toString(): String = "TripCostOption(redacted)"
}

class TripCostUnavailable : IllegalStateException("Trip unavailable for this cost")

/** The finished trips offered for each vehicle beside its open one. */
internal const val FINISHED_COST_TRIPS = 5

private val COST_STATES = setOf(TripLocalState.IN_PROGRESS, TripLocalState.PAUSED, TripLocalState.FINISHED)

/** The open trip first, then the most recently finished ones of each vehicle (B-BR-EMP-638). */
internal suspend fun costTrips(store: EnterpriseTripStore?, attempt: EnterpriseQueueAttempt,
    context: EnterpriseContextSummary): List<TripCostOption> {
    if (store == null || context.employeeId == null) return emptyList()
    if (attempt.partition != context.partition || attempt.enrollment.target.membershipId != context.membershipId) throw EnterpriseLocalDenied()
    val snapshot = try { store.read(attempt) } catch (_: EnterprisePersistenceUnavailable) { return emptyList() }
    attempt.assertCurrent()
    val book = snapshot.book?.requireBinding(context.membershipId, attempt.enrollment.enrollmentId) ?: return emptyList()
    val entries = snapshot.entries
    return book.trips.mapNotNull { trip ->
        if (trip.state !in COST_STATES) return@mapNotNull null
        val entry = entries[trip.startOperationId] ?: return@mapNotNull null
        if (entry.acknowledgement?.result in setOf(SyncResult.REJECTED, SyncResult.ACCEPTED_FOR_REVIEW)) return@mapNotNull null
        val start = TripOperations.read(entry.operation) as? TripOperationFact.Start ?: return@mapNotNull null
        if (start.driverEmployeeId != context.employeeId || start.assetId != trip.assetId || start.tripId != trip.tripId) return@mapNotNull null
        TripCostOption(trip.tripId, trip.assetId, trip.startedAt, trip.finishedAt)
    }.groupBy { it.assetId }.values.flatMap { own ->
        own.filter { it.finishedAt == null } + own.filter { it.finishedAt != null }.sortedByDescending { it.finishedAt }.take(FINISHED_COST_TRIPS)
    }
}

/** Repeat the state/asset check under the same protected transaction that inserts the cost. */
internal fun checkCostTrip(tx: EnterpriseQueueTransaction, attempt: EnterpriseQueueAttempt, tripId: String?, assetId: String) {
    if (tripId == null) return
    val current = bookOf(tx, attempt).trip(tripId)
    if (current == null || current.state !in COST_STATES || current.assetId != assetId) throw TripCostUnavailable()
}

internal fun bookOf(tx: EnterpriseQueueTransaction, attempt: EnterpriseQueueAttempt): TripBook {
    val member = attempt.enrollment.target.membershipId
    val enrollment = attempt.enrollment.enrollmentId
    return tx.record(EnterpriseTripProducers.BOOK_RECORD_ID)?.let { TripBook.decode(it.envelope).requireBinding(member, enrollment) }
        ?: TripBook.empty(member, enrollment)
}

/** One of the registered `trip.*` producers: it indexes its operation in the book in the same protected write. */
class EnterpriseTripProducer(private val type: String, private val hints: EnterpriseTripStartHints) : EnterpriseQueueProducer {
    init { require(type in TripOperations.TYPES) }
    override fun descriptor(): EnterpriseQueueProducerDescriptor = EnterpriseQueueProducerDescriptor(type)

    override fun save(tx: EnterpriseQueueTransaction, attempt: EnterpriseQueueAttempt, operation: EnterpriseOperation) {
        require(operation.type == type)
        val fact = TripOperations.read(operation)
        val book = bookOf(tx, attempt)
        val id = operation.operationId
        val at = fact.declared.occurredAt
        val next = when (fact) {
            is TripOperationFact.Start -> {
                val (label, warning) = hints.peek(id) ?: (TripAssetLabel("", "", "") to false)
                book.withStart(LocalTrip(fact.tripId, fact.assetId, label, warning, id, at, missionId = fact.missionId))
            }
            is TripOperationFact.Event -> {
                // A device event depends on its own trip's start, nothing else.
                val trip = book.trip(fact.tripId)
                require(fact.dependsOn == listOfNotNull(trip?.startOperationId))
                // After the submission only a note at the finish enters, for a trip the company returned (B-BR-EMP-782).
                if (trip?.submitOperationId != null && fact.type == TripLogbookType.NOTE) book.withReturnedNote(fact.tripId, id, at)
                else book.withEvent(fact.tripId, id, at)
            }
            is TripOperationFact.Finish -> {
                require(fact.dependsOn == listOfNotNull(book.trip(fact.tripId)?.startOperationId))
                book.withFinish(fact.tripId, id, at)
            }
            is TripOperationFact.Submit -> {
                // A resubmission follows a confirmed finish. Both the original and first return name revision 1.
                if (fact.dependsOn.isEmpty()) book.withResubmission(fact.tripId, id, fact.revision)
                else {
                    require(fact.revision == 1L && fact.dependsOn == listOfNotNull(book.trip(fact.tripId)?.finishOperationId))
                    book.withSubmission(fact.tripId, id)
                }
            }
            is TripOperationFact.Lifecycle -> {
                // A device command depends on its own trip's start and expects the trip's next local revision (EDR-344).
                val trip = book.trip(fact.tripId) ?: throw TripLocalException(TripLocalFailure.UNKNOWN_TRIP)
                require(fact.dependsOn == listOf(trip.startOperationId) && fact.revision == trip.nextRevision)
                when (fact.command) {
                    TripCommand.PAUSE -> book.withPause(fact.tripId, id, at)
                    TripCommand.RESUME -> book.withResume(fact.tripId, id, at)
                    else -> book.withCancel(fact.tripId, id, at)
                }
            }
        }
        tx.put(EnterpriseLocalRecord(attempt.partition, EnterpriseTripProducers.BOOK_RECORD_ID, next.canonicalBytes))
    }

    /** Only a final REJECTED start changes the index: its asset is free again on this device (B-BR-EMP-377). */
    override fun acknowledge(tx: EnterpriseQueueTransaction, attempt: EnterpriseQueueAttempt, operation: EnterpriseOperation,
        ack: OperationAcknowledgement) {
        if (type != TripOperations.START || ack.result != SyncResult.REJECTED) return
        val fact = TripOperations.read(operation) as TripOperationFact.Start
        val book = bookOf(tx, attempt)
        // The receipt is the truth; an index that does not know this start keeps the receipt and changes nothing.
        if (book.trip(fact.tripId)?.startOperationId != operation.operationId) return
        tx.put(EnterpriseLocalRecord(attempt.partition, EnterpriseTripProducers.BOOK_RECORD_ID,
            book.withStartRefused(fact.tripId, operation.operationId).canonicalBytes))
    }
    override fun toString(): String = "EnterpriseTripProducer(redacted)"
}

object EnterpriseTripProducers {
    /** The fixed identifier of the one trip-book record per partition. */
    const val BOOK_RECORD_ID = "f05e0b00-0000-4000-8000-000000000005"
    /** The EMP-TRIP-005 producers and the EMP-TRIP-011 lifecycle producers (EMP-TRIP-021, B-BR-EMP-530). */
    fun all(hints: EnterpriseTripStartHints): Array<EnterpriseQueueProducer> =
        listOf(TripOperations.START, TripOperations.EVENT, TripOperations.FINISH, TripOperations.SUBMIT, TripOperations.PAUSE,
            TripOperations.RESUME, TripOperations.CANCEL).map { EnterpriseTripProducer(it, hints) }.toTypedArray()
}

/** A meter the driver may read at the start or finish: the picker's in-service meter or the departure one. */
class TripMeterChoice(val meterId: String, val segmentId: String, val kind: MeterKind, val modulus: Long?) {
    override fun toString(): String = "TripMeterChoice(redacted)"
}

/** What the driver entered for a departure or final reading. */
sealed class TripCapture {
    class Reading(val meter: TripMeterChoice, val form: MeterEntryForm, val raw: String, val minutes: String? = null) : TripCapture()
    class Absent(val reason: String) : TripCapture()
    final override fun toString(): String = "TripCapture(redacted)"
}

/** The entered value or reason does not fit its profile; nothing was saved. */
class TripCaptureInvalid : IllegalArgumentException("Trip capture invalid")
/** The selected context has no employee identifier (B-BR-EMP-380); confirm the organization again. */
class TripDriverUnknown : IllegalStateException("Trip driver unknown")

/** Offline trip actions of one partition; every write is durable before it returns (B-BR-EMP-376). */
class EnterpriseTripService(
    private val source: EnterpriseQueueSource,
    private val save: suspend (EnterprisePartition, EnterpriseOperation) -> Boolean,
    private val store: EnterpriseTripStore,
    private val hints: EnterpriseTripStartHints,
    private val clock: () -> EnterpriseDeviceClock,
    private val zone: () -> ZoneId,
    private val wallMillis: () -> Long = System::currentTimeMillis,
    private val newId: () -> String = { java.util.UUID.randomUUID().toString() },
    /** EMP-TRIP-021: the partition's mission inbox, which a planned trip's start is checked against (B-BR-EMP-529). */
    private val missions: EnterpriseMissionStore? = null,
    private val incidentStore: EnterpriseIncidentStore? = null,
) {
    private suspend fun attempt(account: EnterpriseQueueAccountLease, partition: EnterprisePartition): EnterpriseQueueAttempt {
        account.assertCurrent()
        if (!account.identity.owns(partition)) throw EnterpriseLocalDenied()
        val attempt = source.attempt(account, partition)
        if (attempt.account !== account || attempt.partition != partition) throw EnterpriseLocalDenied()
        attempt.assertCurrent()
        return attempt
    }

    private suspend fun book(attempt: EnterpriseQueueAttempt): TripBook {
        val snapshot = store.read(attempt)
        attempt.assertCurrent()
        return snapshot.book ?: TripBook.empty(attempt.enrollment.target.membershipId, attempt.enrollment.enrollmentId)
    }

    /** B-BR-EMP-378: the device wall instant, zone and offset; the run clock only when it can be read. */
    private fun now(): Pair<TimeDeclaration, TripClockReading?> {
        val device = try { clock() } catch (_: Exception) { null }
        val declared = TripDeclarations.at(wallMillis(), zone())
        val run = device?.let { TripClockReading(it.boot, it.elapsedMillis) }
            ?.takeIf { runCatching { TripRunClock(it.bootId, it.elapsedMillis) }.isSuccess }
        return declared to run
    }

    private fun envelope(attempt: EnterpriseQueueAttempt, operationId: String, declared: TimeDeclaration): TripEnvelope {
        val p = attempt.partition
        return TripEnvelope(SyncBinding.of(p.ownerAccount, p.origin, p.organizationId), attempt.enrollment.target.membershipId,
            attempt.enrollment.enrollmentId, operationId, declared)
    }

    private fun value(capture: TripCapture.Reading): MeterValue = try {
        MeterValues.parse(capture.meter.kind, capture.form, capture.raw.trim(), capture.minutes?.trim(), capture.meter.modulus)
    } catch (_: MeterDomainException) { throw TripCaptureInvalid() }

    private fun evidence(capture: TripCapture): Pair<TripReadingInput?, String?> = when (capture) {
        is TripCapture.Absent -> {
            try { MeterPresence.missing(capture.reason) } catch (_: MeterDomainException) { throw TripCaptureInvalid() }
            null to capture.reason
        }
        is TripCapture.Reading -> {
            val parsed = value(capture)
            TripReadingInput(capture.meter.meterId, capture.meter.segmentId, newId(), parsed.kind.name, parsed.units.toString()) to null
        }
    }

    private inline fun build(block: () -> EnterpriseOperation): EnterpriseOperation =
        try { block() } catch (_: TripOperationException) { throw TripCaptureInvalid() }

    suspend fun trips(account: EnterpriseQueueAccountLease, partition: EnterprisePartition): List<TripView> {
        val attempt = attempt(account, partition)
        val snapshot = store.read(attempt)
        attempt.assertCurrent()
        val book = snapshot.book ?: return emptyList()
        return TripPresentation.views(book, snapshot.entries)
    }

    /**
     * [departureRunId] names the vehicle's departure checklist run on the start (EMP-TRIP-019, B-BR-EMP-511); the server decides it.
     * [missionId] starts the planned trip of a mission whose acceptance the company confirmed (EMP-TRIP-021, B-BR-EMP-529).
     */
    suspend fun start(account: EnterpriseQueueAccountLease, context: EnterpriseContextSummary, choice: EnterpriseAssetChoice,
        label: TripAssetLabel, departure: TripCapture, departureRunId: String? = null, missionId: String? = null): String {
        val driver = context.employeeId ?: throw TripDriverUnknown()
        val partition = context.partition
        if (choice.organizationId != partition.organizationId) throw EnterpriseLocalDenied()
        val attempt = attempt(account, partition)
        if (attempt.enrollment.target.membershipId != context.membershipId) throw EnterpriseLocalDenied()
        val (reading, reason) = evidence(departure)
        val (declared, run) = now()
        val tripId = newId()
        val operationId = newId()
        val book = book(attempt)
        if (missionId != null) requireStartable(attempt, book, missionId, choice.assetId)
        // The exact local rule first (B-BR-EMP-377); the producer re-checks it inside the protected write.
        book.withStart(LocalTrip(tripId, choice.assetId, label, choice.reviewWarningAccepted, operationId, declared.occurredAt, missionId = missionId))
        val operation = build {
            TripOperations.start(envelope(attempt, operationId, declared), tripId, choice.assetId, driver, reading, reason, run, departureRunId,
                missionId)
        }
        hints.put(operationId, label, choice.reviewWarningAccepted)
        try { save(partition, operation) } finally { hints.remove(operationId) }
        return operationId
    }

    suspend fun incidents(account: EnterpriseQueueAccountLease, partition: EnterprisePartition): List<IncidentView> {
        val reports = incidentStore ?: return emptyList()
        val attempt = attempt(account, partition)
        val entries = reports.read(attempt)
        attempt.assertCurrent()
        return entries.map(IncidentOperations::view)
    }

    /** A trip report always names this driver's own active trip and its vehicle. */
    suspend fun reportIncident(account: EnterpriseQueueAccountLease, context: EnterpriseContextSummary,
        tripId: String, report: IncidentReport): String {
        val attempt = attempt(account, context.partition)
        if (incidentStore == null || !context.offersNewWork || context.employeeId == null ||
            attempt.enrollment.target.membershipId != context.membershipId) throw EnterpriseLocalDenied()
        val snapshot = store.read(attempt)
        val trip = snapshot.book?.requireBinding(context.membershipId, attempt.enrollment.enrollmentId)?.trip(tripId)
            ?: throw TripLocalException(TripLocalFailure.UNKNOWN_TRIP)
        val start = snapshot.entries[trip.startOperationId] ?: throw EnterprisePersistenceUnavailable()
        val fact = TripOperations.read(start.operation) as? TripOperationFact.Start ?: throw EnterprisePersistenceUnavailable()
        if (fact.driverEmployeeId != context.employeeId || fact.assetId != trip.assetId || fact.tripId != tripId)
            throw EnterpriseLocalDenied()
        if (!trip.open || start.acknowledgement?.result in setOf(SyncResult.ACCEPTED_FOR_REVIEW, SyncResult.REJECTED))
            throw TripLocalException(TripLocalFailure.TRIP_NOT_OPEN)
        val declared = now().first
        if (declared.occurredAt < trip.startedAt) throw TripLocalException(TripLocalFailure.BEFORE_START)
        val id = newId()
        val operation = IncidentOperations.report(envelope(attempt, id, declared), newId(), trip.assetId, tripId, report)
        attempt.assertCurrent()
        save(context.partition, operation)
        return id
    }

    suspend fun log(account: EnterpriseQueueAccountLease, partition: EnterprisePartition, tripId: String, type: TripLogbookType,
        text: String?): String {
        val attempt = attempt(account, partition)
        val book = book(attempt)
        val trip = book.trip(tripId) ?: throw TripLocalException(TripLocalFailure.UNKNOWN_TRIP)
        val (declared, _) = now()
        val operationId = newId()
        book.withEvent(tripId, operationId, declared.occurredAt)
        val note = text?.takeIf { it.isNotBlank() }
        val operation = build { TripOperations.event(envelope(attempt, operationId, declared), newId(), tripId, type.name, note, trip.startOperationId) }
        save(partition, operation)
        return operationId
    }

    suspend fun finish(account: EnterpriseQueueAccountLease, partition: EnterprisePartition, tripId: String, final: TripCapture, returnRunId: String? = null): String {
        val attempt = attempt(account, partition)
        val book = book(attempt)
        val trip = book.trip(tripId) ?: throw TripLocalException(TripLocalFailure.UNKNOWN_TRIP)
        val (reading, reason) = evidence(final)
        val (declared, run) = now()
        val operationId = newId()
        book.withFinish(tripId, operationId, declared.occurredAt)
        val operation = build { TripOperations.finish(envelope(attempt, operationId, declared), tripId, reading, reason, run, trip.startOperationId, returnRunId) }
        save(partition, operation)
        return operationId
    }

    /**
     * EMP-TRIP-021 (B-BR-EMP-529): a planned trip starts only from the company's confirmed acceptance, on the mission's own
     * vehicle, once from this device; the matrix is the inbox's own (EDR-343).
     */
    private suspend fun requireStartable(attempt: EnterpriseQueueAttempt, book: TripBook, missionId: String, assetId: String) {
        val missions = missions ?: throw MissionLocalException(MissionLocalFailure.UNKNOWN_MISSION)
        val snapshot = missions.read(attempt)
        attempt.assertCurrent()
        val now = try { clock() } catch (_: Exception) { EnterpriseDeviceClock("unknown", 0, wallMillis()) }
        val mission = MissionInboxPresentation.view(snapshot.inbox, snapshot.entries, book, now).missions
            .firstOrNull { it.missionId == missionId && it.item != null } ?: throw MissionLocalException(MissionLocalFailure.UNKNOWN_MISSION)
        if (MissionAction.START_TRIP !in mission.actions) throw MissionLocalException(mission.startBlocked ?: MissionLocalFailure.NOT_CONFIRMED)
        mission.item?.assetId?.let { if (it != assetId) throw MissionLocalException(MissionLocalFailure.WRONG_VEHICLE) }
    }

    /** EMP-TRIP-011 lifecycle command at the trip's next local revision (B-BR-EMP-530); a cancellation needs [reason]. */
    suspend fun lifecycle(account: EnterpriseQueueAccountLease, partition: EnterprisePartition, tripId: String, command: TripCommand,
        reason: String?): String {
        val attempt = attempt(account, partition)
        val book = book(attempt)
        val trip = book.trip(tripId) ?: throw TripLocalException(TripLocalFailure.UNKNOWN_TRIP)
        val (declared, _) = now()
        val operationId = newId()
        // The exact local rule first; the producer re-checks it inside the protected write.
        when (command) {
            TripCommand.PAUSE -> book.withPause(tripId, operationId, declared.occurredAt)
            TripCommand.RESUME -> book.withResume(tripId, operationId, declared.occurredAt)
            TripCommand.CANCEL -> book.withCancel(tripId, operationId, declared.occurredAt)
            else -> throw IllegalArgumentException("Not a lifecycle command")
        }
        val note = reason?.takeIf { it.isNotBlank() }
        val operation = build { TripOperations.lifecycle(envelope(attempt, operationId, declared), command, tripId, trip.nextRevision, note,
            trip.startOperationId) }
        save(partition, operation)
        return operationId
    }

    suspend fun markReady(account: EnterpriseQueueAccountLease, partition: EnterprisePartition, tripId: String): String {
        val attempt = attempt(account, partition)
        val book = book(attempt)
        val operationId = newId()
        val finish = book.withSubmission(tripId, operationId).trip(tripId)!!.finishOperationId
        val (declared, _) = now()
        val operation = build { TripOperations.submit(envelope(attempt, operationId, declared), tripId, 1, finish) }
        save(partition, operation)
        return operationId
    }

    /** B-BR-EMP-782: a note for the exact return on the screen, with the finish's own declaration (EDR-440). */
    internal suspend fun noteReturned(account: EnterpriseQueueAccountLease, context: EnterpriseContextSummary, review: TripAuthorReview,
        text: String, current: () -> Boolean): String {
        val attempt = attempt(account, context.partition)
        if (attempt.enrollment.target.membershipId != context.membershipId || !context.offersNewWork) throw EnterpriseLocalDenied()
        require(review.state == TripReviewState.RETURNED)
        val snapshot = store.read(attempt)
        val book = snapshot.book ?: throw EnterpriseLocalDenied()
        val trip = book.trip(review.tripId) ?: throw EnterpriseLocalDenied()
        val view = TripPresentation.view(trip, snapshot.entries)
        if (view.review != TripReviewLine.AWAITING_APPROVAL || trip.reviewRevision != review.revision)
            throw TripLocalException(TripLocalFailure.ALREADY_SUBMITTED)
        val finish = view.finish?.fact?.declared ?: throw TripLocalException(TripLocalFailure.NOT_FINISHED)
        val id = newId()
        book.withReturnedNote(trip.tripId, id, finish.occurredAt)
        val operation = build { TripOperations.event(envelope(attempt, id, finish), newId(), trip.tripId, TripLogbookType.NOTE.name, text, trip.startOperationId) }
        attempt.assertCurrent()
        if (!current()) throw EnterpriseLocalDenied()
        save(context.partition, operation)
        return id
    }

    /** A returned trip reuses the finish but never the identity of an earlier submission (BR-REV-002). */
    internal suspend fun resubmit(account: EnterpriseQueueAccountLease, context: EnterpriseContextSummary,
        review: TripAuthorReview, current: () -> Boolean): String {
        val attempt = attempt(account, context.partition)
        if (attempt.enrollment.target.membershipId != context.membershipId || !context.offersNewWork) throw EnterpriseLocalDenied()
        require(review.state == TripReviewState.RETURNED)
        val snapshot = store.read(attempt)
        val book = snapshot.book ?: throw EnterpriseLocalDenied()
        val trip = book.trip(review.tripId) ?: throw EnterpriseLocalDenied()
        val view = TripPresentation.view(trip, snapshot.entries)
        if (view.review != TripReviewLine.AWAITING_APPROVAL) throw TripLocalException(TripLocalFailure.ALREADY_SUBMITTED)
        // The resubmission names only the finish, so an entry on its way would arrive after the new revision (B-BR-EMP-782).
        if (view.entriesUnconfirmed) throw TripLocalException(TripLocalFailure.ENTRY_NOT_RECEIVED)
        val id = newId()
        book.withResubmission(review.tripId, id, review.revision)
        val operation = build { TripOperations.submit(envelope(attempt, id, now().first), review.tripId, review.revision, null) }
        attempt.assertCurrent()
        if (!current()) throw EnterpriseLocalDenied()
        save(context.partition, operation)
        return id
    }

    /** METER-003: a final reading below the departure or at an implausible rate is warned, never blocked. */
    fun finishWarnings(trip: TripView, final: TripCapture): List<ReadingFlag> {
        if (final !is TripCapture.Reading) return emptyList()
        val departure = ((trip.start.fact as? TripOperationFact.Start)?.evidence as? TripEvidence.Reading) ?: return emptyList()
        if (departure.meterId != final.meter.meterId || departure.segmentId != final.meter.segmentId) return emptyList()
        val value = try { value(final) } catch (_: TripCaptureInvalid) { return emptyList() }
        val startedAt = trip.trip.startedAt
        val at = Instant.ofEpochMilli(wallMillis())
        if (value.kind != departure.value.kind || !at.isAfter(startedAt)) return emptyList()
        val series = listOf(MeterSeriesEntry(MeterPoint(departure.readingId, departure.value.units, startedAt, startedAt), ReadingState.VALID))
        return MeterValidation.check(MeterPlausibility.DEFAULT, value.kind, series, MeterPoint("final", value.units, at, at)).flags
            .filter { it != ReadingFlag.FUTURE_INSTANT }
    }
    override fun toString(): String = "EnterpriseTripService(redacted)"
}

/**
 * EMP-TRIP-020 (EDR-339): this partition's own fuelings and expenses, read for the closing conference only. They are
 * grouped with a trip on the device by vehicle and interval; no reference is sent and nothing is added up.
 */
class TripRelatedRecords(
    private val fuelings: suspend (EnterpriseQueueAccountLease, EnterprisePartition) -> List<FuelingView>,
    private val expenses: suspend (EnterpriseQueueAccountLease, EnterprisePartition) -> List<ExpenseView>,
) {
    suspend fun fuelings(account: EnterpriseQueueAccountLease, partition: EnterprisePartition): List<FuelingView> = fuelings.invoke(account, partition)
    suspend fun expenses(account: EnterpriseQueueAccountLease, partition: EnterprisePartition): List<ExpenseView> = expenses.invoke(account, partition)
    override fun toString(): String = "TripRelatedRecords(redacted)"
}

/** Only the signed author's own review. A read never calls the manager's review endpoint. */
fun interface TripAuthorReviewGateway {
    suspend fun read(context: EnterpriseContextSummary, tripId: String): EnterpriseAccessResult<TripAuthorReview>
}

data class TripViewState(
    val generation: Long = 0,
    val epoch: Long? = null,
    val context: EnterpriseContextSummary? = null,
    val busy: Boolean = false,
    /** The protected book was read; an empty list then means no trip on this device. */
    val loaded: Boolean = false,
    val trips: List<TripView> = emptyList(),
    val openTripId: String? = null,
    /** The reason remains in memory only while the corresponding trip stays open. */
    val authorReview: TripAuthorReview? = null,
    val reviewFailed: EnterpriseAccessError? = null,
    /** The latest action was refused on the device (B-BR-EMP-377); nothing was saved. */
    val refusal: TripLocalFailure? = null,
    val captureInvalid: Boolean = false,
    /** The latest write failed; nothing was saved (B-BR-EMP-376). */
    val saveFailed: Boolean = false,
    val driverUnknown: Boolean = false,
    /** The operation identifier of the latest durable save, for one polite announcement. */
    val lastSaved: String? = null,
    val sendFailed: Boolean = false,
    val error: EnterpriseAccessError? = null,
    val unlockRequired: Boolean = false,
    val unrecoverable: Boolean = false,
    /** EMP-DOC-004: the partition's attachments by owning operation, each with its own label (B-BR-EMP-454). */
    val attachments: Map<String, List<AttachmentView>> = emptyMap(),
    /** The attachment index could not be read; the trips themselves are still shown. */
    val attachmentsUnavailable: Boolean = false,
    /** The latest photo was refused on the device with this reason; nothing was saved (B-BR-EMP-453). */
    val attachmentRefusal: AttachmentLocalFailure? = null,
    /** The owning operation of the latest durably saved photo, for one polite announcement. */
    val lastAttached: String? = null,
    /** EMP-TRIP-020: the conference reads related records; null lists were unreadable (said, never shown as none). */
    val relatedEnabled: Boolean = false,
    /** Null means the reports could not be read, so the timeline is incomplete. */
    val incidents: List<IncidentView>? = emptyList(),
    val fuelings: List<FuelingView>? = null,
    val expenses: List<ExpenseView>? = null,
    /** EMP-GPS-002: the partition's tracking state; null when tracking is not wired or could not be read. */
    val tracking: TrackingScreen? = null,
    /** The latest tracking action was refused on the device (B-BR-EMP-495/496); nothing was saved. */
    val trackingRefusal: TrackingLocalFailure? = null,
    /** The latest online policy read failed; the cached policy, if any, stays shown. */
    val trackingPolicyFailed: Boolean = false,
    /** EMP-TRIP-021: the missions inbox; null when it is switched off or could not be read. */
    val missions: MissionInboxView? = null,
    /** The inbox could not be read; the trips themselves are still shown. */
    val missionsUnavailable: Boolean = false,
    /** The latest mission action was refused on the device with this reason; nothing was saved. */
    val missionRefusal: MissionLocalFailure? = null,
    /** The latest refresh reached no answer or was refused; the copy and its age stayed as they were. */
    val refreshFailed: EnterpriseAccessError? = null,
    /** The latest refresh replaced the copy, for one polite announcement. */
    val refreshed: Boolean = false,
) {
    val openTrip: TripView? get() = openTripId?.let { id -> trips.firstOrNull { it.trip.tripId == id } }
    /** The device-local closing conference of one listed trip (B-BR-EMP-522..526); null when it is not listed or not enabled. */
    fun closing(tripId: String): TripClosing? {
        if (!relatedEnabled) return null
        val view = trips.firstOrNull { it.trip.tripId == tripId } ?: return null
        return TripClosings.of(view, attachments.takeUnless { attachmentsUnavailable }, fuelings, expenses)
    }
    override fun toString(): String = "TripViewState(redacted)"
}

/** EMP-GPS-002 hooks of the trip screen: the tracking service and the process's running-collector and boot facts. */
class TripTracking(val service: EnterpriseTrackingService, val running: (String) -> Boolean, val bootId: () -> String,
    /** EMP-GPS-010: the permission and notification visibility the platform reports now; null when not observed. */
    val device: () -> TrackingDevice? = { null },
    /** EMP-GPS-010: the session this process is collecting for, if any (one listener per phone). */
    val collecting: () -> String? = { null }) {
    override fun toString(): String = "TripTracking(redacted)"
}

/** One visible trip owner per screen, bound to account, epoch and background lease like "Meus ativos". */
class TripFlow(
    private val source: EnterpriseQueueSource,
    private val service: EnterpriseTripService,
    private val fence: EnterpriseSessionFence,
    /** EMP-DOC-004 photos of trip readings; absent when the attachment queue is not composed. */
    private val receipts: EnterpriseReceipts? = null,
    /** EMP-TRIP-020 closing conference sources; absent when the trip screen composes no conference. */
    private val related: TripRelatedRecords? = null,
    /** EMP-GPS-002 hooks; null when tracking is not wired. Before [deliver] so existing trailing-lambda callers stay valid. */
    private val tracking: TripTracking? = null,
    /** EMP-TRIP-021 missions inbox; absent when it is switched off (`ENTERPRISE_MISSION_UI_ENABLED`). Before [deliver] too. */
    private val missions: EnterpriseMissionService? = null,
    private val reviews: TripAuthorReviewGateway? = null,
    private val deliver: suspend (EnterpriseQueueAccountLease, EnterprisePartition) -> Unit,
) {
    private val mutable = MutableStateFlow(TripViewState())
    val state: StateFlow<TripViewState> = mutable.asStateFlow()
    private val monitor = Any()
    private var serial = 0L
    private var closed = false
    private class Owner(val token: Long, val context: EnterpriseContextSummary, val epoch: Long, val background: Long,
        var account: EnterpriseQueueAccountLease? = null)
    private var owner: Owner? = null

    private fun next(): Long = Math.addExact(serial, 1).also { serial = it }
    private fun viewCurrent(request: Owner): Boolean = synchronized(monitor) {
        !closed && owner === request && mutable.value.generation == request.token &&
            fence.epoch == request.epoch && fence.backgroundEpoch == request.background
    }
    private fun retained(request: Owner): Boolean {
        if (!viewCurrent(request)) return false
        if (runCatching { request.account?.assertCurrent() }.isFailure) return false
        return viewCurrent(request)
    }
    private fun clearLocked(error: EnterpriseAccessError? = null) {
        owner = null
        mutable.value = TripViewState(generation = next(), error = error)
    }
    fun withdraw() = synchronized(monitor) { clearLocked() }
    fun close() = synchronized(monitor) { if (!closed) { clearLocked(); closed = true } }
    fun invalidateIfStale() {
        val captured = synchronized(monitor) { owner } ?: return
        if (!retained(captured)) synchronized(monitor) { if (owner === captured) clearLocked(EnterpriseAccessError.STALE) }
    }

    /** A new generation of the current owner for a rendered gesture; transient outcomes of the previous one are dropped. */
    private fun begin(renderedEpoch: Long, generation: Long): Owner? {
        invalidateIfStale()
        return synchronized(monitor) {
            val before = owner ?: return@synchronized null
            if (closed || mutable.value.busy || before.epoch != renderedEpoch || before.token != generation ||
                fence.epoch != renderedEpoch || fence.backgroundEpoch != before.background) return@synchronized null
            val request = Owner(next(), before.context, before.epoch, before.background, before.account)
            owner = request
            mutable.value = mutable.value.copy(generation = request.token, busy = true, refusal = null, captureInvalid = false,
                saveFailed = false, driverUnknown = false, lastSaved = null, sendFailed = false, attachmentRefusal = null, lastAttached = null,
                trackingRefusal = null, trackingPolicyFailed = false, missionRefusal = null, refreshFailed = null, refreshed = false)
            request
        }
    }

    private suspend fun account(request: Owner, delivery: Boolean = false): EnterpriseQueueAccountLease {
        val account = if (delivery) source.deliveryAccount() else source.account()
        if (!account.identity.owns(request.context.partition) || account.epoch != request.epoch || account.background != request.background)
            throw EnterpriseLocalDenied()
        synchronized(monitor) { if (owner === request) request.account = account }
        return account
    }

    private suspend fun publish(request: Owner, saved: String? = null, sendFailed: Boolean = false, attached: String? = null,
        policyFailed: Boolean = false, refreshed: Boolean = false, refreshFailed: EnterpriseAccessError? = null) {
        val account = account(request)
        val trips = service.trips(account, request.context.partition)
        // EMP-TRIP-021: the inbox is read beside the trips; an unreadable copy never hides the trips.
        val inbox = missions?.let {
            try { it.inbox(account, request.context.partition) }
            catch (cancelled: CancellationException) { throw cancelled }
            catch (denied: EnterpriseLocalDenied) { throw denied }
            catch (_: Exception) { null }
        }
        // EMP-DOC-004: photos are read beside the trips; an unreadable index never hides the trips (B-BR-EMP-454).
        val photos = receipts?.takeIf { it.enabled }?.let {
            try { it.byOwner(request.context.partition) }
            catch (cancelled: CancellationException) { throw cancelled }
            catch (denied: EnterpriseLocalDenied) { throw denied }
            catch (_: Exception) { null }
        }
        // A tracking read failure never hides the trips (BR-GPS-005); the screen then shows no tracking control.
        val screen = tracking?.let { hooks ->
            try { hooks.service.screen(account, request.context.partition) }
            catch (cancelled: CancellationException) { throw cancelled }
            catch (denied: EnterpriseLocalDenied) { throw denied }
            catch (_: Exception) { null }
        }
        // EMP-TRIP-020: the same partition's own fuelings and expenses; an unreadable list is kept as unknown (null).
        suspend fun <T> readable(read: suspend () -> List<T>): List<T>? = try { read() }
            catch (cancelled: CancellationException) { throw cancelled }
            catch (denied: EnterpriseLocalDenied) { throw denied }
            catch (_: Exception) { null }
        val incidents = readable { service.incidents(account, request.context.partition) }
        val fuelings = related?.let { r -> readable { r.fuelings(account, request.context.partition) } }
        val expenses = related?.let { r -> readable { r.expenses(account, request.context.partition) } }
        if (!retained(request)) { invalidateIfStale(); return }
        synchronized(monitor) {
            if (owner !== request || !viewCurrent(request)) return
            val open = mutable.value.openTripId?.takeIf { id -> trips.any { it.trip.tripId == id } }
            mutable.value = mutable.value.copy(busy = false, loaded = true, trips = trips, openTripId = open, lastSaved = saved,
                authorReview = mutable.value.authorReview?.takeIf { decision -> decision.tripId == open &&
                    trips.any { it.trip.tripId == open && it.review == TripReviewLine.AWAITING_APPROVAL &&
                        it.trip.reviewRevision == decision.revision } },
                reviewFailed = null,
                sendFailed = sendFailed, error = null, unlockRequired = false, unrecoverable = false,
                attachments = photos ?: emptyMap(), attachmentsUnavailable = receipts?.enabled == true && photos == null, lastAttached = attached,
                relatedEnabled = related != null, fuelings = fuelings, expenses = expenses, incidents = incidents, tracking = screen,
                trackingPolicyFailed = policyFailed,
                missions = inbox, missionsUnavailable = missions != null && inbox == null, refreshed = refreshed, refreshFailed = refreshFailed)
        }
    }

    /** BR-GPS-011/012 at the opening: a recording session with no running collector is interrupted, a finished trip followed. */
    private suspend fun recoverTracking(request: Owner) {
        val hooks = tracking ?: return
        try { hooks.service.recover(account(request), request.context.partition, hooks.running, hooks.bootId(), hooks.device()) }
        catch (cancelled: CancellationException) { throw cancelled }
        catch (denied: EnterpriseLocalDenied) { throw denied }
        catch (_: Exception) { /* The checkpoint stays; the next opening tries again. */ }
    }

    private fun failed(request: Owner, failure: Exception, write: Boolean) {
        val sourceCurrent = retained(request)
        synchronized(monitor) {
            if (owner !== request || closed) return
            val current = mutable.value
            mutable.value = when {
                failure is EnterpriseLocalDenied || !sourceCurrent || !viewCurrent(request) -> { clearLocked(EnterpriseAccessError.STALE); return }
                failure is TripLocalException -> current.copy(busy = false, refusal = failure.failure)
                failure is MissionLocalException -> current.copy(busy = false, missionRefusal = failure.failure)
                failure is ReceiptSaveRefused -> current.copy(busy = false, attachmentRefusal = failure.failure)
                failure is TrackingLocalException -> current.copy(busy = false, trackingRefusal = failure.failure)
                failure is TripCaptureInvalid -> current.copy(busy = false, captureInvalid = true)
                failure is TripDriverUnknown -> current.copy(busy = false, driverUnknown = true)
                failure is EnterpriseUnlockRequired || failure is EnterpriseVaultUnrecoverable -> current.copy(busy = false, loaded = false,
                    trips = emptyList(), openTripId = null, authorReview = null, incidents = null, error = EnterpriseAccessError.UNAVAILABLE,
                    unlockRequired = failure is EnterpriseUnlockRequired, unrecoverable = failure is EnterpriseVaultUnrecoverable)
                // A failed write saved nothing and says so; the list read before it stays as it was.
                write -> current.copy(busy = false, saveFailed = true)
                else -> current.copy(busy = false, loaded = false, trips = emptyList(), openTripId = null, authorReview = null, incidents = null, error = EnterpriseAccessError.UNAVAILABLE)
            }
        }
    }

    private suspend fun perform(request: Owner, write: Boolean, block: suspend () -> Unit) {
        try { currentCoroutineContext().ensureActive(); block() }
        catch (cancelled: CancellationException) { synchronized(monitor) { if (owner === request) clearLocked() }; throw cancelled }
        catch (failure: Exception) { failed(request, failure, write) }
    }

    /** Reads the protected trip book of the exact partition; no network. */
    suspend fun open(context: EnterpriseContextSummary, renderedEpoch: Long) {
        invalidateIfStale()
        val request = synchronized(monitor) {
            if (closed || fence.epoch != renderedEpoch) return
            val created = Owner(next(), context, renderedEpoch, fence.backgroundEpoch)
            owner = created
            mutable.value = TripViewState(generation = created.token, epoch = created.epoch, context = context, busy = true)
            created
        }
        perform(request, write = false) { recoverTracking(request); publish(request) }
    }

    suspend fun reload(renderedEpoch: Long, generation: Long) {
        val request = begin(renderedEpoch, generation) ?: return
        perform(request, write = false) { publish(request) }
    }

    private suspend fun write(renderedEpoch: Long, generation: Long, action: suspend (Owner, EnterpriseQueueAccountLease) -> String) {
        val request = begin(renderedEpoch, generation) ?: return
        perform(request, write = true) {
            val saved = action(request, account(request))
            if (!retained(request)) { invalidateIfStale(); return@perform }
            publish(request, saved = saved)
        }
    }

    suspend fun start(choice: EnterpriseAssetChoice, label: TripAssetLabel, departure: TripCapture, renderedEpoch: Long, generation: Long,
        departureRunId: String? = null) =
        write(renderedEpoch, generation) { request, account -> service.start(account, request.context, choice, label, departure, departureRunId) }

    suspend fun reportIncident(tripId: String, report: IncidentReport, renderedEpoch: Long, generation: Long) =
        write(renderedEpoch, generation) { request, account -> service.reportIncident(account, request.context, tripId, report) }

    suspend fun log(tripId: String, type: TripLogbookType, text: String?, renderedEpoch: Long, generation: Long) =
        write(renderedEpoch, generation) { request, account -> service.log(account, request.context.partition, tripId, type, text) }

    suspend fun finish(tripId: String, final: TripCapture, renderedEpoch: Long, generation: Long, returnRunId: String? = null) =
        write(renderedEpoch, generation) { request, account ->
            val saved = service.finish(account, request.context.partition, tripId, final, returnRunId)
            // The session ends at the finish's own instant (B-BR-EMP-499); a failure here is retried at the next opening.
            tracking?.let { hooks ->
                try { hooks.service.follow(account, request.context.partition, tripId) }
                catch (cancelled: CancellationException) { throw cancelled }
                catch (denied: EnterpriseLocalDenied) { throw denied }
                catch (_: Exception) { }
            }
            saved
        }

    /** EMP-GPS-002: the driver's tap on "Iniciar/Retomar rastreamento" on this visible screen (B-BR-EMP-496). */
    suspend fun startTracking(tripId: String, device: TrackingDevice, renderedEpoch: Long, generation: Long,
        /** EMP-GPS-010 (B-BR-EMP-547): with a connection the policy in force is read first, in the same gesture. */
        online: Boolean = false) {
        val hooks = tracking ?: return
        val request = begin(renderedEpoch, generation) ?: return
        perform(request, write = true) {
            // A failed online read keeps the cached policy and says so, also when the tap is then refused (B-BR-EMP-547).
            val policyFailed = online && hooks.service.refreshPolicy(account(request, delivery = true), request.context) == null
            if (policyFailed) synchronized(monitor) { if (owner === request) mutable.value = mutable.value.copy(trackingPolicyFailed = true) }
            val saved = hooks.service.start(account(request), request.context, tripId, device, hooks.collecting()).records.last().operationId
            if (!retained(request)) { invalidateIfStale(); return@perform }
            publish(request, saved = saved, policyFailed = policyFailed)
        }
    }

    /** "Parar rastreamento" on the trip screen: interrupted by the driver, the trip continues (B-BR-EMP-499). */
    suspend fun stopTracking(tripId: String, renderedEpoch: Long, generation: Long) {
        val hooks = tracking ?: return
        write(renderedEpoch, generation) { request, account ->
            hooks.service.stop(account, request.context.partition, tripId).records.last().operationId
        }
    }

    /** Online only: reads the policy in force for this member and keeps it on the device (B-BR-EMP-495). */
    suspend fun refreshTrackingPolicy(renderedEpoch: Long, generation: Long) {
        val hooks = tracking ?: return
        val request = begin(renderedEpoch, generation) ?: return
        perform(request, write = false) {
            val read = hooks.service.refreshPolicy(account(request, delivery = true), request.context)
            if (!retained(request)) { invalidateIfStale(); return@perform }
            publish(request, policyFailed = read == null)
        }
    }

    suspend fun markReady(tripId: String, renderedEpoch: Long, generation: Long) =
        write(renderedEpoch, generation) { request, account -> service.markReady(account, request.context.partition, tripId) }

    /** Online only: one delivery attempt of this partition's queue, then a local re-read. */
    suspend fun sendNow(renderedEpoch: Long, generation: Long) {
        val request = begin(renderedEpoch, generation) ?: return
        perform(request, write = false) {
            val failedSend = try { deliver(account(request, delivery = true), request.context.partition); false }
            catch (cancelled: CancellationException) { throw cancelled }
            catch (denied: EnterpriseLocalDenied) { throw denied }
            catch (_: Exception) { true }
            if (!retained(request)) { invalidateIfStale(); return@perform }
            publish(request, sendFailed = failedSend)
        }
    }

    /** EMP-DOC-004: seals [draft] beside the record [ownerOperationId] of the visible partition (EDR-293). */
    suspend fun attach(ownerOperationId: String, target: AttachmentTarget, draft: ReceiptDraft, renderedEpoch: Long, generation: Long) {
        val request = begin(renderedEpoch, generation) ?: return
        perform(request, write = true) {
            val photos = receipts ?: throw ReceiptSaveRefused(AttachmentLocalFailure.DISABLED)
            // The record's own partition: the capture is refused unless its operation is queued there (BR-OFFL-003).
            photos.save(request.context.partition, ownerOperationId, target, draft)
            if (!retained(request)) { invalidateIfStale(); return@perform }
            publish(request, attached = ownerOperationId)
        }
    }

    /** EMP-TRIP-021: a planned trip of [missionId] (B-BR-EMP-529), with the departure run of EMP-TRIP-019 when one is named. */
    suspend fun startMission(missionId: String, choice: EnterpriseAssetChoice, label: TripAssetLabel, departure: TripCapture, renderedEpoch: Long,
        generation: Long, departureRunId: String? = null) = write(renderedEpoch, generation) { request, account ->
        service.start(account, request.context, choice, label, departure, departureRunId, missionId)
    }

    /**
     * EMP-TRIP-011 pause, resume or cancel of the visible partition's trip (B-BR-EMP-530). A pause suspends and a cancellation
     * ends the trip's recording session at the command's own instant (EMP-GPS-002 follow); a failure there is retried at the
     * next opening, like the finish's.
     */
    suspend fun lifecycle(tripId: String, command: TripCommand, reason: String?, renderedEpoch: Long, generation: Long) =
        write(renderedEpoch, generation) { request, account ->
            val saved = service.lifecycle(account, request.context.partition, tripId, command, reason)
            if (command != TripCommand.RESUME) tracking?.let { hooks ->
                try { hooks.service.follow(account, request.context.partition, tripId) }
                catch (cancelled: CancellationException) { throw cancelled }
                catch (denied: EnterpriseLocalDenied) { throw denied }
                catch (_: Exception) { }
            }
            saved
        }

    /** Offline answer to an assigned mission (B-BR-EMP-528). */
    suspend fun respond(missionId: String, response: TripMissionResponse, reason: String?, renderedEpoch: Long, generation: Long) =
        write(renderedEpoch, generation) { request, account ->
            (missions ?: throw MissionLocalException(MissionLocalFailure.UNKNOWN_MISSION)).respond(account, request.context, missionId, response, reason)
        }

    /** Online only: the own list replaces the copy; a failure keeps it and its age and says so (B-BR-EMP-527). */
    suspend fun refreshMissions(renderedEpoch: Long, generation: Long) {
        val request = begin(renderedEpoch, generation) ?: return
        perform(request, write = false) {
            val service = missions ?: throw MissionLocalException(MissionLocalFailure.UNKNOWN_MISSION)
            val failure = try { service.refresh(account(request), request.context); null }
            catch (unreachable: MissionUnreachable) { unreachable.error }
            if (!retained(request)) { invalidateIfStale(); return@perform }
            publish(request, refreshed = failure == null, refreshFailed = failure)
        }
    }

    /** An explicit resubmission rereads the exact return. A stale tap never acknowledges a changed decision. */
    suspend fun review(tripId: String, resubmitRevision: Long?, renderedEpoch: Long, generation: Long) {
        val gateway = reviews ?: return
        val screen = mutable.value
        val open = screen.openTrip?.takeIf { it.trip.tripId == tripId && it.review == TripReviewLine.AWAITING_APPROVAL } ?: return
        val previous = screen.authorReview
        if (resubmitRevision != null && (previous?.state != TripReviewState.RETURNED || previous.tripId != tripId ||
                previous.revision != resubmitRevision || screen.context?.offersNewWork != true)) return
        val request = begin(renderedEpoch, generation) ?: return
        perform(request, write = resubmitRevision != null) {
            val lease = account(request)
            val answer = try { gateway.read(request.context, tripId) }
                catch (cancelled: CancellationException) { throw cancelled }
                catch (_: Exception) { EnterpriseAccessResult.Err(EnterpriseAccessError.UNAVAILABLE) }
            if (!retained(request)) { invalidateIfStale(); return@perform }
            val decision = (answer as? EnterpriseAccessResult.Ok)?.value?.takeIf {
                it.tripId == tripId && it.revision == open.trip.reviewRevision &&
                    (previous == null || it == previous || it.sequence > previous.sequence)
            }
            val submit = resubmitRevision != null && decision != null && decision == previous
            synchronized(monitor) {
                if (!viewCurrent(request)) return@perform
                val visible = mutable.value.openTripId == tripId
                if (!visible || !submit) {
                    val error = if (visible && decision == null) (answer as? EnterpriseAccessResult.Err)?.error
                        ?: EnterpriseAccessError.UNAVAILABLE else null
                    mutable.value = mutable.value.copy(busy = false, authorReview = decision?.takeIf { visible }, reviewFailed = error)
                    return@perform
                }
            }
            val saved = service.resubmit(lease, request.context, requireNotNull(decision)) {
                retained(request) && mutable.value.openTripId == tripId
            }
            if (retained(request)) publish(request, saved = saved) else invalidateIfStale()
        }
    }

    /** Offline like any entry; only while the return of this exact revision is on the screen (B-BR-EMP-782). */
    suspend fun note(tripId: String, text: String, renderedEpoch: Long, generation: Long) {
        val screen = mutable.value
        val decision = screen.authorReview?.takeIf { it.tripId == tripId && it.state == TripReviewState.RETURNED } ?: return
        if (text.isBlank() || screen.openTripId != tripId || screen.context?.offersNewWork != true) return
        write(renderedEpoch, generation) { request, account ->
            service.noteReturned(account, request.context, decision, text) { retained(request) && mutable.value.openTripId == tripId }
        }
    }

    fun openTrip(tripId: String?, renderedEpoch: Long, generation: Long) {
        invalidateIfStale()
        synchronized(monitor) {
            val current = owner ?: return
            if (closed || current.epoch != renderedEpoch || current.token != generation || fence.epoch != renderedEpoch) return
            if (tripId != null && mutable.value.trips.none { it.trip.tripId == tripId }) return
            mutable.value = mutable.value.copy(openTripId = tripId, authorReview = null, reviewFailed = null)
        }
    }

    fun finishWarnings(tripId: String, final: TripCapture): List<ReadingFlag> =
        mutable.value.trips.firstOrNull { it.trip.tripId == tripId }?.let { service.finishWarnings(it, final) } ?: emptyList()
}
