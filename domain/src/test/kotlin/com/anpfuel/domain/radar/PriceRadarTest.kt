package com.anpfuel.domain.radar

import com.anpfuel.domain.community.FeedCity
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.FuelProduct
import java.time.Instant
import java.time.LocalDate
import java.time.temporal.ChronoUnit
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/** B-BR-NOTIF-11. The picks and the limit are proven by the shared cases of price-radar-v1.psv. */
class PriceRadarTest {
    private val cuiaba = FeedCity("5103403", BrazilianState.MATO_GROSSO, "Cuiabá")
    private val sinop = FeedCity("5107909", BrazilianState.MATO_GROSSO, "Sinop")
    private val now = Instant.parse("2026-12-24T12:00:00Z")

    private fun radar(fuel: FuelProduct, city: FeedCity = cuiaba, limit: Long = 5_990) = PriceRadar(city, fuel, limit)

    @Test
    fun `one radar per city and fuel, and saving the pair again replaces the limit in its place`() {
        val saved = listOf(radar(FuelProduct.ETHANOL), radar(FuelProduct.CNG), radar(FuelProduct.ETHANOL, sinop))
        val cheaper = radar(FuelProduct.ETHANOL, limit = 3_990)

        assertEquals(listOf(cheaper) + saved.drop(1), PriceRadarRule.saved(saved, cheaper))
        val renamed = cheaper.copy(city = cuiaba.copy(name = "CUIABA"))
        assertEquals(listOf(renamed) + saved.drop(1), PriceRadarRule.saved(saved, renamed))
    }

    @Test
    fun `an edited radar gives its place to the new pair and never leaves the pair twice`() {
        val ethanol = radar(FuelProduct.ETHANOL)
        val cng = radar(FuelProduct.CNG)
        val diesel = radar(FuelProduct.DIESEL_S10)

        assertEquals(listOf(diesel, cng), PriceRadarRule.saved(listOf(ethanol, cng), diesel, edited = ethanol))
        assertEquals(listOf(cng), PriceRadarRule.saved(listOf(ethanol, cng), cng, edited = ethanol))
    }

    @Test
    fun `a sixth radar has no room but an edit of the fifth does`() {
        val five = FuelProduct.entries.take(PriceRadarRule.MOST_SAVED).map { radar(it) }
        val sixth = radar(FuelProduct.LPG_P13, limit = 120_000)

        assertNull(PriceRadarRule.saved(five, sixth))
        assertEquals(five.dropLast(1) + sixth, PriceRadarRule.saved(five, sixth, edited = five.last()))
        assertEquals(five, PriceRadarRule.saved(five.take(4), five.last()))
    }

    @Test
    fun `a limit outside the accepted prices is not a radar`() {
        listOf(0L, -1L, PriceRadarRule.HIGHEST_LIMIT + 1).forEach { limit ->
            assertThrows(IllegalArgumentException::class.java) { radar(FuelProduct.CNG, limit = limit) }
        }
    }

    @Test
    fun `an announced report is remembered for thirty days`() {
        fun at(age: Long) = AnnouncedReport("a", FuelProduct.ETHANOL, 3_990, now.minus(age, ChronoUnit.SECONDS))
        val month = PriceRadarRule.REPEAT_DAYS * 24 * 60 * 60

        assertTrue(PriceRadarRule.stillAnnounced(at(month - 1), now))
        assertFalse(PriceRadarRule.stillAnnounced(at(month), now))
    }

    @Test
    fun `a notice keeps only named stations within the limit`() {
        fun fuel(vararg stations: SurveyedPrice) = RadarFuelPrices(FuelProduct.ETHANOL, 3_990, stations.toList())
        val station = SurveyedPrice("a", "Posto A", 3_990, LocalDate.parse("2026-12-15"))

        assertEquals(1, fuel(station).stations.size)
        listOf(
            { fuel() }, { fuel(station.copy(amountMilliBrl = 3_991)) }, { fuel(station.copy(amountMilliBrl = 0)) },
            { fuel(station.copy(stationName = " ")) }, { fuel(station.copy(stationId = "")) },
            { fuel(*Array(PriceRadarRule.DETAIL_STATIONS + 1) { station }) },
        ).forEach { malformed -> assertThrows(IllegalArgumentException::class.java) { malformed() } }
    }
}
