package com.anpfuel.data.remote

import com.anpfuel.domain.valueobject.SurveyWeek
import org.jsoup.nodes.Element

/**
 * Parses pt-BR ANP listing week section headers (Phase 12.2.1).
 * Example: "07/06/2026 a 13/06/2026"
 */
internal object AnpListingWeekHeaderParser {

    private val WEEK_HEADER_PATTERN = Regex(
        """(\d{1,2}/\d{1,2}/\d{4})\s+a\s+(\d{1,2}/\d{1,2}/\d{4})""",
        RegexOption.IGNORE_CASE,
    )

    private const val HEADINGS = "p, h1, h2, h3, h4, h5, h6"
    private val formatting = setOf("b", "strong", "em", "i", "u", "span")

    /** A single displayed day can straddle two bold spans. Never join separate blocks or rewrite links. */
    fun joinFormattedDates(body: Element): Element {
        for (heading in body.select(HEADINGS)) {
            if (heading.childrenSize() == 0 || heading.hasAttr("hidden")) continue
            val text = heading.wholeText().trim()
            if (!WEEK_HEADER_PATTERN.matches(text)) continue
            if (heading.parents().any { it.tagName() == "a" || it.hasAttr("hidden") }) continue
            if (heading.getAllElements().any { it !== heading && (it.tagName() !in formatting || it.hasAttr("hidden")) }) continue
            heading.text(text)
        }
        return body
    }

    /** A date split by a link is a section boundary even when it cannot become a trusted heading. */
    fun sectionLinks(section: Element): Sequence<Element> =
        section.select("$HEADINGS, a[href]").asSequence()
            .takeWhile { it.tagName() == "a" || !WEEK_HEADER_PATTERN.matches(it.wholeText().trim()) }
            .filter { it.tagName() == "a" }

    fun parseWeekHeader(text: String): SurveyWeek? {
        val match = WEEK_HEADER_PATTERN.find(text.trim()) ?: return null
        return try {
            val startDate = AnpBrazilianDateParser.parseDate(match.groupValues[1]) ?: return null
            val endDate = AnpBrazilianDateParser.parseDate(match.groupValues[2]) ?: return null
            SurveyWeek(startDate = startDate, endDate = endDate)
        } catch (_: Exception) {
            null
        }
    }
}
