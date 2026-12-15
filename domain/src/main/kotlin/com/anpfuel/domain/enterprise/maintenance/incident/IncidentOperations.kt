package com.anpfuel.domain.enterprise.maintenance.incident

import com.anpfuel.domain.enterprise.EnterpriseTime
import com.anpfuel.domain.enterprise.TimeDeclaration
import com.anpfuel.domain.enterprise.sync.CanonicalJson
import com.anpfuel.domain.enterprise.sync.EnterpriseOperation
import com.anpfuel.domain.enterprise.sync.EnterpriseQueueEntry
import com.anpfuel.domain.enterprise.sync.EnterpriseSyncProjection
import com.anpfuel.domain.enterprise.sync.EnterpriseSyncStatus
import com.anpfuel.domain.enterprise.sync.SyncJson
import com.anpfuel.domain.enterprise.trip.TripEnvelope

/** EMP-CHECK-003. A report owns its text and optional photo targets separately from trip events. */
class IncidentFact(val operationId: String, val reportId: String, val assetId: String, val tripId: String?,
    val declared: TimeDeclaration, val report: IncidentReport) {
    override fun toString(): String = "IncidentFact(redacted)"
}

class IncidentView(val fact: IncidentFact, val sync: EnterpriseSyncStatus, val code: String?) {
    override fun toString(): String = "IncidentView(redacted)"
}

/** B-BR-EMP-369..372. An unavailable trip is retried by the intake. Pictures have their own delivery. */
object IncidentOperations {
    const val TYPE = "check.incident.report"
    private const val ENTITY = "incident_report"
    private val keys = setOf("report_type", "incident_kind", "asset_id", "trip_id", "description", "location", "blocks_use")
    private fun id(raw: String): String = raw.also { require(Incident.canonicalId(it)) }
    private fun text(value: String?) = value?.let { SyncJson.Text(it) } ?: SyncJson.Null

    fun report(envelope: TripEnvelope, reportId: String, assetId: String, tripId: String?, draft: IncidentReport): EnterpriseOperation {
        val declared = envelope.declared
        val payload = SyncJson.Object(mapOf(
            "report_type" to text(draft.type.name), "incident_kind" to text(draft.kind?.name),
            "asset_id" to text(id(assetId)), "trip_id" to text(tripId?.let(::id)),
            "description" to text(draft.description), "location" to text(draft.location), "blocks_use" to SyncJson.Bool(draft.blocksUse),
        ))
        val root = SyncJson.Object(mapOf(
            "schema_version" to SyncJson.Integer("1"), "operation_id" to text(envelope.operationId),
            "owner_account_id" to text(envelope.binding.ownerAccountId), "api_origin" to text(envelope.binding.apiOrigin),
            "org_id" to text(envelope.binding.organizationId), "membership_id" to text(envelope.membershipId),
            "enrollment_id" to text(envelope.enrollmentId), "type" to text(TYPE), "operation_schema" to SyncJson.Integer("1"),
            "entity" to SyncJson.Object(mapOf("type" to text(ENTITY), "id" to text(id(reportId)), "expected_revision" to SyncJson.Null)),
            "occurred_at" to text(EnterpriseTime.formatInstant(declared.occurredAt)), "entry_zone" to text(declared.entryZone),
            "device_offset_seconds" to SyncJson.Integer(declared.deviceOffsetSeconds.toString()),
            "depends_on" to SyncJson.Array(emptyList()), "soft_references" to SyncJson.Array(emptyList()),
            "attachments" to SyncJson.Array(emptyList()), "payload" to payload,
        ))
        return EnterpriseOperation.seal(CanonicalJson.encode(root, CanonicalJson.MAX_OPERATION_DEPTH), envelope.binding)
    }

    fun read(operation: EnterpriseOperation): IncidentFact {
        val entity = operation.entity
        require(operation.type == TYPE && operation.supportsSchema && entity.reference.type == ENTITY && entity.expectedRevision == null)
        require(operation.dependsOn.size <= 1 && operation.softReferences.isEmpty() && operation.attachments.isEmpty())
        val values = operation.payload.fields
        require(values.keys == keys)
        fun field(key: String): String? = when (val field = values.getValue(key)) {
            SyncJson.Null -> null
            is SyncJson.Text -> field.value
            else -> throw IllegalArgumentException("Invalid incident field")
        }
        val kind = field("incident_kind")
        require(kind == null || kind.isNotEmpty())
        val report = IncidentReport.draft(requireNotNull(field("report_type")), kind, requireNotNull(field("description")),
            field("location"), requireNotNull(values["blocks_use"] as? SyncJson.Bool).value)
        return IncidentFact(operation.operationId, id(entity.reference.id), id(requireNotNull(field("asset_id"))),
            field("trip_id")?.let(::id), operation.declaration, report)
    }

    fun view(entry: EnterpriseQueueEntry) = IncidentView(read(entry.operation),
        EnterpriseSyncProjection.status(EnterpriseSyncProjection.item(entry)), entry.acknowledgement?.code)
}
