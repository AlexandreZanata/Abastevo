package com.anpfuel.data.map

import com.anpfuel.application.usecase.map.ResolveRouteEntrance
import com.anpfuel.data.mapper.MapDiscoveryResponseCodec
import com.anpfuel.data.remote.DirectoryStationHttpClient
import com.anpfuel.domain.discovery.StationPageIdentity
import com.anpfuel.domain.routing.RoutePoint
import com.anpfuel.domain.routing.reviewedEntrance
import javax.inject.Inject
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext
import kotlinx.coroutines.withTimeoutOrNull

/** Optional public geometry only. No driver position, route, private trip or credentials. */
class RouteEntranceRepository @Inject constructor(private val http: DirectoryStationHttpClient) : ResolveRouteEntrance {
    override suspend fun find(stationId: String, marker: RoutePoint, community: Boolean): RoutePoint? {
        val station = StationPageIdentity.parse(stationId) as? StationPageIdentity.Canonical ?: return null
        if (marker.latitude !in -90.0..90.0 || marker.longitude !in -180.0..180.0) return null
        // Run in parallel with the GPS fix. A map download or a slow server must never gate offline navigation.
        return withTimeoutOrNull(1_000L) {
            try {
                val raw = http.awaitStationAssertions(marker.latitude, marker.longitude, community)
                withContext(Dispatchers.Default) {
                    val page = MapDiscoveryResponseCodec.decode(raw)
                    if (page.generation?.status != "ACTIVE" || page.nextCursor != null) return@withContext null
                    marker.reviewedEntrance(station.stationId, page.items)
                }
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: Exception) {
                null
            }
        }
    }
}
