package com.anpfuel.data.remote

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.condition.EnabledIfEnvironmentVariable
import java.io.File

class AnpListingVisibleWeekParserTest {

    private val summary = """<a href="https://example.org/arquivos-lpc/2026/resumo_semanal_lpc_2026_10_25-2026_10_31.xlsx">Summary</a>"""
    private val stations = """<a href="https://example.org/arquivos-lpc/2026/revendas_lpc_2026_10_25-2026_10_31.xlsx">Stations</a>"""

    @Test
    fun readsAWeekWhoseFirstDayIsSplitAcrossBoldElements() {
        val html = "<p><strong>2</strong><strong>5/10/2026 a 31/10/2026</strong></p>$summary$stations"
        val entry = AnpListingWeekCatalogParser.parse(html, AnpEndpoints.LISTING_PAGE_URL).single()
        assertEquals("2026-10-25", entry.surveyWeek.startDate.toString())
        assertEquals("2026-10-31", entry.surveyWeek.endDate.toString())
        assertEquals(setOf(entry.surveyWeek), AnpListingVisibleWeekParser.discoverVisibleWeeks(html))
        assertEquals(WeekCatalogComparison(1, 1, 1), AnpListingWeekCatalogComparator.compare(html))
    }

    @Test
    fun formattingNeverMergesBlocksOrCompletesAMissingFile() {
        val separate = "<p>2</p><p>5/10/2026 a 31/10/2026</p>"
        assertTrue(AnpListingWeekCatalogParser.parse(separate + summary + stations, AnpEndpoints.LISTING_PAGE_URL).isEmpty())
        val split = "<h3><span>2</span><em>5/10/2026 a 31/10/2026</em></h3>"
        val next = "<p>01/11/2026 a 07/11/2026</p>"
        assertEquals(WeekCatalogComparison(2, 0, 0), AnpListingWeekCatalogComparator.compare(split + summary + next + stations))
    }


    @Test
    fun countsWeekHeadersInMinimalFixture() {
        val html = AnpFixtureFiles.readListingHtml()

        assertEquals(2, AnpListingVisibleWeekParser.countVisibleWeekHeaders(html))
        assertEquals(2, AnpListingVisibleWeekParser.countCompleteVisibleWeekBlocks(html))
    }

    @Test
    fun fullFixtureCatalogCountMatchesCompleteVisibleWeekBlocks() {
        val html = AnpFixtureFiles.readFullListingHtml()
        val comparison = AnpListingWeekCatalogComparator.compare(html)

        assertTrue(comparison.catalogEntryCount >= 30)
        assertTrue(comparison.visibleWeekHeaderCount >= comparison.catalogEntryCount)
        assertEquals(comparison.catalogEntryCount, comparison.completeVisibleWeekBlockCount)
    }
}

@EnabledIfEnvironmentVariable(named = "ANP_LIVE_POC", matches = "true")
class AnpListingLiveCatalogValidationTest {

    @Test
    fun liveListingCatalogMatchesCompleteVisibleWeekBlocks() {
        val htmlPath = System.getenv("ANP_LIVE_HTML_PATH")
            ?: error("ANP_LIVE_HTML_PATH must point to a live listing HTML snapshot")
        val html = File(htmlPath).readText()
        val comparison = AnpListingWeekCatalogComparator.compare(html)

        comparison.requireValidDiscovery()

        System.getenv("ANP_LIVE_POC_OUTPUT")?.let { outputPath ->
            File(outputPath).writeText(formatWeekCatalogPocMarkdown(comparison))
        }
    }
}
