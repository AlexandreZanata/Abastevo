package com.anpfuel.data.remote

import com.anpfuel.domain.valueobject.SurveyWeek
import okhttp3.OkHttpClient
import org.json.JSONObject
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.DynamicTest
import org.junit.jupiter.api.DynamicTest.dynamicTest
import org.junit.jupiter.api.TestFactory
import java.io.File

/** The pages of `listing-v1.json`, which both apps read with the same result (B-BR-APP-SURVEY-04 and 06). */
class AnpListingPagesTest {

    private val contract = File("../contracts/testdata/anp-source")
    private val source = JSONObject(File(contract, "source-v1.json").readText())
    private val pages = JSONObject(File(contract, "listing-v1.json").readText()).getJSONArray("pages")

    @TestFactory
    fun everyPageGivesItsWeeks(): List<DynamicTest> = (0 until pages.length()).map { pages.getJSONObject(it) }.map { page ->
        dynamicTest(page.getString("id")) {
            val address = source.getString("listing_url").let {
                if (page.optBoolean("second_root")) it.replace(source.getString("price_root"), source.getString("second_root")) else it
            }
            val found = AnpListingScraper(OkHttpClient()).parseSurveyWeekCatalogFromHtml(page.getString("html"), address)
                .map { Triple(it.surveyWeek, it.summaryUrl, it.stationUrl) }

            val weeks = page.getJSONArray("weeks")
            val expected = (0 until weeks.length()).map { weeks.getJSONObject(it) }.map { week ->
                Triple(
                    SurveyWeek.fromIsoDates(week.getString("start"), week.getString("end")),
                    address(week, "summary"),
                    address(week, "stations"),
                )
            }
            assertEquals(expected, found)
        }
    }

    private fun address(week: JSONObject, file: String): String? =
        if (week.isNull(file)) null else "https://www.gov.br" + week.getString(file)
}
