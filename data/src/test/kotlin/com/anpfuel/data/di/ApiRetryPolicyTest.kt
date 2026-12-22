package com.anpfuel.data.di

import com.anpfuel.data.remote.ApiEnvironment
import com.anpfuel.data.remote.interceptor.HttpsOnlyInterceptor
import io.mockk.mockk
import java.io.IOException
import okhttp3.OkHttpClient
import okhttp3.Request
import okhttp3.RequestBody.Companion.toRequestBody
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.SocketPolicy
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Test

/**
 * What the clients of our own API send to a server that refuses: a phone must
 * not multiply the load of a busy server. The interceptor under test is the one
 * the bindings install, so a client wired with another policy fails here.
 */
class ApiRetryPolicyTest {

    private val origin = ApiEnvironment.STAGING

    private val wired: Map<String, Any> = mapOf(
        "stations" to DirectoryModule.provideDirectoryStationHttpClient(origin),
        "prices" to CommunityModule.provideBackendStationPriceHttpClient(origin),
        "votes" to CommunityModule.provideCommunityVoteHttpClient(origin),
        "helpfulness" to CommunityModule.provideCommunityHelpfulnessHttpClient(mockk(), origin),
        "intake" to IntakeModule.provideStationIntakeClient(origin),
        "feedback" to FeedbackModule.provideFeedbackHttpClient(mockk(), mockk(), origin),
        "forum" to ForumModule.provideForumHttpClient(origin, mockk(), mockk(), mockk()),
        "safety" to CommunitySafetyModule.provideCommunitySafetyGateway(origin, mockk(), mockk(), mockk()),
    )
    private val live = mapOf("live" to ForumModule.provideForumLivePort(origin))

    @Test
    fun `a refusal by the rate limit is never repeated`() = forEachClient { name, client, server ->
        server.enqueue(MockResponse().setResponseCode(429).setHeader("Retry-After", "1"))
        server.enqueue(MockResponse().setBody("ok"))
        assertEquals(429, client.status(read(server)), name)
        assertEquals(1, server.requestCount, "$name repeated a 429")
    }

    @Test
    fun `an unavailable server gets one more read and no third`() = forEachClient { name, client, server ->
        repeat(4) { server.enqueue(MockResponse().setResponseCode(503)) }
        assertEquals(503, client.status(read(server)), name)
        assertEquals(2, server.requestCount, "$name sent more than one extra read")
    }

    @Test
    fun `an internal error is not repeated`() = forEachClient { name, client, server ->
        server.enqueue(MockResponse().setResponseCode(500))
        assertEquals(500, client.status(read(server)), name)
        assertEquals(1, server.requestCount, "$name repeated a 500")
    }

    @Test
    fun `a write is never repeated`() = forEachClient { name, client, server ->
        server.enqueue(MockResponse().setResponseCode(503))
        server.enqueue(MockResponse().setBody("ok"))
        assertEquals(503, client.status(write(server)), name)
        assertEquals(1, server.requestCount, "$name repeated a write after 503")
    }

    @Test
    fun `a write whose answer was lost is never repeated`() = forEachClient { name, client, server ->
        // OkHttp itself sends a request again when a connection that it used before breaks.
        server.enqueue(MockResponse().setBody("ok"))
        assertEquals(200, client.status(read(server)), name)
        server.enqueue(MockResponse().setSocketPolicy(SocketPolicy.DISCONNECT_AFTER_REQUEST))
        server.enqueue(MockResponse().setBody("ok"))
        assertThrows(IOException::class.java, { client.status(write(server)) }, name)
        assertEquals(2, server.requestCount, "$name repeated a write after a lost answer")
    }

    @Test
    fun `the live conversation leaves every repetition to the screen, which waits longer each time`() =
        forEachClient(live) { name, client, server ->
            repeat(4) { server.enqueue(MockResponse().setResponseCode(503)) }
            assertEquals(503, client.status(read(server)), name)
            assertEquals(1, server.requestCount, "$name repeated a refused stream")
        }

    private fun forEachClient(
        owners: Map<String, Any> = wired,
        check: (String, OkHttpClient, MockWebServer) -> Unit,
    ) = owners.forEach { (name, owner) ->
        val field = owner.javaClass.getDeclaredField("client").apply { isAccessible = true }
        // The client that the app uses; only its refusal of cleartext is out, because the local server has no certificate.
        val client = (field.get(owner) as OkHttpClient).newBuilder()
            .apply { interceptors().removeAll { it is HttpsOnlyInterceptor } }.build()
        MockWebServer().use { server ->
            server.start()
            check(name, client, server)
        }
    }

    private fun read(server: MockWebServer) = Request.Builder().url(url(server, "/v1/stations")).build()
    private fun write(server: MockWebServer) = Request.Builder().url(url(server, "/v1/observations")).post("{}".toRequestBody()).build()

    /** One address only: "localhost" would send the repetition to ::1, where nobody listens, and hide it. */
    private fun url(server: MockWebServer, path: String) = server.url(path).newBuilder().host("127.0.0.1").build()
    private fun OkHttpClient.status(request: Request): Int = newCall(request).execute().use { it.code }
}
