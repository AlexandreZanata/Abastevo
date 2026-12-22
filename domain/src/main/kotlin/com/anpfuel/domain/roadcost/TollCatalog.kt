package com.anpfuel.domain.roadcost

import java.time.LocalDate

enum class TollKind { PLAZA, FREE_FLOW }

/** How far a toll price can be trusted (B-BR-ROAD-02). */
enum class TollPriceStatus { OFFICIAL, COMMUNITY, UNCONFIRMED, UNKNOWN }

/** One charging point. A null [bearing] charges both directions. */
data class TollPoint(val latitude: Double, val longitude: Double, val bearing: Int?)

/** Integer centavos for the three published bases. Null means nobody published it; zero is a real price. */
data class TollPrices(val car: Long? = null, val moto: Long? = null, val axle: Long? = null)

/** One place where a charge happens (B-BR-ROAD-01). */
data class Toll(
    val id: String,
    val name: String,
    val kind: TollKind,
    val latitude: Double,
    val longitude: Double,
    val points: List<TollPoint> = emptyList(),
    val operator: String? = null,
    val operatorId: String? = null,
    val road: String? = null,
    val uf: String? = null,
    val prices: TollPrices = TollPrices(),
    val weekendPrices: TollPrices = TollPrices(),
    val priceSource: String? = null,
    val priceDate: LocalDate? = null,
    val priceStatus: TollPriceStatus = TollPriceStatus.UNKNOWN,
    val byDistance: Boolean = false,
)

data class TollCatalog(
    val generatedOn: LocalDate?,
    val attribution: String?,
    val tolls: List<Toll>,
)

data class RoadOperator(
    val id: String,
    val name: String,
    val phone: String? = null,
    val whatsapp: String? = null,
    val site: String? = null,
    val freeFlow: Boolean = false,
    val paymentUrl: String? = null,
    val sourceUrl: String? = null,
    val checkedOn: LocalDate? = null,
)

data class RoadEmergencyContact(val name: String, val number: String)

/** Contacts and free-flow rules of the operators (B-BR-ROAD-08). */
data class RoadOperatorDirectory(
    val generatedOn: LocalDate?,
    val operators: List<RoadOperator>,
    val emergency: List<RoadEmergencyContact>,
    val freeFlowDueDays: Int?,
) {
    private val byId = operators.associateBy { it.id }

    fun operatorOf(toll: Toll): RoadOperator? = toll.operatorId?.let(byId::get)
}
