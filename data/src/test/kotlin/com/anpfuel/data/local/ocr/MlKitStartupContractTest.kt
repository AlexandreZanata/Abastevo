package com.anpfuel.data.local.ocr

import java.nio.file.Files
import java.nio.file.Path
import javax.xml.parsers.DocumentBuilderFactory
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import org.w3c.dom.Element

/** The standalone data instrumentation package has its own process and manifest merge. */
class MlKitStartupContractTest {
    private val root = generateSequence(Path.of("").toAbsolutePath()) { it.parent }
        .first { Files.exists(it.resolve("settings.gradle.kts")) }

    @Test fun noAutomaticProviderInEitherProcess() {
        val parser = DocumentBuilderFactory.newInstance().apply { isNamespaceAware = true }.newDocumentBuilder()
        for (source in listOf("app/src/main", "data/src/androidTest")) {
            val providers = parser.parse(root.resolve("$source/AndroidManifest.xml").toFile()).getElementsByTagName("provider")
            assertTrue((0 until providers.length).map { providers.item(it) as Element }.any {
                it.getAttributeNS("http://schemas.android.com/apk/res/android", "name") ==
                    "com.google.mlkit.common.internal.MlKitInitProvider" &&
                    it.getAttributeNS("http://schemas.android.com/tools", "node") == "remove"
            }, source)
        }
    }

    @Test fun onlyTheSharedFactoryCanCreateAnOcrClient() {
        val clients = listOf("app", "data").flatMap { module ->
            val dir = root.resolve("$module/src/main/kotlin/com/anpfuel/$module")
            Files.walk(dir).use { files ->
                files.filter { it.toString().endsWith(".kt") }
                    .filter { it.toFile().readText(Charsets.UTF_8).contains("TextRecognition.getClient(") }
                    .map { root.relativize(it).toString() }.toList()
            }
        }
        assertEquals(listOf("data/src/main/kotlin/com/anpfuel/data/local/ocr/LocalTextClients.kt"), clients)
    }
}
