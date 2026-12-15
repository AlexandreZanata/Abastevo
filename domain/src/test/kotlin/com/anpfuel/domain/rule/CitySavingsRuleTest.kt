package com.anpfuel.domain.rule

import com.anpfuel.domain.model.AveragePrice
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.DomainId
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.PriceAmount
import com.anpfuel.domain.valueobject.SurveyWeek
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

/** B-BR-HOME-SAVINGS-01. */
class CitySavingsRuleTest {

    @Test
    fun `saving is the gap between the lowest and the average price over fifty litres`() {
        val saving = requireNotNull(
            CitySavingsRule.saving(listOf(price(FuelProduct.GASOLINE_REGULAR, average = "6.34", minimum = "5.49"))),
        )

        assertEquals(FuelProduct.GASOLINE_REGULAR, saving.fuelProduct)
        assertEquals(PriceAmount.of("5.49"), saving.lowest)
        assertEquals(PriceAmount.of("6.34"), saving.average)
        assertEquals(50, saving.litres)
        assertEquals(PriceAmount.of("42.50"), saving.amount)
    }

    @Test
    fun `regular gasoline leads and another liquid fuel stands in when it has no usable sample`() {
        val ethanol = price(FuelProduct.ETHANOL, average = "4.09", minimum = "3.49")
        val diesel = price(FuelProduct.DIESEL_S10, average = "6.10", minimum = "5.90")
        val gasoline = price(FuelProduct.GASOLINE_REGULAR, average = "6.34", minimum = "5.49")

        assertEquals(FuelProduct.GASOLINE_REGULAR, CitySavingsRule.saving(listOf(diesel, ethanol, gasoline))?.fuelProduct)
        assertEquals(FuelProduct.ETHANOL, CitySavingsRule.saving(listOf(diesel, ethanol))?.fuelProduct)
        assertEquals(
            FuelProduct.ETHANOL,
            CitySavingsRule.saving(
                listOf(price(FuelProduct.GASOLINE_REGULAR, "6.34", "5.49", stations = 4), ethanol),
            )?.fuelProduct,
        )
    }

    @Test
    fun `a thin, incomplete, flat or inconsistent sample promises nothing`() {
        val cases = listOf(
            price(FuelProduct.GASOLINE_REGULAR, "6.34", "5.49", stations = 4),
            price(FuelProduct.GASOLINE_REGULAR, "6.34", "5.49", stations = null),
            price(FuelProduct.GASOLINE_REGULAR, "6.34", null),
            price(FuelProduct.GASOLINE_REGULAR, null, "5.49"),
            price(FuelProduct.GASOLINE_REGULAR, "6.34", "6.34"),
            price(FuelProduct.GASOLINE_REGULAR, "6.34", "6.50"),
            price(FuelProduct.GASOLINE_REGULAR, "6.34", "0.00"),
            // Gas products are sold by volume or cylinder, not by a tank of litres.
            price(FuelProduct.CNG, "5.00", "4.00"),
            price(FuelProduct.LPG_P13, "110.00", "95.00"),
        )

        cases.forEach { assertNull(CitySavingsRule.saving(listOf(it))) }
        assertNull(CitySavingsRule.saving(emptyList()))
    }

    @Test
    fun `ethanol parity compares the two averages with the seventy percent reference`() {
        assertEquals(EthanolParity(645, EthanolParityPosition.BELOW), parity(ethanol = "4.09", gasoline = "6.34"))
        assertEquals(EthanolParity(700, EthanolParityPosition.EVEN), parity(ethanol = "4.20", gasoline = "6.00"))
        assertEquals(EthanolParity(750, EthanolParityPosition.ABOVE), parity(ethanol = "4.50", gasoline = "6.00"))
    }

    @Test
    fun `parity needs both averages with the minimum sample`() {
        val ethanol = price(FuelProduct.ETHANOL, "4.09", "3.49")
        val gasoline = price(FuelProduct.GASOLINE_REGULAR, "6.34", "5.49")

        assertNull(CitySavingsRule.ethanolParity(listOf(ethanol)))
        assertNull(CitySavingsRule.ethanolParity(listOf(gasoline)))
        assertNull(CitySavingsRule.ethanolParity(listOf(ethanol, price(FuelProduct.GASOLINE_REGULAR, "6.34", "5.49", stations = 4))))
        assertNull(CitySavingsRule.ethanolParity(listOf(ethanol, price(FuelProduct.GASOLINE_REGULAR, "0.00", "0.00"))))
        assertNull(CitySavingsRule.ethanolParity(listOf(price(FuelProduct.ETHANOL, null, null), gasoline)))
    }

    private fun parity(ethanol: String, gasoline: String) = CitySavingsRule.ethanolParity(
        listOf(price(FuelProduct.ETHANOL, ethanol, ethanol), price(FuelProduct.GASOLINE_REGULAR, gasoline, gasoline)),
    )

    private fun price(product: FuelProduct, average: String?, minimum: String?, stations: Int? = 210) =
        AveragePrice.create(
            priceSurveyId = DomainId.generate(),
            surveyWeek = SurveyWeek.fromIsoDates("2026-11-08", "2026-11-14"),
            state = BrazilianState.SAO_PAULO,
            municipality = "SAO PAULO",
            fuelProduct = product,
            stationCount = stations,
            average = average?.let(PriceAmount::of),
            minimum = minimum?.let(PriceAmount::of),
        )
}
