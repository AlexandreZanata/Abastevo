package com.anpfuel.app.ui.coins

import java.io.File
import javax.xml.parsers.DocumentBuilderFactory
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import org.w3c.dom.Element

/** Every Abastevo Coins text exists in all eight languages with the same values and the plural forms of the language. */
class CoinsStringsTest {
    private val quantities = mapOf(
        "" to setOf("one", "other"),
        "-de" to setOf("one", "other"),
        "-es" to setOf("one", "many", "other"),
        "-fr" to setOf("one", "many", "other"),
        "-pt-rBR" to setOf("one", "many", "other"),
        "-ru" to setOf("one", "few", "many", "other"),
        "-ja" to setOf("other"),
        "-zh-rCN" to setOf("other"),
    )
    private val placeholder = Regex("%(\\d\\$)?,?[sd]")

    private fun rows(folder: String, tag: String): List<Element> {
        val file = File("src/main/res/values$folder/coins.xml")
        val nodes = DocumentBuilderFactory.newInstance().newDocumentBuilder().parse(file).getElementsByTagName(tag)
        return (0 until nodes.length).map { nodes.item(it) as Element }.filter { it.getAttribute("translatable") != "false" }
    }

    private fun values(raw: String) = placeholder.findAll(raw).map { it.value }.sorted().toList()

    @Test fun `texts are complete`() {
        val english = rows("", "string").associate { it.getAttribute("name") to it.textContent }
        assertTrue(english.isNotEmpty())
        quantities.keys.forEach { folder ->
            val translated = rows(folder, "string").associate { it.getAttribute("name") to it.textContent }
            assertEquals(english.keys, translated.keys, folder)
            translated.forEach { (key, text) ->
                assertTrue(text.isNotBlank(), "$folder $key")
                assertEquals(values(english.getValue(key)), values(text), "$folder $key")
            }
        }
    }

    @Test fun `plurals are complete`() {
        fun plurals(folder: String) = rows(folder, "plurals").associate { plural ->
            val items = plural.getElementsByTagName("item")
            plural.getAttribute("name") to (0 until items.length).associate { (items.item(it) as Element).getAttribute("quantity") to items.item(it).textContent }
        }
        val english = plurals("")
        quantities.forEach { (folder, expected) ->
            val translated = plurals(folder)
            assertEquals(english.keys, translated.keys, folder)
            translated.forEach { (key, forms) ->
                assertEquals(expected, forms.keys, "$folder $key")
                forms.values.forEach { assertEquals(values(english.getValue(key).getValue("other")), values(it), "$folder $key") }
            }
        }
    }
}
