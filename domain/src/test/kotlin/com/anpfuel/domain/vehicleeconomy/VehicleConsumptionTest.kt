package com.anpfuel.domain.vehicleeconomy

import com.anpfuel.domain.exception.DomainException
import com.anpfuel.domain.valueobject.Propulsion
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class VehicleConsumptionTest {

    private val fuel = RoadEfficiency.of(99, 107)
    private val official = OfficialModel("hb20-sense", "HYUNDAI HB20 Sense", "2026")

    @Test
    fun `an empty pair is no efficiency and an impossible value is refused`() {
        assertNull(RoadEfficiency.of(null, null))
        assertEquals(RoadEfficiency(99, null), RoadEfficiency.of(99, null))
        listOf(0, 4, 1501).forEach { tenths ->
            assertThrows(DomainException::class.java) { RoadEfficiency.of(tenths, null) }
            assertThrows(DomainException::class.java) { RoadEfficiency.of(null, tenths) }
        }
    }

    @Test
    fun `consumption needs at least one value and a possible electric one`() {
        assertThrows(DomainException::class.java) { VehicleConsumption() }
        assertThrows(DomainException::class.java) { VehicleConsumption(kwhPer100KmTenths = 9) }
        assertThrows(DomainException::class.java) { VehicleConsumption(kwhPer100KmTenths = 3001) }
        assertEquals(114, VehicleConsumption(kwhPer100KmTenths = 114).kwhPer100KmTenths)
    }

    @Test
    fun `official model reference must be complete`() {
        assertThrows(DomainException::class.java) { OfficialModel("", "HB20", "2026") }
        assertThrows(DomainException::class.java) { OfficialModel("x", " ", "2026") }
        assertThrows(DomainException::class.java) { OfficialModel("x", "HB20", "") }
    }

    @Test
    fun `a propulsion keeps only the energy the car can use`() {
        val both = VehicleConsumption(ethanol = fuel, gasoline = fuel, kwhPer100KmTenths = 150, official = official)

        assertEquals(both, both.forPropulsion(Propulsion.PHEV))
        listOf(Propulsion.ICE, Propulsion.HEV, Propulsion.MHEV).forEach {
            // The remaining values are no longer the table row that was picked.
            assertEquals(VehicleConsumption(ethanol = fuel, gasoline = fuel), both.forPropulsion(it))
        }
        assertEquals(VehicleConsumption(kwhPer100KmTenths = 150), both.forPropulsion(Propulsion.BEV))
        assertNull(VehicleConsumption(diesel = fuel).forPropulsion(Propulsion.BEV))
        assertNull(VehicleConsumption(kwhPer100KmTenths = 150).forPropulsion(Propulsion.ICE))
        val flex = VehicleConsumption(ethanol = fuel, gasoline = fuel, official = official)
        assertEquals(flex, flex.forPropulsion(Propulsion.ICE))
    }

    @Test
    fun `knows when both flex consumptions can be compared`() {
        assertTrue(VehicleConsumption(ethanol = fuel, gasoline = fuel).comparesEthanol)
        assertFalse(VehicleConsumption(ethanol = fuel).comparesEthanol)
        assertFalse(
            VehicleConsumption(ethanol = RoadEfficiency.of(99, null), gasoline = RoadEfficiency.of(null, 150)).comparesEthanol,
        )
    }
}
