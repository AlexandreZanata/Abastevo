package com.anpfuel.app.ui.ledger

import com.anpfuel.application.usecase.community.GetCityCommunityFeedUseCase
import com.anpfuel.domain.community.FeedCity
import com.anpfuel.domain.discovery.ServerStation
import com.anpfuel.domain.discovery.ServerStationPage
import com.anpfuel.domain.discovery.StationLocationQuality
import com.anpfuel.domain.repository.ServerStationGateway
import com.anpfuel.domain.roadcost.RoadCity
import com.anpfuel.domain.roadcost.RoadCostRepository
import com.anpfuel.domain.valueobject.BrazilianState
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.mockk
import java.io.IOException
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

/** B-BR-PR13: a driver names the station of a refuel; nobody knows its ID. */
@OptIn(ExperimentalCoroutinesApi::class)
class RefuelStationViewModelTest {

    private val dispatcher = StandardTestDispatcher()
    private val home = FeedCity("5107909", BrazilianState.MATO_GROSSO, "Sinop")
    private val away = RoadCity("5103403", "Cuiabá", "MT")
    private val alfa = station("123e4567-e89b-12d3-a456-426614174000", "Posto Alfa", "5107909")
    private val beta = station("123e4567-e89b-12d3-a456-426614174001", "Posto Beta", "5103403")

    private val city = mockk<GetCityCommunityFeedUseCase>()
    private val directory = mockk<ServerStationGateway>()
    private val roads = mockk<RoadCostRepository>()
    private lateinit var viewModel: RefuelStationViewModel

    private val state get() = viewModel.state.value

    private fun station(id: String, name: String, code: String) =
        ServerStation.create(id, name, StationLocationQuality.UNKNOWN, null, null, null, code, "MT", null)

    private fun page(vararg stations: ServerStation) = ServerStationPage(stations.toList(), null)

    @BeforeEach
    fun setUp() {
        Dispatchers.setMain(dispatcher)
        coEvery { city.city() } returns home
        coEvery { directory.search(any(), any(), any(), any()) } returns page()
        viewModel = RefuelStationViewModel(city, directory, roads)
    }

    @AfterEach
    fun tearDown() = Dispatchers.resetMain()

    @Test
    fun `the picker opens with the stations of the driver's city`() = runTest(dispatcher) {
        coEvery { directory.search("5107909", "", any(), any()) } returns page(alfa)
        viewModel.open()
        advanceUntilIdle()
        assertEquals("Sinop - MT", state.cityName)
        assertEquals(listOf(alfa), state.stations)
        assertFalse(state.searching)
    }

    @Test
    fun `without a saved city nothing is searched until one is chosen`() = runTest(dispatcher) {
        coEvery { city.city() } returns null
        coEvery { directory.search("5103403", "", any(), any()) } returns page(beta)
        viewModel.open()
        viewModel.search("posto")
        advanceUntilIdle()
        assertNull(state.cityCode)
        assertFalse(state.searching)
        coVerify(exactly = 0) { directory.search(any(), any(), any(), any()) }
        viewModel.selectCity(away)
        advanceUntilIdle()
        assertEquals("Cuiabá - MT", state.cityName)
        assertEquals(listOf(beta), state.stations)
    }

    @Test
    fun `one letter waits, a name asks once and only this city answers`() = runTest(dispatcher) {
        coEvery { directory.search("5107909", "alfa", any(), any()) } returns page(alfa, beta)
        viewModel.open()
        advanceUntilIdle()
        for (typed in listOf("a", "al", "alf", "alfa ")) viewModel.search(typed)
        advanceUntilIdle()
        assertEquals("alfa ", state.query)
        assertEquals(listOf(alfa), state.stations)
        coVerify(exactly = 0) { directory.search(any(), "a", any(), any()) }
        coVerify(exactly = 0) { directory.search(any(), "al", any(), any()) }
        coVerify(exactly = 1) { directory.search(any(), "alfa", any(), any()) }
        viewModel.search("a")
        advanceUntilIdle()
        assertTrue(state.stations.isEmpty() && !state.searching && !state.failed)
    }

    @Test
    fun `an answer for the last city never shows under the new one`() = runTest(dispatcher) {
        val late = CompletableDeferred<ServerStationPage>()
        coEvery { directory.search("5107909", "", any(), any()) } coAnswers { late.await() }
        coEvery { directory.search("5103403", "", any(), any()) } returns page(beta)
        viewModel.open()
        dispatcher.scheduler.runCurrent()
        viewModel.selectCity(away)
        late.complete(page(alfa))
        advanceUntilIdle()
        assertEquals(listOf(beta), state.stations)
    }

    @Test
    fun `a failed search says so and can be repeated`() = runTest(dispatcher) {
        coEvery { directory.search("5107909", "", any(), any()) } throws IOException("offline") andThen page(alfa)
        viewModel.open()
        advanceUntilIdle()
        assertTrue(state.failed && !state.searching)
        viewModel.search("")
        advanceUntilIdle()
        assertFalse(state.failed)
        assertEquals(listOf(alfa), state.stations)
    }

    @Test
    fun `a saved station gets its name, and offline it stays without one`() = runTest(dispatcher) {
        coEvery { directory.detail(alfa.stationId) } throws IOException("offline") andThen alfa
        viewModel.name("")
        viewModel.name(alfa.stationId)
        advanceUntilIdle()
        assertTrue(state.names.isEmpty())
        viewModel.name(alfa.stationId)
        advanceUntilIdle()
        assertEquals(mapOf(alfa.stationId to "Posto Alfa"), state.names)
        viewModel.name(alfa.stationId)
        advanceUntilIdle()
        coVerify(exactly = 2) { directory.detail(any()) }
        viewModel.chosen(beta)
        assertEquals("Posto Beta", state.names[beta.stationId])
    }

    @Test
    fun `the city list can be asked again after it failed`() = runTest(dispatcher) {
        coEvery { roads.cities() } throws IOException("offline") andThen listOf(away)
        viewModel.loadCities()
        advanceUntilIdle()
        assertTrue(state.citiesFailed)
        viewModel.loadCities()
        advanceUntilIdle()
        assertEquals(listOf(away), state.cities)
        assertFalse(state.citiesFailed)
    }
}
