package com.anpfuel.data.enterprise.notice

import com.anpfuel.application.enterprise.EnterpriseAccessError
import com.anpfuel.application.enterprise.EnterpriseAccessResult
import com.anpfuel.application.enterprise.EnterpriseContextSummary
import com.anpfuel.application.enterprise.notice.CompanyNoticeGateway
import com.anpfuel.data.enterprise.CompanyAccessClient
import com.anpfuel.data.enterprise.strictBoolean
import com.anpfuel.data.enterprise.strictString
import com.anpfuel.domain.enterprise.EnterpriseDataMode
import com.anpfuel.domain.enterprise.EnterprisePartition
import com.anpfuel.domain.enterprise.EnterpriseSuspensionReason
import com.anpfuel.domain.enterprise.notice.CompanyNotice
import com.anpfuel.domain.enterprise.notice.CompanyNoticePage
import com.anpfuel.domain.enterprise.notice.CompanyNoticeSubject
import com.anpfuel.domain.enterprise.notice.CompanyNoticeSubject.Advance
import com.anpfuel.domain.enterprise.notice.CompanyNoticeSubject.Decision
import com.anpfuel.domain.enterprise.notice.CompanyNoticeSubject.Delegation
import com.anpfuel.domain.enterprise.notice.CompanyNoticeSubject.Fleet
import com.anpfuel.domain.enterprise.notice.ReturnedPage
import com.anpfuel.domain.enterprise.notice.ReturnedRecord
import com.anpfuel.domain.enterprise.notice.UnreadNotices
import java.time.Instant
import java.time.LocalDate
import org.json.JSONObject

/**
 * B-BR-EMP-844 (BUC-EMP-421): `/v1/orgs/{org_id}/memberships/{membership_id}/notifications/self/…` on the account cookie
 * plane. A known kind is parsed strictly. A kind registered after this version becomes [CompanyNoticeSubject.Other].
 */
class EnterpriseNoticeHttpGateway(private val client: CompanyAccessClient) : CompanyNoticeGateway {
    private val owner = CompanyAccessClient.Owner()

    override suspend fun count(context: EnterpriseContextSummary): EnterpriseAccessResult<UnreadNotices> =
        parsed(client.countOwnNotices(context)) { root ->
            root.keysExactly(setOf("unread", "more", "data_mode"))
            require(root.strictString("data_mode") == context.dataMode.name)
            val number = when (val raw = root.get("unread")) {
                is Int -> raw
                is Long -> Math.toIntExact(raw)
                else -> throw IllegalArgumentException()
            }
            UnreadNotices(number, root.strictBoolean("more"))
        }

    override suspend fun returns(context: EnterpriseContextSummary, kind: Decision.Record,
        cursor: String?, notice: String?): EnterpriseAccessResult<ReturnedPage> {
        require(cursor == null || notice == null && cursor.isNotEmpty() && CURSOR.matches(cursor))
        val body = JSONObject().put("limit", LIMIT)
        if (cursor != null) body.put("cursor", cursor)
        if (notice != null) body.put("notice_id", EnterprisePartition.requireId(notice))
        return parsed(client.returnedRecords(owner, context, kind, body)) { root ->
            root.keysExactly(setOf("items", "next_cursor", "data_mode"))
            require(root.strictString("data_mode") == context.dataMode.name)
            val rows = root.getJSONArray("items")
            val next = root.strictString("next_cursor").ifEmpty { null }
            require(rows.length() <= LIMIT && (notice == null || (rows.length() <= 1 && next == null)))
            ReturnedPage(kind, (0 until rows.length()).map { index ->
                val row = rows.getJSONObject(index)
                row.keysExactly(setOf("record_id", "returned_at", "reason"))
                ReturnedRecord(row.strictString("record_id"), Instant.parse(row.strictString("returned_at")), row.strictString("reason"))
            }, next)
        }
    }

    override suspend fun list(context: EnterpriseContextSummary, unreadOnly: Boolean, cursor: String?): EnterpriseAccessResult<CompanyNoticePage> {
        val body = JSONObject().put("limit", LIMIT).put("unread_only", unreadOnly).apply { if (cursor != null) put("cursor", cursor) }
        return parsed(client.ownNotices(owner, context, body)) { root ->
            root.keysExactly(setOf("notices", "next_cursor", "data_mode"))
            EnterpriseDataMode.valueOf(root.strictString("data_mode"))
            val rows = root.getJSONArray("notices")
            require(rows.length() <= LIMIT)
            val items = (0 until rows.length()).map { notice(rows.getJSONObject(it)) }
            require(!unreadOnly || items.all { it.unread })
            CompanyNoticePage(items, root.strictString("next_cursor").also { require(CURSOR.matches(it)) }.ifEmpty { null })
        }
    }

    override suspend fun markRead(context: EnterpriseContextSummary, notice: String, operation: String): EnterpriseAccessResult<CompanyNotice> {
        val body = JSONObject().put("schema_version", 1).put("operation_id", operation)
        return parsed(client.readOwnNotice(owner, context, EnterprisePartition.requireId(notice), body)) { root ->
            root.keysExactly(setOf("notice", "operation_id", "replayed", "data_mode"))
            EnterpriseDataMode.valueOf(root.strictString("data_mode"))
            root.strictBoolean("replayed")
            require(root.strictString("operation_id") == operation)
            notice(root.getJSONObject("notice")).also { require(it.id == notice && !it.unread) }
        }
    }

    private fun <T> parsed(result: EnterpriseAccessResult<JSONObject>, read: (JSONObject) -> T): EnterpriseAccessResult<T> = when (result) {
        is EnterpriseAccessResult.Err -> result
        is EnterpriseAccessResult.Ok -> try { EnterpriseAccessResult.Ok(read(result.value)) }
            catch (_: Exception) { EnterpriseAccessResult.Err(EnterpriseAccessError.UNAVAILABLE) }
    }

    private fun notice(row: JSONObject): CompanyNotice {
        row.keysExactly(ITEM)
        // A link is only checked. The app never follows it: opening a page needs its own current permission.
        if (!row.isNull("link_path")) require(row.strictString("link_path").startsWith("/"))
        val kind = row.strictString("kind")
        val params = row.getJSONObject("params")
        val subject = subject(kind, params)
        require(subject == CompanyNoticeSubject.Other || row.strictString("template") == kind)
        return CompanyNotice(row.strictString("id"), subject, Instant.parse(row.strictString("created_at")),
            if (row.isNull("read_at")) null else Instant.parse(row.strictString("read_at")))
    }

    private fun subject(kind: String, params: JSONObject): CompanyNoticeSubject = when (kind) {
        "org.lifecycle.closure_requested" -> CompanyNoticeSubject.Closure(params.only("closes_on").day("closes_on"))
        "org.lifecycle.suspension_changed" -> {
            params.keysExactly(setOf("change", "reason"))
            CompanyNoticeSubject.Suspension(EnterpriseSuspensionReason.valueOf(params.strictString("reason")), ended = when (params.strictString("change")) {
                "SUSPENDED" -> false
                "REACTIVATED" -> true
                else -> throw IllegalArgumentException()
            })
        }
        "idn.invitation.locked" -> CompanyNoticeSubject.InvitationLocked.also { params.keysExactly(emptySet()) }
        "exp.reimbursement.changed" -> CompanyNoticeSubject.Reimbursement(reversed = when (params.only("change").strictString("change")) {
            "PAYMENT" -> false
            "REVERSAL" -> true
            else -> throw IllegalArgumentException()
        })
        "exp.advance.changed" -> Advance(Advance.Change.valueOf(params.only("change").strictString("change")))
        "auth.delegation.changed" -> {
            params.keysExactly(setOf("change", "role"))
            Delegation(Delegation.Role.valueOf(params.strictString("role")), ended = when (params.strictString("change")) {
                "GIVEN" -> false
                "ENDED" -> true
                else -> throw IllegalArgumentException()
            })
        }
        "appr.record.decided" -> {
            params.keysExactly(setOf("record", "outcome"))
            Decision(Decision.Record.valueOf(params.strictString("record")), rejected = when (params.strictString("outcome")) {
                "RETURNED" -> false
                "REJECTED" -> true
                else -> throw IllegalArgumentException()
            })
        }
        "find.finding.raised" -> CompanyNoticeSubject.Findings(params.count())
        "fleet.tenure.ended" -> Fleet(Fleet.Need.TENURE_ENDED, params.count())
        "maint.service.overdue" -> Fleet(Fleet.Need.SERVICE_OVERDUE, params.count())
        "maint.reading.missing" -> Fleet(Fleet.Need.READING_MISSING, params.count())
        "data.watch.changed" -> {
            params.keysExactly(setOf("change", "source", "survey_end"))
            require(params.strictString("source") == "ANP")
            CompanyNoticeSubject.PriceSeries(rose = when (params.strictString("change")) {
                "INCREASE" -> true
                "DECREASE" -> false
                else -> throw IllegalArgumentException()
            }, surveyEnd = params.day("survey_end"))
        }
        else -> CompanyNoticeSubject.Other.also { require(KIND.matches(kind)) }
    }

    private fun JSONObject.only(field: String): JSONObject = also { keysExactly(setOf(field)) }
    private fun JSONObject.count(): Long = only("count").strictString("count").also { require(COUNT.matches(it)) }.toLong()
    private fun JSONObject.day(field: String): LocalDate = LocalDate.parse(strictString(field))
    private fun JSONObject.keysExactly(fields: Set<String>) = require(keys().asSequence().toSet() == fields)

    override fun toString(): String = "EnterpriseNoticeHttpGateway(redacted)"

    private companion object {
        const val LIMIT = 20
        val CURSOR = Regex("[A-Za-z0-9_-]{0,2048}")
        val COUNT = Regex("[1-9][0-9]{0,9}")
        val KIND = Regex("[a-z][a-z0-9_]*(\\.[a-z][a-z0-9_]*){1,5}")
        val ITEM = setOf("id", "kind", "template", "params", "link_path", "created_at", "read_at")
    }
}
