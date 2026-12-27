package com.anpfuel.data.remote

import com.anpfuel.domain.valueobject.PriceTableType
import kotlinx.coroutines.runBlocking
import okhttp3.OkHttpClient
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/** B-BR-ANP-REDISCOVERY-01. */
class AnpListingRediscoveryTest {

    private val scraper = AnpListingScraper(OkHttpClient())
    private val directory = AnpEndpoints.DOWNLOAD_BASE_PATH + "2025/"
    private val heading = "<p>19/10/2025 a 25/10/2025</p>"
    private val next = "<p>26/10/2025 a 01/11/2025</p>"
    private val summary = """<a href="${directory}resumo_semanal_lpc.xlsx">Preços médios semanais</a>"""
    private val station = """<a href="${directory}revendas_lpc.xlsx">Preços por posto revendedor</a>"""
    private val section = heading + summary + station
    private val numbered = next + (summary + station).replace(".xlsx", "-1.xlsx")

    /** Week start, file and name of each discovered workbook. */
    private fun files(html: String) = scraper.parsePriceTablesFromHtml(html)
        .map { Triple(it.surveyWeek.startDate.toString(), it.tableType, it.sourceUrl.substringAfterLast('/')) }

    @Test
    fun aChosenWeekAndALaterStationRequestFindTheSameWorkbooks() = runBlocking {
        MockWebServer().use { server ->
            server.enqueue(MockResponse().setBody(section + numbered))
            server.enqueue(MockResponse().setResponseCode(500))
            val listing = server.url("/listing").toString()
            val source = AnpListingScraper(OkHttpClient(), setOf("localhost"))
            val catalog = source.discoverSurveyWeekCatalog(listing)
            val found = source.discoverPriceTables(listing)
            assertEquals(2, catalog.size)
            assertEquals(4, found.size)
            for (entry in catalog) {
                val pair = found.filter { it.surveyWeek == entry.surveyWeek }
                assertEquals(entry.summaryUrl, pair.single { it.tableType == PriceTableType.WEEKLY_SUMMARY }.sourceUrl)
                assertEquals(entry.stationUrl, pair.single { it.tableType == PriceTableType.STATION_DETAIL }.sourceUrl)
            }
            assertEquals(1, server.requestCount)
        }
    }

    @Test
    fun aRepeatedHeadingIsOneWeek() {
        val once = scraper.parseSurveyWeekCatalogFromHtml(section)
        assertEquals(once, scraper.parseSurveyWeekCatalogFromHtml(section + section))
        assertEquals(once, scraper.parseSurveyWeekCatalogFromHtml(heading + summary + heading + station))
        assertEquals(files(section), files(section + section))
        // Seven days typed from Monday are the same survey week as the heading that is right.
        assertEquals(once, scraper.parseSurveyWeekCatalogFromHtml(section + "<p>20/10/2025 a 26/10/2025</p>" + summary))
    }

    @Test
    fun aDatedFileOutsideTheCatalogKeepsItsOwnWeek() {
        val legacy = station.replace("lpc.xlsx", "lpc_2025-10-12_2025-10-18.xlsx")
        assertEquals(
            files(section) + Triple("2025-10-12", PriceTableType.STATION_DETAIL, "revendas_lpc_2025-10-12_2025-10-18.xlsx"),
            files(legacy + section),
        )
    }

    @Test
    fun aFileDatedInAnotherWeekDoesNotFillTheMissingOne() {
        val dated = station.replace("lpc.xlsx", "lpc_2025-10-19_2025-10-25.xlsx")
        assertEquals(
            listOf(
                Triple("2025-10-26", PriceTableType.WEEKLY_SUMMARY, "resumo_semanal_lpc.xlsx"),
                Triple("2025-10-19", PriceTableType.STATION_DETAIL, "revendas_lpc_2025-10-19_2025-10-25.xlsx"),
            ),
            files(next + summary + dated),
        )
    }

    @Test
    fun aNameWithImpossibleDatesIsReadUnderItsHeading() {
        // B-BR-APP-SURVEY-06: the heading says the week, whatever the name. The rows of the file decide the rest.
        for (range in listOf("2025-01-01_2025-01-31", "31022025-a-01032025")) {
            val names = files(heading + summary.replace("lpc.xlsx", "lpc_$range.xlsx") + station)
            assertEquals(listOf("2025-10-19", "2025-10-19"), names.map { it.first })
            assertTrue(files(summary.replace("lpc.xlsx", "lpc_$range.xlsx")).isEmpty())
        }
    }

    @Test
    fun oneFileNeverFillsBothPlacesAndAForeignLinkFillsNone() {
        assertEquals(
            listOf(PriceTableType.WEEKLY_SUMMARY),
            files(section.replace("revendas_lpc", "resumo_semanal_lpc")).map { it.second },
        )
        assertTrue(files(section.replace(directory, "https://example.org/arquivos-lpc/2025/")).isEmpty())
    }
}
