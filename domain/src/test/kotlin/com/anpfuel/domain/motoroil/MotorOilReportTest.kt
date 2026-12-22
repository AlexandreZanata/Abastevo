package com.anpfuel.domain.motoroil

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

/** B-BR-ROAD-11. */
class MotorOilReportTest {

    private fun brand(name: String, samples: Int, bad: Int) = MotorOilBrand(name, "Detentor $name", samples, bad, 2025)

    private val report = MotorOilReport(
        years = listOf(MotorOilYear(2025, 400, 20), MotorOilYear(2024, 380, 42)),
        brands = listOf(brand("Zeta", 40, 0), brand("Óleo Alfa", 9, 9), brand("alfa sul", 4, 4)),
        recentNonconforming = listOf(
            NonconformingOil("Óleo Alfa", "Detentor Óleo Alfa", "15W40", "SL", "L1", "3", 2025, "Viscosidade"),
            NonconformingOil("Zeta", "Detentor Zeta", "5W30", "SN", "L2", "3", 2025, null),
        ),
    )

    @Test
    fun `fewer than five samples show counts and never a rate`() {
        assertNull(MotorOilRule.nonconformingTenths(samples = 4, nonconforming = 4))
        assertNull(MotorOilRule.nonconformingTenths(samples = 0, nonconforming = 0))
        assertEquals(0, MotorOilRule.nonconformingTenths(samples = 5, nonconforming = 0))
        assertEquals(1_000, MotorOilRule.nonconformingTenths(samples = 9, nonconforming = 9))
        assertEquals(111, MotorOilRule.nonconformingTenths(samples = 380, nonconforming = 42))
    }

    @Test
    fun `brands come in alphabetical order, whatever their results`() {
        assertEquals(listOf("alfa sul", "Óleo Alfa", "Zeta"), MotorOilRule.find(report, "").map { it.brand })
        assertEquals(listOf("alfa sul", "Óleo Alfa"), MotorOilRule.find(report, "ALFA").map { it.brand })
        assertEquals(emptyList<String>(), MotorOilRule.find(report, "beta").map { it.brand })
    }

    @Test
    fun `a report names its period and the failures of one brand`() {
        assertEquals(2024..2025, report.period)
        assertNull(report.copy(years = emptyList()).period)
        assertEquals(listOf("L1"), MotorOilRule.failuresOf(report, report.brands[1]).map { it.batch })
    }
}
