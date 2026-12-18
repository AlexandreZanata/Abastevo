package com.anpfuel.data.remote.premium

import com.anpfuel.domain.premium.StoreProduct
import com.anpfuel.domain.premium.StoreProvider
import java.io.IOException
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.test.runTest
import okhttp3.OkHttpClient
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.assertThrows

/** B-BR-STORE-14. */
class PublicStoreCatalogHttpClientTest {
    private fun client(server: MockWebServer) = PublicStoreCatalogHttpClient(OkHttpClient(), server.url("/").toString())

    @Test fun `anonymous get returns the valid catalogs`() = runTest {
        MockWebServer().use { server ->
            server.enqueue(MockResponse().setBody(
                """{"store_offers":[{"provider":"play","products":[{"product_id":"abastevo_premium","plan_ids":["monthly","yearly"]}]},""" +
                    """{"provider":"web","products":[{"product_id":"x","plan_ids":["m"]}]},""" +
                    """{"provider":"play","products":[{"product_id":"Bad Id","plan_ids":["monthly"]}]}]}""",
            ))
            val catalogs = client(server).catalogs()
            assertEquals(1, catalogs.size)
            assertEquals(StoreProvider.PLAY, catalogs[0].provider)
            assertEquals(listOf(StoreProduct("abastevo_premium", listOf("monthly", "yearly"))), catalogs[0].products)
            val request = server.takeRequest(1, TimeUnit.SECONDS)!!
            assertEquals("GET", request.method)
            assertEquals("/v1/premium/catalog", request.path)
            assertNull(request.getHeader("Authorization"))
            assertEquals(0L, request.bodySize)
        }
    }

    @Test fun `an empty or missing list means no catalog`() = runTest {
        MockWebServer().use { server ->
            server.enqueue(MockResponse().setBody("""{"store_offers":[]}"""))
            server.enqueue(MockResponse().setBody("""{}"""))
            assertTrue(client(server).catalogs().isEmpty())
            assertTrue(client(server).catalogs().isEmpty())
        }
    }

    @Test fun `server errors and malformed bodies fail instead of showing prices`() = runTest {
        MockWebServer().use { server ->
            server.enqueue(MockResponse().setResponseCode(503))
            server.enqueue(MockResponse().setBody("not json"))
            server.enqueue(MockResponse().setResponseCode(302).setHeader("Location", "https://example.com/"))
            assertThrows<IOException> { client(server).catalogs() }
            assertThrows<IOException> { client(server).catalogs() }
            assertThrows<IOException> { client(server).catalogs() }
        }
    }
}
