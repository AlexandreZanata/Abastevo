package com.anpfuel.data.enterprise

import com.anpfuel.application.enterprise.*
import com.anpfuel.application.portable.AuthApiResult
import com.anpfuel.application.portable.AuthFlow
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.domain.enterprise.EnterpriseDataMode
import com.anpfuel.domain.enterprise.EnterprisePanelGuide
import com.anpfuel.domain.enterprise.EnterprisePartition
import com.anpfuel.domain.enterprise.expense.ExpenseCorrection
import com.anpfuel.domain.enterprise.expense.ExpenseReviewValues
import com.anpfuel.domain.enterprise.fueling.FillLevel
import com.anpfuel.domain.enterprise.fueling.FuelProduct
import com.anpfuel.domain.enterprise.fueling.FuelingRevisionValues
import com.anpfuel.data.enterprise.expense.EnterpriseExpenseHttpGateway
import com.anpfuel.data.enterprise.fueling.EnterpriseFuelingHttpGateway
import com.anpfuel.domain.portable.PortableAuth
import io.mockk.every
import io.mockk.mockk
import java.time.Instant
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.async
import kotlinx.coroutines.runBlocking
import okhttp3.Call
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

class EnterpriseContextHttpGatewayTest {
    private val a = "7b0e2a54-0000-4000-8000-000000000001"
    private val b = "7b0e2a54-0000-4000-8000-000000000002"
    private val c = "7b0e2a54-0000-4000-8000-000000000003"
    private val origin = "https://api.example.invalid"
    private val cookie = "__Host-empresas-session=abv_company_${"c".repeat(64)}; Path=/; Expires=Thu, 01 Jan 2099 08:00:00 GMT; Secure; HttpOnly; SameSite=Strict"
    private fun metadata(org: String = a, member: String = b) = JSONObject().put("id", org).put("name", "Synthetic company").put("membership_id", member)
    private fun summary(org: String = a, member: String = b, account: String = a, server: String = origin) =
        EnterpriseContextSummary(EnterprisePartition.of(account, server, org), member, "Synthetic company")
    private fun login() = JSONObject().put("account_id", a).put("csrf_token", "abv_company_csrf_${"d".repeat(64)}")
        .put("authenticated_at", "2098-12-31T23:55:00Z").put("expires_at", "2099-01-01T08:00:00Z")
    private fun page(values: List<JSONObject> = listOf(metadata()), next: String = "") = JSONObject().put("account_id", a)
        .put("organizations", JSONArray(values)).put("next_after_org_id", next)
    private fun read(value: JSONObject = metadata()) = JSONObject().put("account_id", a).put("organization", value)
        .put("permissions", JSONArray().put("idn.employee.read")).put("invitation_grants", JSONArray()).put("invitation_validity_days", 7)
    private fun preview() = JSONObject().put("organization", JSONObject().put("name", "Synthetic company").put("legal_entity_verified", false))
        .put("grants", JSONArray().put(JSONObject().put("role", "DRIVER").put("scope", "SELF")))
        .put("confirmation_required", true).put("consent_digest", "a".repeat(64))
        .put("notice", JSONObject().put("version", EnterpriseInvitationContract.NOTICE_VERSION).put("text", EnterpriseInvitationContract.NOTICE_TEXT))
        .put("data_mode", "SYNTHETIC")

    private inner class Fixture(private val handle: (Request, Int) -> Response) {
        val fence = EnterpriseSessionFence()
        var stored: PortableAuth.Session? = PortableAuth.Session(a, a, "synthetic-access", "synthetic-refresh", 2000, 4000)
        val sessions = object : AuthSessionStore {
            override fun load() = stored
            override fun save(session: PortableAuth.Session) { stored = session }
            override fun clear() { stored = null }
        }
        val auth = mockk<AuthFlow>().also { every { it.refreshSession() } answers { AuthApiResult.Ok(stored) } }
        val requests = java.util.Collections.synchronizedList(mutableListOf<Request>())
        val calls = java.util.Collections.synchronizedList(mutableListOf<Call>())
        val client = CompanyAccessClient(OkHttpClient.Builder().addInterceptor(Interceptor { chain ->
            calls += chain.call()
            val index = synchronized(requests) { requests.add(chain.request()); requests.size - 1 }
            handle(chain.request(), index)
        }).build(), origin, sessions, auth, fence)
        val gateway = EnterpriseContextHttpGateway(client)
        suspend fun open() = (gateway.open() as EnterpriseAccessResult.Ok).value
    }

    private fun response(request: Request, body: String, status: Int = 200, cookie: Boolean = false, json: Boolean = true): Response =
        Response.Builder().request(request).protocol(Protocol.HTTP_1_1).code(status).message("Synthetic response")
            .header("Cache-Control", "no-store").body(body.toResponseBody((if (json) "application/json" else "text/html").toMediaType()))
            .apply { if (cookie) addHeader("Set-Cookie", this@EnterpriseContextHttpGatewayTest.cookie) }.build()
    private fun body(request: Request): JSONObject = JSONObject(Buffer().also { request.body!!.writeTo(it) }.readUtf8())
    private fun error(value: EnterpriseAccessError, result: EnterpriseAccessResult<*>) = assertEquals(EnterpriseAccessResult.Err(value), result)


    @Test fun `only selected explicit non-pilot organizations with bounded future GPS leases qualify`() = runBlocking {
        val now = java.time.Instant.parse("2026-12-30T10:00:00Z")
        var reply = read(metadata().put("data_mode", "SYNTHETIC"))
        val fixture = Fixture { request, index -> if (index == 0) response(request, login().toString(), cookie = true)
            else response(request, reply.toString()) }
        val gateway = EnterpriseContextHttpGateway(fixture.client) { now }
        val binding = (gateway.open() as EnterpriseAccessResult.Ok).value
        suspend fun lease() = (gateway.read(binding, summary()) as EnterpriseAccessResult.Ok).value.fieldGpsUntil
        assertEquals(null, lease())
        for (v in listOf("invalid", now.toString(), now.plusSeconds(301).toString())) {
            reply.put("field_gps_until", v)
            assertEquals(null, lease())
        }
        reply.put("field_gps_until", now.plusSeconds(240).toString())
        assertEquals(now.plusSeconds(240), lease())
        reply = read().put("field_gps_until", now.plusSeconds(240).toString())
        assertEquals(null, lease())
    }

    @Test fun `own fueling decisions only disclose the matching synthetic record with the company proof`() = runBlocking {
        fun values() = JSONObject().put("product", "DIESEL_S10").put("unit", "L").put("quantity", "50000").put("paid_centavos", "32450").put("fill", "FULL")
        fun review() = JSONObject().put("fueling_id", c).put("sequence", 3).put("revision", 1).put("state", "RETURNED")
            .put("reason", "Conferir os litros").put("recorded_at", "2026-11-15T16:00:00Z").put("data_mode", "SYNTHETIC").put("values", values())
        var reply = review()
        var status = 200
        val fixture = Fixture { request, index -> if (index == 0) response(request, login().toString(), cookie = true)
            else response(request, reply.toString(), status) }
        val gateway = EnterpriseFuelingHttpGateway(fixture.client)
        error(EnterpriseAccessError.ACCESS_DENIED, gateway.read(summary(account = b), c))
        error(EnterpriseAccessError.ACCESS_DENIED, gateway.read(summary(), "../review"))
        assertTrue(fixture.requests.isEmpty())
        val decision = (gateway.read(summary(), c) as EnterpriseAccessResult.Ok).value
        assertEquals("Conferir os litros", decision.reason)
        val request = fixture.requests.last()
        assertEquals("/v1/orgs/$a/fuelings/$c/mine/read", request.url.encodedPath)
        assertEquals("""{"include_values":true}""", body(request).toString())
        assertEquals(FuelingRevisionValues(FuelProduct.DIESEL_S10, 50_000, 32_450, FillLevel.FULL), decision.values)
        assertNotNull(request.header("X-CSRF"))
        assertNotNull(request.header("Cookie"))
        assertNull(request.header("Authorization"))
        val pilot = summary().copy(dataMode = EnterpriseDataMode.PILOT)
        error(EnterpriseAccessError.ACCESS_DENIED, gateway.read(pilot, c))
        reply = review().put("data_mode", "PILOT")
        assertTrue(gateway.read(pilot, c) is EnterpriseAccessResult.Ok)
        error(EnterpriseAccessError.ACCESS_DENIED, gateway.read(summary(), c))
        for (bad in listOf(review().put("fueling_id", b), review().put("data_mode", "OTHER"))) {
            reply = bad
            error(EnterpriseAccessError.ACCESS_DENIED, gateway.read(summary(), c))
        }
        for (bad in listOf(review().put("state", "APPROVED"), review().put("state", "OTHER"), review().put("reason", ""),
            review().put("revision", 0), review().put("sequence", "3"), review().put("extra", a), review().put("recorded_at", "yesterday"),
            review().apply { remove("values") }, review().put("values", values().put("unit", "M3")), review().put("values", values().put("quantity", 50000)),
            review().put("values", values().put("quantity", "0")), review().put("values", values().put("paid_centavos", "-1")),
            review().put("values", values().put("fill", "HALF")), review().put("values", values().put("receipt_document_id", a)))) {
            reply = bad
            error(EnterpriseAccessError.UNAVAILABLE, gateway.read(summary(), c))
        }
        for (state in listOf("SUBMITTED", "IN_REVIEW", "CANCELLED", "APPROVED", "REJECTED")) {
            reply = review().put("state", state).put("reason", if (state == "REJECTED") "Conferir" else "")
            assertEquals(state, (gateway.read(summary(), c) as EnterpriseAccessResult.Ok).value.state.name)
        }
        status = 403
        error(EnterpriseAccessError.ACCESS_DENIED, gateway.read(summary(), c))
    }

    @Test fun `author expense correction uses the exact signed sequence and refuses foreign or inconsistent history`() = runBlocking {
        fun amounts() = JSONObject().put("category", "TOLL").put("payer", "EMPLOYEE")
            .put("paid_centavos", "1250").put("company_centavos", "1250")
        fun entry(sequence: Int, kind: String, state: String, reason: String = "") =
            amounts().put("revision", 1).put("sequence", sequence).put("state", state).put("kind", kind)
                .put("recorded_at", "2026-11-15T16:00:00Z").put("reason", reason)
        fun review() = amounts().put("expense_id", c).put("asset_id", b).put("reporting_day", "2026-11-15")
            .put("revision", 1).put("sequence", 3).put("state", "RETURNED").put("attachments", JSONArray())
            .put("history", JSONArray().put(entry(1, "SUBMIT", "SUBMITTED")).put(entry(2, "OPEN", "IN_REVIEW"))
                .put(entry(3, "RETURN", "RETURNED", "Conferir o valor").put("recorded_at", "2026-11-15T16:02:00.123456Z")))
        var reply = review()
        var status = 200
        val fixture = Fixture { request, index -> if (index == 0) response(request, login().toString(), cookie = true)
            else response(request, reply.toString(), status) }
        val gateway = EnterpriseExpenseHttpGateway(fixture.client)
        error(EnterpriseAccessError.ACCESS_DENIED, gateway.read(summary(account = b), c))
        error(EnterpriseAccessError.ACCESS_DENIED, gateway.read(summary(), "../review"))
        assertTrue(fixture.requests.isEmpty())
        val expense = (gateway.read(summary(), c) as EnterpriseAccessResult.Ok).value
        assertEquals("/v1/orgs/$a/expenses/$c/mine/read", fixture.requests.last().url.encodedPath)
        assertEquals("Conferir o valor", expense.reason)
        assertEquals(Instant.parse("2026-11-15T16:02:00.123456Z"), expense.recordedAt)
        assertFalse(expense.toString().contains(expense.reason))
        for (bad in listOf(review().put("state", "APPROVED"), review().put("revision", 3), review().put("company_centavos", "1300"),
            review().put("company_centavos", 1250), review().put("sequence", "3"), review().put("extra", a),
            review().also { it.getJSONArray("history").getJSONObject(2).put("reason", "") },
            review().also { it.getJSONArray("history").getJSONObject(1).put("paid_centavos", "2000") },
            review().also { it.getJSONArray("history").getJSONObject(1).put("state", "APPROVED") })) {
            reply = bad
            error(EnterpriseAccessError.UNAVAILABLE, gateway.read(summary(), c))
        }
        reply = review().put("expense_id", b)
        error(EnterpriseAccessError.ACCESS_DENIED, gateway.read(summary(), c))
        val correction = ExpenseCorrection(a, expense, ExpenseReviewValues("PARKING", "EMPLOYEE", 980, 800))
        assertNull(expense.afterCorrection(correction.amounts).recordedAt)
        reply = JSONObject().put("sequence", 4).put("revision", 2).put("state", "SUBMITTED").put("replayed", true)
        assertTrue(gateway.resubmit(summary(), correction) is EnterpriseAccessResult.Ok)
        val request = fixture.requests.last()
        assertEquals("/v1/orgs/$a/expenses/$c/mine/resubmit", request.url.encodedPath)
        assertNotNull(request.header("X-CSRF"))
        assertNotNull(request.header("Cookie"))
        assertNull(request.header("Authorization"))
        val command = body(request)
        assertEquals(a, command.getString("operation_id"))
        assertEquals(3, command.getInt("revision"))
        assertEquals("980", command.get("paid_centavos"))
        assertEquals("800", command.get("company_centavos"))
        assertFalse(command.has("asset_id"))
        reply.put("state", "APPROVED")
        error(EnterpriseAccessError.UNAVAILABLE, gateway.resubmit(summary(), correction))
        status = 404
        error(EnterpriseAccessError.ACCESS_DENIED, gateway.read(summary(), c))
    }

    @Test fun `the driver reads only the signed own review and never the manager route`() = runBlocking {
        fun review() = JSONObject().put("trip_id", c).put("review_state", "RETURNED").put("revision", 1).put("sequence", 3)
            .put("recorded_at", "2026-11-15T16:00:00Z").put("reason", "Conferir despesa").put("data_mode", "SYNTHETIC")
        var reply = review()
        val fixture = Fixture { request, index -> if (index == 0) response(request, login().toString(), cookie = true)
            else response(request, reply.toString()) }
        val gateway = com.anpfuel.data.enterprise.trip.EnterpriseMissionHttpGateway(fixture.client)
        error(EnterpriseAccessError.ACCESS_DENIED, gateway.read(summary(account = b), c))
        error(EnterpriseAccessError.ACCESS_DENIED, gateway.read(summary(), "../manager"))
        assertTrue(fixture.requests.isEmpty())
        val decision = (gateway.read(summary(), c) as EnterpriseAccessResult.Ok).value
        assertEquals("Conferir despesa", decision.reason)
        val request = fixture.requests.last()
        assertEquals("/v1/orgs/$a/trips/mine/$c/review/read", request.url.encodedPath)
        assertEquals(0, body(request).length())
        assertNotNull(request.header("X-CSRF"))
        assertNotNull(request.header("Cookie"))
        assertNull(request.header("Authorization"))
        val pilot = summary().copy(dataMode = EnterpriseDataMode.PILOT)
        error(EnterpriseAccessError.ACCESS_DENIED, gateway.read(pilot, c))
        reply = review().put("data_mode", "PILOT")
        assertTrue(gateway.read(pilot, c) is EnterpriseAccessResult.Ok)
        error(EnterpriseAccessError.ACCESS_DENIED, gateway.read(summary(), c))
        for (bad in listOf(review().put("trip_id", b), review().put("data_mode", "OTHER"))) {
            reply = bad
            error(EnterpriseAccessError.ACCESS_DENIED, gateway.read(summary(), c))
        }
        for (bad in listOf(review().put("reason", ""), review().put("reason", "a".repeat(281)), review().put("revision", "3"),
            review().put("review_state", "APPROVED"), review().put("review_state", "FUTURE"), review().put("sequence", 0),
            review().put("recorded_at", "unknown"), review().put("manager_id", b))) {
            reply = bad
            error(EnterpriseAccessError.UNAVAILABLE, gateway.read(summary(), c))
        }
    }

    @Test fun `context mode and manager guide come only from matched server responses`() = runBlocking {
        val company = metadata().put("data_mode", "PILOT")
        val permissions = JSONArray().put("fleet.asset.manage")
        var reply = read(company).put("permissions", permissions)
        val fixture = Fixture { request, index -> when (index) {
            0 -> response(request, login().toString(), cookie = true)
            1 -> response(request, page(listOf(company.put("permissions", permissions))).toString())
            else -> response(request, reply.toString())
        } }
        val binding = fixture.open()
        val listed = (fixture.gateway.list(binding) as EnterpriseAccessResult.Ok).value.contexts.single()
        assertEquals(EnterpriseDataMode.PILOT, listed.dataMode)
        assertNull(listed.panelGuide)
        val selected = (fixture.gateway.read(binding, listed) as EnterpriseAccessResult.Ok).value
        assertEquals(EnterprisePanelGuide.FLEET, selected.panelGuide)
        reply = read(company).put("permissions", JSONArray().put("fleet.asset.manage").put(1))
        assertNull((fixture.gateway.read(binding, listed) as EnterpriseAccessResult.Ok).value.panelGuide)
        for (invalid in listOf("SYNTHETIC", "pilot", "unknown", "")) {
            reply = read(metadata().put("data_mode", invalid))
            error(EnterpriseAccessError.ACCESS_DENIED, fixture.gateway.read(binding, listed))
        }
    }

    @Test fun `web capability hints do not grant or prevent driver access on Android`() = runBlocking {
        val hints = JSONArray(List(38) { "web.permission.$it" })
        val fixture = Fixture { request, index -> when (index) {
            0 -> response(request, login().toString(), cookie = true)
            1 -> response(request, read().put("permissions", hints).toString())
            else -> response(request, read().put("permissions", JSONArray()).toString())
        } }
        val binding = fixture.open()
        repeat(2) {
            val value = (fixture.gateway.read(binding, summary()) as EnterpriseAccessResult.Ok).value
            assertEquals(summary(), value)
        }
    }

    @Test fun `actual context DTOs bind account partition membership and expose minimum metadata only`() = runBlocking {
        val fixture = Fixture { request, index -> when (index) {
            0 -> response(request, login().toString(), cookie = true)
            1 -> response(request, page().toString())
            else -> response(request, read().toString())
        } }
        val binding = fixture.open()
        val page = (fixture.gateway.list(binding) as EnterpriseAccessResult.Ok).value
        assertEquals(listOf(summary()), page.contexts)
        assertNull(page.nextAfterOrganizationId)
        val result = fixture.gateway.read(binding, page.contexts.single()) as EnterpriseAccessResult.Ok
        assertEquals(summary(), result.value)
        assertEquals(setOf("limit"), body(fixture.requests[1]).keySet())
        assertEquals(100, body(fixture.requests[1]).getInt("limit"))
        assertEquals(setOf("organization_id", "membership_id"), body(fixture.requests[2]).keySet())
        for (request in fixture.requests.drop(1)) {
            assertEquals(origin, request.header("Origin"))
            assertEquals(cookie.substringBefore(';'), request.header("Cookie"))
            assertEquals("abv_company_csrf_${"d".repeat(64)}", request.header("X-CSRF"))
            assertFalse(body(request).has("account_id"))
            assertNull(request.header("Authorization"))
        }
        assertFalse(result.toString().contains(a))
        assertFalse(result.value.toString().contains("Synthetic"))
    }

    /** EMP-TRIP-005 (B-BR-EMP-380, EDR-244): only the read names the member's own employee record, strictly. */
    @Test fun `the context read carries the member's own employee identifier and refuses a malformed one`() = runBlocking {
        val employee = "7b0e2a54-0000-4000-8000-000000000005"
        val fixture = Fixture { request, index -> when (index) {
            0 -> response(request, login().toString(), cookie = true)
            1 -> response(request, page(listOf(metadata().put("employee_id", employee))).toString())
            else -> response(request, read().put("employee_id", employee).toString())
        } }
        val binding = fixture.open()
        val listed = (fixture.gateway.list(binding) as EnterpriseAccessResult.Ok).value.contexts.single()
        assertNull(listed.employeeId, "a list entry never supplies the driver identity")
        val selected = (fixture.gateway.read(binding, listed) as EnterpriseAccessResult.Ok).value
        assertEquals(employee, selected.employeeId)
        assertEquals(summary().copy(employeeId = employee), selected)
        assertFalse(selected.toString().contains(employee))
        // An older server without the field reads as unknown; a malformed value refuses the read.
        val older = Fixture { request, index -> if (index == 0) response(request, login().toString(), cookie = true) else response(request, read().toString()) }
        assertNull((older.gateway.read(older.open(), summary()) as EnterpriseAccessResult.Ok).value.employeeId)
        for (bad in listOf(employee.uppercase(), "", "00000000-0000-0000-0000-000000000000", "synthetic")) {
            val malformed = Fixture { request, index -> if (index == 0) response(request, login().toString(), cookie = true)
                else response(request, read().put("employee_id", bad).toString()) }
            error(EnterpriseAccessError.UNAVAILABLE, malformed.gateway.read(malformed.open(), summary()))
        }
    }

    @Test fun `B-BR-EMP-171 closed unknown or contradictory lifecycle metadata cannot open a context`() = runBlocking {
        for ((state, reason) in listOf("CLOSED" to "", "FUTURE" to "", "ACTIVE" to "SECURITY",
            "SUSPENDED" to "", "ARCHIVED" to "unexpected", "PENDING_SETUP" to "BILLING")) {
            val value = metadata().put("state", state).put("suspension_reason", reason)
            val fixture = Fixture { request, index -> when (index) {
                0 -> response(request, login().toString(), cookie = true)
                1 -> response(request, page(listOf(value)).toString())
                else -> response(request, read(value).toString())
            } }
            val binding = fixture.open()
            // A failed lifecycle check must also withdraw any previous offline display hint.
            error(EnterpriseAccessError.ACCESS_DENIED, fixture.gateway.list(binding))
            error(EnterpriseAccessError.ACCESS_DENIED, fixture.gateway.read(binding, summary()))
        }
    }

    @Test fun `SCR-ORG-12 two companies retain distinct notices and a read can replace the old one`() = runBlocking {
        val archived = metadata().put("state", "ARCHIVED").put("suspension_reason", "SECURITY")
        val active = metadata(b, c).put("state", "ACTIVE").put("suspension_reason", "")
        val suspended = metadata().put("state", "SUSPENDED").put("suspension_reason", "TERMS")
        val fixture = Fixture { request, index -> when (index) {
            0 -> response(request, login().toString(), cookie = true)
            1 -> response(request, page(listOf(archived, active)).toString())
            else -> response(request, read(suspended).toString())
        } }
        val at = java.time.Instant.parse("2026-11-10T12:00:00Z")
        val gateway = EnterpriseContextHttpGateway(fixture.client) { at }
        val binding = (gateway.open() as EnterpriseAccessResult.Ok).value
        val contexts = (gateway.list(binding) as EnterpriseAccessResult.Ok).value.contexts
        assertEquals("ARCHIVED", contexts[0].status?.state?.name)
        assertEquals("SECURITY", contexts[0].status?.reason?.name)
        assertFalse(contexts[0].offersNewWork)
        assertTrue(contexts[1].offersNewWork)
        assertNull(contexts[1].status?.reason)
        val selected = (gateway.read(binding, contexts[0]) as EnterpriseAccessResult.Ok).value
        assertEquals("SUSPENDED", selected.status?.state?.name)
        assertEquals("TERMS", selected.status?.reason?.name)
        assertEquals(at, selected.status?.observedAt)
    }

    @Test fun `empty scanned pages retain the forward cursor and the next request sends it exactly`() = runBlocking {
        val fixture = Fixture { request, index -> when (index) {
            0 -> response(request, login().toString(), cookie = true)
            1 -> response(request, page(emptyList(), a).toString())
            else -> response(request, page(listOf(metadata(b))).toString())
        } }
        val binding = fixture.open()
        val first = (fixture.gateway.list(binding) as EnterpriseAccessResult.Ok).value
        assertTrue(first.contexts.isEmpty())
        assertEquals(a, first.nextAfterOrganizationId)
        assertEquals(listOf(summary(b)), (fixture.gateway.list(binding, first.nextAfterOrganizationId) as EnterpriseAccessResult.Ok).value.contexts)
        assertEquals(a, body(fixture.requests.last()).getString("after_org_id"))
    }

    @Test fun `generic 403 and 404 context refusal is definitive even without a JSON private body`() = runBlocking {
        for (status in listOf(403, 404)) {
            val fixture = Fixture { request, index -> if (index == 0) response(request, login().toString(), cookie = true)
                else response(request, "Synthetic denial", status, json = false) }
            error(EnterpriseAccessError.ACCESS_DENIED, fixture.gateway.list(fixture.open()))
        }
        val fixture = Fixture { request, index -> if (index == 0) response(request, login().toString(), cookie = true)
            else response(request, "{\"error\":{\"code\":\"UNAVAILABLE\"}}", 503) }
        error(EnterpriseAccessError.UNAVAILABLE, fixture.gateway.read(fixture.open(), summary()))
    }

    @Test fun `wrong account org membership and foreign local selectors refuse without granting a selection`() = runBlocking {
        for (value in listOf(read().put("account_id", b), read(metadata(b)), read(metadata(member = c)))) {
            val fixture = Fixture { request, index -> if (index == 0) response(request, login().toString(), cookie = true) else response(request, value.toString()) }
            error(EnterpriseAccessError.ACCESS_DENIED, fixture.gateway.read(fixture.open(), summary()))
        }
        val fixture = Fixture { request, _ -> response(request, login().toString(), cookie = true) }
        val binding = fixture.open()
        error(EnterpriseAccessError.ACCESS_DENIED, fixture.gateway.read(binding, summary(account = b)))
        error(EnterpriseAccessError.ACCESS_DENIED, fixture.gateway.read(binding, summary(server = "https://other.example.invalid")))
        assertEquals(1, fixture.requests.size)
    }

    @Test fun `a suspended access carries only the company name and an older server sends none`() = runBlocking {
        for ((names, expected) in listOf(null to emptyList(), JSONArray() to emptyList(),
            JSONArray().put(JSONObject().put("name", "Synthetic company B")) to listOf("Synthetic company B"))) {
            val body = page().apply { if (names != null) put("suspended_memberships", names) }
            val fixture = Fixture { request, index -> if (index == 0) response(request, login().toString(), cookie = true) else response(request, body.toString()) }
            val result = fixture.gateway.list(fixture.open()) as EnterpriseAccessResult.Ok
            assertEquals(expected, result.value.suspended)
            assertEquals(1, result.value.contexts.size)
        }
    }

    @Test fun `duplicate malformed unsorted oversized and backward pages refuse honestly`() = runBlocking {
        val bodies = listOf(
            page(listOf(metadata(), metadata())), page(listOf(metadata(b), metadata())), page(List(101) { metadata() }),
            page().put("next_after_org_id", "invalid"), page().put("next_after_org_id", JSONObject.NULL),
            page(listOf(metadata(b)), a), page(listOf(metadata().put("name", "\nprivate"))),
            page(listOf(metadata().put("membership_id", "bad"))),
            page().put("suspended_memberships", JSONArray().put(JSONObject().put("name", "\nprivate"))),
            page().put("suspended_memberships", JSONArray().put("Synthetic company")),
        )
        for (value in bodies) {
            val fixture = Fixture { request, index -> if (index == 0) response(request, login().toString(), cookie = true) else response(request, value.toString()) }
            error(EnterpriseAccessError.UNAVAILABLE, fixture.gateway.list(fixture.open()))
        }
        val fixture = Fixture { request, index -> if (index == 0) response(request, login().toString(), cookie = true) else response(request, page(emptyList(), a).toString()) }
        error(EnterpriseAccessError.UNAVAILABLE, fixture.gateway.list(fixture.open(), a))
    }

    @Test fun `background or source identity changes withhold late context reads`() = runBlocking {
        for (mode in listOf("background", "family", "account", "logout")) {
            val entered = CountDownLatch(1)
            val release = CountDownLatch(1)
            val fixture = Fixture { request, index -> if (index == 0) response(request, login().toString(), cookie = true) else {
                entered.countDown(); check(release.await(5, TimeUnit.SECONDS)); response(request, read().toString())
            } }
            val binding = fixture.open()
            val pending = async(Dispatchers.Default) { fixture.gateway.read(binding, summary()) }
            assertTrue(entered.await(5, TimeUnit.SECONDS))
            when (mode) {
                "background" -> fixture.fence.markBackground()
                "family" -> fixture.stored = fixture.stored!!.copy(familyId = b)
                "account" -> fixture.stored = fixture.stored!!.copy(accountId = b)
                else -> fixture.sessions.clear()
            }
            release.countDown()
            error(EnterpriseAccessError.STALE, pending.await())
        }
    }

    @Test fun `outgoing gateway cleanup cannot cancel incoming open or borrow its channel in either direction`() = runBlocking {
        for (direction in listOf("invitation-context", "context-invitation", "context-context")) {
            val entered = CountDownLatch(1)
            val release = CountDownLatch(1)
            val fixture = Fixture { request, index -> when {
                index == 0 -> response(request, login().toString(), cookie = true)
                index == 1 -> { entered.countDown(); check(release.await(5, TimeUnit.SECONDS)); response(request, login().toString(), cookie = true) }
                request.url.encodedPath.endsWith("/invitations/preview") -> response(request, preview().toString())
                else -> response(request, page().toString())
            } }
            val invitation = EnterpriseInvitationHttpGateway(fixture.client)
            val outgoingContext = fixture.gateway
            val incomingContext = EnterpriseContextHttpGateway(fixture.client)
            val first = if (direction == "invitation-context") invitation.open() else outgoingContext.open()
            val oldBinding = (first as EnterpriseAccessResult.Ok).value
            val incoming = async(Dispatchers.Default) { if (direction == "context-invitation") invitation.open() else incomingContext.open() }
            assertTrue(entered.await(5, TimeUnit.SECONDS))
            if (direction == "invitation-context") invitation.invalidate() else outgoingContext.invalidate()
            assertFalse(fixture.calls.last().isCanceled())
            val oldPost = if (direction == "invitation-context") invitation.preview(oldBinding, "code") else outgoingContext.list(oldBinding)
            error(EnterpriseAccessError.STALE, oldPost)
            assertEquals(2, fixture.requests.size)
            release.countDown()
            val current = (incoming.await() as EnterpriseAccessResult.Ok).value
            if (direction == "context-invitation") assertTrue(invitation.preview(current, "code") is EnterpriseAccessResult.Ok)
            else assertTrue(incomingContext.list(current) is EnterpriseAccessResult.Ok)
            assertEquals(3, fixture.requests.size)
        }
    }
}
