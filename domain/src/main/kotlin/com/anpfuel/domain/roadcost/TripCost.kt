package com.anpfuel.domain.roadcost

/** What moves the vehicle. The unit is the litre, the cubic metre for CNG and the kWh for electric cars. */
enum class TripEnergy { GASOLINE, ETHANOL, DIESEL, CNG, ELECTRIC }

/** Tenths of a kilometre per unit of [energy], as in the Inmetro table (124 is 12.4 km/l). */
data class TripConsumption(val energy: TripEnergy, val cityTenths: Int, val highwayTenths: Int) {
    init {
        require(cityTenths in 1..MAX_TENTHS && highwayTenths in 1..MAX_TENTHS)
    }

    companion object {
        const val MAX_TENTHS = 2_000
    }
}

/** Costs the person typed, in centavos. */
data class TripExtras(val parking: Long = 0, val food: Long = 0, val lodging: Long = 0, val other: Long = 0) {
    init {
        require(listOf(parking, food, lodging, other).all { it in 0..MAX_CENTAVOS })
    }

    val totalCentavos: Long get() = parking + food + lodging + other

    companion object {
        const val MAX_CENTAVOS = 100_000_000L
    }
}

/**
 * [returnMeters] is zero for a one-way trip. [priceMilli] is thousandths of a
 * real per unit, the precision of the pump. [tolls] is null when nobody looked
 * them up, which is not the same as a route without tolls.
 */
data class TripCostInput(
    val distanceMeters: Long,
    val returnMeters: Long = 0,
    val citySharePercent: Int = 0,
    val consumption: TripConsumption,
    val priceMilli: Long,
    val marginPercent: Int = 0,
    val tolls: RouteTollSummary? = null,
    val extras: TripExtras = TripExtras(),
    val people: Int = 1,
    /** Tank in millilitres, or battery in Wh. */
    val tankMilliUnits: Long? = null,
) {
    init {
        require(distanceMeters in 1..MAX_DISTANCE_METERS && returnMeters in 0..MAX_DISTANCE_METERS)
        require(citySharePercent in 0..100)
        require(priceMilli in 1..MAX_PRICE_MILLI)
        require(marginPercent in 0..MAX_MARGIN_PERCENT)
        require(people in 1..MAX_PEOPLE)
        require(tankMilliUnits == null || tankMilliUnits > 0)
    }

    companion object {
        const val MAX_DISTANCE_METERS = 20_000_000L
        const val MAX_PRICE_MILLI = 100_000L
        const val MAX_MARGIN_PERCENT = 100
        const val MAX_PEOPLE = 100
    }
}

data class TripCostResult(
    val distanceMeters: Long,
    /** Thousandths of a litre, cubic metre or kWh. */
    val energyMilliUnits: Long,
    val energyCentavos: Long,
    val tolls: RouteTollSummary?,
    val extrasCentavos: Long,
    val people: Int,
    /** Stops after leaving with a full tank; null without a tank size. */
    val refuelStops: Int?,
) {
    val tollCentavos: Long get() = tolls?.totalCentavos ?: 0
    val totalCentavos: Long get() = energyCentavos + tollCentavos + extrasCentavos
    val centavosPerKm: Long get() = roundedDivision(totalCentavos * 1_000, distanceMeters)
    val centavosPerPerson: Long get() = roundedDivision(totalCentavos, people.toLong())
    val energyShareBp: Int get() = shareBp(energyCentavos)
    val tollShareBp: Int get() = shareBp(tollCentavos)
    val extrasShareBp: Int get() = shareBp(extrasCentavos)

    private fun shareBp(part: Long): Int =
        if (totalCentavos == 0L) 0 else roundedDivision(part * 10_000, totalCentavos).toInt()
}

/** Total = energy + tolls + typed costs (B-BR-ROAD-05). Nothing is corrected behind the person's back. */
object TripCostCalculator {

    fun calculate(input: TripCostInput): TripCostResult {
        val distance = input.distanceMeters + input.returnMeters
        val city = roundedDivision(distance * input.citySharePercent, 100)
        val micro = roundedDivision(
            (microUnits(city, input.consumption.cityTenths) +
                microUnits(distance - city, input.consumption.highwayTenths)) * (100 + input.marginPercent),
            100,
        )
        val milliUnits = roundedDivision(micro, 1_000)
        return TripCostResult(
            distanceMeters = distance,
            energyMilliUnits = milliUnits,
            energyCentavos = roundedDivision(micro * input.priceMilli, 10_000_000),
            tolls = input.tolls,
            extrasCentavos = input.extras.totalCentavos,
            people = input.people,
            refuelStops = input.tankMilliUnits?.let { tank -> ((milliUnits + tank - 1) / tank - 1).coerceAtLeast(0).toInt() },
        )
    }

    private fun microUnits(meters: Long, tenths: Int): Long = roundedDivision(meters * 10_000, tenths.toLong())
}

/** Half up, for values that are never negative. */
private fun roundedDivision(value: Long, divisor: Long): Long = (value + divisor / 2) / divisor
