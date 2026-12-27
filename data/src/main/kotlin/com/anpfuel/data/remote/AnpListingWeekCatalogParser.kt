package com.anpfuel.data.remote

import com.anpfuel.domain.model.SurveyWeekCatalogEntry
import com.anpfuel.domain.valueobject.PriceTableType
import com.anpfuel.domain.valueobject.SurveyWeek
import org.jsoup.Jsoup
import org.jsoup.nodes.Element

/**
 * Groups ANP listing links under week section headers (Phase 12.2.1–12.2.5).
 * Uses gov.br week-block boundaries (date-range header → next header) for reliable grouping.
 * A week appears also when only one of its two files is listed (B-BR-APP-SURVEY-04), and the file is the one that
 * the page links under the week, whatever its name (B-BR-APP-SURVEY-06).
 */
internal object AnpListingWeekCatalogParser {

    private val WEEK_HEADER_PATTERN = Regex(
        """(\d{1,2}/\d{1,2}/\d{4})\s+a\s+(\d{1,2}/\d{1,2}/\d{4})""",
        RegexOption.IGNORE_CASE,
    )

    fun parse(html: String, baseUrl: String): List<SurveyWeekCatalogEntry> {
        val document = Jsoup.parse(html, baseUrl)
        val bodyHtml = document.body()?.let(AnpListingWeekHeaderParser::joinFormattedDates)?.html() ?: return emptyList()
        val headers = WEEK_HEADER_PATTERN.findAll(bodyHtml).toList()
        if (headers.isEmpty()) {
            return emptyList()
        }

        return headers.mapIndexedNotNull { index, match ->
            parseWeekSection(
                surveyWeek = AnpListingWeekHeaderParser.parseWeekHeader(match.value)
                    ?: return@mapIndexedNotNull null,
                sectionHtml = sectionHtml(bodyHtml, headers, index),
                baseUrl = baseUrl,
            )
        }.groupBy { it.surveyWeek }.values.map(::oneWeek).sortedByDescending { it.surveyWeek.endDate }
    }

    /** B-BR-ANP-REDISCOVERY-01: a heading that the page repeats is one week, with the first file of each type. */
    private fun oneWeek(sections: List<SurveyWeekCatalogEntry>): SurveyWeekCatalogEntry =
        sections.singleOrNull() ?: SurveyWeekCatalogEntry.create(
            surveyWeek = sections.first().surveyWeek,
            summaryUrl = sections.firstNotNullOfOrNull { it.summaryUrl },
            stationUrl = sections.firstNotNullOfOrNull { it.stationUrl },
            publishedAt = sections.mapNotNull { it.publishedAt }.maxOrNull(),
            operationalNote = sections.firstNotNullOfOrNull { it.operationalNote },
        )

    private fun sectionHtml(bodyHtml: String, headers: List<MatchResult>, index: Int): String {
        val sectionStart = headers[index].range.last + 1
        val sectionEnd = headers.getOrNull(index + 1)?.range?.first ?: bodyHtml.length
        return bodyHtml.substring(sectionStart, sectionEnd)
    }

    private fun parseWeekSection(
        surveyWeek: SurveyWeek,
        sectionHtml: String,
        baseUrl: String,
    ): SurveyWeekCatalogEntry? {
        val section = Jsoup.parseBodyFragment(sectionHtml, baseUrl)
        val files = AnpListingWeekHeaderParser.sectionFiles(section, surveyWeek)
        if (files.isEmpty()) return null

        return SurveyWeekCatalogEntry.create(
            surveyWeek = surveyWeek,
            summaryUrl = files[PriceTableType.WEEKLY_SUMMARY]?.url,
            stationUrl = files[PriceTableType.STATION_DETAIL]?.url,
            publishedAt = files.values
                .mapNotNull { AnpListingUpdatedAtParser.parseUpdatedAt(anchorContextText(it.link)) }
                .maxOrNull(),
            operationalNote = parseOperationalNote(section),
        )
    }

    private fun parseOperationalNote(section: Element): String? {
        section.select("p, div, em, small, span").forEach { element ->
            val note = AnpListingOperationalNoteParser.parseOperationalNote(element.text())
            if (note != null) {
                return note
            }
        }
        return AnpListingOperationalNoteParser.parseOperationalNote(section.text())
    }

    private fun anchorContextText(anchor: Element): String {
        val listItem = anchor.parent()?.takeIf { it.tagName() == "li" }
        return listItem?.text() ?: anchor.text()
    }
}
