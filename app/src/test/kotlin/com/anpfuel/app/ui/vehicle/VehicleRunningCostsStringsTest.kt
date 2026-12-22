package com.anpfuel.app.ui.vehicle

import java.io.File
import javax.xml.parsers.DocumentBuilderFactory
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/** Every language states the same facts: same texts, same values in them. */
class VehicleRunningCostsStringsTest {

    private val folders = listOf(
        "values", "values-de", "values-es", "values-fr", "values-ja", "values-pt-rBR", "values-ru", "values-zh-rCN",
    )
    private val argument = Regex("%[0-9]+\\$[sd]")

    private fun strings(folder: String): Map<String, String> {
        val file = sequenceOf("src/main/res", "app/src/main/res")
            .map { File("$it/$folder/vehicle_running_costs.xml") }.first(File::exists)
        val nodes = DocumentBuilderFactory.newInstance().newDocumentBuilder().parse(file).getElementsByTagName("string")
        return (0 until nodes.length).associate { i ->
            nodes.item(i).let { it.attributes.getNamedItem("name").nodeValue to it.textContent }
        }
    }

    @Test
    fun `every language has every text with the same arguments`() {
        val reference = strings("values")
        folders.forEach { folder ->
            val translated = strings(folder)
            assertEquals(reference.keys, translated.keys, folder)
            translated.forEach { (key, text) ->
                assertTrue(text.isNotBlank(), "$folder $key")
                assertEquals(arguments(reference.getValue(key)), arguments(text), "$folder $key")
            }
        }
    }

    private fun arguments(text: String) = argument.findAll(text).map { it.value }.toSet()
}
