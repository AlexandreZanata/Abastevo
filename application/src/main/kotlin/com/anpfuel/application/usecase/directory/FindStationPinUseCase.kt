package com.anpfuel.application.usecase.directory

import com.anpfuel.application.port.CommunityReadsFlagProvider
import com.anpfuel.domain.discovery.ServerStation
import com.anpfuel.domain.repository.ServerStationCache
import com.anpfuel.domain.valueobject.GeoCoordinates
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.withTimeoutOrNull

/** B-BR-MAP-ROUTE-04: the position a route to a surveyed station starts from; null when nobody knows it. */
class FindStationPinUseCase(
    private val flags: CommunityReadsFlagProvider,
    private val cache: ServerStationCache,
    private val resolve: ResolveStationByCnpjUseCase,
) {
    suspend operator fun invoke(cnpj: String): GeoCoordinates? = stored(cnpj) ?: fromServer(cnpj)

    /** Device records only: no network, so it may run before a screen is shown. */
    suspend fun stored(cnpj: String): GeoCoordinates? {
        if (!flags.isEnabled()) return null
        return orNull { cache.loadByCnpj(cnpj) }?.pin()
    }

    private suspend fun fromServer(cnpj: String): GeoCoordinates? {
        if (!flags.isEnabled()) return null
        val outcome = withTimeoutOrNull(SERVER_TIMEOUT_MILLIS) { orNull { resolve(cnpj) } }
        return (outcome as? ServerStationDetailOutcome.Fresh)?.station?.pin()
    }

    private suspend fun <T> orNull(read: suspend () -> T?): T? =
        try { read() }
        catch (cancelled: CancellationException) { throw cancelled }
        catch (_: Exception) { null }

    /** Only the pin tiers are positions; a city centre never stands in for a station. */
    private fun ServerStation.pin(): GeoCoordinates? {
        val lat = latitude
        val lon = longitude
        return if (hasPin && lat != null && lon != null) GeoCoordinates.of(lat, lon) else null
    }

    private companion object {
        const val SERVER_TIMEOUT_MILLIS = 5_000L
    }
}
