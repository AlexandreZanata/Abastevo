package com.anpfuel.domain.contract

import com.anpfuel.domain.enterprise.TimeDeclaration
import com.anpfuel.domain.enterprise.expense.ExpenseEnvelope
import com.anpfuel.domain.enterprise.expense.ExpenseOperationException
import com.anpfuel.domain.enterprise.expense.ExpenseOperations
import com.anpfuel.domain.enterprise.expense.ExpensePresentation
import com.anpfuel.domain.enterprise.fueling.FuelingEntry
import com.anpfuel.domain.enterprise.sync.EnterpriseOperation
import com.anpfuel.domain.enterprise.sync.EnterpriseQueueEntry
import com.anpfuel.domain.enterprise.sync.OperationAcknowledgement
import com.anpfuel.domain.enterprise.sync.ReviewResolution
import com.anpfuel.domain.enterprise.sync.ReviewResolutionSnapshot
import com.anpfuel.domain.enterprise.sync.SyncBinding
import java.time.Instant
import org.junit.jupiter.api.Test

/** An expense that a driver writes on the phone, against contracts/lean/Abastevo/Rules/Emp5Expense.lean. */
class LeanEmp5ExpenseContractTest {
    private val origin = "https://sync.example.invalid"
    private val start: Instant = Instant.parse("2026-11-13T00:00:00Z")
    private val binding = SyncBinding.of(id(901), origin, id(902))

    private fun id(n: Long): String = "7b0e2a54-0000-4000-8000-" + n.toString().padStart(12, '0')

    /** B-BR-EMP-519: the text of an amount becomes exactly its centavos, or nothing. */
    @Test
    fun theTextOfAnAmount() = LeanContract.replay("emp5/expense-amount") { input ->
        FuelingEntry.money(input["text"] as String) }

    private fun saved(input: Map<String, Any?>): EnterpriseOperation? {
        // The same steps as EnterpriseExpenseService.record, which needs the sealed storage of the phone.
        val paid = FuelingEntry.money(input["paid"] as String) ?: return null
        val company = FuelingEntry.money(input["company"] as String) ?: return null
        val category = input["category"] as String
        if (category !in ExpenseOperations.DIRECT_CATEGORIES) return null
        val envelope = ExpenseEnvelope(binding, id(903), id(904), id(1), TimeDeclaration(start, "UTC", 0),
            if (input["linked"] as Boolean) id(31) else null)
        return try {
            ExpenseOperations.submit(envelope, id(40), id(20), category, paid, company, input["payer"] as String, null)
        } catch (_: ExpenseOperationException) {
            null
        }
    }

    /** B-BR-EMP-517 and 519: what the driver typed is what the saved operation says. */
    @Test
    fun theExpenseThatIsSaved() = LeanContract.replay("emp5/expense-entry") { input ->
        saved(input)?.let(ExpenseOperations::read)?.let { fact ->
            check(fact.linkedTripId == null || fact.linkedTripId == id(31))
            mapOf("paid" to fact.paidCentavos, "company" to fact.companyCentavos, "category" to fact.category,
                "payer" to fact.payer,
                "linked" to (fact.linkedTripId != null))
        }
    }

    /** B-BR-EMP-517: the phone refuses the same forms as the server. */
    @Test
    fun theFormsThatThePhoneReads() = LeanContract.replay("emp5/expense-read") { input ->
        // A value that is absent in the model is a text that is not canonical.
        fun centavos(key: String) = (input[key] as Long?)?.toString() ?: "01"
        val trip = when (input["trip"]) { "VALID" -> "\"${id(31)}\""; "WRONG" -> "\"trip\""; else -> "null" }
        val fields = listOfNotNull(
            "\"asset_id\":\"" + (if (input["asset"] as Boolean) id(20) else "FR-001") + "\"",
            "\"category\":\"${input["category"]}\"",
            "\"paid_total\":\"${centavos("paid")}\"",
            "\"company_amount\":\"${centavos("company")}\"",
            "\"payer\":\"${input["payer"]}\"",
            "\"trip_id\":$trip".takeIf { input["keys"] != "MISSING" },
            "\"note\":\"x\"".takeIf { input["keys"] == "EXTRA" },
        ).joinToString(",")
        val revision = if (input["entity"] as Boolean) "null" else "1"
        val soft = when (input["soft"]) {
            "VALID" -> """{"type":"trip","id":"${id(31)}"}"""
            "WRONG" -> """{"type":"mission","id":"${id(31)}"}"""
            else -> ""
        }
        val file = """{"id":"${id(50)}","sha256":"${"0".repeat(64)}","bytes":10,"mime":"image/png"}"""
        val raw = """{"schema_version":1,"operation_id":"${id(1)}","owner_account_id":"${id(901)}",""" +
            """"api_origin":"$origin","org_id":"${id(902)}","membership_id":"${id(903)}",""" +
            """"enrollment_id":"${id(904)}",""" +
            """"type":"expense.submit","operation_schema":1,""" +
            """"entity":{"type":"expense","id":"${id(40)}","expected_revision":$revision},""" +
            """"occurred_at":"$start","entry_zone":"UTC","device_offset_seconds":0,""" +
            """"depends_on":[${if (input["depends"] as Boolean) "\"${id(19)}\"" else ""}],""" +
            """"soft_references":[$soft],""" +
            """"attachments":[${if (input["attachments"] as Boolean) file else ""}],"payload":{$fields}}"""
        val operation = EnterpriseOperation.seal(raw.toByteArray(), binding)
        try {
            ExpenseOperations.read(operation)
            "ACCEPTED"
        } catch (refused: ExpenseOperationException) {
            refused.failure.name
        }
    }

    /** B-BR-EMP-521: what the screen says about the decision of the company. */
    @Test
    fun theLineAboutTheDecision() = LeanContract.replay("emp5/expense-line") { input ->
        val operation = checkNotNull(saved(mapOf("paid" to "12,50", "company" to "12,50", "category" to "TOLL",
            "payer" to "EMPLOYEE",
            "linked" to false)))
        val receipt = (input["answer"] as String?)?.let { answer ->
            val (code, revision, review) = when (answer) {
                "ACCEPTED" -> Triple("null", "1", "null")
                "REJECTED" -> Triple("\"MALFORMED\"", "null", "null")
                else -> Triple("\"PERMISSION_CHANGED\"", "null", "\"${id(906)}\"")
            }
            OperationAcknowledgement.parse(("""{"schema_version":1,"operation_id":"${operation.operationId}",""" +
                """"payload_digest":"${operation.payloadDigest}","result":"$answer","code":$code,""" +
                """"entity_revision":$revision,""" +
                """"review_item_id":$review,"warnings":[],"received_at":"$start"}""").toByteArray(), operation)
        }
        val decision = (input["decision"] as Boolean?)?.let { accepted ->
            ReviewResolution.create(ReviewResolutionSnapshot(operation.operationId, operation.payloadDigest, id(906),
                id(907), 2,
                if (accepted) "ACCEPTED" else "REFUSED", "Synthetic decision", start.plusSeconds(60).toString(),
                    if (accepted) 1 else null))
        }
        ExpensePresentation.view(EnterpriseQueueEntry(operation, acknowledgement = receipt,
            resolution = decision)).review.name
    }
}
