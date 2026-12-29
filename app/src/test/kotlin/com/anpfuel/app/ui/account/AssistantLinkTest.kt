package com.anpfuel.app.ui.account

import com.anpfuel.app.locale.AppLocales
import java.io.File
import java.util.Locale
import javax.xml.parsers.DocumentBuilderFactory
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class AssistantLinkTest {
    private val portuguese = Locale.forLanguageTag("pt-BR")

    @Test fun `only the public guide and the separate connection portal open without account data`() {
        val opened = mutableListOf<String>()
        for (link in AssistantLink.entries) assertTrue(link.open(portuguese) { opened += it })
        assertEquals(listOf("https://abastevo.com.br/ia/", "https://www.abastevo.com.br/conectar/"), opened)
    }

    @Test fun `the guide opens in the language of the app when the site has that translation`() {
        for (tag in AppLocales.supportedLocaleTags + listOf("en-GB", "es-MX")) {
            val locale = Locale.forLanguageTag(tag)
            val guide = when (locale.language) {
                "en" -> "https://abastevo.com.br/en/ai/"
                "es" -> "https://abastevo.com.br/es/ia/"
                else -> "https://abastevo.com.br/ia/"
            }
            assertTrue(AssistantLink.GUIDE.open(locale) { assertEquals(guide, it, tag) }, tag)
            assertEquals("https://www.abastevo.com.br/conectar/", AssistantLink.CONNECTIONS.url(locale), tag)
        }
    }

    @Test fun `a missing or restricted browser permits an explicit retry`() {
        for (link in AssistantLink.entries) {
            var attempts = 0
            for (failure in listOf(IllegalArgumentException(), SecurityException())) {
                assertFalse(link.open(portuguese) { attempts++; throw failure })
            }
            assertEquals(2, attempts)
            assertTrue(link.open(portuguese) { attempts++; assertEquals(link.url(portuguese), it) })
            assertEquals(3, attempts)
        }
    }

    @Test fun `all account languages explain consent and both local key states`() {
        // No provider is open to everyone yet: the card says so and the button promises only the guide.
        val trial = mapOf(
            "values" to "in testing", "values-pt-rBR" to "em teste", "values-es" to "en prueba",
            "values-de" to "Testphase", "values-fr" to "en test", "values-ja" to "テスト中",
            "values-ru" to "тестовом режиме", "values-zh-rCN" to "测试阶段",
        )
        val folders = File("src/main/res").listFiles { file ->
            file.isDirectory && file.name.startsWith("values") && File(file, "strings.xml").exists()
        }.orEmpty()
        assertTrue(folders.isNotEmpty())
        for (folder in folders) {
            val document = DocumentBuilderFactory.newInstance().newDocumentBuilder()
                .parse(File(folder, "account_assistants.xml"))
            val nodes = document.getElementsByTagName("string")
            val byName = (0 until nodes.length).associate {
                val item = nodes.item(it)
                item.attributes.getNamedItem("name").nodeValue to item.textContent
            }
            for (key in listOf("title", "guide", "access", "key_path", "key_missing", "key_warning", "manage")) {
                val text = byName.getValue("account_assistants_$key")
                assertTrue(text.isNotBlank(), "$folder/$key")
                val fields = when (key) {
                    "key_path" -> 4
                    "key_warning" -> 1
                    else -> 0
                }
                assertEquals(fields, text.count { it == '%' }, "$folder/$key")
                for (n in 1..fields) assertTrue("%$n\$s" in text, "$folder/$key/$n")
            }
            assertTrue(trial.getValue(folder.name) in byName.getValue("account_assistants_access"), "$folder/access")
            for (provider in listOf("ChatGPT", "Gemini", "Claude")) {
                assertFalse(provider in byName.getValue("account_assistants_guide"), "$folder/$provider")
            }
        }
    }
}
