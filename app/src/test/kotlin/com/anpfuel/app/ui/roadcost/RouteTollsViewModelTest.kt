package com.anpfuel.app.ui.roadcost

import com.anpfuel.application.port.RoadCostPreferences
import com.anpfuel.application.port.TripPlan
import com.anpfuel.application.usecase.roadcost.EstimateRouteFuelUseCase
import com.anpfuel.application.usecase.roadcost.FindRouteTollsUseCase
import com.anpfuel.application.usecase.roadcost.RouteTolls
import com.anpfuel.application.usecase.vehicle.ListVehiclesUseCase
import com.anpfuel.domain.model.Vehicle
import com.anpfuel.domain.roadcost.RoadCostRepository
import com.anpfuel.domain.roadcost.RoadOperatorDirectory
import com.anpfuel.domain.roadcost.Toll
import com.anpfuel.domain.roadcost.TollKind
import com.anpfuel.domain.roadcost.TollPriceStatus
import com.anpfuel.domain.roadcost.TollPrices
import com.anpfuel.domain.roadcost.TollVehicleClass
import com.anpfuel.domain.routing.NativeRoutePreview
import com.anpfuel.domain.routing.RoutePoint
import com.anpfuel.domain.valueobject.DomainId
import io.mockk.coEvery
import io.mockk.every
import io.mockk.mockk
import java.time.LocalDate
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
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

internal class FakeRoadCostPreferences : RoadCostPreferences {
    override var tollVehicleClass = TollVehicleClass.CAR
    override var tripPlan: TripPlan? = null
}

internal fun pricedToll(id: String, car: Long?, axle: Long? = car, weekendCar: Long? = null) = Toll(
    id = id, name = id, kind = TollKind.PLAZA, latitude = -25.0, longitude = -49.0,
    prices = TollPrices(car = car, axle = axle), weekendPrices = TollPrices(car = weekendCar),
    priceStatus = if (car == null) TollPriceStatus.UNKNOWN else TollPriceStatus.OFFICIAL,
)

@OptIn(ExperimentalCoroutinesApi::class)
class RouteTollsViewModelTest {
    private val dispatcher = StandardTestDispatcher()
    private val geometry = listOf(RoutePoint(-25.0, -49.0, ""), RoutePoint(-24.0, -49.0, ""))
    private val preview = NativeRoutePreview(110_000.4, 5_000, geometry, emptyList(), false)
    private val tolls = RouteTolls(
        outbound = listOf(pricedToll("a", 1_000, weekendCar = 1_500), pricedToll("b", null)),
        returning = listOf(pricedToll("c", 700)),
        generatedOn = null, attribution = "OSM", catalogAvailable = true,
    )
    private val find = mockk<FindRouteTollsUseCase> { coEvery { this@mockk.invoke(geometry) } returns tolls }
    private val fuel = mockk<EstimateRouteFuelUseCase> { coEvery { this@mockk.invoke(any()) } returns null }
    private val vehicles = mockk<ListVehiclesUseCase> { coEvery { this@mockk.invoke() } returns emptyList() }
    private val repository = mockk<RoadCostRepository> {
        coEvery { operators() } returns RoadOperatorDirectory(null, emptyList(), emptyList(), 30)
    }
    private val preferences = FakeRoadCostPreferences()
    private val planned = PlannedRouteHolder()

    @BeforeEach
    fun setUp() = Dispatchers.setMain(dispatcher)

    @AfterEach
    fun tearDown() = Dispatchers.resetMain()

    private fun viewModel(day: String = "2026-12-21") =
        RouteTollsViewModel(find, fuel, vehicles, repository, preferences, planned)
            .apply { today = { LocalDate.parse(day) } }

    @Test
    fun `the total covers the way there only and reaches the calculator`() = runTest(dispatcher) {
        val vm = viewModel()
        vm.onRoute(preview, "Aqui", "Lá")
        advanceUntilIdle()

        val ui = vm.ui.value
        assertEquals(1_000L, ui.summary?.totalCentavos)
        assertEquals(1, ui.summary?.unknown)
        assertEquals(30, ui.directory?.freeFlowDueDays)
        assertEquals(emptyList<ExpenseVehicle>(), ui.vehicles)
        assertEquals(PlannedRoute("Aqui", "Lá", 110_000, tolls), planned.route)
    }

    @Test
    fun `the vehicle class is remembered and prices the same tolls again`() = runTest(dispatcher) {
        val vm = viewModel()
        vm.onRoute(preview, "", "")
        advanceUntilIdle()
        vm.selectClass(TollVehicleClass.COMMERCIAL_3)

        assertEquals(3_000L, vm.ui.value.summary?.totalCentavos)
        assertEquals(TollVehicleClass.COMMERCIAL_3, preferences.tollVehicleClass)
        assertEquals(TollVehicleClass.COMMERCIAL_3, viewModel().ui.value.vehicleClass)
    }

    @Test
    fun `saturday uses the weekend price`() = runTest(dispatcher) {
        val vm = viewModel(day = "2026-12-19")
        vm.onRoute(preview, "", "")
        advanceUntilIdle()

        assertEquals(1_500L, vm.ui.value.summary?.totalCentavos)
    }

    @Test
    fun `closing the route forgets it`() = runTest(dispatcher) {
        val vm = viewModel()
        vm.onRoute(preview, "Aqui", "Lá")
        advanceUntilIdle()
        vm.onRoute(null, "", "")

        assertNull(vm.ui.value.summary)
        assertNull(planned.route)
    }

    @Test
    fun `a failed extra keeps the tolls`() = runTest(dispatcher) {
        coEvery { fuel(any()) } throws IllegalStateException("price table")
        coEvery { repository.operators() } throws IllegalStateException("catalog")
        val garage = mockk<Vehicle> {
            every { id } returns DomainId.from("eeeeeeee-5555-4555-8555-000000000001")
            every { displayName } returns "Gol"
        }
        coEvery { vehicles() } returns listOf(garage)
        val vm = viewModel()
        vm.onRoute(preview, "", "")
        advanceUntilIdle()

        assertEquals(1_000L, vm.ui.value.summary?.totalCentavos)
        assertNull(vm.ui.value.fuel)
        assertEquals(listOf(ExpenseVehicle("eeeeeeee-5555-4555-8555-000000000001", "Gol")), vm.ui.value.vehicles)
    }
}
