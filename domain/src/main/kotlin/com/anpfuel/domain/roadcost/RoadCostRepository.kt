package com.anpfuel.domain.roadcost

/** A municipality with a road connection. */
data class RoadCity(val ibge: String, val name: String, val uf: String)

/** Best route between two municipalities; its tolls carry no charging points. */
data class RoadTrip(
    val from: RoadCity,
    val to: RoadCity,
    val distanceMeters: Long,
    val durationSeconds: Long,
    val roads: List<String>,
    val ufs: List<String>,
    val tolls: List<Toll>,
)

/** The service could not be read and there is no usable copy on the device. */
class RoadCostUnavailable : Exception("Road cost data is unavailable")

/** No road connects the two municipalities. */
class NoRoadRoute : Exception("No road connects the municipalities")

/**
 * Public road cost facts. Catalogs answer from the device (last copy or the one
 * shipped with the app); only [refreshIfDue], [cities] and [trip] may use the network,
 * and a route or position is never sent.
 */
interface RoadCostRepository {
    suspend fun tolls(): TollCatalog

    suspend fun operators(): RoadOperatorDirectory

    /** Asks for newer catalogs at most once a day; true when one of them changed. */
    suspend fun refreshIfDue(): Boolean

    /** @throws RoadCostUnavailable */
    suspend fun cities(): List<RoadCity>

    /**
     * @throws RoadCostUnavailable
     * @throws NoRoadRoute
     */
    suspend fun trip(fromIbge: String, toIbge: String): RoadTrip
}
