package com.anpfuel.domain.rule

import com.anpfuel.domain.valueobject.FuelProduct
import java.time.LocalDate
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

class PersonalDiscountTest {
    private val today = LocalDate.of(2026, 12, 26)
    private val fuel = FuelProduct.ETHANOL
    private val pay = DiscountPayment.PIX
    private val station = PumpPrice("a", " My brand ", 605, today)
    private val flat = PersonalDiscount("a", false, fuel, pay, today, 50, false)
    private val percent = PersonalDiscount("my BRAND", true, fuel, pay, today.plusDays(1), 1000, true)

    private fun compare(
        offers: List<PersonalDiscount>,
        rows: List<PumpPrice> = listOf(station),
        extra: Map<String, String> = mapOf("a" to "0"),
    ) = DiscountComparison.rank(rows, offers, fuel, pay, today, "6", "10", "10", extra)

    @Test fun finalUnitPriceRoundsHalfUpAndBestEligibleOfferWinsAlone() {
        assertEquals(545L, compare(listOf(percent, flat)).single().personal)
        assertEquals(545L, compare(listOf(flat, percent)).single().personal)
        assertEquals(555L, compare(listOf(flat)).single().personal)
        assertEquals(605L, station.cents)
        assertEquals(550L, compare(listOf(percent)).single().net)
    }

    @Test fun invalidExpiredWrongTargetFuelOrPaymentNeverChangeAQuote() {
        val ignored = listOf(
            flat.copy(amount = 700), flat.copy(amount = 605), flat.copy(amount = 0),
            flat.copy(expiry = today.minusDays(1)), flat.copy(payment = DiscountPayment.CASH),
            flat.copy(fuel = FuelProduct.DIESEL_S500), flat.copy(target = "b"),
            percent.copy(target = "other"), percent.copy(amount = 10000),
        )
        val result = compare(ignored).single()
        assertNull(result.personal)
        assertEquals(-50L, result.net)
        assertNull(compare(listOf(percent), listOf(station.copy(brand = null))).single().personal)
    }

    @Test fun detourCanReverseAnAdvantageAndUnknownDistancesAreNeverFree() {
        val rows = listOf(station, station.copy(id = "b", cents = 599), station.copy(id = "c", cents = 400))
        val result = compare(listOf(flat), rows, mapOf("a" to "10", "b" to "0"))
        assertEquals(listOf("b", "a", "c"), result.map { it.quote.id })
        assertEquals(-105L, result[1].net)
        assertNull(result.last().net)
        assertNull(compare(listOf(flat), listOf(station.copy(date = null))).single().net)
        assertNull(compare(listOf(flat), extra = mapOf("a" to "-1")).single().net)
    }

    @Test fun tiesPreferTheNewerSurveyAndThenTheStationId() {
        val rows = listOf(station.copy(id = "c"), station.copy(date = today.minusDays(1)), station.copy(id = "b"))
        val result = compare(emptyList(), rows, rows.associate { it.id to "0" })
        assertEquals(listOf("b", "c", "a"), result.map { it.quote.id })
    }

    @Test fun stationsWithoutADetourFollowTheDriversOwnPrice() {
        val rows = listOf(
            station, // 605, or 555 with the discount
            station.copy(id = "b", cents = 560),
            station.copy(id = "c", cents = 555, date = today.minusDays(7)),
            station.copy(id = "undated", cents = 300, date = null),
            station.copy(id = "future", cents = 310, date = today.plusDays(1)),
        )
        val none = emptyMap<String, String>()
        assertEquals(listOf("c", "b", "a", "undated", "future"), compare(emptyList(), rows, none).map { it.quote.id })
        assertEquals(listOf("a", "c", "b", "undated", "future"), compare(listOf(flat), rows, none).map { it.quote.id })
        // A known result after the detour still leads, even with the most expensive pump.
        val dear = station.copy(id = "z", cents = 900)
        val ranked = compare(listOf(flat), rows + dear, mapOf("z" to "0"))
        assertEquals(listOf("z", "a", "c", "b", "undated", "future"), ranked.map { it.quote.id })
    }

    @Test fun percentUsesBasisPointsAndFlatDiscountUsesWholeCentavos() {
        assertEquals(1250L, PersonalDiscount.parseAmount("12,50", true))
        assertEquals(1250L, PersonalDiscount.parseAmount("12.50", true))
        assertEquals(12L, PersonalDiscount.parseAmount("12", false))
        assertNull(PersonalDiscount.parseAmount("12.5", false))
        assertNull(PersonalDiscount.parseAmount("0", true))
        assertNull(PersonalDiscount.parseAmount("100", true))
        assertFalse(DiscountComparison.eligible(FuelProduct.LPG_P13))
        assertFalse(DiscountComparison.eligible(FuelProduct.CNG))
        assertNull(compare(emptyList(), listOf(station.copy(date = today.plusDays(1)))).single().net)
    }

    @Test fun unbrandedStationsCannotShareOffersButKeepIndividualDiscounts() {
        for (label in listOf("BRANCA", "bRaNcA", " BANDEIRA BRANCA ", "bandeira   branca")) {
            val row = station.copy(brand = label)
            val shared = percent.copy(target = label)
            assertFalse(shared.matches(row))
            assertNull(compare(listOf(shared), listOf(row)).single().personal)
            assertEquals(555L, compare(listOf(shared, flat), listOf(row)).single().personal)
            assertNull(compare(listOf(shared, flat), listOf(row.copy(id = "b"))).single().personal)
        }
        assertTrue(percent.copy(target = "Rede Branca").matches(station.copy(brand = "REDE BRANCA")))
    }
}
