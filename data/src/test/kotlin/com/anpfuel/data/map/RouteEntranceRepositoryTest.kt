package com.anpfuel.data.map

import com.anpfuel.data.remote.DirectoryStationHttpClient
import com.anpfuel.domain.routing.RoutePoint
import java.io.File
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.runBlocking
import kotlinx.coroutines.withTimeout
import okhttp3.OkHttpClient
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.SocketPolicy
import org.json.JSONObject
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class RouteEntranceRepositoryTest {
    private val server = MockWebServer()
    private val repository = RouteEntranceRepository(
        DirectoryStationHttpClient(OkHttpClient(), server.url("/").toString()),
    )
    private val station = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
    private val marker = RoutePoint(-15.7939, -47.8828, "Synthetic station")
    private val page = File("../contracts/testdata/map/assertions-response-v1.json").readText()

    @AfterEach fun stop() = server.shutdown()

    @Test fun `only the station vicinity and source travel to the public endpoint`() = runBlocking {
        server.enqueue(MockResponse().setBody(page))
        val point = repository.find(station, marker, community = true)
        assertEquals(RoutePoint(-15.7941, -47.8825, marker.label, approximateEntrance = false), point)
        val request = server.takeRequest(3, TimeUnit.SECONDS)!!
        assertNull(request.getHeader("Authorization"))
        val url = request.requestUrl!!
        assertEquals("/v1/map/assertions", url.encodedPath)
        assertEquals(setOf("min_lat", "max_lat", "min_lon", "max_lon", "source", "limit"), url.queryParameterNames)
        assertEquals("COMMUNITY", url.queryParameter("source"))
        assertTrue(url.queryParameter("min_lat")!!.toDouble() < marker.latitude)
        assertTrue(url.queryParameter("max_lat")!!.toDouble() > marker.latitude)
        assertTrue(url.queryParameter("min_lon")!!.toDouble() < marker.longitude)
        assertTrue(url.queryParameter("max_lon")!!.toDouble() > marker.longitude)
    }

    @Test fun `a nearby station with a different identity cannot supply the entrance`() = runBlocking {
        server.enqueue(MockResponse().setBody(page))
        assertNull(repository.find("bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb", marker, false))
    }

    @Test fun `conflicting incomplete revoked or malformed assertions never redirect the driver`() = runBlocking {
        val conflict = JSONObject(page)
        conflict.getJSONArray("items").getJSONObject(1).getJSONObject("entrance").put("latitude_deg", "-15.7944")
        val revoked = JSONObject(page)
        revoked.getJSONObject("generation").put("status", "REVOKED")
        for (body in listOf(
            conflict.toString(),
            revoked.toString(),
            JSONObject(page).put("next_cursor", "more").toString(),
            page.replace("-15.7941000", "91"),
            page.replace("-15.7941000", "-20"),
            "{}",
        )) {
            server.enqueue(MockResponse().setBody(body))
            assertNull(repository.find(station, marker, false))
        }
    }

    @Test fun `invalid pins are rejected before network and stalled or unavailable data permits offline routing`() = runBlocking {
        assertNull(repository.find(station, marker.copy(latitude = Double.NaN), false))
        assertNull(repository.find("", marker, false))
        assertNull(repository.find("bad-id", marker, false))
        assertEquals(0, server.requestCount)
        server.enqueue(MockResponse().setResponseCode(503))
        assertNull(repository.find(station, marker, false))
        server.enqueue(MockResponse().setSocketPolicy(SocketPolicy.NO_RESPONSE))
        withTimeout(3_000) { assertNull(repository.find(station, marker, false)) }
    }
}
