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

    private val formatting = setOf("b", "strong", "em", "i", "u", "span")

    /** A single displayed day can straddle two bold spans. Never join separate blocks or rewrite links. */
    fun joinFormattedDates(body: Element): Element {
        for (heading in body.select("p, h1, h2, h3, h4, h5, h6")) {
            if (heading.childrenSize() == 0) continue
            val text = heading.wholeText().trim()
            if (!WEEK_HEADER_PATTERN.matches(text)) continue
            if (heading.getAllElements().any { it !== heading && (it.tagName() !in formatting || it.hasAttr("hidden")) }) continue
            heading.text(text)
        }
        return body
    }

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
