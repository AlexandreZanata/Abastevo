package com.anpfuel.data.remote.roadcost

import java.io.File
import java.nio.file.Path
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.test.runTest
import okhttp3.OkHttpClient
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.json.JSONObject
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.io.TempDir

/** Shared read of the B-BR-ROAD-07/10/11 documents. */
class VehicleReferenceHttpClientTest {

    @TempDir lateinit var folder: Path
    private var now = 1_000_000L
    private val hour = 60 * 60 * 1_000L

    private fun cache() = File(folder.toFile(), "road-costs/doc.cache")

    private fun client(server: MockWebServer, bundled: String? = null) = VehicleReferenceHttpClient(
        http = OkHttpClient(), url = server.url("/v1/road-costs/vehicles").toString(), cacheFile = cache(),
        budgetBytes = 200, parse = { it.getString("edition") }, bundled = { bundled }, edition = { it }, nowMillis = { now },
    )

    private fun body(edition: String) = JSONObject().put("edition", edition).toString()

    @Test
    fun `an anonymous read is kept on disk and only asked again after an hour, by its etag`() = runTest {
        MockWebServer().use { server ->
            server.enqueue(MockResponse().setBody(body("2026")).setHeader("ETag", "\"v1\""))
            server.enqueue(MockResponse().setResponseCode(304))
            server.enqueue(MockResponse().setBody(body("2027")).setHeader("ETag", "\"v2\""))
            assertNull(client(server).local())

            assertEquals("2026", client(server).refresh()?.value)
            val first = server.takeRequest(1, TimeUnit.SECONDS)!!
            assertEquals("GET", first.method)
            assertEquals("/v1/road-costs/vehicles", first.path)
            assertNull(first.getHeader("Authorization"))
            assertNull(first.getHeader("If-None-Match"))

            now += hour - 1
            val reopened = client(server)
            assertEquals("2026", reopened.local()?.value)
            assertNull(reopened.refresh())
            assertEquals(1, server.requestCount)

            now += 1
            assertEquals(now, reopened.refresh()?.checkedAtMillis)
            assertEquals("\"v1\"", server.takeRequest(1, TimeUnit.SECONDS)!!.getHeader("If-None-Match"))
            // The confirmation itself is stored.
            assertEquals(now, client(server).local()?.checkedAtMillis)

            now += hour
            assertEquals("2027", client(server).refresh()?.value)
            assertEquals("2027", client(server).local()?.value)
        }
    }

    @Test
    fun `errors, redirects, oversized and unreadable answers keep the copy already here`() = runTest {
        MockWebServer().use { server ->
            server.enqueue(MockResponse().setBody(body("2026")))
            client(server).refresh()
            now += hour
            server.enqueue(MockResponse().setResponseCode(503))
            server.enqueue(MockResponse().setResponseCode(302).setHeader("Location", "https://example.com/"))
            server.enqueue(MockResponse().setBody(body("2".repeat(300))))
            server.enqueue(MockResponse().setBody("not json"))
            server.enqueue(MockResponse().setBody("""{"other":1}"""))
            repeat(5) { assertNull(client(server).refresh()) }
            assertEquals("2026", client(server).local()?.value)
            assertEquals(1_000_000L, client(server).local()?.checkedAtMillis)
        }
    }

    @Test
    fun `offline or with a broken file the shipped copy answers without a date`() = runTest {
        val server = MockWebServer()
        val offline = client(server, bundled = body("2026"))
        server.shutdown()

        assertEquals("2026", offline.local()?.value)
        assertNull(offline.local()?.checkedAtMillis)
        assertNull(offline.refresh())

        cache().parentFile!!.mkdirs()
        cache().writeText("not a cache")
        MockWebServer().use { assertEquals("2026", client(it, bundled = body("2026")).local()?.value) }
    }

    @Test
    fun `an app update with a newer edition wins over an older download`() = runTest {
        MockWebServer().use { server ->
            server.enqueue(MockResponse().setBody(body("2026")).setHeader("ETag", "\"v1\""))
            client(server).refresh()

            assertEquals("2027", client(server, bundled = body("2027")).local()?.value)
            assertEquals("2026", client(server, bundled = body("2025")).local()?.value)

            server.enqueue(MockResponse().setBody(body("2027")))
            server.takeRequest(1, TimeUnit.SECONDS)
            assertEquals("2027", client(server, bundled = body("2027")).refresh()?.value)
            // The etag belongs to the older download, not to the shipped copy.
            assertNull(server.takeRequest(1, TimeUnit.SECONDS)!!.getHeader("If-None-Match"))
        }
    }

    @Test
    fun `no temporary file is left behind`() = runTest {
        MockWebServer().use { server ->
            server.enqueue(MockResponse().setBody(body("2026")))
            client(server).refresh()
            assertFalse(File(cache().path + ".tmp").exists())
        }
    }
}
