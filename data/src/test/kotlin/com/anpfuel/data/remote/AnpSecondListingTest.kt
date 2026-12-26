package com.anpfuel.data.remote

import com.anpfuel.domain.valueobject.SurveyWeek
import kotlinx.coroutines.runBlocking
import okhttp3.OkHttpClient
import okhttp3.mockwebserver.Dispatcher
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import okhttp3.mockwebserver.RecordedRequest
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Test

/** B-BR-APP-SURVEY-06: the second address of the survey, asked only while the page of the first one is gone. */
class AnpSecondListingTest {

    private val asked = mutableListOf<String>()
    private val pages = mutableMapOf<String, MockResponse>()
    private val server = MockWebServer().apply {
        dispatcher = object : Dispatcher() {
            override fun dispatch(request: RecordedRequest): MockResponse {
                synchronized(asked) { asked += request.path.orEmpty() }
                return pages[request.path] ?: MockResponse().setResponseCode(404)
            }
        }
        start()
    }
    private val scraper = AnpListingScraper(OkHttpClient(), extraAllowedHosts = setOf("localhost"))
    private val week = SurveyWeek.fromIsoDates("2026-06-07", "2026-06-13")

    @AfterEach
    fun stop() = server.shutdown()

    private fun weeks() = runBlocking {
        scraper.discoverSurveyWeekCatalog(server.url(FIRST).toString(), server.url(SECOND).toString()).map { it.surveyWeek }
    }

    @Test
    fun aPageThatIsGoneLeadsToTheSecondAddress() {
        for (status in listOf(404, 410)) {
            asked.clear()
            scraper.clearListingCache()
            pages[FIRST] = MockResponse().setResponseCode(status)
            pages[SECOND] = MockResponse().setBody(AnpFixtureFiles.readListingHtml())

            assertEquals(week, weeks().first(), "$status")
            assertEquals(listOf(FIRST, SECOND), asked)
        }
    }

    @Test
    fun theSecondPageIsKeptLikeTheFirstOne() {
        pages[SECOND] = MockResponse().setBody(AnpFixtureFiles.readListingHtml())
        weeks()
        val tables = runBlocking { scraper.discoverPriceTables(server.url(FIRST).toString(), server.url(SECOND).toString()) }

        assertEquals(week, tables.first().surveyWeek)
        assertEquals(listOf(FIRST, SECOND), asked)
    }

    @Test
    fun anyOtherAnswerOfTheFirstPageStaysThere() {
        pages[SECOND] = MockResponse().setBody(AnpFixtureFiles.readListingHtml())

        pages[FIRST] = MockResponse().setResponseCode(503)
        assertThrows(IllegalStateException::class.java) { weeks() }
        pages[FIRST] = MockResponse().setBody("<h1>Página em manutenção</h1>")
        assertEquals(emptyList<SurveyWeek>(), weeks())

        assertEquals(listOf(FIRST, FIRST), asked)
    }

    @Test
    fun aSecondPageWithoutWeeksTellsTheFailureOfTheFirstOne() {
        pages[SECOND] = MockResponse().setBody("<h1>Página em manutenção</h1>")
        val withoutWeeks = assertThrows(IllegalStateException::class.java) { weeks() }
        pages[SECOND] = MockResponse().setResponseCode(503)
        val withoutAnswer = assertThrows(IllegalStateException::class.java) { weeks() }

        assertEquals(listOf("ANP listing request failed with HTTP 404").repeated(2), listOf(withoutWeeks.message, withoutAnswer.message))
    }

    private fun List<String>.repeated(times: Int) = List(times) { this }.flatten()

    private companion object {
        const val FIRST = "/precos/listing"
        const val SECOND = "/arquivos-precos/listing"
    }
}
