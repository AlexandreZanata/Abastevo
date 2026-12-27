package com.anpfuel.data.remote

import com.anpfuel.domain.valueobject.PriceTableType
import com.anpfuel.domain.valueobject.SurveyWeek
import java.time.DayOfWeek
import java.time.temporal.TemporalAdjusters
import org.jsoup.nodes.Element

/**
 * B-BR-ANP-DATE-01: ANP surveys from Sunday to Saturday. Seven days typed from another weekday are a mistake of the
 * page, and the middle day says which week it is, as on the server. The rows of the file still have to be of that week.
 */
internal fun SurveyWeek.fromSundayToSaturday(): SurveyWeek {
    if (startDate.plusDays(6) != endDate) return this
    val sunday = startDate.plusDays(3).with(TemporalAdjusters.previousOrSame(DayOfWeek.SUNDAY))
    return SurveyWeek(startDate = sunday, endDate = sunday.plusDays(6))
}

/** One file that the listing links under a week. */
internal class AnpListingFile(val url: String, val link: Element)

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

    /**
     * B-BR-ANP-DATE-01: the files that a section links for its [week], the first link of each type. A link whose name
     * says other dates only fills a type that has no other link, and only when the two weeks share a day: a section
     * can also carry links of past weeks.
     */
    fun sectionFiles(section: Element, week: SurveyWeek): Map<PriceTableType, AnpListingFile> {
        val own = mutableMapOf<PriceTableType, AnpListingFile>()
        val misnamed = mutableMapOf<PriceTableType, AnpListingFile>()
        for (link in sectionLinks(section)) {
            val href = link.absUrl("href").ifBlank { link.attr("href") }
            // Another address is ANP's to explain: nothing is asked there.
            if (!AnpEndpoints.isApprovedUrl(href) || !AnpPriceTableUrlParser.isPriceTableUrl(href)) continue
            val named = AnpPriceTableUrlParser.toPriceTable(href)
            val type = named?.tableType ?: AnpPriceTableUrlParser.inferTableTypeFromLinkText(link.text(), href) ?: continue
            val file = AnpListingFile(named?.sourceUrl ?: href, link)
            when {
                named == null || named.surveyWeek == week -> own.getOrPut(type) { file }
                named.surveyWeek.startDate <= week.endDate && named.surveyWeek.endDate >= week.startDate ->
                    misnamed.getOrPut(type) { file }
            }
        }
        return misnamed + own
    }

    fun parseWeekHeader(text: String): SurveyWeek? {
        val match = WEEK_HEADER_PATTERN.find(text.trim()) ?: return null
        return try {
            val startDate = AnpBrazilianDateParser.parseDate(match.groupValues[1]) ?: return null
            val endDate = AnpBrazilianDateParser.parseDate(match.groupValues[2]) ?: return null
            SurveyWeek(startDate = startDate, endDate = endDate).fromSundayToSaturday()
        } catch (_: Exception) {
            null
        }
    }
}
