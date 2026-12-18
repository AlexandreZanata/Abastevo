package com.anpfuel.app.ui.vehicle

import com.anpfuel.app.notification.NotificationPermissionHandler
import com.anpfuel.application.usecase.alert.ConfigurePriceDropAlertUseCase
import com.anpfuel.application.usecase.price.GetStationPricesUseCase
import com.anpfuel.application.usecase.vehicle.DeleteVehicleUseCase
import com.anpfuel.application.usecase.vehicle.GetVehicleAdmissionStatusUseCase
import com.anpfuel.application.usecase.vehicle.ListVehiclesUseCase
import com.anpfuel.application.usecase.vehicle.SaveVehicleUseCase
import com.anpfuel.application.usecase.vehicle.VehicleAdmissionStatus
import com.anpfuel.domain.model.Vehicle
import com.anpfuel.domain.premium.AdmissionOutcome
import com.anpfuel.domain.premium.VehicleAdmissionRefused
import com.anpfuel.domain.repository.VehicleInUseByShift
import com.anpfuel.domain.rule.MaxRegisteredVehiclesRule
import com.anpfuel.domain.valueobject.DomainId
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.TankCapacity
import com.anpfuel.domain.valueobject.VehiclePriceSource
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.every
import io.mockk.mockk
import io.mockk.slot
import java.io.IOException
import java.util.Locale
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.TestScope
import kotlinx.coroutines.test.advanceUntilIdle
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.runCurrent
import kotlinx.coroutines.test.runTest
import kotlinx.coroutines.test.setMain
import kotlinx.coroutines.withContext
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

@OptIn(ExperimentalCoroutinesApi::class)
class VehicleViewModelTest {

    private val dispatcher = StandardTestDispatcher()

    private val listVehiclesUseCase = mockk<ListVehiclesUseCase>()
    private val saveVehicleUseCase = mockk<SaveVehicleUseCase>()
    private val deleteVehicleUseCase = mockk<DeleteVehicleUseCase>()
    private val getStationPricesUseCase = mockk<GetStationPricesUseCase>()
    private val configurePriceDropAlertUseCase = mockk<ConfigurePriceDropAlertUseCase>(relaxed = true)
    private val admissionStatusUseCase = mockk<GetVehicleAdmissionStatusUseCase>()
    private val notificationPermissionHandler = mockk<NotificationPermissionHandler>()
    private val vehiclePhotoStore = mockk<com.anpfuel.data.local.media.VehiclePhotoStore>(relaxed = true)

    private lateinit var viewModel: VehicleViewModel

    @BeforeEach
    fun setUp() {
        Dispatchers.setMain(dispatcher)
        coEvery { notificationPermissionHandler.hasPostNotificationsPermission() } returns true
        coEvery { admissionStatusUseCase.invoke() } returns com.anpfuel.application.usecase.vehicle.VehicleAdmissionStatus(0, com.anpfuel.domain.premium.AdmissionOutcome.ACCEPT)
        viewModel = VehicleViewModel(
            listVehiclesUseCase = listVehiclesUseCase,
            saveVehicleUseCase = saveVehicleUseCase,
            deleteVehicleUseCase = deleteVehicleUseCase,
            getStationPricesUseCase = getStationPricesUseCase,
            configurePriceDropAlertUseCase = configurePriceDropAlertUseCase,
        getVehicleAdmissionStatusUseCase = admissionStatusUseCase,
            notificationPermissionHandler = notificationPermissionHandler,
            vehiclePhotoStore = vehiclePhotoStore,
        )
        viewModel.photoIoDispatcher = dispatcher
    }

    @AfterEach
    fun tearDown() {
        Dispatchers.resetMain()
    }

    @Test
    fun loadPopulatesVehicleList() = runTest(dispatcher) {
        val vehicles = listOf(sampleVehicle("Gol"))
        coEvery { listVehiclesUseCase.invoke() } returns vehicles

        viewModel.load()
        advanceUntilIdle()

        assertEquals(vehicles, viewModel.uiState.value.vehicles)
        assertFalse(viewModel.uiState.value.isLoading)
        assertTrue(viewModel.uiState.value.canAddVehicle)
    }

    @Test
    fun loadSetsCanAddVehicleFalseWhenMaxReached() = runTest(dispatcher) {
        val vehicles = List(MaxRegisteredVehiclesRule.MAX_VEHICLES) { index ->
            sampleVehicle("Vehicle $index")
        }
        coEvery { listVehiclesUseCase.invoke() } returns vehicles

        viewModel.load()
        advanceUntilIdle()

        assertFalse(viewModel.uiState.value.canAddVehicle)
    }

    @Test
    fun startAddVehicleDoesNothingWhenMaxReached() = runTest(dispatcher) {
        val vehicles = List(MaxRegisteredVehiclesRule.MAX_VEHICLES) { index ->
            sampleVehicle("Vehicle $index")
        }
        coEvery { listVehiclesUseCase.invoke() } returns vehicles

        viewModel.load()
        advanceUntilIdle()
        viewModel.startAddVehicle()

        assertFalse(viewModel.uiState.value.showForm)
    }

    private fun withPlans(result: () -> com.anpfuel.application.port.StoreQueryResult<List<com.anpfuel.domain.premium.StorePlan>>): Pair<VehicleViewModel, () -> Int> {
        var calls = 0
        val plans = mockk<com.anpfuel.application.usecase.premium.LoadPublicStorePlansUseCase>()
        coEvery { plans.invoke() } answers { calls++; result() }
        val vm = VehicleViewModel(
            listVehiclesUseCase = listVehiclesUseCase,
            saveVehicleUseCase = saveVehicleUseCase,
            deleteVehicleUseCase = deleteVehicleUseCase,
            getStationPricesUseCase = getStationPricesUseCase,
            configurePriceDropAlertUseCase = configurePriceDropAlertUseCase,
            getVehicleAdmissionStatusUseCase = admissionStatusUseCase,
            notificationPermissionHandler = notificationPermissionHandler,
            vehiclePhotoStore = vehiclePhotoStore,
            loadPublicStorePlans = plans,
        )
        vm.photoIoDispatcher = dispatcher
        return vm to { calls }
    }

    private val monthlyTrial = com.anpfuel.domain.premium.StorePlan(
        "abastevo_premium", "monthly", "token", "R$ 9,90",
        com.anpfuel.domain.premium.StoreBillingPeriod(com.anpfuel.domain.premium.StoreBillingPeriod.PeriodUnit.MONTH, 1),
        hasOneMonthFreeTrial = true,
    )

    /** B-BR-STORE-15: the second-vehicle notice quotes Play's free month and price. */
    @Test
    fun premiumNoticeQuotesPlaysFreeMonthAndPrice() = runTest(dispatcher) {
        coEvery { listVehiclesUseCase.invoke() } returns listOf(sampleVehicle("Gol"))
        coEvery { admissionStatusUseCase.invoke() } returns VehicleAdmissionStatus(1, AdmissionOutcome.PREMIUM_REQUIRED)
        val (vm, calls) = withPlans { com.anpfuel.application.port.StoreQueryResult.Ok(listOf(monthlyTrial)) }
        vm.load()
        advanceUntilIdle()
        assertEquals(0, calls(), "plans load only when the notice shows")

        vm.startAddVehicle()
        advanceUntilIdle()
        assertTrue(vm.uiState.value.showPremiumRequired)
        assertEquals(com.anpfuel.app.ui.premium.PremiumTeaser("R$ 9,90", monthlyTrial.billingPeriod, freeMonth = true), vm.uiState.value.premiumTeaser)

        vm.dismissPremiumRequired()
        vm.startAddVehicle()
        advanceUntilIdle()
        assertEquals(1, calls(), "a quoted price is kept for the screen")
    }

    @Test
    fun premiumNoticeKeepsItsTextWithoutAPlayPlan() = runTest(dispatcher) {
        coEvery { listVehiclesUseCase.invoke() } returns listOf(sampleVehicle("Gol"))
        coEvery { admissionStatusUseCase.invoke() } returns VehicleAdmissionStatus(1, AdmissionOutcome.PREMIUM_REQUIRED)
        for (result in listOf<() -> com.anpfuel.application.port.StoreQueryResult<List<com.anpfuel.domain.premium.StorePlan>>>(
            { com.anpfuel.application.port.StoreQueryResult.Unavailable },
            { throw IOException("offline") },
        )) {
            val (vm, _) = withPlans(result)
            vm.load()
            advanceUntilIdle()
            vm.startAddVehicle()
            advanceUntilIdle()
            assertTrue(vm.uiState.value.showPremiumRequired)
            assertEquals(null, vm.uiState.value.premiumTeaser)
        }
    }

    @Test
    fun premiumRoundTripRechecksAndOpensTheNewFormOnlyWhenGranted() = runTest(dispatcher) {
        val vehicles = listOf(sampleVehicle("Gol"))
        coEvery { listVehiclesUseCase.invoke() } returns vehicles
        coEvery { admissionStatusUseCase.invoke() } returnsMany listOf(
            VehicleAdmissionStatus(1, AdmissionOutcome.PREMIUM_REQUIRED),
            VehicleAdmissionStatus(1, AdmissionOutcome.PREMIUM_REQUIRED),
            VehicleAdmissionStatus(1, AdmissionOutcome.PREMIUM_REQUIRED),
            VehicleAdmissionStatus(1, AdmissionOutcome.ACCEPT),
        )
        viewModel.load()
        advanceUntilIdle()
        coVerify(exactly = 0) { admissionStatusUseCase.invoke() }
        viewModel.startAddVehicle()
        advanceUntilIdle()
        assertTrue(viewModel.uiState.value.showPremiumRequired)
        viewModel.openPremiumForVehicle()
        viewModel.load()
        advanceUntilIdle()
        assertFalse(viewModel.uiState.value.showForm)
        assertFalse(viewModel.uiState.value.showPremiumRequired)
        viewModel.startAddVehicle()
        advanceUntilIdle()
        assertTrue(viewModel.uiState.value.showPremiumRequired)
        viewModel.openPremiumForVehicle()
        viewModel.load()
        advanceUntilIdle()
        assertTrue(viewModel.uiState.value.showForm)
        assertEquals(vehicles, viewModel.uiState.value.vehicles)
        coVerify(exactly = 0) { saveVehicleUseCase.invoke(any()) }
    }

    private fun TestScope.openPremiumFromGarage() {
        coEvery { listVehiclesUseCase() } returns listOf(sampleVehicle("Gol"))
        coEvery { admissionStatusUseCase() } returns VehicleAdmissionStatus(1, AdmissionOutcome.PREMIUM_REQUIRED)
        viewModel.load()
        advanceUntilIdle()
        viewModel.startAddVehicle()
        advanceUntilIdle()
        assertTrue(viewModel.uiState.value.showPremiumRequired)
        viewModel.openPremiumForVehicle()
    }

    @Test
    fun recreatingTheGarageDuringAdmissionResumesOnlyAfterTheReplacementCheck() = runTest(dispatcher) {
        openPremiumFromGarage()
        val first = CompletableDeferred<VehicleAdmissionStatus>()
        val replacement = CompletableDeferred<VehicleAdmissionStatus>()
        var checks = 0
        coEvery { admissionStatusUseCase() } coAnswers {
            if (++checks == 1) withContext(NonCancellable) { first.await() } else replacement.await()
        }
        viewModel.load()
        runCurrent()
        viewModel.load()
        runCurrent()
        first.complete(VehicleAdmissionStatus(1, AdmissionOutcome.ACCEPT))
        runCurrent()
        assertFalse(viewModel.uiState.value.showForm)
        assertTrue(viewModel.uiState.value.isLoading)
        replacement.complete(VehicleAdmissionStatus(1, AdmissionOutcome.ACCEPT))
        advanceUntilIdle()
        assertTrue(viewModel.uiState.value.showForm)
        assertFalse(viewModel.uiState.value.isLoading)
        viewModel.dismissForm()
        viewModel.load()
        advanceUntilIdle()
        assertFalse(viewModel.uiState.value.showForm)
        assertEquals(2, checks)
        coVerify(exactly = 0) { saveVehicleUseCase(any()) }
    }

    @Test
    fun retryAfterATemporaryAdmissionErrorCanResumeWithoutSubmitting() = runTest(dispatcher) {
        openPremiumFromGarage()
        coEvery { admissionStatusUseCase() } throws IOException("offline") andThen
            VehicleAdmissionStatus(1, AdmissionOutcome.ACCEPT)
        viewModel.load()
        advanceUntilIdle()
        assertTrue(viewModel.uiState.value.error != null)
        assertFalse(viewModel.uiState.value.showForm)
        viewModel.load()
        advanceUntilIdle()
        assertTrue(viewModel.uiState.value.showForm)
        assertEquals(null, viewModel.uiState.value.error)
        coVerify(exactly = 0) { saveVehicleUseCase(any()) }
    }

    @Test
    fun aRefusedReturnCannotOpenAFormOnALaterRefresh() = runTest(dispatcher) {
        openPremiumFromGarage()
        viewModel.load()
        advanceUntilIdle()
        coEvery { admissionStatusUseCase() } returns VehicleAdmissionStatus(1, AdmissionOutcome.ACCEPT)
        viewModel.load()
        advanceUntilIdle()
        assertFalse(viewModel.uiState.value.showForm)
        assertFalse(viewModel.uiState.value.showPremiumRequired)
        coVerify(exactly = 2) { admissionStatusUseCase() }
    }

    @Test
    fun aFullGarageClearsTheReturnRequestEvenIfAPlaceLaterOpens() = runTest(dispatcher) {
        openPremiumFromGarage()
        val full = List(MaxRegisteredVehiclesRule.MAX_VEHICLES) { sampleVehicle("Vehicle $it") }
        coEvery { listVehiclesUseCase() } returnsMany listOf(full, full.take(1))
        viewModel.load()
        advanceUntilIdle()
        assertFalse(viewModel.uiState.value.canAddVehicle)
        viewModel.load()
        advanceUntilIdle()
        assertTrue(viewModel.uiState.value.canAddVehicle)
        assertFalse(viewModel.uiState.value.showForm)
        coVerify(exactly = 1) { admissionStatusUseCase() }
    }

    @Test
    fun closingAHeldDraftDuringTheReturnCheckCannotReopenAnEmptyForm() = runTest(dispatcher) {
        coEvery { listVehiclesUseCase() } returns listOf(sampleVehicle("Gol"))
        viewModel.load()
        advanceUntilIdle()
        viewModel.startAddVehicle()
        advanceUntilIdle()
        assertTrue(viewModel.uiState.value.showForm)
        viewModel.onDisplayNameChanged("Civic")
        val delayed = CompletableDeferred<VehicleAdmissionStatus>()
        coEvery { admissionStatusUseCase() } coAnswers { delayed.await() }
        viewModel.openPremiumForVehicle()
        viewModel.load()
        runCurrent()
        viewModel.dismissForm()
        delayed.complete(VehicleAdmissionStatus(1, AdmissionOutcome.ACCEPT))
        advanceUntilIdle()
        assertFalse(viewModel.uiState.value.showForm)
        assertFalse(viewModel.uiState.value.isLoading)
        coVerify(exactly = 0) { saveVehicleUseCase(any()) }
    }

    @Test
    fun purchaseReturnResumesHeldDraftWithoutSubmittingOrClearingIt() = runTest(dispatcher) {
        coEvery { listVehiclesUseCase.invoke() } returns listOf(sampleVehicle("Gol"))
        coEvery { saveVehicleUseCase.invoke(any()) } throws VehicleAdmissionRefused(AdmissionOutcome.PREMIUM_REQUIRED)
        every { vehiclePhotoStore.savePhoto(any(), any()) } returns "draft.jpg"
        val photo = byteArrayOf(1, 2, 3)
        viewModel.load()
        advanceUntilIdle()
        viewModel.startAddVehicle()
        advanceUntilIdle()
        viewModel.onDisplayNameChanged("Civic")
        viewModel.onTankCapacityChanged("45")
        viewModel.onPhotoPicked(photo)
        viewModel.saveVehicle(Locale.US)
        viewModel.saveVehicle(Locale.US)
        advanceUntilIdle()
        assertTrue(viewModel.uiState.value.showPremiumRequired)
        coVerify(exactly = 1) { vehiclePhotoStore.deletePhoto(any()) }
        viewModel.openPremiumForVehicle()
        viewModel.load()
        advanceUntilIdle()
        assertFalse(viewModel.uiState.value.showPremiumRequired)
        assertTrue(viewModel.uiState.value.showForm)
        assertEquals("Civic", viewModel.uiState.value.form.displayName)
        assertEquals("45", viewModel.uiState.value.form.tankCapacityInput)
        assertTrue(photo.contentEquals(viewModel.uiState.value.form.pendingPhotoBytes))
        coVerify(exactly = 1) { saveVehicleUseCase.invoke(any()) }
    }

    @Test
    fun saveVehicleCallsUseCaseAndReloads() = runTest(dispatcher) {
        coEvery { listVehiclesUseCase.invoke() } returnsMany listOf(
            emptyList(),
            listOf(sampleVehicle("Gol")),
        )
        coEvery { saveVehicleUseCase.invoke(any()) } answers {
            com.anpfuel.application.usecase.vehicle.SaveVehicleResult(
                vehicle = firstArg(),
                events = emptyList(),
            )
        }

        viewModel.load()
        advanceUntilIdle()
        viewModel.startAddVehicle()
        viewModel.onDisplayNameChanged("Gol")
        viewModel.onTankCapacityChanged("50")
        viewModel.saveVehicle(Locale.US)
        advanceUntilIdle()

        coVerify(exactly = 1) { saveVehicleUseCase.invoke(any()) }
        coVerify(exactly = 1) { configurePriceDropAlertUseCase.invoke(updated = any(), previous = null) }
        coVerify(exactly = 2) { listVehiclesUseCase.invoke() }
        assertFalse(viewModel.uiState.value.showForm)
        assertEquals(1, viewModel.uiState.value.vehicles.size)
    }

    @Test
    fun deletingVehicleWithOpenShiftKeepsListAndPhotoAndExplainsHowToFinish() = runTest(dispatcher) {
        val vehicle = sampleVehicle("Gol").withPhotoPath("photo.jpg")
        coEvery { listVehiclesUseCase.invoke() } returns listOf(vehicle)
        coEvery { deleteVehicleUseCase.invoke(vehicle.id) } throws VehicleInUseByShift()
        viewModel.load()
        advanceUntilIdle()
        viewModel.requestDeleteVehicle(vehicle.id)
        viewModel.confirmDeleteVehicle()
        viewModel.confirmDeleteVehicle()
        advanceUntilIdle()

        val blocked = viewModel.uiState.value
        assertTrue(blocked.deleteBlockedByShift)
        assertFalse(blocked.showDeleteConfirm)
        assertEquals(null, blocked.vehicleToDelete)
        assertEquals(null, blocked.error)
        assertEquals(null, blocked.errorMessage)
        assertEquals(listOf(vehicle), blocked.vehicles)
        coVerify(exactly = 0) { vehiclePhotoStore.deletePhoto(any()) }
        viewModel.dismissDeleteConfirm()
        assertFalse(viewModel.uiState.value.deleteBlockedByShift)
        viewModel.confirmDeleteVehicle()
        advanceUntilIdle()
        coVerify(exactly = 1) { deleteVehicleUseCase.invoke(vehicle.id) }
    }

    @Test
    fun confirmDeleteVehicleCallsUseCase() = runTest(dispatcher) {
        val vehicle = sampleVehicle("Gol")
        coEvery { listVehiclesUseCase.invoke() } returnsMany listOf(
            listOf(vehicle),
            emptyList(),
        )
        coEvery { deleteVehicleUseCase.invoke(vehicle.id) } returns
            com.anpfuel.application.usecase.vehicle.DeleteVehicleResult(
                vehicleId = vehicle.id,
                event = mockk(relaxed = true),
            )

        viewModel.load()
        advanceUntilIdle()
        viewModel.requestDeleteVehicle(vehicle.id)
        viewModel.confirmDeleteVehicle()
        advanceUntilIdle()

        coVerify(exactly = 1) { deleteVehicleUseCase.invoke(vehicle.id) }
        assertTrue(viewModel.uiState.value.vehicles.isEmpty())
    }

    @Test
    fun saveVehiclePersistsPickedPhotoPath() = runTest(dispatcher) {
        coEvery { listVehiclesUseCase.invoke() } returnsMany listOf(
            emptyList(),
            listOf(sampleVehicle("Gol")),
        )
        coEvery { saveVehicleUseCase.invoke(any()) } answers {
            com.anpfuel.application.usecase.vehicle.SaveVehicleResult(
                vehicle = firstArg(),
                events = emptyList(),
            )
        }
        every { vehiclePhotoStore.savePhoto(any(), any()) } returns "photo.jpg"

        viewModel.load()
        advanceUntilIdle()
        viewModel.startAddVehicle()
        viewModel.onDisplayNameChanged("Gol")
        viewModel.onTankCapacityChanged("50")
        viewModel.onPhotoPicked(byteArrayOf(1, 2, 3))
        viewModel.saveVehicle(Locale.US)
        advanceUntilIdle()

        val saved = slotVehicle()
        assertEquals("photo.jpg", saved.photoPath)
        coVerify { vehiclePhotoStore.savePhoto(any(), byteArrayOf(1, 2, 3)) }
    }

    @Test
    fun confirmDeleteVehicleRemovesPhotoFile() = runTest(dispatcher) {
        val vehicle = sampleVehicle("Gol").withPhotoPath("photo.jpg")
        coEvery { listVehiclesUseCase.invoke() } returnsMany listOf(
            listOf(vehicle),
            emptyList(),
        )
        coEvery { deleteVehicleUseCase.invoke(vehicle.id) } returns
            com.anpfuel.application.usecase.vehicle.DeleteVehicleResult(
                vehicleId = vehicle.id,
                event = mockk(relaxed = true),
            )

        viewModel.load()
        advanceUntilIdle()
        viewModel.requestDeleteVehicle(vehicle.id)
        viewModel.confirmDeleteVehicle()
        advanceUntilIdle()

        coVerify { vehiclePhotoStore.deletePhoto(vehicle.id) }
    }

    @Test
    fun saveVehicleSetsValidationErrorWhenNameBlank() = runTest(dispatcher) {
        coEvery { listVehiclesUseCase.invoke() } returns emptyList()

        viewModel.load()
        advanceUntilIdle()
        viewModel.startAddVehicle()
        viewModel.saveVehicle(Locale.US)
        advanceUntilIdle()

        assertEquals(
            VehicleFormValidationError.NAME_REQUIRED,
            viewModel.uiState.value.form.validationErrorKey,
        )
        coVerify(exactly = 0) { saveVehicleUseCase.invoke(any()) }
    }

    private fun slotVehicle(): Vehicle {
        val captured = slot<Vehicle>()
        coVerify { saveVehicleUseCase.invoke(capture(captured)) }
        return captured.captured
    }

    private fun sampleVehicle(name: String): Vehicle =
        Vehicle.create(
            displayName = name,
            tankCapacity = TankCapacity.of(50.0),
            fuelProduct = FuelProduct.GASOLINE_REGULAR,
            priceSource = VehiclePriceSource.cheapest(),
        )
}
