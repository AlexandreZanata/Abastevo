package com.anpfuel.domain.contract

import com.anpfuel.domain.enterprise.EnterpriseDeviceClock
import com.anpfuel.domain.enterprise.sync.EnterpriseOperation
import com.anpfuel.domain.enterprise.sync.EnterpriseQueueEntry
import com.anpfuel.domain.enterprise.sync.EnterpriseQueueOrdering
import com.anpfuel.domain.enterprise.sync.EnterpriseQueueStats
import com.anpfuel.domain.enterprise.sync.EnterpriseSyncProjection
import com.anpfuel.domain.enterprise.sync.OperationAcknowledgement
import com.anpfuel.domain.enterprise.sync.QueueRetryPolicy
import com.anpfuel.domain.enterprise.sync.QueueRetryState
import com.anpfuel.domain.enterprise.sync.ReviewResolution
import com.anpfuel.domain.enterprise.sync.ReviewResolutionSnapshot
import com.anpfuel.domain.enterprise.sync.SyncBinding
import java.time.Instant
import org.junit.jupiter.api.Test

/** The work that a phone keeps until the server answers, against contracts/lean/Abastevo/Rules/Emp1Queue.lean. */
class LeanEmp1QueueContractTest {
    private val origin = "https://sync.example.invalid"
    private val start: Instant = Instant.parse("2026-11-13T00:00:00Z")

    private fun id(n: Long): String = "7b0e2a54-0000-4000-8000-" + n.toString().padStart(12, '0')
    private fun number(id: String): Long = id.takeLast(12).toLong()
    private fun Map<String, Any?>.long(key: String): Long = this[key] as Long

    @Suppress("UNCHECKED_CAST")
    private fun rows(raw: Any?): List<Map<String, Any?>> = raw as List<Map<String, Any?>>

    private fun operation(n: Long, depends: List<Long> = emptyList(), files: Long = 0): EnterpriseOperation {
        val parents = depends.joinToString(",") { "\"${id(it)}\"" }
        val attachments = (1..files).joinToString(",") { file ->
            """{"id":"${id(n * 1000 + file)}","sha256":"${"0".repeat(64)}","bytes":10,"mime":"image/png"}"""
        }
        val raw = """{"schema_version":1,"operation_id":"${id(n)}","owner_account_id":"${id(901)}",""" +
            """"api_origin":"$origin","org_id":"${id(902)}","membership_id":"${id(903)}",""" +
            """"enrollment_id":"${id(904)}","type":"validation.queue","operation_schema":1,""" +
            """"entity":{"type":"record","id":"${id(905)}","expected_revision":null},""" +
            """"occurred_at":"$start","entry_zone":"UTC","device_offset_seconds":0,"depends_on":[$parents],""" +
            """"soft_references":[],"attachments":[$attachments],"payload":{"value":"synthetic"}}"""
        return EnterpriseOperation.seal(raw.toByteArray(), SyncBinding.of(id(901), origin, id(902)))
    }

    /** B-BR-EMP-119: parents first, each operation once, a circle held back. */
    @Test
    fun theOrderOfTheQueue() = LeanContract.replay("emp1/queue-order") { input ->
        val near = mutableMapOf<String, Set<String>>()
        val operations = rows(input["operations"]).map { row ->
            val parents = (row["near"] as List<*>).map { id(it as Long) }.toSet()
            if (parents.isNotEmpty()) near[id(row.long("id"))] = parents
            operation(row.long("id"), (row["depends"] as List<*>).map { it as Long })
        }
        val result = EnterpriseQueueOrdering.order(operations, near)
        mapOf(
            "order" to result.ordered.map { number(it.operationId) },
            "blocked" to result.cycleBlocked.map { number(it) },
        )
    }

    /** B-BR-EMP-120: how long the phone waits after a failure. */
    @Test
    fun theWaitAfterAFailure() = LeanContract.replay("emp1/queue-retry") { input ->
        val policy = QueueRetryPolicy()
        val wait: Long? = try {
            policy.delayMillis(input.long("failures"), { input.long("sample") }, input["asked"] as Long?)
        } catch (_: IllegalArgumentException) {
            null
        }
        mapOf("wait" to wait, "next" to policy.nextAttempts(input.long("failures")))
    }

    /** B-BR-EMP-120 and 130: when a wait is over, and when the phone warns about its space. */
    @Test
    fun theEndOfAWaitAndTheWarning() = LeanContract.replay("emp1/queue-due") { input ->
        fun clock(boot: Long, elapsed: Long) = EnterpriseDeviceClock("boot-$boot", elapsed, 10_000)
        val since = (input["since"] as Map<*, *>?)?.let { clock(it["boot"] as Long, it["elapsed"] as Long) }
        val state = QueueRetryState(if (since == null) 0 else 1, since, input.long("wait"))
        mapOf(
            "due" to state.isDue(clock(input.long("boot"), input.long("elapsed"))),
            "pressure" to EnterpriseQueueStats.underPressure(input.long("entries").toInt(), input.long("bytes")),
        )
    }

    private fun entry(n: Long, row: Map<String, Any?>): EnterpriseQueueEntry {
        val operation = operation(n, files = row.long("files"))
        val receipt = (row["answer"] as String?)?.let { answer ->
            val (code, revision, review) = when (answer) {
                "ACCEPTED" -> Triple("null", "1", "null")
                "REJECTED" -> Triple("\"MALFORMED\"", "null", "null")
                else -> Triple("\"PERMISSION_CHANGED\"", "null", "\"${id(906)}\"")
            }
            val raw = """{"schema_version":1,"operation_id":"${operation.operationId}",""" +
                """"payload_digest":"${operation.payloadDigest}","result":"$answer","code":$code,""" +
                """"entity_revision":$revision,"review_item_id":$review,"warnings":[],""" +
                """"received_at":"${start.plusSeconds(row.long("answeredAt"))}"}"""
            OperationAcknowledgement.parse(raw.toByteArray(), operation)
        }
        val decision = (row["decision"] as String?)?.let { outcome ->
            ReviewResolution.create(
                ReviewResolutionSnapshot(
                    operation.operationId, operation.payloadDigest, id(906), id(907), 2, outcome, "Synthetic decision",
                    start.plusSeconds(row.long("decidedAt")).toString(), if (outcome == "ACCEPTED") 1 else null,
                ),
            )
        }
        return EnterpriseQueueEntry(operation, acknowledgement = receipt, dismissedRejected = row["hidden"] as Boolean,
            resolution = decision)
    }

    /** B-BR-EMP-123, 127, 130 and 167: what the screen may say about each record, and how they are counted. */
    @Test
    fun theStateOfEachRecord() = LeanContract.replay("emp1/queue-status") { input ->
        val items = try {
            rows(input["items"]).mapIndexed { n, row -> EnterpriseSyncProjection.item(entry(n + 1L, row)) }
        } catch (_: IllegalArgumentException) {
            null
        }
        if (items == null) {
            "INVALID"
        } else {
            val t = EnterpriseSyncProjection.totals(items, EnterpriseQueueStats(0, 0, 0, 0, 0))
            mapOf(
                "states" to items.map { it.status.name },
                "sending" to items.map { EnterpriseSyncProjection.status(it, sending = true).name },
                "pending" to items.map { it.pending },
                "totals" to listOf(
                    t.totalCount.toLong(), t.pendingCount.toLong(), t.savedCount.toLong(), t.reviewCount.toLong(),
                    t.rejectedCount.toLong(), t.acceptedCount.toLong(), t.hiddenRejectedCount.toLong(),
                    t.declaredAttachmentCount, t.unconfirmedAttachmentCount,
                    t.latestConfirmedReceiptAt?.let { it.epochSecond - start.epochSecond } ?: 0L,
                ),
            )
        }
    }
}
