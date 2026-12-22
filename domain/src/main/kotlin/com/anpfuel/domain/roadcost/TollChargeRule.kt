package com.anpfuel.domain.roadcost

import java.time.DayOfWeek
import java.time.LocalDate

enum class TollBase { MOTO, CAR, AXLE }

/** Toll classes (B-BR-ROAD-04). [halves] is the multiplier of [base] in halves. */
enum class TollVehicleClass(val base: TollBase, val halves: Int, val axles: Int) {
    MOTORCYCLE(TollBase.MOTO, 2, 2),
    CAR(TollBase.CAR, 2, 2),
    CAR_TRAILER_3_AXLES(TollBase.CAR, 3, 3),
    CAR_TRAILER_4_AXLES(TollBase.CAR, 4, 4),
    COMMERCIAL_2(TollBase.AXLE, 4, 2),
    COMMERCIAL_3(TollBase.AXLE, 6, 3),
    COMMERCIAL_4(TollBase.AXLE, 8, 4),
    COMMERCIAL_5(TollBase.AXLE, 10, 5),
    COMMERCIAL_6(TollBase.AXLE, 12, 6),
    COMMERCIAL_7(TollBase.AXLE, 14, 7),
    COMMERCIAL_8(TollBase.AXLE, 16, 8),
    COMMERCIAL_9(TollBase.AXLE, 18, 9),
}

object TollChargeRule {

    /** Centavos one pass costs, or null when no price was published for the class. */
    fun charge(toll: Toll, vehicleClass: TollVehicleClass, weekend: Boolean): Long? {
        if (toll.priceStatus == TollPriceStatus.UNKNOWN) return null
        val base = weekendBase(toll, vehicleClass, weekend) ?: toll.prices.of(vehicleClass.base) ?: return null
        return (base * vehicleClass.halves + 1) / 2
    }

    fun usesWeekendPrice(toll: Toll, vehicleClass: TollVehicleClass, weekend: Boolean): Boolean =
        weekendBase(toll, vehicleClass, weekend) != null

    /** Weekend prices apply on Saturday and Sunday; holidays are not published apart. */
    fun isWeekend(date: LocalDate): Boolean =
        date.dayOfWeek == DayOfWeek.SATURDAY || date.dayOfWeek == DayOfWeek.SUNDAY

    private fun weekendBase(toll: Toll, vehicleClass: TollVehicleClass, weekend: Boolean): Long? =
        if (weekend) toll.weekendPrices.of(vehicleClass.base) else null

    private fun TollPrices.of(base: TollBase): Long? = when (base) {
        TollBase.MOTO -> moto
        TollBase.CAR -> car
        TollBase.AXLE -> axle
    }
}
