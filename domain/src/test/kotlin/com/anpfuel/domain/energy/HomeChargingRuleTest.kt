package com.anpfuel.domain.energy

import com.anpfuel.domain.exception.DomainException
import java.time.LocalDate
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Test

/** B-BR-ROAD-10. */
class HomeChargingRuleTest {

    private val eac = EnergyDistributor("eac", "EAC", "04065033000170", 8_906, "2026-12-12", "2027-12-11", "REH 3.622/2026")
    private val reference = HomeEnergyReference(EnergyFlag("Amarela", "2026-12", 189), listOf(eac))

    @Test
    fun `the reference adds the flag surcharge to the distributor's tariff`() {
        val price = HomeChargingRule.price(HomeEnergyChoice("eac", null), reference)

        assertEquals(HomeEnergyPrice.Reference(9_095, eac, reference.flag), price)
    }

    @Test
    fun `the value on the bill wins, with or without a distributor`() {
        assertEquals(HomeEnergyPrice.Bill(10_250), HomeChargingRule.price(HomeEnergyChoice("eac", 10_250), reference))
        assertEquals(HomeEnergyPrice.Bill(10_250), HomeChargingRule.price(HomeEnergyChoice(null, 10_250), null))
    }

    @Test
    fun `nothing is assumed without a choice or for a distributor that left the table`() {
        assertNull(HomeChargingRule.price(HomeEnergyChoice(null, null), reference))
        assertNull(HomeChargingRule.price(HomeEnergyChoice("other", null), reference))
        assertNull(HomeChargingRule.price(HomeEnergyChoice("eac", null), null))
    }

    @Test
    fun `from the fifth day on, the flag of an earlier month is late`() {
        val december = EnergyFlag("Amarela", "2026-12", 189)
        val late = listOf("2026-12-31", "2027-01-01", "2027-01-04", "2027-01-05", "2027-01-06", "2027-02-01")
            .filter { HomeChargingRule.isLate(december, LocalDate.parse(it)) }

        // On the first days only the month before is accepted.
        assertEquals(listOf("2027-01-05", "2027-01-06", "2027-02-01"), late)
        assertFalse(HomeChargingRule.isLate(december, LocalDate.parse("2026-11-30")))
    }

    @Test
    fun `cost is rounded to the centavo once`() {
        // 38 kWh x R$ 0.9095 = R$ 34.561.
        assertEquals(3_456L, HomeChargingRule.costCentavos(energyWh = 38_000, priceE4 = 9_095))
        // 11.4 kWh x R$ 0.9095 = R$ 10.3683.
        assertEquals(1_037L, HomeChargingRule.costPer100KmCentavos(kwhPer100KmTenths = 114, priceE4 = 9_095))
        // Half a centavo rounds up.
        assertEquals(1L, HomeChargingRule.costCentavos(energyWh = 5, priceE4 = 10_000))
        assertEquals(0L, HomeChargingRule.costCentavos(energyWh = 4, priceE4 = 10_000))
        assertThrows(DomainException::class.java) { HomeChargingRule.costCentavos(-1, 9_095) }
        assertThrows(DomainException::class.java) { HomeChargingRule.costCentavos(1, 0) }
    }

    @Test
    fun `reads the bill value as typed, up to four decimals`() {
        assertEquals(9_500, HomeChargingRule.parseBill("0,95"))
        assertEquals(10_250, HomeChargingRule.parseBill(" 1.025 "))
        assertEquals(8_906, HomeChargingRule.parseBill("0,8906"))
        listOf("", "0", "abc", "-1", "0,95001", "10,01", "95", "1,0.2").forEach { assertNull(HomeChargingRule.parseBill(it), it) }
    }
}
