package com.anpfuel.domain.roadcost

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/** B-BR-ROAD-02, B-BR-ROAD-03 and B-BR-ROAD-08 applied to the tolls of one trip. */
class RouteTollSummaryTest {
    private val priced = toll("priced", car = 1000)
    private val unconfirmed = toll("unconfirmed", car = 500, status = TollPriceStatus.UNCONFIRMED)
    private val unknown = toll("unknown", status = TollPriceStatus.UNKNOWN)
    private val distance = toll("distance", car = 9900, kind = TollKind.FREE_FLOW, byDistance = true)

    @Test
    fun `unknown and by distance tolls are counted and never added`() {
        val summary = RouteTollSummary.of(listOf(priced, unconfirmed, unknown, distance), TollVehicleClass.CAR)

        assertEquals(1500L, summary.totalCentavos)
        assertEquals(4, summary.charges.size)
        assertEquals(2, summary.priced)
        assertEquals(1, summary.unconfirmed)
        assertEquals(1, summary.unknown)
        assertEquals(1, summary.byDistance)
        assertNull(summary.charges.single { it.toll.id == "distance" }.centavos)
        assertTrue(summary.hasFreeFlow)
        assertFalse(summary.isComplete)
    }

    @Test
    fun `the return adds its own passes`() {
        val summary = RouteTollSummary.of(listOf(priced), TollVehicleClass.CAR, returning = listOf(priced, unknown))

        assertEquals(2000L, summary.totalCentavos)
        assertEquals(listOf(false, true, true), summary.charges.map { it.returning })
        assertEquals(1, summary.unknown)
    }

    @Test
    fun `a class without a published base makes the toll unknown`() {
        val summary = RouteTollSummary.of(listOf(priced), TollVehicleClass.COMMERCIAL_3)

        assertEquals(0L, summary.totalCentavos)
        assertEquals(1, summary.unknown)
        assertFalse(summary.isComplete)
    }

    @Test
    fun `an empty route is complete and free`() {
        val summary = RouteTollSummary.of(emptyList(), TollVehicleClass.CAR)

        assertEquals(0L, summary.totalCentavos)
        assertTrue(summary.isComplete)
        assertFalse(summary.hasFreeFlow)
    }

    @Test
    fun `weekend prices follow the day of each leg`() {
        val beach = toll("beach", car = 1000, weekend = TollPrices(car = 1600))

        val summary = RouteTollSummary.of(
            listOf(beach),
            TollVehicleClass.CAR,
            weekend = true,
            returning = listOf(beach),
            returningWeekend = false,
        )

        assertEquals(listOf(1600L, 1000L), summary.charges.map { it.centavos })
        assertEquals(listOf(true, false), summary.charges.map { it.weekendPrice })
    }
}
