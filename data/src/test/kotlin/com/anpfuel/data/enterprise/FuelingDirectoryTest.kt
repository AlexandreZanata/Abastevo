package com.anpfuel.data.enterprise

import com.anpfuel.application.enterprise.fueling.FuelingSearch
import com.anpfuel.data.di.EnterpriseFuelingModule
import com.anpfuel.domain.discovery.ServerStation
import com.anpfuel.domain.discovery.ServerStationPage
import com.anpfuel.domain.discovery.StationLocationQuality
import com.anpfuel.domain.model.MunicipalitySearchResult
import com.anpfuel.domain.repository.MunicipalityCatalogRepository
import com.anpfuel.domain.repository.MunicipalitySearchRepository
import com.anpfuel.domain.repository.ServerStationGateway
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.DataAvailability
import com.anpfuel.domain.valueobject.MunicipalityCatalogEntry
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.confirmVerified
import io.mockk.mockk
import kotlinx.coroutines.test.runTest
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Test

class FuelingDirectoryTest {
    @Test fun onlyTheSelectedCityAndPublicStationQueryReachTheDirectory() = runTest {
        val cities = mockk<MunicipalitySearchRepository>()
        val catalog = mockk<MunicipalityCatalogRepository>()
        val stations = mockk<ServerStationGateway>()
        val service = EnterpriseFuelingModule.publicDirectory(cities, catalog, stations)
        val uf = BrazilianState.PARANA
        coEvery { cities.search("Teste", 12) } returns listOf(MunicipalitySearchResult("Teste", uf, DataAvailability.HAS_DATA))
        coEvery { catalog.getCatalogMunicipalities(uf) } returns listOf(MunicipalityCatalogEntry(uf, "Teste", "1234567"))
        val city = service.search(FuelingSearch.Cities(" Teste ")).cities.single()
        assertEquals("Teste · PR", city.label)
        confirmVerified(stations)
        fun station(code: String, n: Int) = ServerStation.create("7b0e2a54-0000-4000-8000-00000000979$n",
            "Posto sintético", StationLocationQuality.UNKNOWN, null, null, null, code, "PR", null)
        val item = station("1234567", 1)
        coEvery { stations.search("1234567", "Posto", 12, "page") } returns
            ServerStationPage(listOf(item, station("7654321", 2), item), "page")
        val request = FuelingSearch.Stations(city, " Posto ", "page")
        val result = service.search(request)
        assertEquals(item.stationId, result.stations.single().ref.id)
        assertEquals(null, result.nextCursor)
        assertFalse(request.toString().contains("Posto"))
        coVerify(exactly = 1) { stations.search("1234567", "Posto", 12, "page") }
        confirmVerified(stations)
    }
}
