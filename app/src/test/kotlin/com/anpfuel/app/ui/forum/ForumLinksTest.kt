package com.anpfuel.app.ui.forum

import java.nio.file.Files
import java.nio.file.Path
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/**
 * B-BR-FOR-12: the text of a person stays plain text, and a source opens only in the system browser,
 * after a question that names its host. The view model test holds which addresses reach the question.
 */
class ForumLinksTest {
    private val forum: Path = generateSequence(Path.of("").toAbsolutePath()) { it.parent }
        .first { Files.exists(it.resolve("settings.gradle.kts")) }
        .resolve("app/src/main/kotlin/com/anpfuel/app/ui/forum")
    private val sources = Files.walk(forum).use { all -> all.filter { it.toString().endsWith(".kt") }.toList() }
        .associate { forum.relativize(it).toString() to String(Files.readAllBytes(it)) }

    private val webPage = Regex("""\b(WebView\w*|CustomTabs\w*|AndroidView|HtmlCompat|fromHtml)\b""")
    private val linkInText = Regex("""\b(LinkAnnotation|withLink|ClickableText|addStringAnnotation|Linkify|autoLink\w*)\b""")
    private val opening = Regex("""\b(ACTION_VIEW|ACTION_WEB_SEARCH|openUri|LocalUriHandler)\b""")

    private fun uses(pattern: Regex) = sources.flatMap { (file, source) -> pattern.findAll(source).map { "$file ${it.value}" } }.sorted()

    @Test fun `forum has no page inside the app and no link inside a text`() {
        assertTrue(sources.size > 5, "the forum screens were found")
        assertEquals(emptyList<String>(), uses(webPage))
        assertEquals(emptyList<String>(), uses(linkInText))
    }

    @Test fun `only the confirmed source of a post is opened`() {
        assertEquals(listOf("$SCREEN ACTION_VIEW"), uses(opening))
        val screen = sources.getValue(SCREEN)
        val question = screen.substringAfter("if (state.linkConfirmationTarget != null) {").substringBefore("\n    }\n")
        assertTrue("stringResource(R.string.forum_external_link_dialog_message, host)" in question, "the question names the host")
        val confirm = question.substringAfter("confirmButton").substringBefore("dismissButton")
        assertTrue("Intent(Intent.ACTION_VIEW, Uri.parse(targetUrl))" in confirm, "only the confirmation opens the browser")
        assertEquals(
            listOf("onExternalLinkClick(sourceUrl)"),
            Regex("""onExternalLinkClick\([^)]*\)""").findAll(screen).map { it.value }.toList(),
        )
        assertTrue("val sourceUrl = source?.url\n" in screen, "the address is the one of the source")
    }

    private companion object {
        const val SCREEN = "ForumDetailScreen.kt"
    }
}
