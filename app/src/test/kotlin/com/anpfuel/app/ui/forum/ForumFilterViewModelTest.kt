package com.anpfuel.app.ui.forum

import com.anpfuel.domain.discovery.ServerStation
import com.anpfuel.domain.discovery.ServerStationPage
import com.anpfuel.domain.forum.ForumFeedFilters
import com.anpfuel.domain.repository.MunicipalityCatalogRepository
import com.anpfuel.domain.repository.ServerStationGateway
import com.anpfuel.domain.valueobject.BrazilianState
import com.anpfuel.domain.valueobject.MunicipalityCatalogEntry
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.every
import io.mockk.mockk
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

@OptIn(ExperimentalCoroutinesApi::class)
class ForumFilterViewModelTest {

    private val dispatcher = StandardTestDispatcher()
    private val catalog = mockk<MunicipalityCatalogRepository>()
    private val directory = mockk<ServerStationGateway>()
    private val sorriso = ForumCity(5107925, "Sorriso", BrazilianState.MATO_GROSSO)

    @BeforeEach
    fun setUp() {
        Dispatchers.setMain(dispatcher)
        coEvery { catalog.getCatalogMunicipalities(any()) } returns emptyList()
        coEvery { catalog.getCatalogMunicipalities(BrazilianState.MATO_GROSSO) } returns listOf(
            MunicipalityCatalogEntry(BrazilianState.MATO_GROSSO, "Sorriso", "5107925"),
            MunicipalityCatalogEntry(BrazilianState.MATO_GROSSO, "Sinop", "5107909"),
        )
        coEvery { catalog.getCatalogMunicipalities(BrazilianState.SAO_PAULO) } returns listOf(
            MunicipalityCatalogEntry(BrazilianState.SAO_PAULO, "São Paulo", "3550308"),
        )
    }

    @AfterEach
    fun tearDown() = Dispatchers.resetMain()

    private fun station(id: String, name: String): ServerStation = mockk {
        every { stationId } returns id
        every { displayName } returns name
        every { addressLine } returns "Avenida Brasil"
        every { legalName } returns null
    }

    private fun viewModel() = ForumFilterViewModel(catalog, directory)

    @Test
    fun `opening shows the active filters with the city by name`() = runTest(dispatcher) {
        val model = viewModel()
        model.open(ForumFeedFilters(uf = "MT", municipalityIbge = 5107925))
        advanceUntilIdle()

        assertEquals("Sorriso", model.state.value.cityName)
        assertEquals(5107925, model.state.value.draft.municipalityIbge)
    }

    @Test
    fun `reopening drops a draft that was never applied`() = runTest(dispatcher) {
        val model = viewModel()
        model.open(ForumFeedFilters(uf = "MT"))
        model.selectFuel("ETHANOL")
        model.selectState("SP")

        model.open(ForumFeedFilters(uf = "MT"))
        advanceUntilIdle()

        assertEquals(ForumFeedFilters(uf = "MT"), model.state.value.draft)
    }

    @Test
    fun `cities are searched by name without accents across the country when no state is chosen`() = runTest(dispatcher) {
        val model = viewModel()
        model.open(ForumFeedFilters())
        model.openCities()
        advanceUntilIdle()
        model.searchCities("sao pau")

        assertEquals(listOf("São Paulo"), model.state.value.cities.map { it.name })

        model.selectCity(model.state.value.cities.single())
        assertEquals(ForumFeedFilters(uf = "SP", municipalityIbge = 3550308), model.state.value.draft)
    }

    @Test
    fun `another state clears the chosen city and station`() = runTest(dispatcher) {
        val model = viewModel()
        model.open(ForumFeedFilters())
        model.selectCity(sorriso)
        model.selectStation(ForumStation("11111111-1111-1111-1111-111111111111", "Posto Vaca", ""))

        model.selectState("SP")

        assertEquals(ForumFeedFilters(uf = "SP"), model.state.value.draft)
        assertNull(model.state.value.cityName)
        assertNull(model.state.value.stationName)
    }

    @Test
    fun `stations of the city are found by name ignoring accents and keep their ids`() = runTest(dispatcher) {
        coEvery { directory.listInMunicipality("5107925", any(), null) } returns ServerStationPage(
            listOf(station("a", "Posto Praça das Fontes"), station("b", "Posto Vaca")), null,
        )
        val model = viewModel()
        model.open(ForumFeedFilters())
        model.selectCity(sorriso)
        model.openStations()
        advanceUntilIdle()
        model.searchStations("PRACA")
        advanceUntilIdle()

        val found = model.state.value.stations.single()
        model.selectStation(found)

        assertEquals("a", model.state.value.draft.stationId)
        assertEquals(5107925, model.state.value.draft.municipalityIbge)
        coVerify(exactly = 0) { directory.search(any(), any(), any(), any()) }
    }

    @Test
    fun `a city too large to read whole is also searched on the server, with and without accents`() = runTest(dispatcher) {
        coEvery { directory.listInMunicipality("5107925", any(), any()) } returns
            ServerStationPage(listOf(station("a", "Posto Vaca")), "more")
        coEvery { directory.search("5107925", any(), any(), any()) } returns ServerStationPage(emptyList(), null)
        coEvery { directory.search("5107925", "PRACA", any(), any()) } returns
            ServerStationPage(listOf(station("b", "Posto Praça das Fontes")), null)
        val model = viewModel()
        model.open(ForumFeedFilters())
        model.selectCity(sorriso)
        model.openStations()
        advanceUntilIdle()
        model.searchStations("praça")
        advanceUntilIdle()

        assertEquals(listOf("b"), model.state.value.stations.map { it.id })
    }

    @Test
    fun `a failed station read says so`() = runTest(dispatcher) {
        coEvery { directory.listInMunicipality(any(), any(), any()) } throws java.io.IOException()
        val model = viewModel()
        model.open(ForumFeedFilters())
        model.selectCity(sorriso)
        model.openStations()
        advanceUntilIdle()

        assertTrue(model.state.value.stationsFailed)
    }
}
