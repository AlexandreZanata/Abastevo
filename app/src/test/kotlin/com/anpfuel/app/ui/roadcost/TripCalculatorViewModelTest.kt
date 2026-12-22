package com.anpfuel.app.ui.roadcost

import androidx.lifecycle.SavedStateHandle
import com.anpfuel.application.port.StoreQueryResult
import com.anpfuel.application.port.TripPlan
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.application.usecase.premium.GetPremiumStatusUseCase
import com.anpfuel.application.usecase.premium.LoadPublicStorePlansUseCase
import com.anpfuel.application.usecase.roadcost.EstimateRouteFuelUseCase
import com.anpfuel.application.usecase.roadcost.RouteFuelBasis
import com.anpfuel.application.usecase.roadcost.RouteFuelEstimate
import com.anpfuel.application.usecase.roadcost.RouteTolls
import com.anpfuel.domain.portable.PortableAuth
import com.anpfuel.domain.premium.PremiumState
import com.anpfuel.domain.premium.PremiumStatus
import com.anpfuel.domain.premium.PremiumStatusException
import com.anpfuel.domain.premium.PremiumStatusSnapshot
import com.anpfuel.domain.roadcost.NoRoadRoute
import com.anpfuel.domain.roadcost.RoadCity
import com.anpfuel.domain.roadcost.RoadCostRepository
import com.anpfuel.domain.roadcost.RoadCostUnavailable
import com.anpfuel.domain.roadcost.RoadOperatorDirectory
import com.anpfuel.domain.roadcost.RoadTrip
import com.anpfuel.domain.roadcost.TollCatalog
import com.anpfuel.domain.roadcost.TollVehicleClass
import com.anpfuel.domain.roadcost.TripEnergy
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.PriceAmount
import com.anpfuel.domain.valueobject.SurveyWeek
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.every
import io.mockk.mockk
import java.io.IOException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNotNull
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

/** B-BR-ROAD-05 and B-BR-ROAD-12. */
@OptIn(ExperimentalCoroutinesApi::class)
class TripCalculatorViewModelTest {
    private val dispatcher = StandardTestDispatcher()
    private val curitiba = RoadCity("4106902", "Curitiba", "PR")
    private val saoPaulo = RoadCity("3550308", "São Paulo", "SP")
    private val status = PremiumStatus(
        1, PremiumState.ACTIVE, "paid", setOf("professional.report"), "2099-01-01T00:00:00Z", true, true, "",
    )
    private val sessions = mockk<AuthSessionStore> {
        every { load() } returns PortableAuth.Session("family", "owner", "access", "refresh", 1, 2)
    }
    private val premium = mockk<GetPremiumStatusUseCase> {
        coEvery { this@mockk.invoke() } returns PremiumStatusSnapshot("owner", status)
    }
    private val plans = mockk<LoadPublicStorePlansUseCase> {
        coEvery { this@mockk.invoke() } returns StoreQueryResult.Ok(emptyList())
    }
    private val fuel = mockk<EstimateRouteFuelUseCase> { coEvery { this@mockk.invoke(any()) } returns null }
    private val repository = mockk<RoadCostRepository> {
        coEvery { cities() } returns listOf(curitiba, saoPaulo)
        coEvery { operators() } returns RoadOperatorDirectory(null, emptyList(), emptyList(), 30)
        coEvery { tolls() } returns TollCatalog(null, "OSM", emptyList())
        coEvery { trip(curitiba.ibge, saoPaulo.ibge) } returns
            RoadTrip(curitiba, saoPaulo, 400_000, 1, listOf("BR-116"), listOf("PR"), listOf(pricedToll("a", 1_000)))
        coEvery { trip(saoPaulo.ibge, curitiba.ibge) } returns
            RoadTrip(saoPaulo, curitiba, 410_000, 1, listOf("BR-116"), listOf("SP"), listOf(pricedToll("b", 300)))
    }
    private val preferences = FakeRoadCostPreferences()
    private val planned = PlannedRouteHolder()
    private val typed = TripPlan(
        from = curitiba, to = saoPaulo, highwayConsumption = "10", price = "6", food = "50", people = "2",
    )

    @BeforeEach
    fun setUp() = Dispatchers.setMain(dispatcher)

    @AfterEach
    fun tearDown() = Dispatchers.resetMain()

    private fun viewModel(fromRoute: Boolean = false) = TripCalculatorViewModel(
        SavedStateHandle(mapOf("fromRoute" to fromRoute)), planned, repository, preferences, fuel, sessions, premium, plans,
    )

    @Test
    fun `two cities give the whole cost of the trip`() = runTest(dispatcher) {
        preferences.tripPlan = typed
        val vm = viewModel()
        vm.refreshAccess()
        advanceUntilIdle()
        vm.calculate()
        advanceUntilIdle()

        val cost = checkNotNull(vm.ui.value.result).cost
        assertEquals(24_000L, cost.energyCentavos)
        assertEquals(1_000L, cost.tollCentavos)
        assertEquals(30_000L, cost.totalCentavos)
        assertEquals(15_000L, cost.centavosPerPerson)
        assertEquals(listOf("BR-116"), vm.ui.value.result?.roads)
    }

    @Test
    fun `a round trip asks for the way back instead of doubling the tolls`() = runTest(dispatcher) {
        preferences.tripPlan = typed.copy(roundTrip = true)
        val vm = viewModel()
        vm.refreshAccess()
        advanceUntilIdle()
        vm.calculate()
        advanceUntilIdle()

        val cost = checkNotNull(vm.ui.value.result).cost
        assertEquals(810_000L, cost.distanceMeters)
        assertEquals(1_300L, cost.tollCentavos)
    }

    @Test
    fun `the route on the map stays on the device`() = runTest(dispatcher) {
        planned.route = PlannedRoute(
            "Aqui", "Lá", 100_000,
            RouteTolls(listOf(pricedToll("a", 1_000)), listOf(pricedToll("b", 300)), null, "OSM", true),
        )
        preferences.tollVehicleClass = TollVehicleClass.CAR_TRAILER_4_AXLES
        preferences.tripPlan = typed.copy(roundTrip = true)
        val vm = viewModel(fromRoute = true)
        vm.refreshAccess()
        advanceUntilIdle()
        assertEquals(TripSource.ROUTE, vm.ui.value.source)
        vm.calculate()
        advanceUntilIdle()

        val cost = checkNotNull(vm.ui.value.result).cost
        assertEquals(200_000L, cost.distanceMeters)
        assertEquals(2_600L, cost.tollCentavos)
        coVerify(exactly = 0) { repository.trip(any(), any()) }
        coVerify(exactly = 0) { repository.cities() }
    }

    @Test
    fun `only a current grant opens the calculator`() = runTest(dispatcher) {
        preferences.tripPlan = typed
        val vm = viewModel()
        coEvery { premium() } returns PremiumStatusSnapshot("owner", status.copy(state = PremiumState.EXPIRED, capabilities = emptySet()))
        vm.refreshAccess()
        advanceUntilIdle()
        assertEquals(TripAccess.LOCKED, vm.ui.value.access)
        vm.calculate()
        advanceUntilIdle()
        assertNull(vm.ui.value.result)
        coVerify(exactly = 0) { repository.trip(any(), any()) }

        coEvery { premium() } throws IOException("offline")
        vm.refreshAccess()
        advanceUntilIdle()
        assertEquals(TripAccess.OFFLINE, vm.ui.value.access)

        coEvery { premium() } throws PremiumStatusException.Denied("denied")
        vm.refreshAccess()
        advanceUntilIdle()
        assertEquals(TripAccess.LOCKED, vm.ui.value.access)

        every { sessions.load() } returns null
        vm.refreshAccess()
        advanceUntilIdle()
        assertEquals(TripAccess.SIGNED_OUT, vm.ui.value.access)
    }

    @Test
    fun `problems are named and an edit clears the old result`() = runTest(dispatcher) {
        val vm = viewModel()
        vm.refreshAccess()
        advanceUntilIdle()
        vm.calculate()
        assertEquals(setOf(TripField.HIGHWAY_CONSUMPTION, TripField.PRICE), vm.ui.value.invalid)

        vm.edit { typed.copy(to = curitiba) }
        vm.calculate()
        assertEquals(TripProblem.CITIES, vm.ui.value.problem)

        coEvery { repository.trip(any(), any()) } throws NoRoadRoute()
        vm.edit { typed }
        vm.calculate()
        advanceUntilIdle()
        assertEquals(TripProblem.NO_ROUTE, vm.ui.value.problem)

        coEvery { repository.trip(any(), any()) } throws RoadCostUnavailable()
        vm.calculate()
        advanceUntilIdle()
        assertEquals(TripProblem.UNAVAILABLE, vm.ui.value.problem)
        assertEquals(typed, preferences.tripPlan)

        vm.edit { it.copy(people = "3") }
        assertNull(vm.ui.value.problem)
    }

    @Test
    fun `a saved vehicle fills an empty form and says so`() = runTest(dispatcher) {
        coEvery { fuel(any()) } returns RouteFuelEstimate(
            vehicleName = "Gol", fuelProduct = FuelProduct.ETHANOL, kmPerLitre = "8.5", unitPrice = PriceAmount.of("4.20"),
            municipality = "Curitiba", surveyWeek = SurveyWeek.fromIsoDates("2026-06-07", "2026-06-13"), centavos = 1,
        )
        val vm = viewModel()
        vm.refreshAccess()
        advanceUntilIdle()

        val plan = vm.ui.value.plan
        assertEquals(TripEnergy.ETHANOL, plan.energy)
        assertEquals("8,5", plan.highwayConsumption)
        assertEquals("4,20", plan.price)
        assertNotNull(vm.ui.value.prefilledFrom)

        vm.selectEnergy(TripEnergy.GASOLINE)
        assertEquals("", vm.ui.value.plan.price)
        assertNull(vm.ui.value.prefilledFrom)
    }

    @Test
    fun `the car's city and highway values start the form but never replace typing`() = runTest(dispatcher) {
        coEvery { fuel(any()) } returns RouteFuelEstimate(
            vehicleName = "Virtus", fuelProduct = FuelProduct.GASOLINE_REGULAR, kmPerLitre = "14.7",
            unitPrice = PriceAmount.of("6.20"), municipality = "Curitiba",
            surveyWeek = SurveyWeek.fromIsoDates("2026-06-07", "2026-06-13"), centavos = 1,
            basis = RouteFuelBasis.HIGHWAY, cityKmPerLitre = "12.1", highwayKmPerLitre = "14.7",
        )
        val vm = viewModel()
        vm.refreshAccess()
        advanceUntilIdle()
        assertEquals("12,1" to "14,7", vm.ui.value.plan.let { it.cityConsumption to it.highwayConsumption })

        vm.edit { it.copy(cityConsumption = "9") }
        vm.refreshAccess()
        advanceUntilIdle()
        assertEquals("9", vm.ui.value.plan.cityConsumption)
    }
}
