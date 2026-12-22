package com.anpfuel.domain.vehicleeconomy

import com.anpfuel.domain.vehicleeconomy.OwnCarVerdict.ETHANOL
import com.anpfuel.domain.vehicleeconomy.OwnCarVerdict.EVEN
import com.anpfuel.domain.vehicleeconomy.OwnCarVerdict.GASOLINE
import java.math.BigDecimal
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

/** B-BR-ROAD-07: ethanol pays off below ethanol km/l over gasoline km/l of that car. */
class OwnCarParityRuleTest {

    private fun evaluate(ethanol: String, gasoline: String, consumption: VehicleConsumption?) =
        OwnCarParityRule.evaluate(ParityPrices(BigDecimal(ethanol), BigDecimal(gasoline)), consumption)

    private fun flex(ethanolCity: Int?, ethanolHighway: Int?, gasolineCity: Int?, gasolineHighway: Int?) =
        VehicleConsumption(
            ethanol = RoadEfficiency.of(ethanolCity, ethanolHighway),
            gasoline = RoadEfficiency.of(gasolineCity, gasolineHighway),
        )

    @Test
    fun `the car's own ratio replaces the general reference in both directions`() {
        // 9.9/13.3 = 74.4% in the city and 10.7/15.4 = 69.5% on the highway.
        val car = flex(99, 107, 133, 154)

        val cheap = requireNotNull(evaluate("4.09", "6.34", car))
        assertEquals(645, cheap.ratioTenths)
        assertEquals(OwnCarLeg(744, ETHANOL), cheap.city)
        assertEquals(OwnCarLeg(695, ETHANOL), cheap.highway)
        assertEquals(ETHANOL, cheap.verdict)

        val dear = requireNotNull(evaluate("4.80", "6.00", car))
        assertEquals(GASOLINE, dear.verdict)
    }

    @Test
    fun `city and highway may disagree and then there is no single answer`() {
        val parity = requireNotNull(evaluate("4.32", "6.00", flex(99, 107, 133, 154)))

        assertEquals(720, parity.ratioTenths)
        assertEquals(ETHANOL, parity.city?.verdict)
        assertEquals(GASOLINE, parity.highway?.verdict)
        assertNull(parity.verdict)
    }

    @Test
    fun `equal ratios cost the same per kilometre`() {
        val parity = requireNotNull(evaluate("4.20", "6.00", flex(70, 84, 100, 120)))

        assertEquals(EVEN, parity.verdict)
    }

    @Test
    fun `one complete leg is enough and a half leg is left out`() {
        val cityOnly = requireNotNull(evaluate("4.00", "6.00", flex(70, null, 100, 120)))
        assertEquals(OwnCarLeg(700, ETHANOL), cityOnly.city)
        assertNull(cityOnly.highway)
        assertEquals(ETHANOL, cityOnly.verdict)

        assertNull(evaluate("4.00", "6.00", flex(70, null, null, 120)))
    }

    @Test
    fun `without both consumptions or with unusable prices the general reference stays`() {
        val gasolineOnly = VehicleConsumption(gasoline = RoadEfficiency.of(100, 120))
        val car = flex(70, 84, 100, 120)

        assertNull(evaluate("4.00", "6.00", null))
        assertNull(evaluate("4.00", "6.00", gasolineOnly))
        assertNull(evaluate("0", "6.00", car))
        assertNull(evaluate("4.00", "0", car))
    }
}
