package com.anpfuel.data.enterprise

import com.anpfuel.application.enterprise.*
import com.anpfuel.application.portable.AuthApiResult
import com.anpfuel.application.portable.AuthFlow
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.data.enterprise.notice.EnterpriseNoticeHttpGateway
import com.anpfuel.domain.enterprise.EnterprisePartition
import com.anpfuel.domain.enterprise.EnterpriseSuspensionReason
import com.anpfuel.domain.enterprise.notice.CompanyNoticeSubject
import com.anpfuel.domain.enterprise.notice.CompanyNoticeSubject.Advance
import com.anpfuel.domain.enterprise.notice.CompanyNoticeSubject.Decision
import com.anpfuel.domain.enterprise.notice.CompanyNoticeSubject.Delegation
import com.anpfuel.domain.enterprise.notice.CompanyNoticeSubject.Fleet
import com.anpfuel.domain.enterprise.notice.CompanyNoticeSubject.Suspension
import com.anpfuel.domain.portable.PortableAuth
import io.mockk.every
import io.mockk.mockk
import java.time.Instant
import java.time.LocalDate
import kotlinx.coroutines.runBlocking
import okhttp3.Interceptor
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Protocol
import okhttp3.Request
import okhttp3.Response
import okhttp3.ResponseBody.Companion.toResponseBody
import okio.Buffer
import org.json.JSONArray
import org.json.JSONObject
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

/** B-BR-EMP-844: the own notices through the real company client; a contradiction refuses the answer, a later kind does not. */
class EnterpriseNoticeHttpGatewayTest {
    private fun id(n: Int) = "7b0e2a54-0000-4000-8000-" + n.toString().padStart(12, '0')
    private val account = id(1)
    private val org = id(2)
    private val employee = id(5)
    private val origin = "https://api.example.invalid"
    private val cookie = "__Host-empresas-session=abv_company_${"c".repeat(64)}; Path=/; Expires=Thu, 01 Jan 2099 08:00:00 GMT; Secure; HttpOnly; SameSite=Strict"
    private val context = EnterpriseContextSummary(EnterprisePartition.of(account, origin, org), id(3), "Synthetic company", employee)
    private fun login() = JSONObject().put("account_id", account).put("csrf_token", "abv_company_csrf_${"d".repeat(64)}")
        .put("authenticated_at", "2098-12-31T23:55:00Z").put("expires_at", "2099-01-01T08:00:00Z")
    private fun notice(n: Int = 40, kind: String = "exp.reimbursement.changed", params: JSONObject = JSONObject().put("change", "PAYMENT"), read: String? = null) =
        JSONObject().put("id", id(n)).put("kind", kind).put("template", kind).put("params", params).put("link_path", JSONObject.NULL)
            .put("created_at", "2026-12-20T12:00:00Z").put("read_at", read ?: JSONObject.NULL)
    private fun page(vararg items: JSONObject, cursor: String = "") =
        JSONObject().put("notices", JSONArray(items.toList())).put("next_cursor", cursor).put("data_mode", "PILOT")
    private fun params(vararg pairs: Pair<String, String>) = JSONObject().apply { pairs.forEach { (key, value) -> put(key, value) } }

    private inner class Fixture(private val answer: () -> Pair<Int, String>) {
        var stored: PortableAuth.Session? = PortableAuth.Session(account, account, "synthetic-access", "synthetic-refresh", 2000, 4000)
        val sessions = object : AuthSessionStore {
            override fun load() = stored
            override fun save(session: PortableAuth.Session) { stored = session }
            override fun clear() { stored = null }
        }
        val auth = mockk<AuthFlow>().also { every { it.refreshSession() } answers { AuthApiResult.Ok(stored) } }
        val requests = java.util.Collections.synchronizedList(mutableListOf<Request>())
        val fence = EnterpriseSessionFence()
        val gateway = EnterpriseNoticeHttpGateway(CompanyAccessClient(OkHttpClient.Builder().addInterceptor(Interceptor { chain ->
            requests += chain.request()
            val open = chain.request().url.encodedPath.endsWith("/session/login")
            val (status, body) = if (open) 200 to login().toString() else answer()
            Response.Builder().request(chain.request()).protocol(Protocol.HTTP_1_1).code(status).message("Synthetic response")
                .header("Cache-Control", "no-store").body(body.toResponseBody("application/json".toMediaType()))
                .apply { if (open) addHeader("Set-Cookie", cookie) }.build()
        }).build(), origin, sessions, auth, fence))
    }
    private fun answering(value: JSONObject, status: Int = 200) = Fixture { status to value.toString() }
    private fun error(expected: EnterpriseAccessError, actual: EnterpriseAccessResult<*>, case: String = "") =
        assertEquals(expected, (actual as? EnterpriseAccessResult.Err)?.error, case)

    private suspend fun Fixture.list(unreadOnly: Boolean = false, cursor: String? = null, from: EnterpriseContextSummary = context) = gateway.list(from, unreadOnly, cursor)

    @Test fun `the member asks the own route with the company session and pages by cursor`(): Unit = runBlocking {
        val fixture = answering(page(notice(), notice(41, read = "2026-12-20T13:00:00Z"), cursor = "next-page"))
        val page = (fixture.list() as EnterpriseAccessResult.Ok).value
        assertEquals("/v1/orgs/$org/memberships/${id(3)}/notifications/self/list", fixture.requests.last().url.encodedPath)
        assertEquals(listOf(true, false), page.items.map { it.unread })
        assertEquals("next-page", page.next)
        fun sent() = JSONObject(Buffer().also { fixture.requests.last().body!!.writeTo(it) }.readUtf8())
        assertEquals(setOf("limit", "unread_only"), sent().keySet())
        fixture.list(cursor = "next-page")
        assertEquals("next-page", sent().getString("cursor"))
        assertNull(fixture.requests.last().header("Authorization"))
        assertNotNull(fixture.requests.last().header("X-CSRF"))
        error(EnterpriseAccessError.UNAVAILABLE, fixture.list(unreadOnly = true), "a read notice in the list of new ones")
    }

    @Test fun `every registered kind has its own meaning and a later kind stays readable`(): Unit = runBlocking {
        val cases = listOf(
            Triple("org.lifecycle.closure_requested", params("closes_on" to "2027-01-31"), CompanyNoticeSubject.Closure(LocalDate.parse("2027-01-31"))),
            Triple("exp.reimbursement.changed", params("change" to "REVERSAL"), CompanyNoticeSubject.Reimbursement(reversed = true)),
            Triple("exp.advance.changed", params("change" to "GIVEN"), Advance(Advance.Change.GIVEN)),
            Triple("exp.advance.changed", params("change" to "SETTLEMENT"), Advance(Advance.Change.SETTLEMENT)),
            Triple("exp.advance.changed", params("change" to "RETURN"), Advance(Advance.Change.RETURN)),
            Triple("exp.advance.changed", params("change" to "REVERSAL"), Advance(Advance.Change.REVERSAL)),
            Triple("auth.delegation.changed", params("change" to "GIVEN", "role" to "SUPERVISOR"), Delegation(Delegation.Role.SUPERVISOR, ended = false)),
            Triple("auth.delegation.changed", params("change" to "ENDED", "role" to "FINANCE"), Delegation(Delegation.Role.FINANCE, ended = true)),
            Triple("appr.record.decided", params("record" to "FUELING", "outcome" to "RETURNED"), Decision(Decision.Record.FUELING, rejected = false)),
            Triple("appr.record.decided", params("record" to "TRIP", "outcome" to "REJECTED"), Decision(Decision.Record.TRIP, rejected = true)),
            Triple("find.finding.raised", params("count" to "9999999999"), CompanyNoticeSubject.Findings(9_999_999_999)),
            Triple("data.watch.changed", params("change" to "DECREASE", "source" to "ANP", "survey_end" to "2026-12-12"),
                CompanyNoticeSubject.PriceSeries(rose = false, surveyEnd = LocalDate.parse("2026-12-12"))),
            Triple("org.lifecycle.suspension_changed", params("change" to "SUSPENDED", "reason" to "BILLING"), Suspension(EnterpriseSuspensionReason.BILLING, ended = false)),
            Triple("org.lifecycle.suspension_changed", params("change" to "REACTIVATED", "reason" to "OWNER_REQUEST"), Suspension(EnterpriseSuspensionReason.OWNER_REQUEST, ended = true)),
            Triple("idn.invitation.locked", params(), CompanyNoticeSubject.InvitationLocked),
            Triple("fleet.tenure.ended", params("count" to "1"), Fleet(Fleet.Need.TENURE_ENDED, 1)),
            Triple("maint.service.overdue", params("count" to "7"), Fleet(Fleet.Need.SERVICE_OVERDUE, 7)),
            Triple("maint.reading.missing", params("count" to "3"), Fleet(Fleet.Need.READING_MISSING, 3)),
            Triple("report.export.ready", params("format" to "CSV"), CompanyNoticeSubject.Other),
        )
        val all = page(*cases.mapIndexed { n, (kind, values, _) -> notice(40 + n, kind, values) }.toTypedArray())
        assertEquals(cases.map { it.third }, (answering(all).list() as EnterpriseAccessResult.Ok).value.items.map { it.subject })
        // A later kind may have another template and a link; the app opens nothing from it.
        val later = notice(kind = "report.export.ready").put("template", "report.export.ready.v1").put("link_path", "/reports/1")
        assertTrue(answering(page(later)).list() is EnterpriseAccessResult.Ok)
    }

    @Test fun `an answer that contradicts itself is no answer`(): Unit = runBlocking {
        val bad = mapOf(
            "unknown change" to page(notice(params = params("change" to "OTHER"))), "missing parameter" to page(notice(params = JSONObject())),
            "extra parameter" to page(notice(params = params("change" to "PAYMENT", "amount" to "10"))),
            "owner role" to page(notice(kind = "auth.delegation.changed", params = params("change" to "GIVEN", "role" to "OWNER"))),
            "approved record" to page(notice(kind = "appr.record.decided", params = params("record" to "TRIP", "outcome" to "APPROVED"))),
            "reason in the notice" to page(notice(kind = "appr.record.decided", params = params("record" to "TRIP", "outcome" to "RETURNED", "reason" to "text"))),
            "unknown suspension" to page(notice(kind = "org.lifecycle.suspension_changed", params = params("change" to "CLOSED", "reason" to "BILLING"))),
            "unknown suspension reason" to page(notice(kind = "org.lifecycle.suspension_changed", params = params("change" to "SUSPENDED", "reason" to "OTHER"))),
            "person of an invitation" to page(notice(kind = "idn.invitation.locked", params = params("person" to "x"))),
            "no service" to page(notice(kind = "maint.service.overdue", params = params("count" to "0"))),
            "supplier of a tenure" to page(notice(kind = "fleet.tenure.ended", params = params("count" to "1", "supplier" to "x"))),
            "zero findings" to page(notice(kind = "find.finding.raised", params = params("count" to "0"))),
            "other source" to page(notice(kind = "data.watch.changed", params = params("change" to "INCREASE", "source" to "OTHER", "survey_end" to "2026-12-12"))),
            "impossible day" to page(notice(kind = "org.lifecycle.closure_requested", params = params("closes_on" to "2026-02-30"))),
            "other template" to page(notice().put("template", "exp.other")), "kind" to page(notice(kind = "Not a kind")),
            "outside link" to page(notice().put("link_path", "https://other.example.invalid")), "read before created" to page(notice(read = "2026-12-20T11:59:59Z")),
            "extra field" to page(notice().put("title", "text")), "repeated notice" to page(notice(), notice()),
            "cursor without items" to page(cursor = "n"), "cursor" to page(notice(), cursor = "a b"), "mode" to page(notice()).put("data_mode", "OTHER"),
            "missing list" to page().apply { remove("notices") }, "too many" to page(*(1..21).map { notice(100 + it) }.toTypedArray()),
        )
        for ((case, value) in bad) error(EnterpriseAccessError.UNAVAILABLE, answering(value).list(), case)
    }

    @Test fun `a read mark keeps its operation and accepts only its own notice`(): Unit = runBlocking {
        fun answer(notice: JSONObject, operation: String = id(90)) =
            JSONObject().put("notice", notice).put("operation_id", operation).put("replayed", true).put("data_mode", "PILOT")
        val read = "2026-12-20T13:00:00Z"
        val fixture = answering(answer(notice(read = read)))
        val value = (fixture.gateway.markRead(context, id(40), id(90)) as EnterpriseAccessResult.Ok).value
        assertEquals(Instant.parse(read), value.readAt)
        assertEquals("/v1/orgs/$org/memberships/${id(3)}/notifications/self/${id(40)}/read", fixture.requests.last().url.encodedPath)
        val sent = JSONObject(Buffer().also { fixture.requests.last().body!!.writeTo(it) }.readUtf8())
        assertEquals(setOf("schema_version", "operation_id"), sent.keySet())
        assertEquals(id(90), sent.getString("operation_id"))
        for ((case, bad) in mapOf("still new" to answer(notice()), "other notice" to answer(notice(41, read = read)), "other operation" to answer(notice(read = read), id(91))))
            error(EnterpriseAccessError.UNAVAILABLE, answering(bad).gateway.markRead(context, id(40), id(90)), case)
    }

    @Test fun `a denial withdraws the notices and another account or server asks nothing`(): Unit = runBlocking {
        for (status in listOf(403, 404)) {
            error(EnterpriseAccessError.ACCESS_DENIED, answering(JSONObject(), status).list())
            error(EnterpriseAccessError.ACCESS_DENIED, answering(JSONObject(), status).gateway.markRead(context, id(40), id(90)))
        }
        error(EnterpriseAccessError.UNAVAILABLE, answering(JSONObject(), 503).list())
        val unknown = answering(page(notice()))
        error(EnterpriseAccessError.ACCESS_DENIED, unknown.list(from = context.copy(partition = EnterprisePartition.of(id(9), origin, org))))
        error(EnterpriseAccessError.ACCESS_DENIED, unknown.list(from = context.copy(partition = EnterprisePartition.of(account, "https://other.example.invalid", org))))
        assertTrue(unknown.requests.isEmpty())
        // The session changed while the answer was on its way: the late list belongs to nobody here.
        lateinit var fixture: Fixture
        fixture = Fixture { fixture.stored = PortableAuth.Session(id(9), id(9), "other-access", "other-refresh", 2000, 4000); 200 to page(notice()).toString() }
        error(EnterpriseAccessError.STALE, fixture.list())
    }

    @Test fun `count is membership bound capped and never invents a zero`(): Unit = runBlocking {
        fun value(n: Any, more: Boolean) = JSONObject().put("unread", n).put("more", more).put("data_mode", "SYNTHETIC")
        val payload = value(99, true)
        val fixture = Fixture { 200 to payload.toString() }
        // A passive badge may not log in or displace another company operation.
        error(EnterpriseAccessError.STALE, fixture.gateway.count(context))
        assertTrue(fixture.requests.isEmpty())
        payload.remove("unread")
        payload.remove("more")
        payload.put("notices", JSONArray()).put("next_cursor", "")
        fixture.list()
        payload.remove("notices")
        payload.remove("next_cursor")
        payload.put("unread", 99).put("more", true)
        assertEquals("99+", (fixture.gateway.count(context) as EnterpriseAccessResult.Ok).value.label)
        assertEquals("/v1/orgs/$org/memberships/${id(3)}/notifications/self/count", fixture.requests.last().url.encodedPath)
        for (n in listOf(-1, 100, "3", 1.5, 98)) {
            payload.put("unread", n)
            error(EnterpriseAccessError.UNAVAILABLE, fixture.gateway.count(context))
        }
        payload.put("unread", 0).put("more", false)
        assertNull((fixture.gateway.count(context) as EnterpriseAccessResult.Ok).value.label)
        payload.put("data_mode", "PILOT")
        error(EnterpriseAccessError.UNAVAILABLE, fixture.gateway.count(context))
        val other = context.copy(partition = EnterprisePartition.of(id(6), origin, org))
        error(EnterpriseAccessError.ACCESS_DENIED, fixture.gateway.count(other))
    }

    @Test fun `only a single author record can resolve a returned notice`(): Unit = runBlocking {
        val item = JSONObject().put("record_id", id(8)).put("returned_at", "2026-12-20T12:00:00Z").put("reason", "Test")
        val body = JSONObject().put("items", JSONArray().put(item)).put("next_cursor", "").put("data_mode", "SYNTHETIC")
        val fixture = Fixture { 200 to body.toString() }
        for ((kind, route) in listOf(Decision.Record.FUELING to "fuelings", Decision.Record.EXPENSE to "expenses", Decision.Record.TRIP to "trips")) {
            val result = fixture.gateway.returns(context, kind, null, id(42)) as EnterpriseAccessResult.Ok
            assertEquals(id(8), result.value.items.single().id)
            assertEquals("/v1/orgs/$org/$route/mine/returns/list", fixture.requests.last().url.encodedPath)
            val bytes = Buffer()
            fixture.requests.last().body!!.writeTo(bytes)
            assertEquals(id(42), JSONObject(bytes.readUtf8()).getString("notice_id"))
        }
        val kind = Decision.Record.TRIP
        body.put("next_cursor", "unexpected")
        error(EnterpriseAccessError.UNAVAILABLE, fixture.gateway.returns(context, kind, null, id(42)))
        body.put("next_cursor", "").getJSONArray("items").put(item)
        error(EnterpriseAccessError.UNAVAILABLE, fixture.gateway.returns(context, kind, null, id(42)))
        body.put("items", JSONArray().put(item.put("unexpected", "value")))
        error(EnterpriseAccessError.UNAVAILABLE, fixture.gateway.returns(context, kind, null, null))
        item.remove("unexpected")
        item.put("reason", " ")
        error(EnterpriseAccessError.UNAVAILABLE, fixture.gateway.returns(context, kind, null, null))
    }

    @Test fun `the author route refuses a lost membership another account and a late logout`(): Unit = runBlocking {
        val kind = Decision.Record.TRIP
        for (status in listOf(403, 404)) {
            error(EnterpriseAccessError.ACCESS_DENIED, answering(JSONObject(), status).gateway.returns(context, kind, null, null))
        }
        val response = JSONObject().put("items", JSONArray()).put("next_cursor", "").put("data_mode", "SYNTHETIC")
        val test = answering(response)
        val other = context.copy(partition = EnterprisePartition.of(id(6), origin, org))
        error(EnterpriseAccessError.ACCESS_DENIED, test.gateway.returns(other, kind, null, null))
        assertTrue(test.requests.isEmpty())
        test.stored = null
        error(EnterpriseAccessError.SIGN_IN_REQUIRED, test.gateway.returns(context, kind, null, null))
        error(EnterpriseAccessError.SIGN_IN_REQUIRED, test.gateway.count(context))
        lateinit var late: Fixture
        late = Fixture { late.stored = null; 200 to response.toString() }
        error(EnterpriseAccessError.STALE, late.gateway.returns(context, kind, null, id(8)))
    }
}
