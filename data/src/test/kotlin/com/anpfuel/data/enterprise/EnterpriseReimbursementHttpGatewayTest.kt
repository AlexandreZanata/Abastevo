package com.anpfuel.data.enterprise

import com.anpfuel.application.enterprise.*
import com.anpfuel.application.portable.AuthApiResult
import com.anpfuel.application.portable.AuthFlow
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.data.enterprise.expense.EnterpriseReimbursementHttpGateway
import com.anpfuel.domain.enterprise.EnterprisePartition
import com.anpfuel.domain.enterprise.expense.ReimbursementState
import com.anpfuel.domain.portable.PortableAuth
import io.mockk.every
import io.mockk.mockk
import java.math.BigInteger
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

/** B-BR-EMP-780: the own balances through the real company client; every contradiction or foreign record refuses the answer. */
class EnterpriseReimbursementHttpGatewayTest {
    private fun id(n: Int) = "7b0e2a54-0000-4000-8000-" + n.toString().padStart(12, '0')
    private val account = id(1)
    private val org = id(2)
    private val employee = id(5)
    private val origin = "https://api.example.invalid"
    private val cookie = "__Host-empresas-session=abv_company_${"c".repeat(64)}; Path=/; Expires=Thu, 01 Jan 2099 08:00:00 GMT; Secure; HttpOnly; SameSite=Strict"
    private val context = EnterpriseContextSummary(EnterprisePartition.of(account, origin, org), id(3), "Synthetic company", employee)
    private fun login() = JSONObject().put("account_id", account).put("csrf_token", "abv_company_csrf_${"d".repeat(64)}")
        .put("authenticated_at", "2098-12-31T23:55:00Z").put("expires_at", "2099-01-01T08:00:00Z")
    private fun cost(n: Int = 70, due: String = "3250", paid: String = "2000", rest: String = "1250", state: String = "PARTIALLY_SETTLED") =
        JSONObject().put("expense_id", id(n)).put("source", "DIRECT").put("category", "TOLL").put("asset_id", id(80)).put("reporting_day", "2026-11-15")
            .put("employee_id", employee).put("employee_name", "Synthetic member").put("state", state).put("revision", 2)
            .put("due_centavos", due).put("paid_centavos", paid).put("remaining_centavos", rest)
    private fun page(vararg items: JSONObject, cursor: String = "", total: Any = "3050") = JSONObject().put("items", JSONArray(items.toList()))
        .put("open_records", 2).put("open_centavos", total).put("next_cursor", cursor).put("data_mode", "SYNTHETIC")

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
        val gateway = EnterpriseReimbursementHttpGateway(CompanyAccessClient(OkHttpClient.Builder().addInterceptor(Interceptor { chain ->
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

    @Test fun `the member reads exact balances from the own route only`(): Unit = runBlocking {
        val fuel = cost(71, "1800", "0", "1800", "OPEN").put("source", "FUELING").put("category", "FUEL")
        val fixture = answering(page(cost(), fuel, cursor = "next-page"))
        val page = (fixture.gateway.mine(context, false, null) as EnterpriseAccessResult.Ok).value
        assertEquals("/v1/orgs/$org/reimbursements/mine/list", fixture.requests.last().url.encodedPath)
        assertEquals(listOf(1_250L, 1_800L), page.items.map { it.remaining })
        assertEquals(BigInteger("3050"), page.openTotal)
        assertEquals("next-page", page.next)
        fun sent() = JSONObject(Buffer().also { fixture.requests.last().body!!.writeTo(it) }.readUtf8())
        assertEquals(setOf("limit"), sent().keySet())
        fixture.gateway.mine(context, true, "next-page")
        assertTrue(sent().getBoolean("history"))
        assertEquals("next-page", sent().getString("cursor"))
        assertNull(fixture.requests.last().header("Authorization"))
        assertNotNull(fixture.requests.last().header("X-CSRF"))
        // The total can pass the range of a 64-bit number and stays exact.
        val large = answering(page(cost(), total = "9999999999999999999"))
        assertEquals(BigInteger("9999999999999999999"), (large.gateway.mine(context, false, null) as EnterpriseAccessResult.Ok).value.openTotal)
    }

    @Test fun `a cancelled cost that was already paid asks for the return and settled costs need the history`(): Unit = runBlocking {
        val over = cost(due = "0", paid = "2000", rest = "0", state = "OVERPAID")
        val value = (answering(page(over)).gateway.mine(context, false, null) as EnterpriseAccessResult.Ok).value.items.single()
        assertEquals(ReimbursementState.OVERPAID, value.state)
        assertEquals(2_000L, value.toReturn)
        val settled = page(cost(paid = "3250", rest = "0", state = "SETTLED"))
        error(EnterpriseAccessError.UNAVAILABLE, answering(settled).gateway.mine(context, false, null))
        assertTrue(answering(settled).gateway.mine(context, true, null) is EnterpriseAccessResult.Ok)
    }

    @Test fun `another member's record refuses the whole answer`(): Unit = runBlocking {
        error(EnterpriseAccessError.ACCESS_DENIED, answering(page(cost(), cost(71).put("employee_id", id(6)))).gateway.mine(context, false, null))
        val unknown = answering(page(cost()))
        error(EnterpriseAccessError.UNAVAILABLE, unknown.gateway.mine(context.copy(employeeId = null), false, null))
        val foreign = context.copy(partition = EnterprisePartition.of(id(9), origin, org))
        error(EnterpriseAccessError.ACCESS_DENIED, unknown.gateway.mine(foreign, false, null))
        val elsewhere = context.copy(partition = EnterprisePartition.of(account, "https://other.example.invalid", org))
        error(EnterpriseAccessError.ACCESS_DENIED, unknown.gateway.mine(elsewhere, false, null))
        assertTrue(unknown.requests.isEmpty(), "nothing is asked with another account or server")
    }

    @Test fun `an answer that contradicts itself is no answer`(): Unit = runBlocking {
        val bad = mapOf(
            "rest" to page(cost(rest = "1249")), "state" to page(cost(state = "OPEN")), "unknown state" to page(cost(state = "FUTURE")),
            "number as money" to page(cost().put("due_centavos", 3250)), "decimal money" to page(cost(due = "32.50")),
            "leading zero" to page(cost(due = "03250")), "fuel as direct" to page(cost().put("category", "FUEL")),
            "unknown type" to page(cost().put("category", "OTHER_THING")), "unknown source" to page(cost().put("source", "TRIP")),
            "day" to page(cost().put("reporting_day", "2026-02-30")), "revision" to page(cost().put("revision", 0)),
            "extra field" to page(cost().put("paid_by", id(8))), "repeated cost" to page(cost(), cost()),
            "cursor without items" to page(cursor = "n"), "total as number" to page(cost(), total = 3050), "negative total" to page(cost(), total = "-1"),
            "mode" to page(cost()).put("data_mode", "OTHER"), "missing total" to page(cost()).apply { remove("open_centavos") },
        )
        for ((case, value) in bad) error(EnterpriseAccessError.UNAVAILABLE, answering(value).gateway.mine(context, false, null), case)
    }

    @Test fun `a denial withdraws the balance and an outage does not claim one`(): Unit = runBlocking {
        for (status in listOf(403, 404)) error(EnterpriseAccessError.ACCESS_DENIED, answering(JSONObject(), status).gateway.mine(context, false, null))
        error(EnterpriseAccessError.UNAVAILABLE, answering(JSONObject(), 503).gateway.mine(context, false, null))
        // The session changed while the answer was on its way: the late balance belongs to nobody here.
        lateinit var fixture: Fixture
        fixture = Fixture { fixture.stored = PortableAuth.Session(id(9), id(9), "other-access", "other-refresh", 2000, 4000); 200 to page(cost()).toString() }
        error(EnterpriseAccessError.STALE, fixture.gateway.mine(context, false, null))
    }
}
