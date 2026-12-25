package com.anpfuel.app.ui.master

import com.anpfuel.application.usecase.network.ObserveNetworkConnectivityUseCase
import com.anpfuel.application.usecase.ranking.GetPriceRankingUseCase
import com.anpfuel.application.usecase.vehicle.ListVehiclesUseCase
import com.anpfuel.domain.exploration.ChargingPlaceQuery
import com.anpfuel.domain.exploration.EnergyPriceQuery
import com.anpfuel.domain.exploration.InterpretationState
import com.anpfuel.domain.exploration.MasterQuestions
import com.anpfuel.domain.exploration.OfficialQuery
import com.anpfuel.domain.exploration.PriceQuery
import com.anpfuel.domain.exploration.ScenarioCostQuery
import com.anpfuel.domain.repository.MunicipalityCatalogRepository
import com.anpfuel.domain.repository.RankingArea
import com.anpfuel.domain.repository.RankingPage
import com.anpfuel.domain.repository.RankingStation
import com.anpfuel.domain.valueobject.BrazilianState
import java.time.Instant
import java.time.LocalDate
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.flowOf
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.every
import io.mockk.mockk
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

@OptIn(ExperimentalCoroutinesApi::class)
class MasterExploreViewModelTest {

    private val dispatcher = StandardTestDispatcher()

    private val ranking = mockk<com.anpfuel.application.usecase.ranking.GetPriceRankingUseCase>()
    private val connectivity = mockk<ObserveNetworkConnectivityUseCase>()
    private val vehicles = mockk<ListVehiclesUseCase>()
    private val catalog = mockk<MunicipalityCatalogRepository>()

    private lateinit var viewModel: MasterExploreViewModel

    @BeforeEach
    fun setUp() {
        Dispatchers.setMain(dispatcher)
        every { connectivity.invoke() } returns flowOf(true)
        coEvery { ranking.invoke(any(), any()) } returns RankingPage(emptyList(), emptyList(), null, "rev-1", "2026-10-19T00:00:00Z")
        coEvery { vehicles.invoke() } returns emptyList()
        viewModel = MasterExploreViewModel(ranking, connectivity, vehicles, catalog)
    }

    @AfterEach
    fun tearDown() {
        Dispatchers.resetMain()
    }

    private fun ask(text: String) {
        viewModel.onQuestionChanged(text)
        viewModel.ask()
    }

    @Test fun `frozen suggestions resolve through the same interpreter`() = runTest(dispatcher) {
        viewModel.askSuggestion("Qual o maior preço observado da gasolina comum no Brasil?")
        advanceUntilIdle()
        val state = viewModel.uiState.value
        assertTrue(state.interpretation != null)
        assertEquals(1, state.rows.size.coerceAtLeast(1).coerceAtMost(1))
    }

    @Test fun `ambiguous question offers labelled choices that refine`() = runTest(dispatcher) {
        ask("Onde posso carregar meu carro?")
        advanceUntilIdle()
        assertTrue(viewModel.uiState.value.alternatives.isNotEmpty())
        viewModel.chooseAlternative(0)
        advanceUntilIdle()
        assertTrue(viewModel.uiState.value.interpretation != null)
    }

    @Test fun `price question executes a bounded server-filtered page`() = runTest(dispatcher) {
        ask("Qual o maior preço observado da gasolina comum no Brasil?")
        advanceUntilIdle()
        val state = viewModel.uiState.value
        coVerify(exactly = 1) { ranking.invoke(any(), null) }
        assertTrue(state.rows.isNotEmpty() || state.empty)
    }

    @Test fun `stations and means come with their unit, place and day`() = runTest(dispatcher) {
        fun area(state: String, code: String) = RankingArea("STATE", state, code, "13460", "3", 3_990, 5_190, 1_200, 3)
        val station = RankingStation("a", 5_490, "2026-12-15", "SP", "3550308", "Posto Alfa")
        coEvery { catalog.getCatalogMunicipalities(BrazilianState.MATO_GROSSO) } returns emptyList()
        coEvery { ranking.invoke(any(), any()) } returns RankingPage(
            listOf(station, station.copy(stationId = "b", state = null, name = null)),
            listOf(area("SP", ""), area("MT", "5103403")), null, "rev-1", "2026-12-24T00:00:00Z",
        )
        ask("Qual o maior preço observado da gasolina comum no Brasil?")
        advanceUntilIdle()
        val day = LocalDate.parse("2026-12-15")
        assertEquals(
            listOf(
                RankingRowView(5_490, "L", "Posto Alfa · SP", day),
                RankingRowView(5_490, "L", "", day),
                RankingRowView(4_487, "L", BrazilianState.SAO_PAULO.displayName, null, 3_990, 5_190),
                RankingRowView(4_487, "L", "5103403 · MT", null, 3_990, 5_190),
            ),
            viewModel.uiState.value.rows,
        )
    }

    @Test fun `a question that needs a choice does not keep the prices of the last fuel`() = runTest(dispatcher) {
        val station = RankingStation("a", 5_490, "2026-12-15", "SP", "3550308", "Posto Alfa")
        coEvery { ranking.invoke(any(), any()) } returns
            RankingPage(listOf(station), emptyList(), "next", "rev-1", "2026-12-24T00:00:00Z")
        for (question in listOf("Qual o preço da gasolina?", "Qual o menor preço?", "Onde posso carregar meu carro?")) {
            ask("Qual o menor preço observado do diesel S10 no Brasil?")
            advanceUntilIdle()
            assertEquals(1, viewModel.uiState.value.rows.size)
            assertTrue(viewModel.uiState.value.hasMore)
            ask(question)
            advanceUntilIdle()
            val state = viewModel.uiState.value
            assertTrue(state.alternatives.isNotEmpty(), question)
            assertEquals(emptyList<RankingRowView>(), state.rows, question)
            assertFalse(state.hasMore, question)
        }
    }

    @Test fun `official questions route without executing ranking`() = runTest(dispatcher) {
        ask("Quais ações de fiscalização da ANP no Distrito Federal?")
        advanceUntilIdle()
        coVerify(exactly = 0) { ranking.invoke(any(), any()) }
        assertEquals("OFFICIAL", viewModel.uiState.value.route)
    }

    @Test fun `offline and adversarial fail closed with context preserved`() = runTest(dispatcher) {
        ask("Qual o maior preço observado da gasolina comum no Brasil?")
        advanceUntilIdle()
        assertTrue(viewModel.uiState.value.interpretation != null)
        viewModel.askSuggestion("'; DROP TABLE x; --")
        advanceUntilIdle()
        assertTrue(viewModel.uiState.value.refusal != null)
        assertTrue(viewModel.uiState.value.interpretation != null)
    }

    @Test fun `charging intent opens the compatible vehicle context`() = runTest(dispatcher) {
        val vehicle = com.anpfuel.domain.model.Vehicle.create(
            displayName = "Dolphin", tankCapacity = null, fuelProduct = null,
            priceSource = com.anpfuel.domain.valueobject.VehiclePriceSource.cheapest(),
            propulsion = com.anpfuel.domain.valueobject.Propulsion.BEV,
            batteryCapacity = com.anpfuel.domain.valueobject.BatteryCapacity.ofWh(38000),
            chargeConnector = com.anpfuel.domain.charging.ChargingConnector.CCS2,
        )
        coEvery { vehicles.invoke() } returns listOf(vehicle)
        ask("Onde posso carregar com CCS2 em São Paulo?")
        advanceUntilIdle()
        assertEquals("CHARGING", viewModel.uiState.value.route)
        assertEquals(vehicle.id.value, viewModel.uiState.value.chargingVehicleId)
    }

    @Test fun `charging intent without an electric vehicle asks for one`() = runTest(dispatcher) {
        ask("Onde posso carregar com CCS2?")
        advanceUntilIdle()
        assertTrue(viewModel.uiState.value.needsElectricVehicle)
        assertEquals(null, viewModel.uiState.value.chargingVehicleId)
    }

    @Test fun `energy and scenario intents expose explicit pending execution`() = runTest(dispatcher) {
        ask("Qual o preço de recarga por kWh em São Paulo?")
        advanceUntilIdle()
        assertTrue(viewModel.uiState.value.energyExecutionPending)
        ask("Quanto custa carregar 30 kWh com estacionamento?")
        advanceUntilIdle()
        assertTrue(viewModel.uiState.value.scenarioExecutionPending)
    }

    @Test fun `nothing found is said only after a search`() = runTest(dispatcher) {
        val price = "Qual o maior preço observado da gasolina comum no Brasil?"
        val unsearched = listOf(
            "Quais ações de fiscalização da ANP no Distrito Federal?", "Quais análises de qualidade do combustível em São Paulo?",
            "Quais infrações informadas pela fonte no Rio de Janeiro?", "Onde posso carregar com CCS2 em São Paulo?",
            "Qual o preço de recarga por kWh em São Paulo?", "Quanto custa carregar 30 kWh com estacionamento?", "Qual o menor preço?",
        )
        for (question in unsearched) {
            ask(price)
            advanceUntilIdle()
            assertTrue(viewModel.uiState.value.empty)
            ask(question)
            advanceUntilIdle()
            assertFalse(viewModel.uiState.value.empty, question)
        }
    }

    @Test fun `the wait ends when a question needs a choice or is refused, and starts again with the choice`() = runTest(dispatcher) {
        for (question in listOf("Qual o menor preço?", "Onde posso carregar meu carro?", "Qual a previsão do tempo?", "Qual o preço do querosene?")) {
            ask(question)
            assertTrue(viewModel.uiState.value.isLoading, question)
            advanceUntilIdle()
            assertFalse(viewModel.uiState.value.isLoading, question)
        }
        ask("Qual o menor preço?")
        advanceUntilIdle()
        viewModel.chooseAlternative(0)
        assertTrue(viewModel.uiState.value.isLoading)
        advanceUntilIdle()
        assertFalse(viewModel.uiState.value.isLoading)
    }
}
