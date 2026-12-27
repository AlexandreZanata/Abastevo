package com.anpfuel.app.ui.designsystem

import java.nio.file.Files
import java.nio.file.Path
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/**
 * A sheet taken straight from material3 has black clock icons over the black header and slides under
 * the status bar when it is tall (docs/android/design-system.md, "Sheets and dialogs").
 */
class BottomSheetUsageTest {
    private val sources: Path = generateSequence(Path.of("").toAbsolutePath()) { it.parent }
        .first { Files.exists(it.resolve("settings.gradle.kts")) }
        .resolve("app/src/main/kotlin")

    private val material3Sheet = Regex("""androidx\.compose\.material3\.ModalBottomSheet\b""")
    private val call = Regex("""(?<![\w.])ModalBottomSheet\(""")
    private val ours = Regex("""(?m)^import com\.anpfuel\.app\.ui\.designsystem\.ModalBottomSheet$""")

    @Test fun `every bottom sheet comes from the design system`() {
        val files = Files.walk(sources).use { all -> all.filter { it.toString().endsWith(".kt") }.toList() }
        assertTrue(files.any { it.fileName.toString() == WRAPPER }, "the design system sheet was found")
        val direct = files.filter { it.fileName.toString() != WRAPPER }.filter { file ->
            val source = String(Files.readAllBytes(file))
            // A wildcard import of material3 also reaches its sheet, so a caller must name ours. Inside the
            // design system package ours wins without an import.
            val named = ours.containsMatchIn(source) || file.parent.fileName.toString() == PACKAGE
            material3Sheet.containsMatchIn(source) || call.containsMatchIn(source) && !named
        }.map { sources.relativize(it).toString() }
        assertEquals(emptyList<String>(), direct.sorted())
    }

    private companion object {
        const val WRAPPER = "BottomSheets.kt"
        const val PACKAGE = "designsystem"
    }
}
