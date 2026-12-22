package com.anpfuel.app.ui

import java.io.File
import javax.xml.parsers.DocumentBuilderFactory
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import org.w3c.dom.Element

/** B-BR-FORM-01 and B-BR-UPDATE-01 speak every app language, with the same arguments. */
class FormAndUpdateStringsTest {
    private val locales = listOf("values", "values-pt-rBR", "values-es", "values-fr", "values-de", "values-ru", "values-ja", "values-zh-rCN")
    private val argument = Regex("%\\d\\$[sd]")

    private fun strings(locale: String, file: String): Map<String, String> {
        val document = DocumentBuilderFactory.newInstance().newDocumentBuilder().parse(File("src/main/res/$locale/$file"))
        val nodes = document.getElementsByTagName("string")
        return (0 until nodes.length).map { nodes.item(it) as Element }.associate { it.getAttribute("name") to it.textContent }
    }

    @Test
    fun `every language has every message with the same arguments`() {
        for (file in listOf("form_errors.xml", "update_notice.xml")) {
            val source = strings("values", file)
            assertTrue(source.isNotEmpty(), file)
            for (locale in locales) {
                val translated = strings(locale, file)
                assertEquals(source.keys, translated.keys, "$locale/$file")
                for ((name, text) in translated) {
                    assertTrue(text.isNotBlank(), "$locale $name")
                    assertEquals(argument.findAll(source.getValue(name)).map { it.value }.toSet(), argument.findAll(text).map { it.value }.toSet(), "$locale $name")
                }
            }
        }
    }
}
