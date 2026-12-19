package com.anpfuel.data.remote.premium

import com.anpfuel.data.remote.PhotoOperationRefused
import com.anpfuel.domain.premium.AdRewardRead
import com.anpfuel.domain.premium.AdRewardReason
import com.anpfuel.domain.premium.AdRewardTicketState
import com.anpfuel.domain.premium.AdTicketIssue
import com.anpfuel.domain.premium.PremiumSource
import com.anpfuel.domain.repository.ContributionRateLimited
import java.io.IOException
import java.time.Instant
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.test.runTest
import okhttp3.OkHttpClient
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.json.JSONObject
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/** Wire contract of docs/product/payments/rewarded-ads.md, "API contract (v1)". */
class AdRewardHttpClientTest {
    private val ticketId = "6666abcd-6666-4666-8666-666666666666"
    private val operationId = "7777abcd-7777-4777-8777-777777777777"
    private val family = "11111111-1111-4111-8111-111111111111"
    private val offer = """
        {"enabled":true,"minutes_per_ad":360,"daily_limit":4,"credited_today":1,"open_tickets":0,
         "can_request":true,"reason":"ok","earned_until":"2026-12-20T15:00:00Z",
         "day_resets_at":"2026-12-20T03:00:00Z",
         "ticket":{"ticket_id":"$ticketId","state":"credited","credited_minutes":360}}
    """.trimIndent()

    private data class Signed(val path: String, val key: String, val owner: String, val body: JSONObject)

    private fun client(
        server: MockWebServer? = null,
        session: suspend (String) -> Pair<String, String> = { family to "token-1" },
        signed: suspend (Signed) -> JSONObject = { error("not signed") },
    ): Pair<AdRewardHttpClient, MutableList<Signed>> {
        val sent = mutableListOf<Signed>()
        val api = AdRewardHttpClient(
            http = OkHttpClient(),
            baseUrl = server?.url("/")?.toString() ?: "http://127.0.0.1:9/",
            session = session,
            signed = { path, key, owner, body -> Signed(path, key, owner, body).also { sent += it }.let { signed(it) } },
        )
        return api to sent
    }

    @Test fun `offer read sends only the session proof and the owner's ticket`() = runTest {
        MockWebServer().use { server ->
            server.enqueue(MockResponse().setBody(offer))
            val (api, _) = client(server)
            val read = api.offer("acct", ticketId) as AdRewardRead.Ok
            assertEquals(360, read.offer.minutesPerAd)
            assertEquals(4, read.offer.dailyLimit)
            assertEquals(1, read.offer.creditedToday)
            assertEquals(AdRewardReason.OK, read.offer.reason)
            assertEquals(Instant.parse("2026-12-20T15:00:00Z"), read.offer.earnedUntil)
            assertEquals(Instant.parse("2026-12-20T03:00:00Z"), read.offer.dayResetsAt)
            assertEquals(AdRewardTicketState.CREDITED, read.offer.ticket?.state)
            assertEquals(360, read.offer.ticket?.creditedMinutes)
            val request = server.takeRequest(1, TimeUnit.SECONDS)!!
            assertEquals("/v1/premium/ad-rewards/offer", request.path)
            assertEquals("POST", request.method)
            assertEquals("no-store", request.getHeader("Cache-Control"))
            val body = JSONObject(request.body.readUtf8())
            assertEquals(setOf("family_id", "access_token", "ticket_id"), body.keySet())
            assertEquals(ticketId, body.getString("ticket_id"))
        }
    }

    @Test fun `offer read without a ticket omits the field and accepts nulls`() = runTest {
        MockWebServer().use { server ->
            server.enqueue(
                MockResponse().setBody(
                    JSONObject(offer).put("earned_until", JSONObject.NULL).put("ticket", JSONObject.NULL).toString(),
                ),
            )
            val (api, _) = client(server)
            val read = api.offer("acct") as AdRewardRead.Ok
            assertNull(read.offer.earnedUntil)
            assertNull(read.offer.ticket)
            assertEquals(setOf("family_id", "access_token"), JSONObject(server.takeRequest().body.readUtf8()).keySet())
        }
    }

    @Test fun `unknown reasons and ticket states stay explicit`() = runTest {
        MockWebServer().use { server ->
            val future = JSONObject(offer).put("reason", "future-limit")
            future.getJSONObject("ticket").put("state", "future").put("credited_minutes", 0)
            server.enqueue(MockResponse().setBody(future.toString()))
            val read = client(server).first.offer("acct", ticketId) as AdRewardRead.Ok
            assertEquals(AdRewardReason.UNKNOWN, read.offer.reason)
            assertEquals(false, read.offer.mayRequest)
            assertEquals(AdRewardTicketState.UNKNOWN, read.offer.ticket?.state)
        }
    }

    @Test fun `malformed offers are refused as invalid`() = runTest {
        val broken = listOf(
            JSONObject(offer).put("minutes_per_ad", "360"),
            JSONObject(offer).put("minutes_per_ad", 360.5),
            JSONObject(offer).put("minutes_per_ad", 0),
            JSONObject(offer).put("daily_limit", 99),
            JSONObject(offer).put("enabled", "true"),
            JSONObject(offer).apply { remove("can_request") },
            JSONObject(offer).put("earned_until", "tomorrow"),
            JSONObject(offer).put("reason", "x".repeat(65)),
            JSONObject(offer).put("ticket", JSONObject(offer).getJSONObject("ticket").put("ticket_id", "NOPE")),
            JSONObject(offer).put("ticket", JSONObject(offer).getJSONObject("ticket").put("credited_minutes", 0)),
        )
        broken.forEach { body ->
            MockWebServer().use { server ->
                server.enqueue(MockResponse().setBody(body.toString()))
                assertEquals(AdRewardRead.Invalid, client(server).first.offer("acct"), body.toString())
            }
        }
        MockWebServer().use { server ->
            server.enqueue(MockResponse().setBody("not json"))
            assertEquals(AdRewardRead.Invalid, client(server).first.offer("acct"))
        }
    }

    @Test fun `offer http failures map to typed reads`() = runTest {
        mapOf(
            400 to AdRewardRead.Invalid,
            401 to AdRewardRead.SignInRequired,
            403 to AdRewardRead.Denied,
            404 to AdRewardRead.Denied,
            429 to AdRewardRead.Unavailable,
            503 to AdRewardRead.Unavailable,
        ).forEach { (code, expected) ->
            MockWebServer().use { server ->
                server.enqueue(MockResponse().setResponseCode(code).setBody("{}"))
                assertEquals(expected, client(server).first.offer("acct"), code.toString())
            }
        }
    }

    @Test fun `offer read refuses bad input and session failures before or without a request`() = runTest {
        MockWebServer().use { server ->
            val (api, _) = client(server)
            assertEquals(AdRewardRead.Invalid, api.offer("", null))
            assertEquals(AdRewardRead.Invalid, api.offer("acct", "ticket"))
            assertEquals(0, server.requestCount)
        }
        val signedOut = client(session = { throw AdSignInRequired() }).first
        assertEquals(AdRewardRead.SignInRequired, signedOut.offer("acct"))
        val switched = client(session = { throw AdOwnerChanged() }).first
        assertEquals(AdRewardRead.OwnerChanged, switched.offer("acct"))
        val offline = client(session = { throw IOException("offline") }).first
        assertEquals(AdRewardRead.Unavailable, offline.offer("acct"))
    }

    @Test fun `a ticket request is signed and carries only the operation id`() = runTest {
        val answer = JSONObject().put("ticket_id", ticketId).put("expires_at", "2026-12-19T12:30:00Z")
            .put("offer", JSONObject(offer).put("ticket", JSONObject.NULL))
        val (api, sent) = client(signed = { answer })

        val issued = api.issueTicket("acct", operationId) as AdTicketIssue.Issued

        assertEquals(ticketId, issued.ticketId)
        assertEquals(Instant.parse("2026-12-19T12:30:00Z"), issued.expiresAt)
        assertEquals(360, issued.offer.minutesPerAd)
        val call = sent.single()
        assertEquals("/v1/premium/ad-rewards/tickets", call.path)
        assertEquals(operationId, call.key)
        assertEquals("acct", call.owner)
        assertEquals(setOf("operation_id"), call.body.keySet())
    }

    @Test fun `ticket refusals map to typed answers`() = runTest {
        val cases = mapOf<Exception, AdTicketIssue>(
            PhotoOperationRefused(400) to AdTicketIssue.Invalid,
            PhotoOperationRefused(401) to AdTicketIssue.SignInRequired,
            PhotoOperationRefused(403) to AdTicketIssue.Denied,
            PhotoOperationRefused(409) to AdTicketIssue.Denied,
            PhotoOperationRefused(429) to AdTicketIssue.Limited(null),
            ContributionRateLimited(60) to AdTicketIssue.Limited(60),
            PhotoOperationRefused(503) to AdTicketIssue.Unavailable,
            IOException("offline") to AdTicketIssue.Unavailable,
            IOException("photo.identity-changed") to AdTicketIssue.OwnerChanged,
            AdSignInRequired() to AdTicketIssue.SignInRequired,
            AdOwnerChanged() to AdTicketIssue.OwnerChanged,
        )
        cases.forEach { (failure, expected) ->
            val (api, _) = client(signed = { throw failure })
            assertEquals(expected, api.issueTicket("acct", operationId), failure.toString())
        }
    }

    @Test fun `bad ticket answers and inputs are invalid`() = runTest {
        val good = JSONObject().put("ticket_id", ticketId).put("expires_at", "2026-12-19T12:30:00Z").put("offer", JSONObject(offer))
        listOf(
            JSONObject(good.toString()).put("ticket_id", "NOPE"),
            JSONObject(good.toString()).put("expires_at", "later"),
            JSONObject(good.toString()).apply { remove("offer") },
        ).forEach { answer ->
            val (api, _) = client(signed = { answer })
            assertEquals(AdTicketIssue.Invalid, api.issueTicket("acct", operationId), answer.toString())
        }
        val (api, sent) = client(signed = { good })
        assertEquals(AdTicketIssue.Invalid, api.issueTicket("acct", "op"))
        assertEquals(AdTicketIssue.Invalid, api.issueTicket("", operationId))
        assertTrue(sent.isEmpty())
    }

    @Test fun `the premium status accepts the ads source`() {
        val status = PremiumStatusJson.decode(
            JSONObject(
                """
                {"policy_version":1,"state":"ACTIVE","reason":"verified-ads","capabilities":["vehicles.multiple"],
                 "valid_until":"2026-12-20T15:00:00Z","retained_data_access":true,"payments_configured":true,
                 "tiers":[{"tier":"PRO","source":"ads","valid_until":"2026-12-20T15:00:00Z"}]}
                """.trimIndent(),
            ),
        )
        assertEquals(PremiumSource.ADS, status.tiers.single().source)
    }
}
