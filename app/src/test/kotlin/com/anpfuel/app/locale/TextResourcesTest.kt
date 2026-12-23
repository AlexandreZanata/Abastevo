package com.anpfuel.app.locale

import java.io.File
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Test

class TextResourcesTest {
    private val folders = File("src/main/res").listFiles { file -> file.isDirectory && file.name.startsWith("values") }.orEmpty()
    private val texts = folders.sorted().flatMap { folder ->
        folder.listFiles { file -> file.extension == "xml" }.orEmpty().flatMap { file ->
            Regex("<string name=\"([^\"]+)\"[^>]*>(.*?)</string>", RegexOption.DOT_MATCHES_ALL).findAll(file.readText())
                .map { Triple(folder.name, it.groupValues[1], it.groupValues[2]) }
        }
    }

    @Test
    fun `the hint over the stations does not name another map app`() {
        val hints = texts.filter { (_, name, _) -> name == "stations_tap_to_navigate_hint" }
        assertEquals(8, hints.size)
        assertEquals(emptyList<Any>(), hints.filter { (_, _, text) -> "Google" in text })
    }

    @Test
    fun `quotation marks inside a text are escaped, because the resource compiler removes bare ones`() {
        val bare = texts.filter { (_, _, text) ->
            Regex("(?<!\\\\)\"").containsMatchIn(text) && !(text.startsWith("\"") && text.endsWith("\""))
        }
        assertEquals(emptyList<Any>(), bare)
    }
}
