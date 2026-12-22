package com.anpfuel.domain.roadcost

import java.time.LocalDate
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/** B-BR-ROAD-02 and B-BR-ROAD-04. */
class TollChargeRuleTest {

    @Test
    fun `each class charges its own base`() {
        val toll = toll(car = 1840, moto = 920, axle = 1700)

        assertEquals(920L, charge(toll, TollVehicleClass.MOTORCYCLE))
        assertEquals(1840L, charge(toll, TollVehicleClass.CAR))
        assertEquals(2760L, charge(toll, TollVehicleClass.CAR_TRAILER_3_AXLES))
        assertEquals(3680L, charge(toll, TollVehicleClass.CAR_TRAILER_4_AXLES))
        assertEquals(3400L, charge(toll, TollVehicleClass.COMMERCIAL_2))
        assertEquals(15300L, charge(toll, TollVehicleClass.COMMERCIAL_9))
    }

    @Test
    fun `half a centavo rounds up`() {
        assertEquals(1283L, charge(toll(car = 855), TollVehicleClass.CAR_TRAILER_3_AXLES))
    }

    @Test
    fun `a published zero is a price and a missing base is unknown`() {
        val toll = toll(car = 1840, moto = 0, axle = null)

        assertEquals(0L, charge(toll, TollVehicleClass.MOTORCYCLE))
        assertNull(charge(toll, TollVehicleClass.COMMERCIAL_5))
        assertNull(charge(toll(car = 1840, status = TollPriceStatus.UNKNOWN), TollVehicleClass.CAR))
    }

    @Test
    fun `the weekend price applies on Saturday and Sunday only`() {
        val toll = toll(car = 1000, axle = 900, weekend = TollPrices(car = 1500))

        assertEquals(1500L, TollChargeRule.charge(toll, TollVehicleClass.CAR, weekend = true))
        assertEquals(1000L, TollChargeRule.charge(toll, TollVehicleClass.CAR, weekend = false))
        assertEquals(1800L, TollChargeRule.charge(toll, TollVehicleClass.COMMERCIAL_2, weekend = true))
        assertTrue(TollChargeRule.isWeekend(LocalDate.parse("2026-12-19")))
        assertTrue(TollChargeRule.isWeekend(LocalDate.parse("2026-12-20")))
        assertFalse(TollChargeRule.isWeekend(LocalDate.parse("2026-12-21")))
    }

    private fun charge(toll: Toll, vehicleClass: TollVehicleClass) =
        TollChargeRule.charge(toll, vehicleClass, weekend = false)
}

internal fun toll(
    id: String = "t",
    car: Long? = null,
    moto: Long? = null,
    axle: Long? = null,
    weekend: TollPrices = TollPrices(),
    status: TollPriceStatus = TollPriceStatus.OFFICIAL,
    kind: TollKind = TollKind.PLAZA,
    byDistance: Boolean = false,
    points: List<TollPoint> = listOf(TollPoint(-25.0, -49.0, null)),
) = Toll(
    id = id,
    name = "Praça $id",
    kind = kind,
    latitude = points.first().latitude,
    longitude = points.first().longitude,
    points = points,
    prices = TollPrices(car, moto, axle),
    weekendPrices = weekend,
    priceStatus = status,
    byDistance = byDistance,
)
