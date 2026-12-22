package com.anpfuel.data.remote.roadcost

import java.io.IOException
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.test.runTest
import okhttp3.OkHttpClient
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.assertThrows

/** B-BR-ROAD-09. */
class WeatherAlertsHttpClientTest {

    private fun client(server: MockWebServer) = WeatherAlertsHttpClient(OkHttpClient(), server.url("/").toString())

    @Test
    fun `only the municipality code travels`() = runTest {
        MockWebServer().use { server ->
            server.enqueue(MockResponse().setBody("""{"source":"INMET","stale":true,"alerts":[]}"""))
            assertEquals(0, client(server).alerts("4106902").size)
            val request = server.takeRequest(1, TimeUnit.SECONDS)!!
            assertEquals("/v1/road-costs/weather-alerts?municipality=4106902", request.path)
            assertNull(request.getHeader("Authorization"))
        }
    }

    @Test
    fun `a failure is never read as no alerts`() = runTest {
        MockWebServer().use { server ->
            server.enqueue(MockResponse().setResponseCode(503))
            server.enqueue(MockResponse().setBody("not json"))
            server.enqueue(MockResponse().setBody("""{"source":"INMET"}"""))
            repeat(3) { assertThrows<IOException> { client(server).alerts("4106902") } }
            assertThrows<IllegalArgumentException> { client(server).alerts("Curitiba") }
            assertEquals(3, server.requestCount)
        }
    }
}
