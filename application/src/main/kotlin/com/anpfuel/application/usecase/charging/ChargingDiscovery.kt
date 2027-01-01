package com.anpfuel.application.usecase.charging

import com.anpfuel.domain.charging.ChargingAccess
import com.anpfuel.domain.charging.ChargingConnector
import com.anpfuel.domain.charging.ChargingCurrent
import com.anpfuel.domain.charging.ChargingPlace
import com.anpfuel.domain.charging.Compatibility
import java.io.IOException
import java.time.Instant

/** One cached public place with its compatibility verdict. Availability
 * is always CACHED_UNKNOWN: an offline snapshot never claims live
 * AVAILABLE or a guaranteed fast charge. */
data class DiscoveryRow(
    val place: ChargingPlace,
    val verdict: Compatibility,
    val profile: String,
    val sourceRevision: String,
    val generation: Long,
    val savedAtMillis: Long,
)

data class ChargingExplorePage(val rows: List<DiscoveryRow>, val nextOffset: Int?)

data class PlaceDetail(
    val place: ChargingPlace,
    val profile: String,
    val sourceRevision: String,
    val generation: Long,
    val savedAtMillis: Long,
)

data class StoredPackMeta(
    val key: String,
    val generation: Long,
    val profile: String,
    val sourceRevision: String,
    val origin: String,
    val license: String,
    val schemaVersion: Int,
    val baseGeneration: Long,
    val placeCount: Long,
    val groupCount: Long,
    val cursor: String?,
    val state: String,
    val savedAtMillis: Long,
)

/** Only this failure permits fallback to another public snapshot. */
open class ChargingReadUnavailable(message: String?, cause: Throwable?) : IOException(message, cause)

interface ChargingDiscovery {
    suspend fun sorrisoPilotForMap(): StoredPackMeta?
    suspend fun matoGrossoPilotForMap(): StoredPackMeta?
    suspend fun matoGrossoNextTenForMap(): StoredPackMeta?
    suspend fun sorrisoSupplementForMap(): StoredPackMeta?
    suspend fun cuiabaSupplementForMap(): StoredPackMeta?
    suspend fun refresh(
        profile: String,
        revision: String? = null,
        baseGeneration: Long? = null,
        licenseNote: String = OCM_LICENSE,
        nowMillis: Long = Instant.now().toEpochMilli(),
    ): StoredPackMeta
    suspend fun explorePage(
        profile: String,
        generation: Long,
        connector: ChargingConnector?,
        current: ChargingCurrent?,
        access: ChargingAccess?,
        minPowerW: Long?,
        limit: Int,
        offset: Int,
    ): ChargingExplorePage
    suspend fun linkedToStation(stationId: String): List<PlaceDetail>
    suspend fun detail(placeId: String, profile: String, generation: Long?): PlaceDetail?
    suspend fun generationMeta(profile: String): StoredPackMeta?

    companion object {
        const val OCM_PROFILE = "ocm-br-20261021-v1"
        const val OCM_LICENSE = "CC-BY-4.0 (provider metadata, attribution required)"
        const val NATIONAL_PROFILE = "charging-br-national-v1"
        const val PAGE_SIZE = 100
    }
}
