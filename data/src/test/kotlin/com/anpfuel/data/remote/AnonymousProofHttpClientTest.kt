package com.anpfuel.data.remote

import java.io.IOException
import java.util.concurrent.TimeUnit
import okhttp3.OkHttpClient
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Test
import java.time.Instant

/**
 * P10-T03: anonymous-proof HTTP bindings (challenge/register/rotate).
 *
 * Network-only with MockWebServer: paths, methods and JSON envelopes are
 * asserted; failures and empty bodies throw. Bodies cap at 64 KiB.
 */
class AnonymousProofHttpClientTest {

    private val fingerprint = "fp:e568c4f52605d14215f6e649000e4ffc2da4caa4bdcbbf2b8bcd9937ff9ea624"

    private fun client(server: MockWebServer): AnonymousProofHttpClient =
        AnonymousProofHttpClient(
            client = OkHttpClient.Builder()
                .connectTimeout(2L, TimeUnit.SECONDS)
                .readTimeout(2L, TimeUnit.SECONDS)
                .build(),
            baseUrl = server.url("/").toString(),
        )

    @Test
    fun `challenge posts fingerprint and parses reply`() {
        val server = MockWebServer()
        try {
            server.enqueue(
                MockResponse().setResponseCode(201)
                    .setBody(
                        "{\"challenge_id\":\"ch-1\",\"nonce\":\"ch-1.client-1\"," +
                            "\"fingerprint\":\"$fingerprint\",\"purpose\":\"REGISTER\"}",
                    ),
            )
            val out = client(server).requestChallenge(fingerprint, "REGISTER")
            assertTrue(out.challengeId == "ch-1")
            val recorded = server.takeRequest()
            assertTrue(recorded.path == "/v1/identity/challenges")
            assertTrue(recorded.method == "POST")
            assertTrue(recorded.body.readUtf8().contains(fingerprint))
        } finally {
            server.shutdown()
        }
    }

    @Test
    fun `register and rotate post frozen envelopes`() {
        val server = MockWebServer()
        try {
            val api = client(server)
            server.enqueue(MockResponse().setResponseCode(201).setBody("""{"contributor_id":"c1"}"""))
            val lines = listOf(
                "\"@method\": POST",
                "\"@authority\": api.example.invalid",
                "\"@path\": /v1/contributors",
                "\"@query\": ",
                "\"created\": 1",
                "\"expires\": 2",
                "\"keyid\": \"$fingerprint\"",
                "\"nonce\": \"ch-1.client-1\"",
            )
            api.register("X", "Y", "ch-1", AnonymousProofHttpClient.Proof(lines, "sig"))
            val recorded = server.takeRequest()
            assertTrue(recorded.path == "/v1/contributors")
            assertTrue(recorded.body.readUtf8().contains("\"public_jwk\""))

            server.enqueue(MockResponse().setResponseCode(200).setBody("""{"contributor_id":"c1"}"""))
            api.rotate(
                "old-1",
                AnonymousProofHttpClient.Proof(lines, "sig-old"),
                "NX",
                "NY",
                "new-1",
                AnonymousProofHttpClient.Proof(lines, "sig-new"),
            )
            val rotated = server.takeRequest()
            assertTrue(rotated.path == "/v1/contributors/me/keys/rotate")
            assertTrue(rotated.body.readUtf8().contains("\"new_jwk\""))
        } finally {
            server.shutdown()
        }
    }

    @Test
    fun `down and empty bodies throw`() {
        val server = MockWebServer()
        try {
            val api = client(server)
            server.enqueue(MockResponse().setResponseCode(500).setBody("down"))
            assertThrows(IOException::class.java) {
                api.requestChallenge(fingerprint, "REGISTER")
            }
            server.enqueue(MockResponse().setResponseCode(201).setBody("  "))
            assertThrows(IOException::class.java) {
                api.requestChallenge(fingerprint, "REGISTER")
            }
        } finally {
            server.shutdown()
        }
    }

    @Test
    fun `bind posts session contributor and proof to the binding ceremony`() {
        val server = MockWebServer()
        try {
            server.enqueue(MockResponse().setResponseCode(200).setBody("{\"binding\":{}}"))
            client(server).bind("family-1", "access-1", "contrib-1", "$fingerprint.10.c2ln")
            val recorded = server.takeRequest()
            assertTrue(recorded.path == "/v1/accounts/bindings/bind")
            val body = org.json.JSONObject(recorded.body.readUtf8())
            assertTrue(body.getString("family_id") == "family-1")
            assertTrue(body.getString("access_token") == "access-1")
            assertTrue(body.getString("contributor_id") == "contrib-1")
            assertTrue(body.getString("proof") == "$fingerprint.10.c2ln")
        } finally {
            server.shutdown()
        }
    }

    @Test
    fun `bind refusal throws`() {
        val server = MockWebServer()
        try {
            server.enqueue(MockResponse().setResponseCode(403).setBody("{}"))
            assertThrows(IOException::class.java) {
                client(server).bind("family-1", "access-1", "contrib-1", "$fingerprint.10.c2ln")
            }
        } finally {
            server.shutdown()
        }
    }
    @Test
    fun `challenge parses server time and falls back to expires minus five minutes`() {
        val server = MockWebServer()
        try {
            val api = client(server)
            server.enqueue(MockResponse().setResponseCode(201).setBody(
                "{\"challenge_id\":\"ch-1\",\"nonce\":\"ch-1.client-1\",\"fingerprint\":\"$fingerprint\",\"purpose\":\"SIGN\"," +
                    "\"server_time\":\"2027-01-01T12:00:00Z\",\"expires_at\":\"2027-01-01T12:05:00Z\"}"))
            assertEquals(Instant.parse("2027-01-01T12:00:00Z").epochSecond, api.requestChallenge(fingerprint, "SIGN").serverTimeEpochSeconds)
            server.takeRequest()
            server.enqueue(MockResponse().setResponseCode(201).setBody(
                "{\"challenge_id\":\"ch-2\",\"nonce\":\"ch-2.client-2\",\"fingerprint\":\"$fingerprint\",\"purpose\":\"SIGN\",\"expires_at\":\"2027-01-01T12:05:00Z\"}"))
            assertEquals(Instant.parse("2027-01-01T12:00:00Z").epochSecond, api.requestChallenge(fingerprint, "SIGN").serverTimeEpochSeconds)
            server.takeRequest()
            server.enqueue(MockResponse().setResponseCode(201).setBody(
                "{\"challenge_id\":\"ch-3\",\"nonce\":\"ch-3.client-3\",\"fingerprint\":\"$fingerprint\",\"purpose\":\"SIGN\"}"))
            assertEquals(null, api.requestChallenge(fingerprint, "SIGN").serverTimeEpochSeconds)
        } finally {
            server.shutdown()
        }
    }

}
