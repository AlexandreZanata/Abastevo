package com.anpfuel.data.diagnostics

import okhttp3.OkHttpClient
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

class CrashUploadTest {
    @Test fun `disabled and refused reports never leave the device and consent allows one request only`() {
        MockWebServer().use { server ->
            server.start()
            val send = CrashUpload(OkHttpClient(), server.url("/").toString())
            val body = """{"version":"3.1.0","android":35,"model":"Sample","screen":"home","frames":[]}"""
            assertFalse(send.submit(body, enabled = false, consent = true))
            assertFalse(send.submit(body, enabled = true, consent = false))
            assertEquals(0, server.requestCount)
            server.enqueue(MockResponse().setResponseCode(307).setHeader("Location", server.url("/other")))
            server.enqueue(MockResponse().setResponseCode(204))
            assertFalse(send.submit(body, enabled = true, consent = true))
            assertEquals(1, server.requestCount)
            val request = server.takeRequest()
            assertEquals("/v1/diagnostics/crashes", request.path)
            assertNull(request.getHeader("Authorization"))
            assertNull(request.getHeader("Cookie"))
            assertEquals(body, request.body.readUtf8())
            assertTrue(send.submit(body, enabled = true, consent = true))
        }
    }
}
