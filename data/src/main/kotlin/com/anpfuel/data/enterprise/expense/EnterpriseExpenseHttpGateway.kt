package com.anpfuel.data.enterprise.expense

import com.anpfuel.application.enterprise.EnterpriseAccessError
import com.anpfuel.application.enterprise.EnterpriseAccessResult
import com.anpfuel.application.enterprise.EnterpriseContextSummary
import com.anpfuel.application.enterprise.expense.ExpenseAuthorReviewGateway
import com.anpfuel.data.enterprise.CompanyAccessClient
import com.anpfuel.data.enterprise.strictBoolean
import com.anpfuel.data.enterprise.strictString
import com.anpfuel.domain.enterprise.EnterprisePartition
import com.anpfuel.domain.enterprise.EnterpriseTime
import com.anpfuel.domain.enterprise.EnterpriseValues
import com.anpfuel.domain.enterprise.expense.ExpenseReviewValues
import com.anpfuel.domain.enterprise.expense.ExpenseAuthorReview
import com.anpfuel.domain.enterprise.expense.ExpenseCorrection
import com.anpfuel.domain.enterprise.expense.ExpenseReviewState
import com.anpfuel.domain.enterprise.review.ReviewCase
import com.anpfuel.domain.enterprise.review.ReviewCommandKind
import com.anpfuel.domain.enterprise.review.ReviewEntry
import java.time.LocalDate
import org.json.JSONObject

/** EMP-APPR-007. Direct expenses only, on the author's company-cookie channel. */
class EnterpriseExpenseHttpGateway(private val client: CompanyAccessClient) : ExpenseAuthorReviewGateway {
    private val owner = CompanyAccessClient.Owner()

    private suspend fun post(context: EnterpriseContextSummary, id: String, action: String, body: JSONObject): EnterpriseAccessResult<JSONObject> {
        val binding = client.currentBinding() ?: return EnterpriseAccessResult.Err(EnterpriseAccessError.SIGN_IN_REQUIRED)
        if (binding.accountId != context.partition.ownerAccount || binding.origin != context.partition.origin ||
            runCatching { EnterprisePartition.requireId(id) }.isFailure) return EnterpriseAccessResult.Err(EnterpriseAccessError.ACCESS_DENIED)
        val path = "/v1/orgs/${context.partition.organizationId}/expenses/$id/mine/$action"
        val response = client.post(owner, binding, path, body)
        if (response !is EnterpriseAccessResult.Err || response.error != EnterpriseAccessError.STALE) return response
        when (val opened = client.open(owner)) {
            is EnterpriseAccessResult.Err -> return opened
            is EnterpriseAccessResult.Ok -> if (opened.value != binding) return EnterpriseAccessResult.Err(EnterpriseAccessError.STALE)
        }
        return client.post(owner, binding, path, body)
    }

    override suspend fun read(context: EnterpriseContextSummary, expenseId: String): EnterpriseAccessResult<ExpenseAuthorReview> =
        when (val result = post(context, expenseId, "read", JSONObject())) {
            is EnterpriseAccessResult.Err -> result
            is EnterpriseAccessResult.Ok -> try {
                if (result.value.strictString("expense_id") != expenseId) EnterpriseAccessResult.Err(EnterpriseAccessError.ACCESS_DENIED)
                else EnterpriseAccessResult.Ok(parse(result.value, expenseId))
            } catch (_: Exception) { EnterpriseAccessResult.Err(EnterpriseAccessError.UNAVAILABLE) }
        }

    override suspend fun resubmit(context: EnterpriseContextSummary, request: ExpenseCorrection): EnterpriseAccessResult<Unit> {
        // The command's revision is the history sequence. The submitted revision increments separately.
        val body = JSONObject().put("schema_version", 1).put("operation_id", request.operationId).put("revision", request.returned.sequence)
            .put("category", request.amounts.category).put("payer", request.amounts.payer)
            .put("paid_centavos", request.amounts.paid.toString()).put("company_centavos", request.amounts.company.toString())
        return when (val result = post(context, request.returned.expenseId, "resubmit", body)) {
            is EnterpriseAccessResult.Err -> result
            is EnterpriseAccessResult.Ok -> try {
                val expected = request.returned.afterCorrection(request.amounts)
                val value = result.value
                value.keysExactly(setOf("sequence", "revision", "state", "replayed"))
                value.strictBoolean("replayed")
                require(value.counter("sequence") == expected.sequence && value.counter("revision") == expected.revision)
                require(value.strictString("state") == expected.state.name)
                EnterpriseAccessResult.Ok(Unit)
            } catch (_: Exception) { EnterpriseAccessResult.Err(EnterpriseAccessError.UNAVAILABLE) }
        }
    }

    private fun parse(root: JSONObject, id: String): ExpenseAuthorReview {
        val fields = setOf("sequence", "revision", "state", "category", "payer", "paid_centavos", "company_centavos")
        root.keysExactly(fields + setOf("expense_id", "asset_id", "reporting_day", "history", "attachments"))
        val asset = EnterprisePartition.requireId(root.strictString("asset_id"))
        LocalDate.parse(root.strictString("reporting_day"))
        val attachments = root.getJSONArray("attachments")
        for (i in 0 until attachments.length()) {
            val row = attachments.getJSONObject(i)
            row.keysExactly(setOf("document_id", "storage_state"))
            EnterprisePartition.requireId(row.strictString("document_id"))
            require(row.strictString("storage_state") in setOf("UPLOADING", "RECEIVED", "STORED", "QUARANTINED", "FAILED", "REPLACED", "DELETED"))
        }
        val history = root.getJSONArray("history")
        require(history.length().toLong() == root.counter("sequence"))
        val entries = mutableListOf<ReviewEntry>()
        var previous: ExpenseAuthorReview? = null
        for (i in 0 until history.length()) {
            val row = history.getJSONObject(i)
            row.keysExactly(fields + setOf("kind", "reason", "recorded_at"))
            EnterpriseTime.parseInstant(row.strictString("recorded_at"))
            val entry = ExpenseAuthorReview(id, asset, row.counter("sequence"), row.counter("revision"),
                ExpenseReviewState.valueOf(row.strictString("state")), row.amounts(), row.strictString("reason"))
            require(entry.sequence == i + 1L)
            val kind = ReviewCommandKind.parse(row.strictString("kind"))
            entries += ReviewEntry(kind, entry.revision, entry.state, entry.reason)
            if (previous != null && kind != ReviewCommandKind.RESUBMIT) require(entry.amounts == previous.amounts)
            previous = entry
        }
        ReviewCase.replay(entries)
        val latest = requireNotNull(previous)
        require(latest.amounts == root.amounts() && latest.revision == root.counter("revision") && latest.state.name == root.strictString("state"))
        return latest
    }

    private fun JSONObject.amounts() = ExpenseReviewValues(strictString("category"), strictString("payer"),
        EnterpriseValues.parseCentavos(strictString("paid_centavos")), EnterpriseValues.parseCentavos(strictString("company_centavos")))
    private fun JSONObject.keysExactly(fields: Set<String>) = require(keys().asSequence().toSet() == fields)
    private fun JSONObject.counter(field: String) = when (val raw = get(field)) {
        is Int -> raw.toLong()
        is Long -> raw
        else -> throw IllegalArgumentException()
    }.also { require(it > 0) }

    override fun toString(): String = "EnterpriseExpenseHttpGateway(redacted)"
}
