package com.anpfuel.app.ui.helpdesk

import com.anpfuel.app.navigation.NavigationTab
import com.anpfuel.app.navigation.Routes
import com.anpfuel.app.notification.HelpdeskOpenRequest
import java.io.File
import javax.xml.parsers.DocumentBuilderFactory
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import org.w3c.dom.Element

class HelpdeskReleaseSurfaceTest {

    private fun elements(manifest: String, tag: String): List<Element> {
        val document = DocumentBuilderFactory.newInstance().newDocumentBuilder().parse(File(manifest))
        val nodes = document.getElementsByTagName(tag)
        return (0 until nodes.length).map { nodes.item(it) as Element }
    }

    private val projection = "android.permission.FOREGROUND_SERVICE_MEDIA_PROJECTION"
    private val recorder = "com.anpfuel.app.ui.helpdesk.recording.ScreenRecordingService"

    @Test
    fun `B-BR-HELP-09 the released manifest has neither the recording permission nor its service`() {
        // Release builds use the main manifest alone.
        val released = "src/main/AndroidManifest.xml"
        assertFalse(elements(released, "uses-permission").any { it.getAttribute("android:name") == projection })
        assertTrue(elements(released, "service").none { it.getAttribute("android:foregroundServiceType") == "mediaProjection" })
        assertTrue(elements(released, "service").none { it.getAttribute("android:name").endsWith("ScreenRecordingService") })
        assertFalse(File("src/release/AndroidManifest.xml").exists())
    }

    @Test
    fun `the builds that are not released declare both`() {
        for (manifest in listOf("src/comapsProbe/AndroidManifest.xml", "src/mapProbe/AndroidManifest.xml")) {
            assertTrue(elements(manifest, "uses-permission").any { it.getAttribute("android:name") == projection }, manifest)
            val service = elements(manifest, "service").single { it.getAttribute("android:name") == recorder }
            assertEquals("mediaProjection", service.getAttribute("android:foregroundServiceType"), manifest)
            assertEquals("false", service.getAttribute("android:exported"), manifest)
        }
    }

    @Test
    fun `B-BR-HELP-10 the app removes what an earlier run left as soon as it starts`() {
        val application = File("src/main/kotlin/com/anpfuel/app/AnpFuelApplication.kt").readText()
        assertTrue("helpdeskFiles.removeLeftovers()" in application.substringAfter("override fun onCreate()"))
    }

    @Test
    fun `the screen and the service both refuse to record without a visible stop button`() {
        for (file in listOf("HelpdeskAttachmentsSection.kt", "recording/ScreenRecordingService.kt")) {
            val source = File("src/main/kotlin/com/anpfuel/app/ui/helpdesk/$file").readText()
            assertTrue("recordingNoticeShown(" in source, file)
        }
    }

    @Test
    fun `attachments need no storage or media permission`() {
        val permissions = elements("src/main/AndroidManifest.xml", "uses-permission").map { it.getAttribute("android:name") }
        assertTrue(permissions.none { "STORAGE" in it || "READ_MEDIA" in it })
    }

    @Test
    fun `every language has every helpdesk message with the same arguments`() {
        val argument = Regex("%\\d\\$[sd]")
        fun strings(locale: String): Map<String, String> =
            elements("src/main/res/$locale/helpdesk.xml", "string").associate { it.getAttribute("name") to it.textContent }
        val source = strings("values")
        assertTrue(source.isNotEmpty())
        for (locale in listOf("values-pt-rBR", "values-es", "values-fr", "values-de", "values-ru", "values-ja", "values-zh-rCN")) {
            val translated = strings(locale)
            assertEquals(source.keys, translated.keys, locale)
            for ((name, text) in translated) {
                assertTrue(text.isNotBlank(), "$locale $name")
                assertEquals(
                    argument.findAll(source.getValue(name)).map { it.value }.toSet(),
                    argument.findAll(text).map { it.value }.toSet(),
                    "$locale $name",
                )
            }
        }
    }

    @Test
    fun `a link from outside only ever opens a helpdesk screen`() {
        val id = "F0000000-0000-4000-8000-000000000001"
        assertEquals("helpdesk/report/${id.lowercase()}", HelpdeskOpenRequest.routeFor(id))
        listOf(HelpdeskTargets.NEW, "", "../auth", "account").forEach {
            assertEquals(Routes.HELPDESK_NEW, HelpdeskOpenRequest.routeFor(it), it)
        }
        listOf(Routes.HELPDESK, Routes.HELPDESK_NEW, Routes.HELPDESK_REPORT).forEach {
            assertEquals(NavigationTab.PROFILE, NavigationTab.fromRoute(it), it)
        }
    }
}
