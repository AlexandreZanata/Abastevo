package com.anpfuel.data.map

import com.anpfuel.domain.map.StationPinQuery
import com.anpfuel.domain.valueobject.GeoCoordinates
import java.io.File
import java.net.InetAddress
import java.nio.file.Files
import java.security.MessageDigest
import java.time.LocalDate
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.runBlocking
import okhttp3.OkHttpClient
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class StaticStationPinsTest {
    private val query = StationPinQuery("4106902")
    private val line = """{"station_id":"11111111-1111-4111-8111-111111111111","name":"Posto Água","municipality_code":"4106902","quality":"anp-reported","latitude_deg":"-25.4","longitude_deg":"-49.2"}"""
    private val header = """{"format":"abastevo.station-pins-v1","generation":"g","uf":"PR","activated_at":"2026-12-01T00:00:00Z"}"""
    private val data = "$header\n$line\n"
    private fun manifest(body: String = data, count: Int = 1, uf: String = "PR"): String {
        val bytes = body.toByteArray()
        val digest = MessageDigest.getInstance("SHA-256").digest(bytes).joinToString("") { "%02x".format(it) }
        return """{"format":"abastevo.map-overlay-manifest-v1","pin_format":"abastevo.station-pins-v1","generation":"g","release":"g-00000000","activated_at":"2026-12-01T00:00:00Z","files":{"$uf.pins":{"bytes":${bytes.size},"sha256":"$digest","assertions":$count}}}"""
    }

    private fun trial(block: suspend (File, MockWebServer, String) -> Unit) {
        val folder = Files.createTempDirectory("pin-test").toFile()
        try {
            MockWebServer().use { server ->
                server.start(InetAddress.getByName("127.0.0.1"), 0)
                val url = "http://127.0.0.1:${server.port}"
                runBlocking { block(folder, server, url) }
            }
        } finally {
            folder.deleteRecursively()
        }
    }

    private fun client(root: File, url: String, budget: Long = 65000000) =
        StaticStationPins(OkHttpClient(), url, root, enabled = true, budgetBytes = budget)

    @Test fun cityPanSearchAndConcurrentReadersShareOneVerifiedRelease() = trial { folder, server, url ->
        server.enqueue(MockResponse().setBody(manifest()))
        server.enqueue(MockResponse().setBody(data))
        val source = client(folder, url)
        val result = kotlinx.coroutines.coroutineScope {
            List(5) { async { source.load(query) } }.awaitAll()
        }
        assertTrue(result.all { it.stations.single().hasPin && !it.cached })
        assertEquals(LocalDate.parse("2026-12-01"), result.first().activatedOn)
        assertTrue(source.load(query.copy(center = GeoCoordinates.of(-25.4, -49.2))).stations.isNotEmpty())
        assertTrue(source.load(query.copy(center = GeoCoordinates.of(-23.0, -49.2))).stations.isEmpty())
        assertEquals(1, source.load(query.copy(search = "agua")).stations.size)
        assertTrue(source.load(StationPinQuery("4113700")).stations.isEmpty())
        assertEquals(2, server.requestCount)
        assertEquals("/dados/mapa/current/manifest.json", server.takeRequest().path)
        assertEquals("/dados/mapa/g-00000000/PR.pins", server.takeRequest().path)
    }

    @Test fun offlineReopenAfterInterruptedTransferKeepsPriorSnapshot() = trial { folder, server, url ->
        server.enqueue(MockResponse().setBody(manifest()))
        server.enqueue(MockResponse().setBody(data))
        client(folder, url).load(query)
        File(folder, "PR.part").writeText("interrupted")
        server.enqueue(MockResponse().setBody(manifest(data.replace("Posto", "Other"))))
        server.enqueue(MockResponse().setBody(data))
        val previous = client(folder, url).load(query)
        assertTrue(previous.cached)
        assertEquals("Posto Água", previous.stations.single().displayName)
        assertFalse(File(folder, "PR.part").exists())
        server.shutdown()
        val reopened = client(folder, url).load(query)
        assertTrue(reopened.cached)
        assertEquals(previous.activatedOn, reopened.activatedOn)
        assertEquals(1, reopened.stations.size)
    }

    @Test fun rejectWrongStateCountByteLimitAndCorruption() = trial { folder, server, url ->
        val wrong = data.replace("PR", "SP")
        for ((descriptor, payload) in listOf(
            manifest(wrong) to wrong, manifest(count = 2) to data,
            manifest() to data.take(30), manifest() to "$data!",
            manifest() to data.replace("Posto","Other"),
        )) {
            server.enqueue(MockResponse().setBody(descriptor))
            server.enqueue(MockResponse().setBody(payload))
            assertThrows(Exception::class.java) { runBlocking { client(folder, url).load(query) } }
            assertTrue(folder.listFiles().orEmpty().none { it.length() > 0 })
        }
        server.enqueue(MockResponse().setBody(manifest().replace("g-00000000", "../bad")))
        assertThrows(Exception::class.java) { runBlocking { client(folder, url).load(query) } }
        server.enqueue(MockResponse().setBody(manifest()))
        assertThrows(Exception::class.java) { runBlocking { client(folder, url, 128).load(query) } }
        assertEquals(12, server.requestCount)
    }

    @Test fun budgetEvictsOtherStatesAndWithdrawalDoesNotResurrectOffline() = trial { folder, server, url ->
        server.enqueue(MockResponse().setBody(manifest()))
        server.enqueue(MockResponse().setBody(data))
        val sp = data.replace("PR", "SP").replace("4106902", "3550308")
        server.enqueue(MockResponse().setBody(manifest(sp, uf = "SP")))
        server.enqueue(MockResponse().setBody(sp))
        val source = client(folder, url, budget = 500)
        source.load(query)
        assertEquals(1, source.load(StationPinQuery("3550308")).stations.size)
        assertTrue(folder.listFiles().orEmpty().sumOf { it.length() } <= 500L)
        server.enqueue(MockResponse().setBody(manifest()))
        assertTrue(client(folder, url).load(StationPinQuery("3550308")).stations.isEmpty())
        server.shutdown()
        assertThrows(Exception::class.java) { runBlocking { client(folder, url).load(query) } }
        assertThrows(Exception::class.java) { runBlocking { client(folder, url).load(StationPinQuery("3550308")) } }
    }
}
