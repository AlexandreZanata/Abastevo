package com.anpfuel.data.repository

import com.anpfuel.data.remote.BackendStationPriceHttpClient
import com.anpfuel.data.remote.interceptor.RetryInterceptor
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.cancelAndJoin
import kotlinx.coroutines.launch
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeoutOrNull
import okhttp3.OkHttpClient
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNotNull
import org.junit.jupiter.api.Test

class BackendPriceHttpGatewayImplTest {

    @Test
    fun `leaving the screen ends the wait before a repetition`() = MockWebServer().use { server ->
        server.enqueue(MockResponse().setResponseCode(503).setHeader("Retry-After", "5"))
        server.start()
        val http = OkHttpClient.Builder().addInterceptor(RetryInterceptor(maxRetries = 1)).build()
        val gateway = BackendPriceHttpGatewayImpl(
            BackendStationPriceHttpClient(http, server.url("/").toString()),
        )

        runBlocking {
            val read = launch(Dispatchers.Default) {
                gateway.fetchGroups("d6c74c23-63db-4c24-a2e5-408cb23bad26", null)
            }
            assertNotNull(server.takeRequest(5, TimeUnit.SECONDS))
            // The answer arrives and the client starts its wait of five seconds or more.
            Thread.sleep(200)
            assertNotNull(withTimeoutOrNull(2_000) { read.cancelAndJoin() }, "the read outlived its screen")
        }
        assertEquals(1, server.requestCount)
    }
}
