package com.anpfuel.app.ui.roadcost

import java.io.File
import javax.xml.parsers.DocumentBuilderFactory
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/** Every road cost string exists in all eight languages with the same placeholders. */
class RoadTollStringsTest {
    private val folders = listOf("-de", "-es", "-fr", "-ja", "-pt-rBR", "-ru", "-zh-rCN")
    private val placeholder = Regex("%\\d\\$[sd]")

    private fun strings(folder: String): Map<String, String> {
        val file = File("src/main/res/values$folder/road_tolls.xml")
        val rows = DocumentBuilderFactory.newInstance().newDocumentBuilder().parse(file).getElementsByTagName("string")
        return (0 until rows.length).associate { index ->
            val row = rows.item(index)
            row.attributes.getNamedItem("name").nodeValue to row.textContent
        }
    }

    @Test
    fun `translations are complete`() {
        val english = strings("")
        assertTrue(english.isNotEmpty())
        folders.forEach { folder ->
            val translated = strings(folder)
            assertEquals(english.keys, translated.keys, folder)
            english.forEach { (key, text) ->
                val value = translated.getValue(key)
                assertTrue(value.isNotBlank(), "$folder $key")
                fun names(raw: String) = placeholder.findAll(raw).map { it.value }.sorted().toList()
                assertEquals(names(text), names(value), "$folder $key")
            }
        }
    }

    /** The route card has room for one line; the full sentence stays in the sheet it opens. */
    @Test
    fun `the no toll button label is short in every language`() {
        (folders + "").forEach { folder ->
            val rows = strings(folder)
            val label = rows["road_route_button_none"].orEmpty()
            assertTrue(label.isNotBlank(), "$folder label")
            assertTrue(label.length <= 28, "$folder '$label' does not fit one line")
            assertTrue(label.length < rows.getValue("road_route_none").length, "$folder '$label'")
        }
        assertEquals("Sem pedágio na rota", strings("-pt-rBR")["road_route_button_none"])
    }
}
