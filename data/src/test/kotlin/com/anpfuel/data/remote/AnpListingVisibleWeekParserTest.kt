package com.anpfuel.data.remote

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import org.junit.jupiter.api.condition.EnabledIfEnvironmentVariable
import java.io.File

class AnpListingVisibleWeekParserTest {

    private val folder = "https://www.gov.br/anp/pt-br/assuntos/precos-e-defesa-da-concorrencia/precos/arquivos-lpc/2026"
    private val summary = """<a href="$folder/resumo_semanal_lpc_2026_10_25-2026_10_31.xlsx">Summary</a>"""
    private val stations = """<a href="$folder/revendas_lpc_2026_10_25-2026_10_31.xlsx">Stations</a>"""

    private fun only(html: String) = AnpListingWeekCatalogParser.parse(html, AnpEndpoints.LISTING_PAGE_URL).single()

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
        val twoWeeks = split + summary + next + stations
        // B-BR-APP-SURVEY-04: the first week has one file. The other one belongs to the next heading, where it is a stranger.
        assertEquals(WeekCatalogComparison(2, 0, 1), AnpListingWeekCatalogComparator.compare(twoWeeks))
        assertNull(only(twoWeeks).stationUrl)
    }

    @Test
    fun anotherWeeksWorkbookCannotCompleteAFragmentedHeading() {
        val heading = "<p><b>2</b><b>5/10/2026 a 31/10/2026</b></p>"
        val linked = """<h3><a href="/notice">01</a>/11/2026 a 07/11/2026</h3>"""
        val wrong = stations.replace("2026_10_25-2026_10_31", "2026_11_01-2026_11_07")
            .replace("Stations", "Preços por posto revendedor")
        val incomplete = heading + summary + linked + wrong
        for (html in listOf(incomplete, heading + summary + wrong)) {
            assertEquals(WeekCatalogComparison(1, 0, 1), AnpListingWeekCatalogComparator.compare(html))
            assertNull(only(html).stationUrl)
        }
        assertEquals("$folder/revendas_lpc_2026_10_25-2026_10_31.xlsx", only(heading + summary + wrong + stations).stationUrl)
    }

    /** B-BR-ANP-DATE-01: a typing mistake in the name does not take the file away from its week. */
    @Test
    fun aNameWithTheWrongDatesOnlyFillsAMissingFileOfAWeekThatItTouches() {
        val heading = "<h3>20/12/2026 a 26/12/2026</h3>"
        fun file(kind: String, dates: String) = """<a href="$folder/${kind}_$dates.xlsx">Planilha</a>"""
        val mistyped = file("resumo_semanal_lpc", "2026_12_20-2026_12_25") + file("revendas_lpc", "2026_12_20-2026_12_25")

        assertEquals(WeekCatalogComparison(1, 1, 1), AnpListingWeekCatalogComparator.compare(heading + mistyped))
        assertEquals("$folder/resumo_semanal_lpc_2026_12_20-2026_12_25.xlsx", only(heading + mistyped).summaryUrl)

        val right = file("revendas_lpc", "2026_12_20-2026_12_26")
        assertEquals("$folder/revendas_lpc_2026_12_20-2026_12_26.xlsx", only(heading + mistyped + right).stationUrl)

        // Seven days from Saturday to Friday name this same week, so the first link stays.
        val shifted = file("revendas_lpc", "2026_12_19-2026_12_25")
        assertEquals("$folder/revendas_lpc_2026_12_19-2026_12_25.xlsx", only(heading + shifted + right).stationUrl)

        val past = file("resumo_semanal_lpc", "2026_12_13-2026_12_19") + file("revendas_lpc", "2026_12_13-2026_12_19")
        assertEquals(WeekCatalogComparison(1, 0, 0), AnpListingWeekCatalogComparator.compare(heading + past))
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
        assertEquals(WeekCatalogComparison(1, 0, 1), AnpListingWeekCatalogComparator.compare(heading + summary + next + legacy))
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
        assertTrue(comparison.completeVisibleWeekBlockCount <= comparison.catalogEntryCount)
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
