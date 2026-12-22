package com.anpfuel.data.remote

import com.anpfuel.domain.rule.UpdateHighlight
import com.anpfuel.domain.rule.UpdateHighlightIcon
import java.io.File
import java.io.IOException
import kotlinx.coroutines.runBlocking
import okhttp3.OkHttpClient
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.assertThrows

class AppReleaseHttpClientTest {

    private fun <T> serve(response: MockResponse, read: suspend AppReleaseHttpClient.() -> T): T =
        MockWebServer().use { server ->
            server.enqueue(response)
            val client = AppReleaseHttpClient(OkHttpClient(), server.url("/novidades").toString(), server.url("/releases").toString())
            runBlocking { client.read() }
        }

    private fun release(tag: String, body: String, draft: Boolean = false) =
        """{"tag_name":"$tag","draft":$draft,"prerelease":true,"body":"$body"}"""

    private fun body(name: String, code: Int) =
        "Signed Android release build for staging: https://abastevo.com.br\\n\\nVersion $name · code $code\\nSource: abc\\n"

    @Test
    fun `reads the highlights and skips what it does not know`() {
        val json = """{"highlights":[
            {"since":90,"icon":"toll","text":{"pt-BR":" Pedágios na rota ","en":"Tolls on your route"}},
            {"since":91,"icon":"hologram","text":{"pt-BR":"Novo"}},
            {"since":0,"icon":"fuel","text":{"pt-BR":"Sem versão"}},
            {"since":92,"icon":"fuel","text":{"pt-BR":"","en":"${"a".repeat(81)}"}},
            {"since":93,"icon":"fuel"},
            "texto"
        ]}"""
        assertEquals(
            listOf(
                UpdateHighlight(90, UpdateHighlightIcon.TOLL, mapOf("pt-BR" to "Pedágios na rota", "en" to "Tolls on your route")),
                UpdateHighlight(91, UpdateHighlightIcon.OTHER, mapOf("pt-BR" to "Novo")),
            ),
            serve(MockResponse().setBody(json)) { highlights() },
        )
    }

    @Test
    fun `the newest signed GitHub build gives the version code`() {
        val releases = listOf(
            release("android-v3.1.87", body("3.1.87", 91), draft = true),
            release("android-v3.1.85", body("3.1.85", 89)),
            release("android-v3.1.86", body("3.1.86", 90)),
            release("backend-v9", body("9.9.9", 999)),
        ).joinToString(",", "[", "]")
        assertEquals(90, serve(MockResponse().setBody(releases)) { latestGithubVersionCode() })
        assertNull(serve(MockResponse().setBody("[${release("android-v4.0.0", "Edited by hand")}]")) { latestGithubVersionCode() })
        assertNull(serve(MockResponse().setBody("[]")) { latestGithubVersionCode() })
    }

    @Test
    fun `the release script still writes the version line this client reads`() {
        val script = sequenceOf("scripts", "../scripts").map { File("$it/android/publish.py") }.first(File::exists).readText()
        assertTrue(script.contains("Version {manifest['version_name']} · code {manifest['version_code']}"))
    }

    @Test
    fun `an error or an oversized answer is a failure, never a version`() {
        assertThrows<IOException> { serve(MockResponse().setResponseCode(403)) { latestGithubVersionCode() } }
        assertThrows<IOException> { serve(MockResponse().setBody("x".repeat(256 * 1024 + 1))) { highlights() } }
    }
}
