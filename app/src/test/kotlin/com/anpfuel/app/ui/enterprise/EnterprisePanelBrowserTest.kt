package com.anpfuel.app.ui.enterprise

import java.io.File
import javax.xml.parsers.DocumentBuilderFactory
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class EnterprisePanelBrowserTest {
    @Test fun `a stale gesture never opens the browser and a current one carries no private state`() {
        val opened = mutableListOf<String>()
        var current = false
        val gesture = { EnterprisePanelBrowser.open({ current }) { opened += it } }
        assertEquals(EnterprisePanelBrowser.Result.STALE, gesture())
        assertTrue(opened.isEmpty())
        current = true
        assertEquals(EnterprisePanelBrowser.Result.OPENED, gesture())
        current = false
        assertEquals(EnterprisePanelBrowser.Result.STALE, gesture())
        assertEquals(listOf("https://abastevo.com.br/empresas/"), opened)
    }

    @Test fun `a browser error has a safe fallback with no server or browser details`() {
        for (failure in listOf(IllegalArgumentException("private"), SecurityException("private"))) {
            val result = EnterprisePanelBrowser.open({ true }) { throw failure }
            assertEquals(EnterprisePanelBrowser.Result.UNAVAILABLE, result)
            assertFalse(result.toString().contains("private"))
        }
    }

    @Test fun `pilot application and manager access have localized actions and a URL fallback`() {
        val locales = listOf("values", "values-pt-rBR", "values-es", "values-fr", "values-de", "values-ja", "values-ru", "values-zh-rCN")
        for (locale in locales) {
            val path = File("src/main/res/$locale/enterprise.xml")
            val strings = DocumentBuilderFactory.newInstance().newDocumentBuilder().parse(path).getElementsByTagName("string")
            val byName = (0 until strings.length).associate {
                val item = strings.item(it)
                item.attributes.getNamedItem("name").nodeValue to item.textContent
            }
            for (suffix in listOf("pilot_notice", "pilot_apply_title", "pilot_apply_body", "pilot_apply",
                "panel_title", "panel_team", "panel_fleet", "panel_review", "panel_open", "panel_failed")) {
                val text = byName.getValue("enterprise_$suffix")
                assertTrue(text.isNotBlank(), "$locale/$suffix")
                assertEquals(if (suffix == "panel_failed") 1 else 0, text.count { it == '%' }, "$locale/$suffix")
                if (suffix == "panel_failed") assertTrue(text.contains("%1\$s"), locale)
            }
        }
    }
}
