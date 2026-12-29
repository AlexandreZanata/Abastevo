package com.anpfuel.app.ui.account

import java.io.File
import javax.xml.parsers.DocumentBuilderFactory
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class AssistantLinkTest {
    @Test fun `only the public guide and the separate connection portal open without account data`() {
        val opened = mutableListOf<String>()
        assertTrue(AssistantLink.GUIDE.open { opened += it })
        assertTrue(AssistantLink.CONNECTIONS.open { opened += it })
        assertEquals(listOf("https://abastevo.com.br/ia/", "https://www.abastevo.com.br/conectar/"), opened)
        assertEquals(opened, AssistantLink.entries.map { it.url })
    }

    @Test fun `a missing or restricted browser permits an explicit retry`() {
        for (link in AssistantLink.entries) {
            var attempts = 0
            for (failure in listOf(IllegalArgumentException(), SecurityException())) {
                assertFalse(link.open { attempts++; throw failure })
            }
            assertEquals(2, attempts)
            assertTrue(link.open { attempts++; assertEquals(link.url, it) })
            assertEquals(3, attempts)
        }
    }

    @Test fun `all account languages explain consent and both local key states`() {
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
        }
    }
}
