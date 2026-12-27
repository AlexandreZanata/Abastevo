package com.anpfuel.data.remote.ranking

import com.anpfuel.application.portable.AuthApiResult
import com.anpfuel.application.portable.AuthFlow
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.data.local.auth.AndroidAnonymousDeviceKeys
import com.anpfuel.data.remote.AnonymousProofHttpClient
import com.anpfuel.data.remote.PhotoProofTransport
import com.anpfuel.domain.comparison.ComparisonState
import com.anpfuel.domain.portable.PortableAuth
import com.anpfuel.domain.valueobject.FuelProduct
import io.mockk.every
import io.mockk.mockk
import java.io.File
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.runBlocking
import okhttp3.OkHttpClient
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.json.JSONObject
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

class StationComparisonTransportTest {
    private val station = "11111111-1111-4111-8111-111111111111"
    private val session = PortableAuth.Session("synthetic-family", "synthetic-account",
        "synthetic-access", "synthetic-refresh", 1100L, 10000L)

    private fun client(server: MockWebServer): StationComparisonClient {
        val keys = mockk<AndroidAnonymousDeviceKeys>()
        val identity = mockk<AnonymousProofHttpClient>()
        val auth = mockk<AuthFlow>()
        val sessions = mockk<AuthSessionStore>()
        every { sessions.load() } returns session
        every { auth.refreshSession() } returns AuthApiResult.Ok(session)
        every { auth.rehydrate() } returns AuthFlow.AuthState.Active(session)
        every { keys.ensureKey() } returns true
        every { keys.fingerprint() } returns "fp:" + "a".repeat(64)
        every { keys.publicJwk() } returns ("synthetic-x" to "synthetic-y")
        every { keys.signDigest(any()) } returns ByteArray(64) { 1 }
        every { keys.signSha256Digest(any()) } returns ByteArray(64) { 1 }
        every { identity.requestChallenge(any(), any()) } answers {
            AnonymousProofHttpClient.ChallengeResponse("challenge", "$station." + "1".repeat(32), firstArg(), secondArg(), "{}")
        }
        every { identity.register(any(), any(), any(), any()) } returns """{"contributor_id":"synthetic","key_id":"synthetic"}"""
        every { identity.bind(any(), any(), any(), any()) } returns """{"binding":{}}"""
        val origin = server.url("/").toString().trimEnd('/')
        val http = OkHttpClient.Builder().callTimeout(5, TimeUnit.SECONDS).build()
        val proof = PhotoProofTransport(keys, identity, auth, origin, http)
        return StationComparisonClient(auth, sessions, proof, PriceRankingHttpClient(http, origin), ComparisonHistory(http, origin))
    }

    @Test fun deniedReadChecksFreeHistoryAndNeverReplaysTheSignature() {
        MockWebServer().use { server ->
            val client = client(server)
            server.enqueue(MockResponse().setResponseCode(403).setBody("""{"error":{"code":"official.capability-required"}}"""))
            server.enqueue(MockResponse().setBody("""{"items":[]}"""))
            val result = runBlocking { client.read(station, FuelProduct.ETHANOL, "DF") }
            assertEquals(ComparisonState.Unsurveyed, result)
            assertEquals(2, server.requestCount)
            val signed = server.takeRequest()
            assertEquals("POST", signed.method)
            assertEquals("/v1/prices/comparison", signed.path)
            assertNotNull(signed.getHeader("Signature"))
            val body = JSONObject(signed.body.readUtf8())
            assertEquals(session.familyId, body.getString("family_id"))
            assertEquals(station, body.getJSONArray("station_ids").getString(0))
            val history = server.takeRequest()
            assertEquals("GET", history.method)
            assertNull(history.getHeader("Signature"))
            assertEquals("/v1/stations/$station/official-prices", history.requestUrl?.encodedPath)
            server.enqueue(MockResponse().setResponseCode(503))
            assertEquals(ComparisonState.Unavailable, runBlocking { client.read(station, FuelProduct.ETHANOL, "DF") })
            assertEquals(3, server.requestCount)
        }
    }

    @Test fun boundsMustMatchTheSignedSurveyAndCityMean() {
        val report = File("../contracts/testdata/parity/station-comparison-v1.json").readText()
        val page = """{
            "source":{"survey_week_start":"2026-12-13","revision_id":"$station"},
            "interpretation":{"product":{"fuel":"ETHANOL","unit":"L"}},
            "generated_at":"2026-12-22T00:00:00Z","stations":[],
            "areas":[{"state":"DF","level":"MUNICIPALITY","ibge_code":"5300108","observations":8,
            "mean":{"numerator":"44800","denominator":"8"},"min_milli_brl":5200,"max_milli_brl":5900}]
        }"""
        MockWebServer().use { server ->
            val client = client(server)
            for (answer in listOf(page, page.replace("44800", "44400"), page.replace("2026-12-13", "2026-12-06"))) {
                server.enqueue(MockResponse().setBody(report))
                server.enqueue(MockResponse().setBody(answer))
                val result = runBlocking { client.read(station, FuelProduct.ETHANOL, "DF") }
                val row = (result as ComparisonState.Available).report
                assertEquals(if (answer == page) .5f else null, row.marker)
                assertEquals(5550L, row.station)
                assertEquals("POST", server.takeRequest().method)
                val query = server.takeRequest().requestUrl!!
                assertEquals("2026-12-13", query.queryParameter("survey_week_start"))
                assertEquals("5300108", query.queryParameter("ibge_code"))
            }
        }
    }
}
