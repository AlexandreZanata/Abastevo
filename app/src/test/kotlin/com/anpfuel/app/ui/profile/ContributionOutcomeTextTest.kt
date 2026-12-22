package com.anpfuel.app.ui.profile

import com.anpfuel.app.R
import com.anpfuel.app.capture.refusalAdvice
import com.anpfuel.domain.contribution.ContributionState
import java.io.File
import javax.xml.parsers.DocumentBuilderFactory
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Test

/** B-BR-C07: "My contributions" says every outcome in words, in the language of the app. */
class ContributionOutcomeTextTest {

    private val states = listOf(
        null,
        ContributionState.Queued(retryable = false),
        ContributionState.Queued(retryable = true),
        ContributionState.Pending,
        ContributionState.Accepted,
        ContributionState.Disputed,
        ContributionState.Rejected,
    )

    private val reasons = listOf(
        "contribution.rejected",
        "contribution.photo-rejected",
        "contribution.photo-expired",
        "contribution.owner-or-origin-changed",
    )

    private val locales = File("src/main/res").listFiles { dir -> File(dir, "strings.xml").isFile }!!
        .associate { dir -> dir.name to strings(File(dir, "strings.xml")) }

    @Test
    fun `every state has its own label in every language`() {
        assertEquals(8, locales.size)
        val keys = states.map { key(contributionStateLabel(it)) }
        assertEquals(states.size, keys.toSet().size)
        val internalNames = states.mapNotNull { it?.javaClass?.simpleName }
        assertEquals(emptyList<String>(), keysWhere(keys) { it.isBlank() || it in internalNames })
    }

    @Test
    fun `every refusal gives advice and hides its code in every language`() {
        val keys = reasons.map { key(refusalAdvice(it)) }
        assertEquals(emptyList<String>(), keysWhere(keys) { it.isBlank() || "contribution." in it })
    }

    /** The "language/key" pairs whose text is missing or matches [wrong]. */
    private fun keysWhere(keys: List<String>, wrong: (String) -> Boolean): List<String> =
        locales.flatMap { (locale, texts) ->
            keys.filter { wrong(texts[it].orEmpty()) }.map { "$locale/$it" }
        }

    private fun key(id: Int): String = R.string::class.java.fields.single { it.getInt(null) == id }.name

    private fun strings(file: File): Map<String, String> {
        val nodes = DocumentBuilderFactory.newInstance().newDocumentBuilder().parse(file).getElementsByTagName("string")
        return (0 until nodes.length).associate { index ->
            nodes.item(index).attributes.getNamedItem("name").nodeValue to nodes.item(index).textContent
        }
    }
}
