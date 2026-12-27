package com.anpfuel.data.roadcost

import com.anpfuel.domain.roadcost.NoRoadRoute
import com.anpfuel.domain.roadcost.RoadCostUnavailable
import java.io.File
import java.util.concurrent.TimeUnit
import kotlinx.coroutines.runBlocking
import okhttp3.OkHttpClient
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.io.TempDir

class HttpRoadCostRepositoryTest {
    @TempDir
    lateinit var directory: File

    private val server = MockWebServer()
    private var now = TimeUnit.DAYS.toMillis(20_000)
    private val requests = mutableListOf<RecordedRequest>()
    private var answer: (RecordedRequest) -> MockResponse = { MockResponse().setResponseCode(503) }

    init {
        server.dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                synchronized(requests) { requests += request }
                return answer(request)
            }
        }
    }

    @AfterEach
    fun stop() = server.shutdown()

    private fun repository(seedTolls: String? = seed("2026-12-01")) = HttpRoadCostRepository(
        client = RoadCostHttpClient(OkHttpClient(), server.url("/").toString()),
        store = RoadCostStore(directory),
        seed = { name -> if (name == "tolls") seedTolls else RoadCostFixtures.OPERATORS },
        now = { now },
    )

    private fun seed(date: String, id: String = "seed") =
        """{"generated_on":"$date","tolls":[{"id":"$id","lat":-25.0,"lon":-49.0}]}"""

    private fun catalogs(tolls: String) = { request: RecordedRequest ->
        when (request.requestUrl!!.encodedPath) {
            "/v1/road-costs/tolls" -> MockResponse().setHeader("ETag", "\"t1\"").setBody(tolls)
            "/v1/road-costs/operators" -> MockResponse().setHeader("ETag", "\"o1\"").setBody(RoadCostFixtures.OPERATORS)
            else -> MockResponse().setResponseCode(404)
        }
    }

    @Test
    fun `the first run answers from the seed without network`() = runBlocking {
        val repository = repository()

        assertEquals("seed", repository.tolls().tolls.single().id)
        assertEquals("epr-iguacu", repository.operators().operators.single().id)
        assertTrue(requests.isEmpty())
    }

    @Test
    fun `a refresh replaces the catalog and happens once a day`() = runBlocking {
        answer = catalogs(RoadCostFixtures.TOLLS)
        val repository = repository()

        assertTrue(repository.refreshIfDue())
        assertEquals("osm-1797706004", repository.tolls().tolls.first().id)
        assertEquals(2, requests.size)
        assertNull(requests.first().getHeader("Authorization"))
        assertNull(requests.first().getHeader("If-None-Match"))

        now += TimeUnit.HOURS.toMillis(23)
        assertFalse(repository.refreshIfDue())
        assertEquals(2, requests.size)

        now += TimeUnit.HOURS.toMillis(2)
        answer = { MockResponse().setResponseCode(304) }
        assertFalse(repository.refreshIfDue())
        assertEquals(setOf("\"t1\"", "\"o1\""), requests.drop(2).map { it.getHeader("If-None-Match") }.toSet())
        assertEquals("osm-1797706004", repository().tolls().tolls.first().id)
    }

    @Test
    fun `a newer seed wins over an older copy`() = runBlocking {
        answer = catalogs(seed("2026-12-10", "cached"))
        repository().refreshIfDue()

        assertEquals("cached", repository(seed("2026-12-01")).tolls().tolls.single().id)
        assertEquals("seed", repository(seed("2026-12-20")).tolls().tolls.single().id)
    }

    @Test
    fun `a broken answer keeps the last good copy`() = runBlocking {
        answer = { MockResponse().setBody("""{"error":"nope"}""") }
        val repository = repository()

        assertFalse(repository.refreshIfDue())
        assertEquals("seed", repository.tolls().tolls.single().id)
        val sent = requests.size
        assertFalse(repository.refreshIfDue())
        assertEquals(sent, requests.size)
        now += HttpRoadCostRepository.RETRY_MILLIS
        answer = catalogs(RoadCostFixtures.TOLLS)
        assertTrue(repository.refreshIfDue())
    }

    @Test
    fun `an empty toll list never replaces the stored one`() = runBlocking {
        answer = catalogs(seed("2026-12-10", "stored"))
        repository().refreshIfDue()
        now += HttpRoadCostRepository.REFRESH_MILLIS
        requests.clear()
        answer = catalogs("""{"generated_on":"2026-12-20","tolls":[]}""")
        val repository = repository()

        assertFalse(repository.refreshIfDue())
        assertEquals("stored", repository.tolls().tolls.single().id)
        assertEquals("stored", repository().tolls().tolls.single().id)
        // The operators do not wait for the tolls.
        assertEquals(setOf("/v1/road-costs/tolls", "/v1/road-costs/operators"), requests.map { it.path }.toSet())
    }

    @Test
    fun `an empty toll list kept by an older version gives way to the seed`() = runBlocking {
        RoadCostStore(directory).save("tolls", """{"generated_on":"2026-12-20","tolls":[]}""", null, now)

        assertEquals("seed", repository().tolls().tolls.single().id)
    }

    @Test
    fun `a corrupted copy on disk falls back to the seed`() = runBlocking {
        answer = catalogs(RoadCostFixtures.TOLLS)
        repository().refreshIfDue()
        directory.listFiles().orEmpty().forEach { it.writeText("{broken") }

        assertEquals("seed", repository().tolls().tolls.single().id)
    }

    @Test
    fun `a trip sends only the two municipality codes and is kept for the day`() = runBlocking {
        answer = { MockResponse().setBody(RoadCostFixtures.TRIP) }
        val repository = repository()

        assertEquals(408_000L, repository.trip("4106902", "3550308").distanceMeters)
        assertEquals("/v1/road-costs/trip?from=4106902&to=3550308", requests.single().path)

        answer = { MockResponse().setResponseCode(503) }
        assertEquals(408_000L, repository().trip("4106902", "3550308").distanceMeters)
        assertEquals(1, requests.size)
        now += TimeUnit.DAYS.toMillis(2)
        assertEquals(408_000L, repository().trip("4106902", "3550308").distanceMeters)
        assertEquals(2, requests.size)
    }

    @Test
    fun `no road and no service are different answers`() {
        answer = {
            MockResponse().setResponseCode(404).setBody("""{"error":{"code":"road-costs.no-route"}}""")
        }
        assertThrows(NoRoadRoute::class.java) { runBlocking { repository().trip("4106902", "2605459") } }
        answer = {
            MockResponse().setResponseCode(404).setBody("""{"error":{"code":"road-costs.unknown-municipality"}}""")
        }
        assertThrows(NoRoadRoute::class.java) { runBlocking { repository().trip("4106902", "2605459") } }
        answer = { MockResponse().setResponseCode(404) }
        assertThrows(RoadCostUnavailable::class.java) { runBlocking { repository().trip("4106902", "2605459") } }
        answer = { MockResponse().setResponseCode(302).setHeader("Location", "https://example.invalid/") }
        assertThrows(RoadCostUnavailable::class.java) { runBlocking { repository().cities() } }
        assertThrows(IllegalArgumentException::class.java) { runBlocking { repository().trip("41069", "2605459") } }
    }

    @Test
    fun `old trips are pruned`() {
        val store = RoadCostStore(directory)
        repeat(RoadCostStore.MAX_TRIPS + 5) { store.save("trip-$it", "{}", null, now + it) }

        val kept = directory.listFiles().orEmpty().map { it.name }
        assertEquals(RoadCostStore.MAX_TRIPS, kept.count { it.endsWith(".json") })
        assertEquals(RoadCostStore.MAX_TRIPS, kept.count { it.endsWith(".meta") })
    }
}
