package com.anpfuel.data.remote

import com.anpfuel.domain.valueobject.PriceTableType
import com.anpfuel.domain.valueobject.SurveyWeek
import java.time.DayOfWeek
import okhttp3.OkHttpClient
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNotNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/**
 * Gate 12.2.4 — full gov.br listing HTML snapshot (Jun/2026).
 */
class AnpListingFullFixtureTest {

    private val scraper = AnpListingScraper(OkHttpClient())

    @Test
    fun fullListingFixtureYieldsAtLeastThirtyCompleteWeekBlocks() {
        val html = AnpFixtureFiles.readFullListingHtml()

        val catalog = scraper.parseSurveyWeekCatalogFromHtml(html)

        assertTrue(
            catalog.size >= 30,
            "Expected at least 30 complete week blocks, got ${catalog.size}",
        )
    }

    @Test
    fun latestWeekInFullFixtureHasSummaryAndStationUrls() {
        val html = AnpFixtureFiles.readFullListingHtml()

        val catalog = scraper.parseSurveyWeekCatalogFromHtml(html)
        val latest = catalog.first()

        assertTrue(latest.summaryUrl.orEmpty().contains("resumo_semanal_lpc"))
        assertTrue(latest.stationUrl.orEmpty().contains("revendas_lpc"))
    }

    @Test
    fun fullListingFixturePreservesOperationalNotesWhenPresent() {
        val html = AnpFixtureFiles.readFullListingHtml()

        val catalog = scraper.parseSurveyWeekCatalogFromHtml(html)
        val withNote = catalog.filter { it.operationalNote != null }

        assertTrue(withNote.isNotEmpty(), "Expected at least one operational note in full fixture")
    }

    @Test
    fun fullListingPriceTableDiscoveryCoversBothFileTypes() {
        val html = AnpFixtureFiles.readFullListingHtml()

        val priceTables = scraper.parsePriceTablesFromHtml(html)

        assertTrue(priceTables.count { it.tableType == PriceTableType.WEEKLY_SUMMARY } >= 30)
        assertTrue(priceTables.count { it.tableType == PriceTableType.STATION_DETAIL } >= 30)
    }

    /** B-BR-ANP-DATE-01: ANP typed two headings of November 2025, and the names of one of them, from Monday to Sunday. */
    @Test
    fun everyFullWeekOfTheFixtureRunsFromSundayToSaturday() {
        val html = AnpFixtureFiles.readFullListingHtml()

        val catalog = scraper.parseSurveyWeekCatalogFromHtml(html)

        assertEquals(emptyList<SurveyWeek>(), catalog.map { it.surveyWeek }.filter { it.inclusiveDayCount == 7L && it.startDate.dayOfWeek != DayOfWeek.SUNDAY })
        val files = catalog.associate { it.surveyWeek to listOf(it.summaryUrl, it.stationUrl).map { url -> url?.substringAfterLast('/') } }
        assertEquals(
            listOf("resumo_semanal_lpc-17112025-a-23112025.xlsx", "revendas_lpc-17112025-a-23112025.xlsx"),
            files[SurveyWeek.fromIsoDates("2025-11-16", "2025-11-22")],
        )
        assertEquals(
            listOf("resumo_semanal_lpc-4.xlsx", "revendas_lpc-4.xlsx"),
            files[SurveyWeek.fromIsoDates("2025-11-23", "2025-11-29")],
        )
        assertEquals(catalog.size, catalog.distinctBy { it.surveyWeek }.size)
        assertEquals(catalog.size, AnpListingVisibleWeekParser.countCompleteVisibleWeekBlocks(html))
    }

    @Test
    fun fullListingCatalogOrdersNewestWeekFirst() {
        val html = AnpFixtureFiles.readFullListingHtml()

        val catalog = scraper.parseSurveyWeekCatalogFromHtml(html)

        assertTrue(catalog.size >= 2)
        assertTrue(catalog.first().surveyWeek.endDate >= catalog.last().surveyWeek.endDate)
        assertNotNull(catalog.first().publishedAt)
    }
}
