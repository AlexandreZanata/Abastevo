package com.anpfuel.data.remote.helpdesk

import com.anpfuel.application.portable.AuthApiResult
import com.anpfuel.application.portable.AuthFlow
import com.anpfuel.domain.helpdesk.HelpdeskError
import com.anpfuel.domain.helpdesk.HelpdeskException
import com.anpfuel.domain.helpdesk.HelpdeskRules
import com.anpfuel.domain.portable.PortableAuth
import io.mockk.every
import io.mockk.mockk
import java.io.ByteArrayOutputStream
import kotlinx.coroutines.runBlocking
import okhttp3.OkHttpClient
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okio.Buffer
import org.json.JSONObject
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertArrayEquals
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Test

class HelpdeskHttpClientTest {

    private val server = MockWebServer().also { it.start() }
    private val reportId = "f0000000-0000-4000-8000-000000000001"
    private val fileId = "f0000000-0000-4000-8000-000000000002"
    private var session: PortableAuth.Session? = session("tok-access")
    private val auth = mockk<AuthFlow> {
        every { refreshSession(null) } answers { AuthApiResult.Ok(session) }
        every { refreshSession(match { true }) } answers {
            AuthApiResult.Ok(if (firstArg<String?>() == null) session else session("tok-renewed"))
        }
    }
    private val client = HelpdeskHttpClient(OkHttpClient(), server.url("/").toString(), auth)

    @AfterEach
    fun stop() = server.shutdown()

    private fun session(access: String) = PortableAuth.Session(
        familyId = "aac027be-d331-40e4-8d63-52ec3b8d2f41",
        accountId = "bbc027be-d331-40e4-8d63-52ec3b8d2f41",
        accessToken = access,
        refreshToken = "tok-refresh",
        accessExpiresAt = Long.MAX_VALUE,
        absoluteExpiresAt = Long.MAX_VALUE,
    )

    private val pageJson = """{"items":[],"next_cursor":null,"open_count":0,"open_limit":3}"""

    private fun json(code: Int, body: String) = MockResponse().setResponseCode(code).setBody(body)

    private fun failing(block: suspend () -> Unit): HelpdeskException =
        runBlocking { runCatching { block() }.exceptionOrNull() as HelpdeskException }

    @Test
    fun `posts the session proof in the body and never caches`() = runBlocking {
        server.enqueue(json(200, pageJson))

        client.reports("after")

        val request = server.takeRequest()
        assertEquals("POST", request.method)
        assertEquals("/v1/helpdesk/reports/list", request.path)
        assertEquals("no-store", request.getHeader("Cache-Control"))
        val body = JSONObject(request.body.readUtf8())
        assertEquals("tok-access", body.getString("access_token"))
        assertEquals("after", body.getString("cursor"))
    }

    @Test
    fun `renews a refused access token once`() = runBlocking {
        server.enqueue(json(401, """{"error":{"code":"helpdesk.auth-required"}}"""))
        server.enqueue(json(200, pageJson))

        client.reports(null)

        server.takeRequest()
        assertEquals("tok-renewed", JSONObject(server.takeRequest().body.readUtf8()).getString("access_token"))
    }

    @Test
    fun `without a session nothing leaves the device`() {
        session = null

        assertEquals(HelpdeskError.SIGNED_OUT, failing { client.reports(null) }.error)
        assertEquals(0, server.requestCount)
    }

    @Test
    fun `maps every refusal of the contract`() {
        val cases = listOf(
            Triple(400, "helpdesk.invalid", HelpdeskError.INVALID),
            Triple(404, "helpdesk.not-found", HelpdeskError.NOT_FOUND),
            Triple(409, "helpdesk.conflict", HelpdeskError.CONFLICT),
            Triple(409, "helpdesk.open-limit", HelpdeskError.OPEN_LIMIT),
            Triple(413, "helpdesk.too-large", HelpdeskError.TOO_LARGE),
            Triple(429, "helpdesk.rate-limited", HelpdeskError.RATE_LIMITED),
            Triple(429, "helpdesk.storage-full", HelpdeskError.STORAGE_FULL),
            Triple(503, "helpdesk.unavailable", HelpdeskError.UNAVAILABLE),
            Triple(500, "internal", HelpdeskError.UNAVAILABLE),
        )
        for ((status, code, expected) in cases) {
            server.enqueue(json(status, """{"error":{"code":"$code"}}""").setHeader("Retry-After", "60"))

            val error = failing { client.read(reportId) }

            assertEquals(expected, error.error, code)
            assertEquals(60L, error.retryAfterSeconds)
        }
    }

    @Test
    fun `a redirect is not followed`() {
        server.enqueue(MockResponse().setResponseCode(302).setHeader("Location", server.url("/elsewhere").toString()))

        assertEquals(HelpdeskError.UNAVAILABLE, failing { client.reports(null) }.error)
        assertEquals(1, server.requestCount)
    }

    @Test
    fun `an identifier that is not one never reaches a path`() {
        assertEquals(HelpdeskError.INVALID, failing { client.read("../../v1/account") }.error)
        assertEquals(0, server.requestCount)
    }

    @Test
    fun `puts the exact part bytes on the address of the origin`() = runBlocking {
        server.enqueue(MockResponse().setResponseCode(204))
        val bytes = ByteArray(1000) { it.toByte() }

        client.sendPart("/v1/helpdesk/files/$fileId/parts/0?expires=1&token=t", bytes)

        val request = server.takeRequest()
        assertEquals("PUT", request.method)
        assertEquals("/v1/helpdesk/files/$fileId/parts/0?expires=1&token=t", request.path)
        assertEquals("application/octet-stream", request.getHeader("Content-Type"))
        assertArrayEquals(bytes, request.body.readByteArray())
    }

    @Test
    fun `an expired part address is told apart and a foreign one is never called`() {
        server.enqueue(MockResponse().setResponseCode(403))
        val path = "/v1/helpdesk/files/$fileId/parts/0?expires=1&token=t"

        assertEquals(HelpdeskError.LINK_EXPIRED, failing { client.sendPart(path, ByteArray(1)) }.error)

        listOf("https://files.example.com$path", "//files.example.com$path", "/v1/account/erase").forEach { address ->
            assertEquals(HelpdeskError.INVALID, failing { client.sendPart(address, ByteArray(1)) }.error, address)
        }
        assertEquals(1, server.requestCount)
    }

    @Test
    fun `downloads a processed file through a fresh link`() = runBlocking {
        val bytes = ByteArray(5000) { (it * 7).toByte() }
        server.enqueue(json(200, """{"url":"/v1/helpdesk/content/$fileId?expires=1&token=t","expires_at":"2026-12-24T12:05:00Z"}"""))
        server.enqueue(MockResponse().setResponseCode(200).setBody(Buffer().write(bytes)))
        val target = ByteArrayOutputStream()

        client.download(fileId, target)

        assertEquals("/v1/helpdesk/files/$fileId/link", server.takeRequest().path)
        assertEquals("GET", server.takeRequest().method)
        assertArrayEquals(bytes, target.toByteArray())
    }

    @Test
    fun `reads the small copy of a picture through the address it was given`() = runBlocking {
        val bytes = ByteArray(2_000) { (it * 3).toByte() }
        server.enqueue(MockResponse().setResponseCode(200).setBody(Buffer().write(bytes)))
        val path = "/v1/helpdesk/content/$fileId?expires=1&token=t&variant=thumbnail"

        assertArrayEquals(bytes, client.thumbnail(path))

        val request = server.takeRequest()
        assertEquals("GET", request.method)
        assertEquals(path, request.path)
        assertEquals("no-store", request.getHeader("Cache-Control"))
    }

    @Test
    fun `a small copy that is too large, elsewhere or gone is not taken`() {
        server.enqueue(MockResponse().setResponseCode(200).setBody(Buffer().write(ByteArray(HelpdeskRules.MAX_THUMBNAIL_BYTES + 1))))
        server.enqueue(MockResponse().setResponseCode(404))
        val path = "/v1/helpdesk/content/$fileId?expires=1&token=t&variant=thumbnail"

        assertEquals(HelpdeskError.INVALID, failing { client.thumbnail(path) }.error)
        assertEquals(HelpdeskError.NOT_FOUND, failing { client.thumbnail(path) }.error)
        listOf(
            "https://files.example.com$path",
            "/v1/helpdesk/reports/list",
            "/v1/helpdesk/content/../../account/erase",
        ).forEach { address ->
            assertEquals(HelpdeskError.INVALID, failing { client.thumbnail(address) }.error, address)
        }
        assertEquals(2, server.requestCount)
    }

    @Test
    fun `no connection is reported as such, without the address`() {
        server.shutdown()

        val error = failing { client.sendPart("/v1/helpdesk/files/$fileId/parts/0?expires=1&token=secret", ByteArray(1)) }

        assertEquals(HelpdeskError.OFFLINE, error.error)
        assertEquals(null, error.cause)
    }
}
