package com.anpfuel.domain.roadcost

/** One charge of a trip. [centavos] is null when the price is unknown or depends on the distance. */
data class TollCharge(
    val toll: Toll,
    val centavos: Long?,
    val returning: Boolean = false,
    val weekendPrice: Boolean = false,
)

/** Tolls of a trip for one vehicle class; what has no price is counted, never added (B-BR-ROAD-02). */
data class RouteTollSummary(
    val vehicleClass: TollVehicleClass,
    val charges: List<TollCharge>,
) {
    val totalCentavos: Long = charges.sumOf { it.centavos ?: 0L }
    val priced: Int = charges.count { it.centavos != null }
    val byDistance: Int = charges.count { it.toll.byDistance }
    val unknown: Int = charges.size - priced - byDistance
    val unconfirmed: Int =
        charges.count { it.centavos != null && it.toll.priceStatus == TollPriceStatus.UNCONFIRMED }
    val hasFreeFlow: Boolean = charges.any { it.toll.kind == TollKind.FREE_FLOW }

    /** True when the total covers every toll of the trip. */
    val isComplete: Boolean = priced == charges.size

    companion object {
        /** [returning] is the way back matched on its own, so one-way charges are not doubled. */
        fun of(
            outbound: List<Toll>,
            vehicleClass: TollVehicleClass,
            weekend: Boolean = false,
            returning: List<Toll> = emptyList(),
            returningWeekend: Boolean = weekend,
        ): RouteTollSummary = RouteTollSummary(
            vehicleClass,
            outbound.map { charge(it, vehicleClass, weekend, returning = false) } +
                returning.map { charge(it, vehicleClass, returningWeekend, returning = true) },
        )

        private fun charge(toll: Toll, vehicleClass: TollVehicleClass, weekend: Boolean, returning: Boolean): TollCharge {
            val centavos = if (toll.byDistance) null else TollChargeRule.charge(toll, vehicleClass, weekend)
            return TollCharge(
                toll = toll,
                centavos = centavos,
                returning = returning,
                weekendPrice = centavos != null && TollChargeRule.usesWeekendPrice(toll, vehicleClass, weekend),
            )
        }
    }
}
