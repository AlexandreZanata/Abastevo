package com.anpfuel.data.map

import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.anpfuel.domain.map.StationPinQuery
import java.io.File
import java.io.IOException
import java.nio.file.Files
import java.security.MessageDigest
import kotlinx.coroutines.runBlocking
import okhttp3.OkHttpClient
import okhttp3.Protocol
import okhttp3.Response
import okhttp3.ResponseBody.Companion.toResponseBody
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class StaticStationPinsDeviceTest {
    @Test fun verifiedStateReopensOfflineAfterInterruptedWrite() {
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        val root = Files.createTempDirectory(context.noBackupFilesDir.toPath(), "pin-test-").toFile()
        val body = """
            {"format":"abastevo.station-pins-v1","generation":"g","uf":"SP","activated_at":"2026-12-01T00:00:00Z"}
            {"station_id":"11111111-1111-4111-8111-111111111111","name":"Posto A","municipality_code":"3550308","quality":"reviewed","latitude_deg":"-23.5","longitude_deg":"-46.6"}
        """.trimIndent() + "\n"
        val digest = MessageDigest.getInstance("SHA-256").digest(body.toByteArray()).joinToString("") { "%02x".format(it) }
        val manifest = """{"format":"abastevo.map-overlay-manifest-v1","pin_format":"abastevo.station-pins-v1","generation":"g","release":"g-00000000","activated_at":"2026-12-01T00:00:00Z","files":{"SP.pins":{"bytes":${body.toByteArray().size},"sha256":"$digest","assertions":1}}}"""
        val paths = mutableListOf<String>()
        var offline = false
        val http = OkHttpClient.Builder().addInterceptor { chain ->
            if (offline) throw IOException("offline")
            val path = chain.request().url.encodedPath
            paths.add(path)
            val data = when (path) {
                "/dados/mapa/current/manifest.json" -> manifest
                "/dados/mapa/g-00000000/SP.pins" -> body
                else -> error("unexpected request")
            }
            Response.Builder().request(chain.request()).code(200).message("OK").protocol(Protocol.HTTP_1_1)
                .body(data.toResponseBody()).build()
        }.build()
        fun open() = StaticStationPins(http, "https://127.0.0.1", root, enabled = true)
        val query = StationPinQuery("3550308")
        try {
            runBlocking {
                assertEquals(1, open().load(query).stations.size)
                assertEquals(2, paths.size)
                File(root, "SP.part").writeText("partial")
                offline = true
                val result = open().load(query.copy(search = "Posto"))
                assertTrue(result.cached)
                assertEquals("2026-12-01", result.activatedOn.toString())
                assertEquals("SP", result.stations.single().state)
                assertEquals(listOf("SP.pins"), root.list().orEmpty().toList())
            }
        } finally {
            root.deleteRecursively()
        }
    }
}
