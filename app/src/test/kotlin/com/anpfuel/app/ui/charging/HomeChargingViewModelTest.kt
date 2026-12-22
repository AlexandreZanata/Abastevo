package com.anpfuel.app.ui.charging

import com.anpfuel.application.usecase.vehicle.ListVehiclesUseCase
import com.anpfuel.domain.energy.EnergyDistributor
import com.anpfuel.domain.energy.EnergyFlag
import com.anpfuel.domain.energy.HomeEnergyChoice
import com.anpfuel.domain.energy.HomeEnergyChoiceStore
import com.anpfuel.domain.energy.HomeEnergyPrice
import com.anpfuel.domain.energy.HomeEnergyReference
import com.anpfuel.domain.model.Vehicle
import com.anpfuel.domain.valueobject.BatteryCapacity
import com.anpfuel.domain.valueobject.DomainId
import com.anpfuel.domain.valueobject.Propulsion
import com.anpfuel.domain.valueobject.VehiclePriceSource
import com.anpfuel.domain.vehicleeconomy.DatedReference
import com.anpfuel.domain.vehicleeconomy.ReferenceSource
import com.anpfuel.domain.vehicleeconomy.VehicleConsumption
import io.mockk.coEvery
import io.mockk.mockk
import java.util.Locale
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

/** B-BR-ROAD-10 screen behavior. */
@OptIn(ExperimentalCoroutinesApi::class)
class HomeChargingViewModelTest {

    private class MemoryChoice(var choice: HomeEnergyChoice = HomeEnergyChoice(null, null)) : HomeEnergyChoiceStore {
        override fun load() = choice
        override fun save(choice: HomeEnergyChoice) { this.choice = choice }
    }

    private val dispatcher = StandardTestDispatcher()
    private val pt = Locale("pt", "BR")
    private val copel = EnergyDistributor("copel", "Copel-DIS", null, 6_750, null, null, null)
    private val reference = HomeEnergyReference(EnergyFlag("Amarela", "2026-12", 189), listOf(copel))
    private val car = Vehicle.create(
        displayName = "Dolphin", tankCapacity = null, fuelProduct = null, priceSource = VehiclePriceSource.cheapest(),
        propulsion = Propulsion.BEV, batteryCapacity = BatteryCapacity.ofWh(38_000), id = DomainId.generate(),
        consumption = VehicleConsumption(kwhPer100KmTenths = 114),
    )
    private val vehicles = mockk<ListVehiclesUseCase>()
    private val source = mockk<ReferenceSource<HomeEnergyReference>>()
    private val choices = MemoryChoice()

    @BeforeEach
    fun setUp() {
        Dispatchers.setMain(dispatcher)
        coEvery { vehicles() } returns listOf(car)
        coEvery { source.local() } returns DatedReference(reference, 1L)
        coEvery { source.refresh() } returns null
    }

    @AfterEach fun tearDown() = Dispatchers.resetMain()

    @Test
    fun `nothing is priced until the person chooses, and the choice is kept`() = runTest(dispatcher) {
        val model = HomeChargingViewModel(vehicles, source, choices)
        model.load(car.id, pt)
        advanceUntilIdle()
        assertNull(model.state.value.price)
        assertEquals(38_000L, model.state.value.batteryWh)
        assertEquals(114, model.state.value.kwhPer100KmTenths)

        model.onDistributorPicked("copel")
        assertEquals(HomeEnergyPrice.Reference(6_939, copel, reference.flag), model.state.value.price)
        assertEquals("copel", choices.choice.distributorId)
    }

    @Test
    fun `the bill value wins, survives an unfinished number and leaves when cleared`() = runTest(dispatcher) {
        choices.choice = HomeEnergyChoice("copel", 9_500)
        val model = HomeChargingViewModel(vehicles, source, choices)
        model.load(car.id, pt)
        advanceUntilIdle()
        assertEquals("0,95", model.state.value.billInput)
        assertEquals(HomeEnergyPrice.Bill(9_500), model.state.value.price)

        model.onBillChanged("1,")
        assertTrue(model.state.value.billInvalid)
        assertEquals(9_500, choices.choice.billE4)

        model.onBillChanged("1,02")
        assertFalse(model.state.value.billInvalid)
        assertEquals(HomeEnergyPrice.Bill(10_200), model.state.value.price)

        model.onBillChanged("")
        assertEquals(6_939, model.state.value.price?.e4)
        assertNull(choices.choice.billE4)
    }

    @Test
    fun `without the table the bill value still works`() = runTest(dispatcher) {
        coEvery { source.local() } returns null
        val model = HomeChargingViewModel(vehicles, source, choices)
        model.load(car.id, pt)
        advanceUntilIdle()
        assertFalse(model.state.value.loading)
        assertNull(model.state.value.reference)

        model.onBillChanged("0,95")
        assertEquals(HomeEnergyPrice.Bill(9_500), model.state.value.price)
    }
}
