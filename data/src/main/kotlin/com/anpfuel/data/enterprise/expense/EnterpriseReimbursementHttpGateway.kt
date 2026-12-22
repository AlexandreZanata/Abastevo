package com.anpfuel.data.enterprise.expense

import com.anpfuel.application.enterprise.EnterpriseAccessError
import com.anpfuel.application.enterprise.EnterpriseAccessResult
import com.anpfuel.application.enterprise.EnterpriseContextSummary
import com.anpfuel.application.enterprise.expense.OwnReimbursementGateway
import com.anpfuel.data.enterprise.CompanyAccessClient
import com.anpfuel.data.enterprise.strictString
import com.anpfuel.domain.enterprise.EnterpriseDataMode
import com.anpfuel.domain.enterprise.EnterprisePartition
import com.anpfuel.domain.enterprise.EnterpriseValues
import com.anpfuel.domain.enterprise.expense.OwnReimbursement
import com.anpfuel.domain.enterprise.expense.OwnReimbursementPage
import com.anpfuel.domain.enterprise.expense.ReimbursementState
import java.math.BigInteger
import java.time.LocalDate
import org.json.JSONObject

/**
 * B-BR-EMP-780 (BUC-EMP-401): `POST /v1/orgs/{org_id}/reimbursements/mine/list` on the account cookie plane. The answer
 * is parsed strictly and refused whole when one cost names another employee record than the context's own.
 */
class EnterpriseReimbursementHttpGateway(private val client: CompanyAccessClient) : OwnReimbursementGateway {
    private val owner = CompanyAccessClient.Owner()
    private class ForeignEmployee : IllegalArgumentException("Reimbursement response unavailable")

    override suspend fun mine(context: EnterpriseContextSummary, history: Boolean, cursor: String?): EnterpriseAccessResult<OwnReimbursementPage> {
        // Without the member's own record there is nothing to compare the answer with.
        val employee = context.employeeId ?: return EnterpriseAccessResult.Err(EnterpriseAccessError.UNAVAILABLE)
        val body = JSONObject().put("limit", LIMIT).apply {
            if (history) put("history", true)
            if (cursor != null) put("cursor", cursor)
        }
        return when (val result = client.ownReimbursements(owner, context, body)) {
            is EnterpriseAccessResult.Err -> result
            is EnterpriseAccessResult.Ok -> try { EnterpriseAccessResult.Ok(page(result.value, employee, history)) }
                catch (_: ForeignEmployee) { EnterpriseAccessResult.Err(EnterpriseAccessError.ACCESS_DENIED) }
                catch (_: Exception) { EnterpriseAccessResult.Err(EnterpriseAccessError.UNAVAILABLE) }
        }
    }

    private fun page(root: JSONObject, employee: String, history: Boolean): OwnReimbursementPage {
        root.keysExactly(setOf("items", "open_records", "open_centavos", "next_cursor", "data_mode"))
        // This route does not repeat the company's own mode, so only the vocabulary is checked.
        EnterpriseDataMode.valueOf(root.strictString("data_mode"))
        val next = root.strictString("next_cursor").also { require(it.length <= 2048) }
        val rows = root.getJSONArray("items")
        require(rows.length() <= LIMIT)
        val items = (0 until rows.length()).map { cost(rows.getJSONObject(it), employee) }
        require(history || items.none { it.state == ReimbursementState.SETTLED })
        val total = root.strictString("open_centavos").also { require(TOTAL.matches(it)) }
        return OwnReimbursementPage(items, root.whole("open_records"), BigInteger(total), next.ifEmpty { null })
    }

    private fun cost(row: JSONObject, employee: String): OwnReimbursement {
        row.keysExactly(ITEM)
        if (EnterprisePartition.requireId(row.strictString("employee_id")) != employee) throw ForeignEmployee()
        EnterprisePartition.requireId(row.strictString("asset_id"))
        require(row.strictString("employee_name").length <= 200)
        val value = OwnReimbursement(row.strictString("expense_id"), row.strictString("category"), LocalDate.parse(row.strictString("reporting_day")),
            row.whole("revision"), row.centavos("due_centavos"), row.centavos("paid_centavos"))
        val fueling = when (row.strictString("source")) { "FUELING" -> true; "DIRECT" -> false; else -> throw IllegalArgumentException() }
        require(fueling == (value.category == OwnReimbursement.FUEL))
        // The state and the rest are the server's words for the same two amounts; a contradiction is not an answer.
        require(row.strictString("state") == value.state.name && row.centavos("remaining_centavos") == value.remaining)
        return value
    }

    private fun JSONObject.centavos(field: String) = EnterpriseValues.parseCentavos(strictString(field))
    private fun JSONObject.keysExactly(fields: Set<String>) = require(keys().asSequence().toSet() == fields)
    private fun JSONObject.whole(field: String): Long = when (val raw = get(field)) {
        is Int -> raw.toLong()
        is Long -> raw
        else -> throw IllegalArgumentException()
    }

    override fun toString(): String = "EnterpriseReimbursementHttpGateway(redacted)"

    private companion object {
        const val LIMIT = 50
        val TOTAL = Regex("0|[1-9][0-9]{0,18}")
        val ITEM = setOf("expense_id", "source", "category", "asset_id", "reporting_day", "employee_id", "employee_name", "state", "revision",
            "due_centavos", "paid_centavos", "remaining_centavos")
    }
}
