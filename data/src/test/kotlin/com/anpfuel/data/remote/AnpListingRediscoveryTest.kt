package com.anpfuel.data.remote

import com.anpfuel.domain.valueobject.PriceTableType
import kotlinx.coroutines.runBlocking
import okhttp3.OkHttpClient
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class AnpListingRediscoveryTest {

    private val scraper = AnpListingScraper(OkHttpClient())
    private val directory = AnpEndpoints.DOWNLOAD_BASE_PATH + "2025/"
    private val heading = "<p>19/10/2025 a 25/10/2025</p>"
    private val next = "<p>26/10/2025 a 01/11/2025</p>"
    private val summary = """<a href="${directory}resumo_semanal_lpc.xlsx">Preços médios semanais</a>"""
    private val station = """<a href="${directory}revendas_lpc.xlsx">Preços por posto revendedor</a>"""
    private val section = heading + summary + station
    private val numbered = next + (summary + station).replace(".xlsx", "-1.xlsx")

    @Test
    fun selectedWeekAndLaterStationRequestShareTheSameListingAndWorkbookUrls() = runBlocking {
        MockWebServer().use { server ->
            server.enqueue(MockResponse().setBody(section + numbered))
            server.enqueue(MockResponse().setResponseCode(500))
            val listing = server.url("/listing").toString()
            val source = AnpListingScraper(OkHttpClient(), setOf("localhost"))
            val catalog = source.discoverSurveyWeekCatalog(listing)
            val files = source.discoverPriceTables(listing)
            assertEquals(2, catalog.size)
            assertEquals(4, files.size)
            assertEquals(catalog.map { it.surveyWeek }, files.map { it.surveyWeek }.distinct())
            for (entry in catalog) {
                val pair = files.filter { it.surveyWeek == entry.surveyWeek }
                assertEquals(entry.summaryUrl, pair.single { it.tableType == PriceTableType.WEEKLY_SUMMARY }.sourceUrl)
                assertEquals(entry.stationUrl, pair.single { it.tableType == PriceTableType.STATION_DETAIL }.sourceUrl)
            }
            assertEquals(files, source.discoverPriceTables(listing))
            assertEquals(1, server.requestCount)
        }
    }

    @Test
    fun duplicateSectionsKeepStableIdsAndDatedFilesOutsideTheCatalogSurvive() {
        val legacy = station.replace("lpc.xlsx", "lpc_2025-10-12_2025-10-18.xlsx")
        val original = scraper.parsePriceTablesFromHtml(legacy + section)
        assertEquals(3, original.size)
        assertEquals(3, original.map { it.id }.distinct().size)
        assertEquals(original, scraper.parsePriceTablesFromHtml(legacy + section + section))
        assertEquals("2025-10-12", original.last().surveyWeek.startDate.toString())
    }

    @Test
    fun aDatedFileWinsAndAConflictingWeekCannotSupplyTheMissingRole() {
        val dated = station.replace("lpc.xlsx", "lpc_2025-10-19_2025-10-25.xlsx")
        val pair = scraper.parsePriceTablesFromHtml(section + dated)
        assertEquals(2, pair.size)
        assertTrue(pair.single { it.tableType == PriceTableType.STATION_DETAIL }.sourceUrl.endsWith("2025-10-25.xlsx"))
        val otherWeek = scraper.parsePriceTablesFromHtml(next + summary + dated)
        assertEquals("2025-10-19", otherWeek.single().surveyWeek.startDate.toString())
    }

    @Test
    fun invalidDatedWorkbooksDoNotBecomeUndatedThroughTheirLabel() {
        for (range in listOf("2025-01-01_2025-01-31", "31022025-a-01032025")) {
            val html = heading + summary.replace("lpc.xlsx", "lpc_$range.xlsx") + station
            assertEquals(WeekCatalogComparison(1, 0, 0), AnpListingWeekCatalogComparator.compare(html))
            assertTrue(scraper.parsePriceTablesFromHtml(html).isEmpty())
        }
    }

    @Test
    fun incompleteForeignAndConflictingLinksCannotCreateAnUndatedPair() {
        for (invalid in listOf(
            heading + summary + next + station,
            section.replace(directory, "https://example.org/arquivos-lpc/2025/"),
            section.replace("revendas_lpc", "resumo_semanal_lpc"),
            section + next + summary + station,
        )) {
            assertTrue(scraper.parsePriceTablesFromHtml(invalid).isEmpty())
        }
    }
}
