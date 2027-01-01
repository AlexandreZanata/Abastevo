package com.anpfuel.domain.contract

import com.anpfuel.domain.enterprise.sync.EnterpriseOperation
import com.anpfuel.domain.enterprise.sync.EnterpriseQueueEntry
import com.anpfuel.domain.enterprise.sync.EnterpriseQueueOrdering
import com.anpfuel.domain.enterprise.sync.EnterpriseRevocationClass
import com.anpfuel.domain.enterprise.sync.OperationAcknowledgement
import com.anpfuel.domain.enterprise.sync.RevocationCleanup
import com.anpfuel.domain.enterprise.sync.SyncBinding
import org.junit.jupiter.api.Test

/** The end of an access and the order of linked records, against contracts/lean/Abastevo/Rules/Emp5Revocation.lean. */
class LeanEmp5QueueContractTest {
    private val origin = "https://sync.example.invalid"
    private val start = "2026-11-13T00:00:00Z"

    private fun id(n: Long): String = "7b0e2a54-0000-4000-8000-" + n.toString().padStart(12, '0')
    private fun number(id: String): Long = id.takeLast(12).toLong()

    @Suppress("UNCHECKED_CAST")
    private fun rows(raw: Any?): List<Map<String, Any?>> = raw as List<Map<String, Any?>>

    private fun operation(n: Long, creates: Long = 905, names: List<Long> = emptyList(),
        depends: List<Long> = emptyList()): EnterpriseOperation {
        val parents = depends.joinToString(",") { "\"${id(it)}\"" }
        val references = names.joinToString(",") { """{"type":"record","id":"${id(it)}"}""" }
        val raw = """{"schema_version":1,"operation_id":"${id(n)}","owner_account_id":"${id(901)}",""" +
            """"api_origin":"$origin","org_id":"${id(902)}","membership_id":"${id(903)}",""" +
            """"enrollment_id":"${id(904)}","type":"validation.queue","operation_schema":1,""" +
            """"entity":{"type":"record","id":"${id(creates)}","expected_revision":null},""" +
            """"occurred_at":"$start","entry_zone":"UTC","device_offset_seconds":0,"depends_on":[$parents],""" +
            """"soft_references":[$references],"attachments":[],"payload":{"value":"synthetic"}}"""
        return EnterpriseOperation.seal(raw.toByteArray(), SyncBinding.of(id(901), origin, id(902)))
    }

    private fun entry(n: Long, answer: String?): EnterpriseQueueEntry {
        val operation = operation(n)
        val (result, code, tail) = when (answer) {
            null -> return EnterpriseQueueEntry(operation)
            "ACCEPTED" -> Triple(answer, "null", """"entity_revision":1,"review_item_id":null""")
            "ACCEPTED_FOR_REVIEW" -> Triple(answer, "\"PERMISSION_CHANGED\"",
                """"entity_revision":null,"review_item_id":"${id(906)}"""")
            else -> Triple("REJECTED", "\"$answer\"", """"entity_revision":null,"review_item_id":null""")
        }
        val raw = """{"schema_version":1,"operation_id":"${operation.operationId}",""" +
            """"payload_digest":"${operation.payloadDigest}",""" +
            """"result":"$result","code":$code,$tail,"warnings":[],"received_at":"$start"}"""
        return EnterpriseQueueEntry(operation, acknowledgement = OperationAcknowledgement.parse(raw.toByteArray(),
            operation))
    }

    /** B-BR-EMP-538 and 539: work that was not sent is delivered before it is erased,
        unless the company revoked the phone. */
    @Test
    fun theEndOfAnAccess() = LeanContract.replay("emp5/revocation") { input ->
        val facts = RevocationCleanup.facts((input["entries"] as List<*>).mapIndexed { n,
            answer -> entry(n + 1L, answer as String?) })
        val action = RevocationCleanup.decide(EnterpriseRevocationClass.valueOf(input["class"] as String), facts)
        val state = try {
            RevocationCleanup.state(action, input["verified"] as Boolean).name
        } catch (_: IllegalArgumentException) {
            "REFUSED"
        }
        mapOf("unsent" to facts.unsent.toLong(), "closed" to facts.windowClosed, "state" to state)
    }

    /** B-BR-EMP-541: a record leaves after the local records that it names. */
    @Test
    fun theOrderOfLinkedRecords() = LeanContract.replay("emp5/reference-order") { input ->
        fun numbers(raw: Any?) = (raw as List<*>).map { it as Long }
        val operations = rows(input["operations"]).map {
            operation(it["id"] as Long, it["creates"] as Long, numbers(it["names"]), numbers(it["depends"]))
        }
        val result = EnterpriseQueueOrdering.order(operations, EnterpriseQueueOrdering.localReferences(operations))
        mapOf("order" to result.ordered.map { number(it.operationId) },
            "blocked" to result.cycleBlocked.map { number(it) })
    }
}
