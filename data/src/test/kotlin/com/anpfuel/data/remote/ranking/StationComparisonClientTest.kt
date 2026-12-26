package com.anpfuel.data.remote.ranking

import com.anpfuel.domain.comparison.ComparisonState
import com.anpfuel.domain.valueobject.FuelProduct
import java.time.LocalDate
import okhttp3.OkHttpClient
import okhttp3.mockwebserver.MockResponse
import okhttp3.mockwebserver.MockWebServer
import org.json.JSONObject
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

class StationComparisonClientTest {
    private val station = "11111111-1111-4111-8111-111111111111"
    private val fuel = FuelProduct.ETHANOL

    @Test fun publicReadBindsStationAndFuelAndRefusesOtherPrices() {
        MockWebServer().use { server ->
            val http = ComparisonHistory(OkHttpClient(), server.url("/").toString())
            server.enqueue(MockResponse().setBody("""{"items":[]}"""))
            assertTrue(http.weeks(station, fuel).isEmpty())
            val url = server.takeRequest().requestUrl!!
            assertEquals("/v1/stations/$station/official-prices", url.encodedPath)
            assertEquals("ETHANOL", url.queryParameter("fuel_product"))
            val row = """{"fuel_product":"ETHANOL","unit":"L","amount_milli_brl":5550,"currency":"BRL","source":{"kind":"ANP"},"survey_week":{"start":"2026-12-13","end":"2026-12-19"},"collected_on":"2026-12-14"}"""
            server.enqueue(MockResponse().setBody("""{"items":[$row]}"""))
            assertEquals(listOf(LocalDate.parse("2026-12-13")), http.weeks(station, fuel))
            server.enqueue(MockResponse().setBody("""{"items":[$row]}"""))
            assertThrows(IllegalArgumentException::class.java) { http.weeks(station, FuelProduct.CNG) }
        }
    }

    @Test fun signedResponseMustNameRightStationAndFuel() {
        val doc = JSONObject("""{"source":"ANP","currency":"BRL","stations":[{"station_id":"$station","fuels":[]}]}""")
        assertThrows(IllegalArgumentException::class.java) { decodeComparison(doc, "another", fuel) }
        assertEquals(ComparisonState.Unsurveyed, decodeComparison(doc, station, fuel))
    }

    @Test fun comparisonPreservesMissingPeriodsAndIndependentTrends() {
        val doc = JSONObject(java.io.File("../contracts/testdata/parity/station-comparison-v1.json").readText())
        val report = (decodeComparison(doc, station, fuel) as ComparisonState.Available).report
        assertEquals(5550L, report.station)
        assertEquals(listOf(-41L, 53L, null), report.periods.map { it.deviation })
        assertEquals(listOf(-100L, null, 400L), report.periods.map { it.change })
        val row = doc.getJSONArray("stations").getJSONObject(0).getJSONArray("fuels").getJSONObject(0)
        row.getJSONArray("windows").getJSONObject(0).put("observed_weeks", 1)
        assertThrows(IllegalArgumentException::class.java) { decodeComparison(doc, station, fuel) }
    }
}
