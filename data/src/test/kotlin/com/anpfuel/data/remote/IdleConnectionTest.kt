package com.anpfuel.data.remote

import com.anpfuel.data.remote.interceptor.HttpsOnlyInterceptor
import java.io.IOException
import java.net.InetAddress
import java.net.ServerSocket
import java.net.Socket
import java.util.concurrent.Executors
import java.util.concurrent.TimeUnit
import java.util.concurrent.atomic.AtomicReference
import okhttp3.Call
import okhttp3.Connection
import okhttp3.Dns
import okhttp3.EventListener
import okhttp3.OkHttpClient
import okhttp3.Protocol
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.SocketPolicy
import org.junit.jupiter.api.Assertions.assertAll
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNotSame
import org.junit.jupiter.api.Assertions.assertSame
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.function.Executable

class IdleConnectionTest {
    private val loopback = InetAddress.getByName("127.0.0.1")

    // Keep the production interceptors and pool. Only this local HTTP fixture needs cleartext.
    private fun local(client: OkHttpClient) = client.newBuilder().apply {
        interceptors().removeAll { it is HttpsOnlyInterceptor }
        protocols(listOf(Protocol.HTTP_1_1))
        callTimeout(8, TimeUnit.SECONDS)
    }

    @Test
    fun firstPublicReadSurvivesTheIdlePeerClosingJustAsOkHttpReusesItsSocket() {
        // Synchronize the idle timeout with connection checkout instead of hoping a sleep
        // lands between OkHttp's health check and transmission on the reused connection.
        ServerSocket(0, 1, loopback).use { server ->
            server.soTimeout = 8_000
            val idle = AtomicReference<Socket>()
            val connections = mutableListOf<Connection>()
            val events = object : EventListener() {
                override fun connectionAcquired(call: Call, connection: Connection) {
                    connections.add(connection)
                    if (connections.size == 2) idle.get().close()
                }
            }
            val http = local(OkHttpClientFactory.create(maxRetries = 0)).eventListener(events).build()
            val worker = Executors.newSingleThreadExecutor()
            try {
                val served = worker.submit<List<String>> {
                    val first = server.accept().also(idle::set).answer("warm")
                    val next = server.accept().use { it.answer("fresh") }
                    listOf(first, next)
                }
                fun get(path: String): String? {
                    val request = Request.Builder().url("http://127.0.0.1:${server.localPort}/$path").build()
                    return http.newCall(request).execute().use { it.body?.string() }
                }
                assertEquals("warm", get("before"))
                assertEquals("fresh", get("after"))
                assertEquals(listOf("GET /before HTTP/1.1", "GET /after HTTP/1.1"), served.get(2, TimeUnit.SECONDS))
                assertEquals(3, connections.size)
                assertSame(connections.first(), connections[1])
                assertNotSame(connections.first(), connections.last())
            } finally {
                idle.get()?.close()
                http.connectionPool.evictAll()
                worker.shutdownNow()
            }
        }
    }

    private fun Socket.answer(body: String): String {
        soTimeout = 5_000
        val reader = getInputStream().bufferedReader()
        val line = checkNotNull(reader.readLine())
        while (checkNotNull(reader.readLine()).isNotEmpty()) Unit
        val response = "HTTP/1.1 200 OK\r\nContent-Length: ${body.length}\r\n\r\n$body"
        getOutputStream().write(response.toByteArray())
        return line
    }

    @Test
    fun serverReceivesEachWriteOnlyOnceEvenWhenTheReplyIsLost() {
        for (factory in listOf(OkHttpClientFactory.create(maxRetries = 0), OkHttpClientFactory.createForApiReads())) {
            for (method in listOf("POST", "PUT", "PATCH", "DELETE")) {
                lostReply(factory) {
                    method(method, "{}".toRequestBody())
                    header("Signature", "test-proof")
                    header("Idempotency-Key", "test-operation")
                }
            }
        }
    }

    @Test
    fun neitherOneTimeReadProofsNorStreamsAreReplayed() {
        for (factory in listOf(OkHttpClientFactory.create(maxRetries = 0), OkHttpClientFactory.createForApiReads())) {
            lostReply(factory) { header("Signature", "test-proof") }
            lostReply(factory) { header("signature-nonce", "test-nonce") }
            lostReply(factory) { header("Authorization", "test-only") }
            lostReply(factory) { header("Accept", "text/event-stream") }
        }
    }

    @Test
    fun aBodylessSignedReadCannotBeReplayedByAnImmediateServiceRetry() {
        MockWebServer().use { server ->
            server.start(loopback, 0)
            server.enqueue(MockResponse().setResponseCode(503).setHeader("Retry-After", "0"))
            server.enqueue(MockResponse().setBody("duplicate"))
            val http = local(OkHttpClientFactory.createForApiReads()).build()
            val request = Request.Builder().url(server.url("/once").newBuilder().host("127.0.0.1").build())
                .header("Signature", "test-proof").build()
            assertThrows(IOException::class.java) { http.newCall(request).execute().close() }
            assertEquals(1, server.requestCount)
        }
    }

    @Test
    fun oneRecoveryOnlyAndNoExtraStatusRetries() {
        for (factory in listOf(OkHttpClientFactory.create(maxRetries = 0), OkHttpClientFactory.createForApiReads())) {
            MockWebServer().use { server ->
                server.start(loopback, 0)
                repeat(2) { server.enqueue(MockResponse().setSocketPolicy(SocketPolicy.DISCONNECT_AFTER_REQUEST)) }
                server.enqueue(MockResponse().setResponseCode(429))
                server.enqueue(MockResponse().setResponseCode(200))
                val http = local(factory).build()
                val request = Request.Builder().url(server.url("/read").newBuilder().host("127.0.0.1").build()).head().build()
                assertThrows(IOException::class.java) { http.newCall(request).execute().close() }
                assertEquals(2, server.requestCount)
                assertEquals(429, http.newCall(request).execute().use { it.code })
                assertEquals(3, server.requestCount)
            }
        }
    }

    @Test
    fun everyClientReachesTheLiveAddressWhenTheFirstOneIsDead() {
        // The local server listens only on 127.0.0.1, so the first address refuses the connection.
        val addresses = object : Dns {
            override fun lookup(hostname: String) =
                listOf(InetAddress.getByAddress(hostname, byteArrayOf(127, 0, 0, 2)), loopback)
        }
        val clients = mapOf(
            "public files" to { OkHttpClientFactory.create() },
            "single attempt" to { OkHttpClientFactory.create(maxRetries = 0) },
            "api reads" to { OkHttpClientFactory.createForApiReads() },
            "private api" to { OkHttpClientFactory.createForPrivateApi() },
        )
        val requests = mapOf<String, Request.Builder.() -> Unit>(
            "unsigned read" to {},
            "signed read" to { header("Signature", "test-proof") },
            "signed write" to {
                post("{}".toRequestBody())
                header("Signature", "test-proof")
                header("Idempotency-Key", "test-operation")
            },
        )
        assertAll(
            clients.flatMap { (client, factory) ->
                requests.map { (kind, prepare) ->
                    Executable {
                        MockWebServer().use { server ->
                            server.start(loopback, 0)
                            repeat(4) { server.enqueue(MockResponse().setBody("answer")) }
                            // A fresh client each time: the dead address is not remembered yet.
                            val http = local(factory()).dns(addresses).build()
                            val url = server.url("/path").newBuilder().host("two-addresses.test").build()
                            val answer = http.newCall(Request.Builder().url(url).apply(prepare).build())
                                .execute().use { it.body?.string() }
                            assertEquals("answer", answer, "$client, $kind")
                            assertEquals(1, server.requestCount, "$client, $kind")
                        }
                    }
                }
            },
        )
    }

    private fun lostReply(factory: OkHttpClient, prepare: Request.Builder.() -> Unit) {
        MockWebServer().use { server ->
            server.start(loopback, 0)
            server.enqueue(MockResponse().setBody("warm"))
            server.enqueue(MockResponse().setSocketPolicy(SocketPolicy.DISCONNECT_AFTER_REQUEST))
            server.enqueue(MockResponse().setBody("duplicate"))
            val http = local(factory).build()
            val url = server.url("/action").newBuilder().host("127.0.0.1").build()
            val request = Request.Builder().url(url)
            http.newCall(request.build()).execute().use { assertEquals("warm", it.body?.string()) }
            assertThrows(IOException::class.java) { http.newCall(request.apply(prepare).build()).execute().close() }
            assertEquals(2, server.requestCount)
            assertEquals(0, server.takeRequest().sequenceNumber)
            assertEquals(1, server.takeRequest().sequenceNumber)
        }
    }
}
