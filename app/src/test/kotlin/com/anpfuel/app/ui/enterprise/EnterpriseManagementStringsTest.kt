package com.anpfuel.app.ui.enterprise

import java.io.File
import javax.xml.parsers.DocumentBuilderFactory
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/** Ensures all F6 field management strings exist across all eight locales with matching placeholders. */
class EnterpriseManagementStringsTest {
    private val locales = listOf("values", "values-pt-rBR", "values-es", "values-fr", "values-de", "values-ja", "values-ru", "values-zh-rCN")
    private fun strings(locale: String, file: String): Map<String, String> {
        val document = DocumentBuilderFactory.newInstance().newDocumentBuilder().parse(File("src/main/res/$locale/$file"))
        val nodes = document.getElementsByTagName("string")
        return (0 until nodes.length).associate { i ->
            nodes.item(i).attributes.getNamedItem("name").nodeValue to nodes.item(i).textContent
        }
    }

    private fun placeholders(text: String) = Regex("%\\d+\\$[sd]").findAll(text).map { it.value }.sorted().toList()

    @Test
    fun `every management string exists in all eight locales with identical placeholders`() =
        verify("enterprise_management_f6.xml")

    @Test
    fun `all invitation context and organization notices keep their fields in all eight locales`() =
        verify("enterprise.xml")

    @Test
    fun `all trip decisions and resubmission actions keep their fields in all eight locales`() =
        verify("enterprise_trips.xml")

    @Test
    fun `all direct expense decisions and correction actions keep their fields in all eight locales`() =
        verify("enterprise_expenses.xml")

    @Test
    fun `all fueling decisions keep their fields in all eight locales`() =
        verify("enterprise_fuelings.xml")

    @Test
    fun `all own balances and their refusals keep their fields in all eight locales`() =
        verify("enterprise_reimbursements.xml")

    @Test
    fun `all company notices keep their fields in all eight locales`() =
        verify("enterprise_notices.xml")

    @Test
    fun `who acts next and the note of a returned trip keep their fields in all eight locales`() =
        verify("enterprise_reviews.xml")

    @Test
    fun `the question before a sign out and the waiting count keep their fields in all eight locales`() =
        verify("enterprise_sign_out.xml")

    private fun verify(file: String) {
        val base = strings("values", file)
        assertTrue(base.isNotEmpty())
        for (locale in locales) {
            val localized = strings(locale, file)
            assertEquals(base.keys, localized.keys, "$locale/$file")
            for ((key, text) in base) {
                assertTrue(localized.getValue(key).isNotBlank(), "$locale/$key")
                assertEquals(placeholders(text), placeholders(localized.getValue(key)), "$locale/$key")
            }
        }
    }
}
