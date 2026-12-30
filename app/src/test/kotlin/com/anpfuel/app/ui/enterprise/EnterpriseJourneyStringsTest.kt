package com.anpfuel.app.ui.enterprise

import java.io.File
import javax.xml.parsers.DocumentBuilderFactory
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class EnterpriseJourneyStringsTest {
    private fun labels(directory: String): Map<String, String> {
        val xml = File("src/main/res/$directory/enterprise_journey.xml")
        val rows = DocumentBuilderFactory.newInstance().newDocumentBuilder().parse(xml).getElementsByTagName("string")
        return (0 until rows.length).associate { i ->
            rows.item(i).attributes.getNamedItem("name").nodeValue to rows.item(i).textContent
        }.also { assertEquals(rows.length, it.size) }
    }

    @Test fun `journey and inspection labels and their format arguments are available in all eight languages`() {
        fun placeholders(text: String) = Regex("%\\d+\\$[sd]").findAll(text).map { it.value }.sorted().toList()
        val english = labels("values")
        for (directory in listOf("values-pt-rBR", "values-es", "values-de", "values-fr", "values-ru", "values-ja", "values-zh-rCN")) {
            val translated = labels(directory)
            assertEquals(english.keys, translated.keys)
            for ((key, value) in translated) {
                assertTrue(value.isNotBlank(), "$directory / $key")
                assertEquals(placeholders(english.getValue(key)), placeholders(value), "$directory / $key")
            }
        }
    }

    @Test fun `the Portuguese guide distinguishes the local journal from official driving or work records`() {
        val pt = labels("values-pt-rBR")
        assertTrue(pt.getValue("enterprise_journey_local").contains("neste aparelho"))
        assertTrue(pt.getValue("enterprise_journey_intervals").contains("tempo de direção"))
        assertTrue(pt.getValue("enterprise_journey_earlier").contains("neste aparelho"))
        assertTrue(pt.getValue("enterprise_journey_attachments").contains("comprovantes"))
    }
}
