package com.anpfuel.domain.enterprise.meter

import com.anpfuel.domain.enterprise.EnterprisePartition
import com.anpfuel.domain.enterprise.EnterpriseTime
import com.anpfuel.domain.enterprise.TimeDeclaration
import com.anpfuel.domain.enterprise.sync.CanonicalJson
import com.anpfuel.domain.enterprise.sync.EnterpriseOperation
import com.anpfuel.domain.enterprise.sync.EnterpriseQueueEntry
import com.anpfuel.domain.enterprise.sync.EnterpriseSyncProjection
import com.anpfuel.domain.enterprise.sync.EnterpriseSyncStatus
import com.anpfuel.domain.enterprise.sync.SyncBinding
import com.anpfuel.domain.enterprise.sync.SyncJson
import com.anpfuel.domain.enterprise.sync.SyncProtocolException

/*
 * A reading taken apart from a trip or a fueling (JRN-07, B-BR-EMP-643, EDR-405): the exact schema 1 payload of
 * `meter.reading.record`, pinned by contracts/testdata/enterprise/meter/meter-reading-record-v1.psv.
 */

/** The envelope facts of one device-produced reading; the binding is the creation partition (BR-OFFL-003). */
class MeterReadingEnvelope(val binding: SyncBinding, val membershipId: String, val enrollmentId: String, val operationId: String,
    val declared: TimeDeclaration) {
    override fun toString(): String = "EnterpriseMeterReadingEnvelope(redacted)"
}

/** One decoded `meter.reading.record`; it proves only its own shape, never acceptance. */
class MeterReadingFact(val operationId: String, val declared: TimeDeclaration, val readingId: String, val assetId: String,
    val meterId: String, val segmentId: String, val value: MeterValue) {
    override fun toString(): String = "EnterpriseMeterReadingFact(redacted)"
}

private fun refused() = MeterDomainException()
private fun id(raw: String): String = try { EnterprisePartition.requireId(raw) } catch (_: IllegalArgumentException) { throw refused() }
private fun text(value: String) = SyncJson.Text(value)

object MeterReadingOperations {
    const val RECORD = "meter.reading.record"
    const val ENTITY = "meter_reading"
    /** Typed by the member; the server refuses every other method until its own producer exists. */
    private const val METHOD = "TYPED"
    private val KEYS = setOf("asset_id", "meter_id", "segment_id", "kind", "value", "method")

    fun record(envelope: MeterReadingEnvelope, readingId: String, assetId: String, meterId: String, segmentId: String,
        value: MeterValue): EnterpriseOperation {
        val entity = id(readingId)
        val payload = mapOf("asset_id" to text(id(assetId)), "meter_id" to text(id(meterId)), "segment_id" to text(id(segmentId)),
            "kind" to text(value.kind.name), "value" to text(value.units.toString()), "method" to text(METHOD))
        return try {
            val declared = envelope.declared
            val root = SyncJson.Object(mapOf(
                "schema_version" to SyncJson.Integer("1"), "operation_id" to text(envelope.operationId),
                "owner_account_id" to text(envelope.binding.ownerAccountId), "api_origin" to text(envelope.binding.apiOrigin),
                "org_id" to text(envelope.binding.organizationId), "membership_id" to text(envelope.membershipId),
                "enrollment_id" to text(envelope.enrollmentId), "type" to text(RECORD), "operation_schema" to SyncJson.Integer("1"),
                "entity" to SyncJson.Object(mapOf("type" to text(ENTITY), "id" to text(entity), "expected_revision" to SyncJson.Null)),
                "occurred_at" to text(EnterpriseTime.formatInstant(declared.occurredAt)), "entry_zone" to text(declared.entryZone),
                "device_offset_seconds" to SyncJson.Integer(declared.deviceOffsetSeconds.toString()),
                "depends_on" to SyncJson.Array(emptyList()), "soft_references" to SyncJson.Array(emptyList()),
                "attachments" to SyncJson.Array(emptyList()), "payload" to SyncJson.Object(payload),
            ))
            EnterpriseOperation.seal(CanonicalJson.encode(root, CanonicalJson.MAX_OPERATION_DEPTH), envelope.binding)
        } catch (_: SyncProtocolException) { throw refused() }
    }

    /** Strict decode of a device reading; anything the intake would not read is refused. */
    fun read(operation: EnterpriseOperation): MeterReadingFact {
        val entity = operation.entity
        val fields = operation.payload.fields
        if (operation.type != RECORD || !operation.supportsSchema || entity.reference.type != ENTITY || entity.expectedRevision != null ||
            fields.keys != KEYS || operation.attachments.isNotEmpty() || operation.softReferences.isNotEmpty() || operation.dependsOn.isNotEmpty()) throw refused()
        fun field(key: String): String = (fields[key] as? SyncJson.Text)?.value ?: throw refused()
        if (field("method") != METHOD) throw refused()
        return MeterReadingFact(operation.operationId, operation.declaration, entity.reference.id, id(field("asset_id")), id(field("meter_id")),
            id(field("segment_id")), MeterValues.parse(MeterKind.parse(field("kind")), MeterEntryForm.BASE, field("value")))
    }
}

/** One saved reading with the state its own retained receipt proves. */
class MeterReadingView(val fact: MeterReadingFact, val sync: EnterpriseSyncStatus, val code: String?) {
    override fun toString(): String = "EnterpriseMeterReadingView(redacted)"
}

object MeterReadingPresentation {
    /** Only `meter.reading.record` entries; newest first, equal instants by reading identifier. */
    fun views(entries: List<EnterpriseQueueEntry>): List<MeterReadingView> = entries.filter { it.operation.type == MeterReadingOperations.RECORD }
        .map { entry -> MeterReadingView(MeterReadingOperations.read(entry.operation),
            EnterpriseSyncProjection.status(EnterpriseSyncProjection.item(entry)), entry.acknowledgement?.code) }
        .sortedWith(compareByDescending<MeterReadingView> { it.fact.declared.occurredAt }.thenBy { it.fact.readingId })
}

object MeterReadingHints {
    /** True when [raw] is lower than the last reading this device kept for the same meter segment; a hint, never a refusal. */
    fun belowLast(readings: List<MeterReadingView>, meterId: String, segmentId: String, kind: MeterKind, raw: String): Boolean {
        val last = readings.firstOrNull { it.sync != EnterpriseSyncStatus.REJECTED && it.fact.meterId == meterId && it.fact.segmentId == segmentId } ?: return false
        val value = try { MeterValues.typed(kind, raw) } catch (_: MeterDomainException) { return false }
        return value.kind == last.fact.value.kind && value.units < last.fact.value.units
    }
}
