package com.anpfuel.data.di

import com.anpfuel.application.enterprise.fueling.FuelingAuthorReviewGateway
import com.anpfuel.application.enterprise.fueling.FuelingCity
import com.anpfuel.application.enterprise.fueling.FuelingDirectory
import com.anpfuel.application.enterprise.fueling.FuelingMatches
import com.anpfuel.application.enterprise.fueling.FuelingSearch
import com.anpfuel.application.enterprise.fueling.FuelingStation
import com.anpfuel.domain.enterprise.fueling.PublicStationRef
import com.anpfuel.domain.repository.MunicipalityCatalogRepository
import com.anpfuel.domain.repository.MunicipalitySearchRepository
import com.anpfuel.domain.repository.ServerStationGateway
import com.anpfuel.data.enterprise.CompanyAccessClient
import com.anpfuel.data.enterprise.fueling.EnterpriseFuelingHttpGateway
import dagger.Module
import dagger.Provides
import dagger.hilt.InstallIn
import dagger.hilt.components.SingletonComponent
import javax.inject.Singleton

@Module
@InstallIn(SingletonComponent::class)
object EnterpriseFuelingModule {
    // The local IBGE catalog and public directory are read-only. No access
    // token, organization identity, GPS or typed private place crosses here.
    @Provides
    fun publicDirectory(
        cities: MunicipalitySearchRepository,
        catalog: MunicipalityCatalogRepository,
        stations: ServerStationGateway,
    ) = FuelingDirectory { request ->
        when (request) {
            is FuelingSearch.Cities -> {
                val hits = cities.search(request.query.trim(), 12)
                val byState = hits.map { it.state }.distinct().associateWith { state ->
                    catalog.getCatalogMunicipalities(state).associateBy { it.municipality }
                }
                FuelingMatches(cities = hits.mapNotNull { city ->
                    val code = byState[city.state]?.get(city.municipality)?.ibgeCode ?: return@mapNotNull null
                    FuelingCity(code, city.municipality + " · " + city.state.abbreviation)
                }.distinctBy { it.code })
            }
            is FuelingSearch.Stations -> {
                val page = stations.search(request.city.code, request.query.trim(), 12, request.cursor)
                FuelingMatches(stations = page.items.filter { it.municipalityCode == request.city.code }.distinctBy { it.stationId }
                    .map { station ->
                        val label = listOf(station.displayName, station.addressLine).filter { it.isNotBlank() }.joinToString(" · ")
                        FuelingStation(PublicStationRef(station.stationId), label)
                    }, nextCursor = page.nextCursor?.takeIf { it != request.cursor })
            }
        }
    }


    @Provides
    @Singleton
    fun authorReviews(client: CompanyAccessClient): FuelingAuthorReviewGateway = EnterpriseFuelingHttpGateway(client)
}
