package com.anpfuel.domain.enterprise.maintenance.incident

import com.anpfuel.domain.enterprise.EnterpriseTime
import com.anpfuel.domain.enterprise.TimeDeclaration
import com.anpfuel.domain.enterprise.sync.*
import com.anpfuel.domain.enterprise.trip.TripEnvelope
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

/** B-BR-EMP-369/371. A report is a separate signed fact, with no copy in the logbook. */
class EnterpriseIncidentOperationsTest {
    private fun id(n: Int) = "7d000000-0000-4000-8000-" + n.toString().padStart(12, '0')
    private val binding = SyncBinding.of(id(1), "https://api.example.invalid", id(2))
    private val envelope = TripEnvelope(binding, id(3), id(4), id(5),
        TimeDeclaration(EnterpriseTime.parseInstant("2026-11-15T12:00:00Z"), "UTC", 0))
    private val damage = IncidentReport.draft("DAMAGE", null, "Risco superficial na porta", "Porta direita", false)

    @Test fun `the signed damage survives reopening and redacts its free text`() {
        val op = IncidentOperations.report(envelope, id(6), id(7), id(8), damage)
        val restored = EnterpriseOperation.parse(op.canonicalBytes, binding)
        val fact = IncidentOperations.read(restored)
        assertEquals("check.incident.report", restored.type)
        assertEquals("incident_report", restored.entity.reference.type)
        assertEquals(listOf(id(5), id(6), id(7), id(8)), listOf(fact.operationId, fact.reportId, fact.assetId, fact.tripId))
        assertEquals(envelope.declared, fact.declared)
        assertTrue(restored.dependsOn.isEmpty() && restored.softReferences.isEmpty() && restored.attachments.isEmpty())
        assertTrue(restored.payload.fields["incident_kind"] === SyncJson.Null)
        assertEquals(damage.description, fact.report.description)
        assertEquals(damage.location, fact.report.location)
        assertFalse(fact.report.blocksUse)
        assertFalse(fact.toString().contains(damage.description))
    }

    @Test fun `all five incidents require their own kind and optional fields stay null`() {
        for (kind in IncidentKind.entries) {
            val incident = IncidentReport.draft("INCIDENT", kind.name, "Teste sintético", null, true)
            val op = IncidentOperations.report(envelope, id(6), id(7), null, incident)
            val fact = IncidentOperations.read(op)
            assertEquals(kind, fact.report.kind)
            assertTrue(fact.report.blocksUse)
            assertNull(fact.tripId)
            assertNull(fact.report.location)
        }
    }

    @Test fun `a wrong kind, extra sensitive field or missing answer is refused`() {
        val op = IncidentOperations.report(envelope, id(6), id(7), id(8), damage)
        fun bad(fields: Map<String, SyncJson>) {
            val root = CanonicalJson.parse(op.canonicalBytes, maxDepth = CanonicalJson.MAX_OPERATION_DEPTH) as SyncJson.Object
            val bytes = CanonicalJson.encode(SyncJson.Object(root.fields.minus("payload_digest") + ("payload" to SyncJson.Object(fields))),
                CanonicalJson.MAX_OPERATION_DEPTH)
            val malformed = EnterpriseOperation.seal(bytes, binding)
            assertThrows(IllegalArgumentException::class.java) { IncidentOperations.read(malformed) }
        }
        bad(op.payload.fields + ("incident_kind" to SyncJson.Text("BREAKDOWN")))
        bad(op.payload.fields + ("incident_kind" to SyncJson.Text("")))
        bad(op.payload.fields + ("amount" to SyncJson.Text("1")))
        bad(op.payload.fields + ("blocks_use" to SyncJson.Null))
        bad(op.payload.fields.minus("blocks_use"))
        bad(op.payload.fields + ("description" to SyncJson.Text(" ")))
    }
}
