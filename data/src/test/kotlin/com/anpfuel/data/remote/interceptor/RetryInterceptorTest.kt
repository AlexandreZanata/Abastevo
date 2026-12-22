package com.anpfuel.data.remote.interceptor

import java.io.IOException
import java.net.InetAddress
import java.net.UnknownHostException
import java.util.concurrent.CountDownLatch
import java.util.concurrent.TimeUnit
import okhttp3.Call
import okhttp3.Callback
import okhttp3.Dns
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.Response
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.SocketPolicy
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

class RetryInterceptorTest {

    private lateinit var server: MockWebServer

    @BeforeEach
    fun setUp() {
        server = MockWebServer()
        server.start()
    }

    @AfterEach
    fun tearDown() {
        server.shutdown()
    }

    @Test
    fun retriesUntilServerReturnsSuccess() {
        server.enqueue(MockResponse().setResponseCode(503))
        server.enqueue(MockResponse().setResponseCode(503))
        server.enqueue(MockResponse().setResponseCode(200).setBody("ok"))

        val client = OkHttpClient.Builder()
            .addInterceptor(RetryInterceptor(maxRetries = 3, sleep = {}))
            .build()

        val response = client.newCall(
            Request.Builder().url(server.url("/listing")).build(),
        ).execute()

        response.use {
            assertEquals(200, it.code)
            assertEquals("ok", it.body?.string())
        }
        assertEquals(3, server.requestCount)
    }

    @Test
    fun doesNotRetryNonRetryableClientErrors() {
        server.enqueue(MockResponse().setResponseCode(404))

        val client = OkHttpClient.Builder()
            .addInterceptor(RetryInterceptor(maxRetries = 3))
            .build()

        val response = client.newCall(
            Request.Builder().url(server.url("/missing")).build(),
        ).execute()

        response.use {
            assertEquals(404, it.code)
        }
        assertEquals(1, server.requestCount)
    }

    @Test
    fun waitsLongerBeforeEveryRepetitionAndNeverComesBackAtOnce() {
        repeat(4) { server.enqueue(MockResponse().setResponseCode(503)) }

        assertEquals(503, client(maxRetries = 3).status("/listing"))

        assertEquals(4, server.requestCount)
        for ((index, limit) in listOf(1_500L, 3_000L, 6_000L).withIndex()) {
            assertTrue(waits[index] in 300L..limit, "wait ${index + 1} was ${waits[index]} ms")
        }
    }

    @Test
    fun honoursRetryAfterAndGivesTheRefusalBackWhenItIsTooLong() {
        server.enqueue(MockResponse().setResponseCode(503).setHeader("Retry-After", "5"))
        server.enqueue(MockResponse().setBody("ok"))
        assertEquals(200, client(maxRetries = 1).status("/listing"))
        assertTrue(waits.single() in 5_300L..6_500L, "waited ${waits.single()} ms")

        waits.clear()
        server.enqueue(MockResponse().setResponseCode(503).setHeader("Retry-After", "6"))
        assertEquals(503, client(maxRetries = 1).status("/listing"))
        assertTrue(waits.isEmpty())
        assertEquals(3, server.requestCount)
    }

    @Test
    fun repeatsAReadWhoseConnectionFailedButNotAWrite() {
        server.enqueue(MockResponse().setSocketPolicy(SocketPolicy.DISCONNECT_AT_START))
        server.enqueue(MockResponse().setBody("ok"))
        assertEquals(200, client(maxRetries = 1).status("/listing"))

        server.enqueue(MockResponse().setSocketPolicy(SocketPolicy.DISCONNECT_AT_START))
        val write = Request.Builder().url(url("/write")).post("{}".toRequestBody()).build()
        assertThrows(IOException::class.java) { client(maxRetries = 3).newCall(write).execute() }
        assertEquals(1, waits.size)
    }

    @Test
    fun aPhoneWithoutNetworkFailsAtOnceSoTheScreenShowsItsStoredData() {
        var lookups = 0
        val offline = client(maxRetries = 3).newBuilder().dns(object : Dns {
            override fun lookup(hostname: String): List<InetAddress> {
                lookups++
                throw UnknownHostException("offline")
            }
        }).build()

        assertThrows(UnknownHostException::class.java) {
            offline.newCall(Request.Builder().url("http://station.example.invalid/").build()).execute()
        }

        assertEquals(1, lookups)
        assertTrue(waits.isEmpty())
    }

    @Test
    fun keepsTheAnswerWhenTheWaitDoesNotFitInTheCallTimeout() {
        server.enqueue(MockResponse().setResponseCode(503).setHeader("Retry-After", "2"))
        val call = client(maxRetries = 3).newCall(Request.Builder().url(server.url("/listing")).build())
        call.timeout().timeout(2, TimeUnit.SECONDS)

        call.execute().use { assertEquals(503, it.code) }

        assertTrue(waits.isEmpty())
        assertEquals(1, server.requestCount)
    }

    @Test
    fun cancellingTheCallEndsTheWait() {
        server.enqueue(MockResponse().setResponseCode(503).setHeader("Retry-After", "5"))
        val client = OkHttpClient.Builder().addInterceptor(RetryInterceptor(maxRetries = 1)).build()
        val ended = CountDownLatch(1)
        val call = client.newCall(Request.Builder().url(server.url("/listing")).build())
        call.enqueue(object : Callback {
            override fun onFailure(call: Call, e: IOException) = ended.countDown()
            override fun onResponse(call: Call, response: Response) = response.close()
        })
        server.takeRequest(5, TimeUnit.SECONDS)
        Thread.sleep(100)

        call.cancel()

        assertTrue(ended.await(2, TimeUnit.SECONDS), "the wait went on after the cancellation")
        assertEquals(1, server.requestCount)
    }

    /** Whole waits, although the interceptor sleeps in short steps to notice a cancellation. */
    private val waits = mutableListOf<Long>()

    private fun client(maxRetries: Int): OkHttpClient {
        var slept = 0L
        return OkHttpClient.Builder()
            .retryOnConnectionFailure(false)
            .addInterceptor(
                RetryInterceptor(
                    maxRetries = maxRetries,
                    sleep = { slept += it },
                ),
            )
            // Runs once per attempt: what was slept since the last one is one wait.
            .addInterceptor { chain ->
                if (slept > 0) waits += slept
                slept = 0
                chain.proceed(chain.request())
            }
            .build()
    }

    private fun OkHttpClient.status(path: String): Int =
        newCall(Request.Builder().url(url(path)).build()).execute().use { it.code }

    /** One address only: "localhost" would send the repetition to ::1, where nobody listens. */
    private fun url(path: String) = server.url(path).newBuilder().host("127.0.0.1").build()
}
