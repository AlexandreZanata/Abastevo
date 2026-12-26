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
    fun anotherWeeksWorkbookCannotCompleteAFragmentedHeading() {
        val heading = "<p><b>2</b><b>5/10/2026 a 31/10/2026</b></p>"
        val linked = """<h3><a href="/notice">01</a>/11/2026 a 07/11/2026</h3>"""
        val wrong = stations.replace("2026_10_25-2026_10_31", "2026_11_01-2026_11_07")
            .replace("Stations", "Preços por posto revendedor")
        val incomplete = heading + summary + linked + wrong
        assertEquals(WeekCatalogComparison(1, 0, 0), AnpListingWeekCatalogComparator.compare(incomplete))
        assertEquals(WeekCatalogComparison(1, 0, 0), AnpListingWeekCatalogComparator.compare(heading + summary + wrong))
        val entry = AnpListingWeekCatalogParser.parse(
            heading + summary + wrong + stations,
            AnpEndpoints.LISTING_PAGE_URL,
        ).single()
        assertTrue(entry.stationUrl.endsWith("revendas_lpc_2026_10_25-2026_10_31.xlsx"))
    }

    @Test
    fun formattingInsideHiddenOrLinkedHeadingsIsNotJoined() {
        val parts = "<strong>2</strong><strong>5/10/2026 a 31/10/2026</strong>"
        val headings = listOf(
            "<p hidden>$parts</p>",
            "<div hidden><p>$parts</p></div>",
            """<a href="/notice"><p>$parts</p></a>""",
        )
        for (heading in headings) {
            assertEquals(WeekCatalogComparison(0, 0, 0), AnpListingWeekCatalogComparator.compare(heading + summary + stations))
        }
    }

    @Test
    fun irregularWorkbookNamesStillUseTheLinkLabel() {
        val heading = "<h3><span>2</span><em>5/10/2026 a 31/10/2026</em></h3>"
        val legacy = stations.replace("revendas_lpc_2026_10_25-2026_10_31", "irregular")
            .replace("Stations", "Preços por posto revendedor")
        assertEquals(WeekCatalogComparison(1, 1, 1), AnpListingWeekCatalogComparator.compare(heading + summary + legacy))
        val next = """<h3><a href="/notice">01</a>/11/2026 a 07/11/2026</h3>"""
        assertEquals(WeekCatalogComparison(1, 0, 0), AnpListingWeekCatalogComparator.compare(heading + summary + next + legacy))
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
