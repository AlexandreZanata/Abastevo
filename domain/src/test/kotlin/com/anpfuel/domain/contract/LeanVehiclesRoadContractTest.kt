package com.anpfuel.domain.contract

import com.anpfuel.domain.energy.EnergyDistributor
import com.anpfuel.domain.energy.EnergyFlag
import com.anpfuel.domain.energy.HomeChargingRule
import com.anpfuel.domain.energy.HomeEnergyChoice
import com.anpfuel.domain.energy.HomeEnergyPrice
import com.anpfuel.domain.energy.HomeEnergyReference
import com.anpfuel.domain.motoroil.MotorOilRule
import com.anpfuel.domain.roadcost.RouteTollSummary
import com.anpfuel.domain.roadcost.Toll
import com.anpfuel.domain.roadcost.TollChargeRule
import com.anpfuel.domain.roadcost.TollKind
import com.anpfuel.domain.roadcost.TollPoint
import com.anpfuel.domain.roadcost.TollPriceStatus
import com.anpfuel.domain.roadcost.TollPrices
import com.anpfuel.domain.roadcost.TollRouteMatcher
import com.anpfuel.domain.roadcost.TollVehicleClass
import com.anpfuel.domain.roadcost.TripConsumption
import com.anpfuel.domain.roadcost.TripCostCalculator
import com.anpfuel.domain.roadcost.TripCostInput
import com.anpfuel.domain.roadcost.TripEnergy
import com.anpfuel.domain.roadcost.TripExtras
import com.anpfuel.domain.routing.RoutePoint
import com.anpfuel.domain.vehicleeconomy.OwnCarLeg
import com.anpfuel.domain.vehicleeconomy.OwnCarParityRule
import com.anpfuel.domain.vehicleeconomy.ParityPrices
import com.anpfuel.domain.vehicleeconomy.RoadEfficiency
import com.anpfuel.domain.vehicleeconomy.VehicleConsumption
import java.time.LocalDate
import kotlin.math.cos
import org.junit.jupiter.api.Test

/** Costs of the road against contracts/lean/Abastevo/Rules/Vehicles{Toll,Trip,Fuel}.lean. */
class LeanVehiclesRoadContractTest {
    @Test
    fun aTollForOneVehicle() = LeanContract.replay("vehicles/toll-charge") { input ->
        TollChargeRule.charge(toll(input.map("toll")), vehicle(input), input["weekend"] as Boolean)
    }

    @Test
    fun theTollsOfARoute() = LeanContract.replay("vehicles/toll-totals") { input ->
        val sum = RouteTollSummary.of(input.list("tolls").map(::toll), vehicle(input), input["weekend"] as Boolean)
        mapOf("amount" to sum.totalCentavos, "priced" to sum.priced.toLong(), "unknown" to sum.unknown.toLong(),
            "unconfirmed" to sum.unconfirmed.toLong(), "bydistance" to sum.byDistance.toLong())
    }

    /** The road of the model is a meridian of 20 km that is driven north and then south. */
    @Test
    fun theTollsThatARoadPasses() = LeanContract.replay("vehicles/toll-passes") { input ->
        val points = input.list("points").map { point ->
            val latitude = START + point.long("along") / METRES_PER_DEGREE
            val beside = point.long("beside") / (METRES_PER_DEGREE * cos(Math.toRadians(latitude)))
            TollPoint(latitude, MERIDIAN + beside, (point["bearing"] as Long?)?.toInt())
        }
        val matcher = TollRouteMatcher(listOf(Toll("t", "Toll", TollKind.PLAZA, START, MERIDIAN, points)))
        val road = (0..20).map { RoutePoint(START + it * 1000 / METRES_PER_DEGREE, MERIDIAN, "") }
        mapOf("north" to matcher.match(road).size.toLong(), "south" to matcher.match(road.reversed()).size.toLong())
    }

    @Test
    fun theCostOfATrip() = LeanContract.replay("vehicles/trip-cost") { input ->
        val result = TripCostCalculator.calculate(
            TripCostInput(
                distanceMeters = input.long("distance"),
                returnMeters = input.long("back"),
                citySharePercent = input.int("share"),
                consumption = TripConsumption(TripEnergy.GASOLINE, input.int("city"), input.int("highway")),
                priceMilli = input.long("price"),
                marginPercent = input.int("margin"),
                tolls = (input["tolls"] as Long?)?.let { amount ->
                    val toll = Toll("t", "Toll", TollKind.PLAZA, START, MERIDIAN, prices = TollPrices(car = amount),
                        priceStatus = TollPriceStatus.OFFICIAL)
                    RouteTollSummary.of(listOf(toll), TollVehicleClass.CAR)
                },
                extras = TripExtras(
                    input.long("parking"), input.long("food"), input.long("lodging"), input.long("other"),
                ),
                people = input.int("people"),
                tankMilliUnits = input["tank"] as Long?,
            ),
        )
        mapOf("energy" to result.energyMilliUnits, "energyCost" to result.energyCentavos,
            "total" to result.totalCentavos, "perKm" to result.centavosPerKm,
            "perPerson" to result.centavosPerPerson, "stops" to result.refuelStops?.toLong())
    }

    @Test
    fun ethanolOrGasolineInTheOwnCar() = LeanContract.replay("vehicles/own-car-parity") { input ->
        val ethanol = efficiency(input["ethanol"])
        val gasoline = efficiency(input["gasoline"])
        // A car with no consumption at all has no object, on the phone too.
        val car = if (ethanol == null && gasoline == null) null else VehicleConsumption(ethanol, gasoline)
        val prices = ParityPrices(reais(input.long("ethanol_price")), reais(input.long("gasoline_price")))
        OwnCarParityRule.evaluate(prices, car)?.let {
            mapOf("ratio" to it.ratioTenths.toLong(), "city" to leg(it.city), "highway" to leg(it.highway),
                "verdict" to it.verdict?.name)
        }
    }

    @Test
    fun thePriceOfAKwhAtHome() = LeanContract.replay("vehicles/home-price") { input ->
        @Suppress("UNCHECKED_CAST")
        val reference = (input["reference"] as Map<String, Any?>?)?.let { table ->
            val distributors = table.list("distributors").map {
                EnergyDistributor(it["id"] as String, "Distributor", null, it.int("kwh"), null, null, null)
            }
            HomeEnergyReference(EnergyFlag("yellow", "2026-12", table.int("surcharge")), distributors)
        }
        val choice = HomeEnergyChoice(input["picked"] as String?, (input["bill"] as Long?)?.toInt())
        when (val price = HomeChargingRule.price(choice, reference)) {
            null -> null
            is HomeEnergyPrice.Bill -> mapOf("kind" to "BILL", "e4" to price.e4.toLong())
            is HomeEnergyPrice.Reference -> mapOf("kind" to "REFERENCE", "e4" to price.e4.toLong())
        }
    }

    @Test
    fun theFlagOfAnEarlierMonth() = LeanContract.replay("vehicles/flag-late") { input ->
        val month = "%04d-%02d".format(input.long("flag_year"), input.long("flag_month"))
        val today = LocalDate.of(input.int("year"), input.int("month"), input.int("day"))
        HomeChargingRule.isLate(EnergyFlag("green", month, 0), today)
    }

    @Test
    fun theCostOfACharge() = LeanContract.replay("vehicles/home-cost") { input ->
        HomeChargingRule.costCentavos(input.long("wh"), input.int("e4"))
    }

    @Test
    fun theShareOfBadOil() = LeanContract.replay("vehicles/oil-rate") { input ->
        MotorOilRule.nonconformingTenths(input.int("samples"), input.int("bad"))?.toLong()
    }

    private fun toll(row: Map<String, Any?>) = Toll(
        id = "t", name = "Toll", kind = TollKind.PLAZA, latitude = START, longitude = MERIDIAN,
        prices = TollPrices(row["car"] as Long?, row["moto"] as Long?, row["axle"] as Long?),
        weekendPrices = TollPrices(
            row["car_weekend"] as Long?, row["moto_weekend"] as Long?, row["axle_weekend"] as Long?,
        ),
        priceStatus = TollPriceStatus.valueOf(row["price_status"] as String),
        byDistance = row["by_distance"] as Boolean,
    )

    private fun vehicle(input: Map<String, Any?>) = TollVehicleClass.valueOf(input["class"] as String)

    @Suppress("UNCHECKED_CAST")
    private fun efficiency(row: Any?): RoadEfficiency? = (row as Map<String, Any?>?)?.let {
        RoadEfficiency.of((it["city"] as Long?)?.toInt(), (it["highway"] as Long?)?.toInt())
    }

    private fun leg(leg: OwnCarLeg?) =
        leg?.let { mapOf("threshold" to it.thresholdTenths.toLong(), "verdict" to it.verdict.name) }

    private fun reais(thousandths: Long) = thousandths.toBigDecimal().movePointLeft(3)

    private fun Map<String, Any?>.long(key: String): Long = this[key] as Long
    private fun Map<String, Any?>.int(key: String): Int = long(key).toInt()

    @Suppress("UNCHECKED_CAST")
    private fun Map<String, Any?>.map(key: String) = this[key] as Map<String, Any?>

    @Suppress("UNCHECKED_CAST")
    private fun Map<String, Any?>.list(key: String) = this[key] as List<Map<String, Any?>>

    private companion object {
        const val START = -12.5
        const val MERIDIAN = -55.7
        const val METRES_PER_DEGREE = 111_195.0
    }
}
