package com.anpfuel.domain.roadcost

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Test

/** B-BR-ROAD-05. */
class TripCostCalculatorTest {
    private val gasoline = TripConsumption(TripEnergy.GASOLINE, cityTenths = 100, highwayTenths = 140)

    private fun input(
        distanceMeters: Long = 420_000,
        returnMeters: Long = 0,
        citySharePercent: Int = 0,
        consumption: TripConsumption = gasoline,
        priceMilli: Long = 6_000,
        marginPercent: Int = 0,
        tolls: RouteTollSummary? = RouteTollSummary.of(emptyList(), TollVehicleClass.CAR),
        extras: TripExtras = TripExtras(),
        people: Int = 1,
        tankMilliUnits: Long? = null,
    ) = TripCostInput(
        distanceMeters, returnMeters, citySharePercent, consumption, priceMilli, marginPercent, tolls, extras, people,
        tankMilliUnits,
    )

    @Test
    fun `highway energy is distance over consumption times price`() {
        val result = TripCostCalculator.calculate(input())

        assertEquals(30_000L, result.energyMilliUnits)
        assertEquals(18_000L, result.energyCentavos)
        assertEquals(18_000L, result.totalCentavos)
        assertEquals(420_000L, result.distanceMeters)
        assertEquals(43L, result.centavosPerKm)
    }

    @Test
    fun `city and highway shares use their own consumption`() {
        val result = TripCostCalculator.calculate(input(citySharePercent = 50))

        // 210 km at 10 km/l plus 210 km at 14 km/l.
        assertEquals(36_000L, result.energyMilliUnits)
        assertEquals(21_600L, result.energyCentavos)
    }

    @Test
    fun `the margin is zero unless the person chooses one`() {
        assertEquals(0, TripCostInput(1_000, consumption = gasoline, priceMilli = 6_000).marginPercent)
        assertEquals(19_800L, TripCostCalculator.calculate(input(marginPercent = 10)).energyCentavos)
    }

    @Test
    fun `tolls and typed costs complete the total and the shares`() {
        val tolls = RouteTollSummary.of(listOf(toll(car = 5_000), toll(car = null)), TollVehicleClass.CAR)
        val extras = TripExtras(parking = 1_000, food = 3_000, lodging = 2_000, other = 1_000)

        val result = TripCostCalculator.calculate(input(tolls = tolls, extras = extras, people = 4))

        assertEquals(30_000L, result.totalCentavos)
        assertEquals(7_500L, result.centavosPerPerson)
        assertEquals(6_000, result.energyShareBp)
        assertEquals(1_667, result.tollShareBp)
        assertEquals(2_333, result.extrasShareBp)
        assertEquals(1, result.tolls?.unknown)
    }

    @Test
    fun `tolls that were not looked up stay missing`() {
        val result = TripCostCalculator.calculate(input(tolls = null))

        assertNull(result.tolls)
        assertEquals(18_000L, result.totalCentavos)
    }

    @Test
    fun `the return doubles energy with its own distance`() {
        val result = TripCostCalculator.calculate(input(returnMeters = 434_000))

        assertEquals(854_000L, result.distanceMeters)
        assertEquals(61_000L, result.energyMilliUnits)
    }

    @Test
    fun `refuel stops start from a full tank`() {
        assertNull(TripCostCalculator.calculate(input()).refuelStops)
        assertEquals(0, TripCostCalculator.calculate(input(tankMilliUnits = 30_000)).refuelStops)
        assertEquals(1, TripCostCalculator.calculate(input(tankMilliUnits = 29_999)).refuelStops)
        assertEquals(2, TripCostCalculator.calculate(input(tankMilliUnits = 10_000)).refuelStops)
    }

    @Test
    fun `electric cars use kilometres per kilowatt hour`() {
        val electric = TripConsumption(TripEnergy.ELECTRIC, cityTenths = 80, highwayTenths = 60)

        val result = TripCostCalculator.calculate(input(consumption = electric, priceMilli = 950))

        assertEquals(70_000L, result.energyMilliUnits)
        assertEquals(6_650L, result.energyCentavos)
    }

    @Test
    fun `the longest valid trip does not overflow`() {
        val result = TripCostCalculator.calculate(
            input(
                distanceMeters = TripCostInput.MAX_DISTANCE_METERS,
                returnMeters = TripCostInput.MAX_DISTANCE_METERS,
                consumption = TripConsumption(TripEnergy.DIESEL, 1, 1),
                priceMilli = TripCostInput.MAX_PRICE_MILLI,
                marginPercent = TripCostInput.MAX_MARGIN_PERCENT,
            ),
        )

        // 40,000 km at 0.1 km/l with double the use: 800,000 l at R$ 100.
        assertEquals(800_000_000L, result.energyMilliUnits)
        assertEquals(8_000_000_000L, result.energyCentavos)
    }

    @Test
    fun `values out of range are refused`() {
        assertThrows(IllegalArgumentException::class.java) { input(distanceMeters = 0) }
        assertThrows(IllegalArgumentException::class.java) { input(citySharePercent = 101) }
        assertThrows(IllegalArgumentException::class.java) { input(priceMilli = 0) }
        assertThrows(IllegalArgumentException::class.java) { input(people = 0) }
        assertThrows(IllegalArgumentException::class.java) { input(marginPercent = -1) }
        assertThrows(IllegalArgumentException::class.java) { TripConsumption(TripEnergy.CNG, 0, 100) }
        assertThrows(IllegalArgumentException::class.java) { TripExtras(parking = -1) }
    }
}
