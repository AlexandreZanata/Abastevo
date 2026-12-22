package com.anpfuel.app.ui.vehicle

import com.anpfuel.app.notification.NotificationPermissionHandler
import com.anpfuel.application.usecase.vehicle.GetVehicleAdmissionStatusUseCase
import com.anpfuel.application.usecase.vehicle.ListVehiclesUseCase
import com.anpfuel.application.usecase.vehicle.SaveVehicleResult
import com.anpfuel.application.usecase.vehicle.SaveVehicleUseCase
import com.anpfuel.domain.model.Vehicle
import com.anpfuel.domain.valueobject.DomainId
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.Propulsion
import com.anpfuel.domain.valueobject.TankCapacity
import com.anpfuel.domain.valueobject.VehiclePriceSource
import com.anpfuel.domain.vehicleeconomy.DatedReference
import com.anpfuel.domain.vehicleeconomy.FuelEconomyCatalog
import com.anpfuel.domain.vehicleeconomy.FuelEconomyModel
import com.anpfuel.domain.vehicleeconomy.ModelFuel
import com.anpfuel.domain.vehicleeconomy.ModelPropulsion
import com.anpfuel.domain.vehicleeconomy.OfficialModel
import com.anpfuel.domain.vehicleeconomy.ReferenceSource
import com.anpfuel.domain.vehicleeconomy.RoadEfficiency
import com.anpfuel.domain.vehicleeconomy.VehicleConsumption
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.every
import io.mockk.mockk
import io.mockk.slot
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

/** B-BR-ROAD-07 in the vehicle form. */
@OptIn(ExperimentalCoroutinesApi::class)
class VehicleConsumptionViewModelTest {

    private val dispatcher = StandardTestDispatcher()
    private val pt = Locale("pt", "BR")
    private val list = mockk<ListVehiclesUseCase>()
    private val save = mockk<SaveVehicleUseCase>()
    private val admission = mockk<GetVehicleAdmissionStatusUseCase>()
    private val permissions = mockk<NotificationPermissionHandler>()
    private val source = mockk<ReferenceSource<FuelEconomyCatalog>>()

    private fun model(id: String, version: String, propulsion: ModelPropulsion, fuel: ModelFuel, mjKm: Int? = null) = FuelEconomyModel(
        id = id, category = "Compacto", brand = "HYUNDAI", model = "HB20", version = version, engine = "1.0", transmission = "M-5",
        propulsion = propulsion, fuel = fuel, ethanolCity = if (fuel == ModelFuel.FLEX) 99 else null,
        ethanolHighway = if (fuel == ModelFuel.FLEX) 107 else null, gasolineCity = if (mjKm == null) 133 else null,
        gasolineHighway = if (mjKm == null) 154 else null, mjKm = mjKm, rangeKm = null,
    )

    private val sense = model("sense", "Sense", ModelPropulsion.COMBUSTION, ModelFuel.FLEX)
    private val diesel = model("diesel", "Diesel", ModelPropulsion.COMBUSTION, ModelFuel.DIESEL)
    private val electric = model("electric", "EV", ModelPropulsion.ELECTRIC, ModelFuel.ELECTRIC, mjKm = 41)
    private val catalog = FuelEconomyCatalog("2026", "https://www.gov.br/inmetro", listOf(sense, diesel, electric))
    private val official = VehicleConsumption(
        ethanol = RoadEfficiency(99, 107), gasoline = RoadEfficiency(133, 154),
        official = OfficialModel("sense", "HYUNDAI HB20 Sense", "2026"),
    )

    private lateinit var viewModel: VehicleViewModel

    @BeforeEach
    fun setUp() {
        Dispatchers.setMain(dispatcher)
        every { permissions.hasPostNotificationsPermission() } returns true
        coEvery { list() } returns emptyList()
        coEvery { save(any()) } answers { SaveVehicleResult(vehicle = firstArg(), events = emptyList()) }
        coEvery { source.local() } returns DatedReference(catalog, null)
        coEvery { source.refresh() } returns null
        viewModel = VehicleViewModel(
            listVehiclesUseCase = list,
            saveVehicleUseCase = save,
            deleteVehicleUseCase = mockk(),
            getStationPricesUseCase = mockk(),
            configurePriceDropAlertUseCase = mockk(relaxed = true),
            getVehicleAdmissionStatusUseCase = admission,
            notificationPermissionHandler = permissions,
            vehiclePhotoStore = mockk(relaxed = true),
            fuelEconomy = source,
        )
        viewModel.photoIoDispatcher = dispatcher
        viewModel.searchDispatcher = dispatcher
    }

    @AfterEach fun tearDown() = Dispatchers.resetMain()

    private fun saved(): Vehicle {
        val vehicle = slot<Vehicle>()
        coVerify(exactly = 1) { save(capture(vehicle)) }
        return vehicle.captured
    }

    private fun newCar() {
        viewModel.startAddVehicle()
        viewModel.onDisplayNameChanged("HB20")
        viewModel.onTankCapacityChanged("50")
    }

    @Test
    fun `picking the exact version saves its published values and its name`() = runTest(dispatcher) {
        newCar()
        viewModel.openModelSearch()
        advanceUntilIdle()
        viewModel.onModelQueryChanged("hb20")
        advanceUntilIdle()
        assertEquals(listOf(sense), viewModel.uiState.value.modelSearch?.results)
        assertEquals("2026", viewModel.uiState.value.modelSearch?.edition)

        viewModel.onModelPicked(sense, pt)
        assertNull(viewModel.uiState.value.modelSearch)
        assertEquals("9,9", viewModel.uiState.value.form.consumption.inputs[ConsumptionField.ETHANOL_CITY])

        viewModel.saveVehicle(pt)
        advanceUntilIdle()
        assertEquals(official, saved().consumption)
    }

    @Test
    fun `retyping one value makes the numbers the person's own`() = runTest(dispatcher) {
        newCar()
        viewModel.openModelSearch()
        advanceUntilIdle()
        viewModel.onModelPicked(sense, pt)
        viewModel.onConsumptionTyped(ConsumptionField.ETHANOL_CITY, "9.5")

        viewModel.saveVehicle(pt)
        advanceUntilIdle()
        assertEquals(official.copy(ethanol = RoadEfficiency(95, 107), official = null), saved().consumption)
    }

    @Test
    fun `consumption is optional and an impossible value stops the save`() = runTest(dispatcher) {
        newCar()
        viewModel.onConsumptionTyped(ConsumptionField.GASOLINE_CITY, "0,2")
        viewModel.saveVehicle(pt)
        advanceUntilIdle()
        assertEquals(VehicleFormValidationError.CONSUMPTION_INVALID, viewModel.uiState.value.form.validationErrorKey)
        assertEquals(setOf(ConsumptionField.GASOLINE_CITY), viewModel.uiState.value.form.consumption.invalid())
        coVerify(exactly = 0) { save(any()) }

        viewModel.onConsumptionCleared()
        viewModel.saveVehicle(pt)
        advanceUntilIdle()
        assertNull(saved().consumption)
    }

    @Test
    fun `editing keeps the stored version and a new propulsion drops what it cannot use`() = runTest(dispatcher) {
        val car = Vehicle.create(
            displayName = "HB20", tankCapacity = TankCapacity.of(50.0), fuelProduct = FuelProduct.GASOLINE_REGULAR,
            priceSource = VehiclePriceSource.cheapest(), id = DomainId.generate(), consumption = official,
        )
        coEvery { list() } returns listOf(car)
        viewModel.load()
        advanceUntilIdle()

        viewModel.startEditVehicle(car.id, pt)
        assertEquals(official, viewModel.uiState.value.form.consumption.toConsumption())
        viewModel.onFuelProductSelected(FuelProduct.DIESEL_S10, pt)
        assertTrue(viewModel.uiState.value.form.consumption.isEmpty)
        assertNull(viewModel.uiState.value.form.consumption.official)

        viewModel.startEditVehicle(car.id, pt)
        viewModel.onPropulsionSelected(Propulsion.BEV)
        assertEquals(listOf(ConsumptionField.KWH), viewModel.uiState.value.form.consumptionFields)
        assertTrue(viewModel.uiState.value.form.consumption.isEmpty)
    }

    @Test
    fun `search offers only what the car can be`() = runTest(dispatcher) {
        newCar()
        viewModel.onPropulsionSelected(Propulsion.BEV)
        viewModel.openModelSearch()
        advanceUntilIdle()
        viewModel.onModelQueryChanged("hyundai")
        advanceUntilIdle()
        assertEquals(listOf(electric), viewModel.uiState.value.modelSearch?.results)

        viewModel.onModelPicked(electric, pt)
        assertEquals("11,4", viewModel.uiState.value.form.consumption.inputs[ConsumptionField.KWH])
    }

    @Test
    fun `a newer table replaces the shipped one while the search is open`() = runTest(dispatcher) {
        val newer = catalog.copy(edition = "2027", vehicles = listOf(sense.copy(id = "sense-27", ethanolCity = 101)))
        coEvery { source.refresh() } returns DatedReference(newer, 1L)
        newCar()
        viewModel.openModelSearch()
        viewModel.onModelQueryChanged("sense")
        advanceUntilIdle()

        assertEquals("2027", viewModel.uiState.value.modelSearch?.edition)
        assertEquals(listOf("sense-27"), viewModel.uiState.value.modelSearch?.results?.map { it.id })
    }

    @Test
    fun `without any table the search says so and typing still works`() = runTest(dispatcher) {
        coEvery { source.local() } returns null
        newCar()
        viewModel.openModelSearch()
        advanceUntilIdle()
        val search = requireNotNull(viewModel.uiState.value.modelSearch)
        assertFalse(search.loading)
        assertNull(search.edition)

        viewModel.closeModelSearch()
        viewModel.onConsumptionTyped(ConsumptionField.GASOLINE_HIGHWAY, "14")
        viewModel.saveVehicle(pt)
        advanceUntilIdle()
        assertEquals(VehicleConsumption(gasoline = RoadEfficiency(null, 140)), saved().consumption)
    }

    @Test
    fun `a plug-in hybrid keeps its typed kWh next to the published km per litre`() {
        val fields = ConsumptionFields.of(Propulsion.PHEV, FuelProduct.GASOLINE_REGULAR)
        val plugIn = model("song", "DM", ModelPropulsion.PLUGIN_HYBRID, ModelFuel.GASOLINE)
        val state = ConsumptionFormState().typed(ConsumptionField.KWH, "15,2").picked(plugIn, "2026", fields, pt)

        val consumption = requireNotNull(state.toConsumption())
        assertEquals(152, consumption.kwhPer100KmTenths)
        assertEquals("song", consumption.official?.id)
        assertEquals("song", state.typed(ConsumptionField.KWH, "16").official?.id)
        assertNull(state.typed(ConsumptionField.GASOLINE_CITY, "16").official)
    }
}
