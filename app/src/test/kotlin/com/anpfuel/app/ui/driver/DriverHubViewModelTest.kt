package com.anpfuel.app.ui.driver

import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.application.usecase.premium.GetPremiumStatusUseCase
import com.anpfuel.application.usecase.vehicle.ListVehiclesUseCase
import com.anpfuel.application.usecase.driver.DriverShiftRecord
import com.anpfuel.application.usecase.driver.DriverWork
import com.anpfuel.domain.model.Vehicle
import com.anpfuel.domain.portable.PortableAuth
import com.anpfuel.domain.premium.PremiumState
import com.anpfuel.domain.premium.PremiumStatus
import com.anpfuel.domain.premium.PremiumStatusException
import com.anpfuel.domain.premium.PremiumStatusSnapshot
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.TankCapacity
import com.anpfuel.domain.valueobject.VehiclePriceSource
import io.mockk.coEvery
import io.mockk.every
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

@OptIn(ExperimentalCoroutinesApi::class)
class DriverHubViewModelTest {
    private val dispatcher = StandardTestDispatcher()
    private val vehicles = mockk<ListVehiclesUseCase>()
    private val premium = mockk<GetPremiumStatusUseCase>()
    private val sessions = mockk<AuthSessionStore>()
    private val store = mockk<DriverWork>()
    private val session = PortableAuth.Session("fam", "acct", "token", "refresh", Long.MAX_VALUE, Long.MAX_VALUE)
    private val active = PremiumStatus(
        policyVersion = 1, state = PremiumState.ACTIVE, reason = "verified",
        capabilities = setOf("professional.write", "professional.report"), validUntil = "2026-11-30T23:59:59Z",
        retainedDataAccess = true, paymentsConfigured = false, managementUrl = PremiumStatus.MANAGEMENT_URL,
    )
    private val expired = active.copy(state = PremiumState.EXPIRED, capabilities = emptySet())
    private val car = Vehicle.create(
        displayName = "Gol", tankCapacity = TankCapacity.of(50.0), fuelProduct = FuelProduct.GASOLINE_REGULAR,
        priceSource = VehiclePriceSource.cheapest(),
    )
    private val second = Vehicle.create(
        displayName = "Polo", tankCapacity = TankCapacity.of(45.0), fuelProduct = FuelProduct.GASOLINE_REGULAR,
        priceSource = VehiclePriceSource.cheapest(),
    )

    @BeforeEach fun setup() { Dispatchers.setMain(dispatcher) }
    @AfterEach fun teardown() { Dispatchers.resetMain() }

    private fun model(): DriverHubViewModel {
        coEvery { store.currentShiftChecked(any(), any()) } returns null
        return DriverHubViewModel(vehicles, premium, sessions, store)
    }

    private fun openShift(owner: String = "acct", id: String = car.id.value) = DriverShiftRecord(
        owner, "android", "shift", id, "UTC", "PAUSED", 2L,
        "boot", 3000L, 5000L, 1000L, 0L, 0L, null, 0L, 5000L,
    )

    @Test fun `a removed vehicle is available only for closing the same owner's shift`() = runTest(dispatcher) {
        val vm = model()
        every { sessions.load() } returns session
        coEvery { premium.invoke() } returns PremiumStatusSnapshot("acct", expired)
        coEvery { vehicles.invoke() } returns emptyList()
        coEvery { store.currentShiftChecked("acct", "android") } returns openShift()
        vm.refresh()
        advanceUntilIdle()
        assertEquals(car.id.value, vm.uiState.value.removedShiftVehicleId)
        assertTrue(vm.canReviewShift(car.id.value))
        assertFalse(vm.isCurrentVehicle(car.id.value))
        assertFalse(vm.canReviewShift(second.id.value))
        every { sessions.load() } returns session.copy(familyId = "other", accountId = "other")
        coEvery { premium.invoke() } returns PremiumStatusSnapshot("other", active)
        assertFalse(vm.canReviewShift(car.id.value))
        advanceUntilIdle()
        assertNull(vm.uiState.value.removedShiftVehicleId)
    }

    @Test fun `a local shift can be closed even with a different car in the garage`() = runTest(dispatcher) {
        val vm = model()
        every { sessions.load() } returns null
        coEvery { vehicles.invoke() } returns listOf(second)
        coEvery { store.currentShiftChecked("local", "android") } returns openShift("local")
        vm.refresh()
        advanceUntilIdle()
        assertTrue(vm.canReviewShift(car.id.value))
        assertEquals(second, vm.uiState.value.selectedVehicle)
        assertFalse(vm.isCurrentVehicle(car.id.value))
        coEvery { vehicles.invoke() } returns listOf(car, second)
        vm.refresh()
        advanceUntilIdle()
        assertNull(vm.uiState.value.removedShiftVehicleId)
    }

    @Test fun `failed garage or identity reads never identify a removed vehicle`() = runTest(dispatcher) {
        val vm = model()
        every { sessions.load() } returns null
        coEvery { store.currentShiftChecked("local", "android") } returns openShift("local")
        coEvery { vehicles.invoke() } throws IOException()
        vm.refresh()
        advanceUntilIdle()
        assertNull(vm.uiState.value.removedShiftVehicleId)
        every { sessions.load() } throws IllegalStateException()
        coEvery { vehicles.invoke() } returns emptyList()
        vm.refresh()
        advanceUntilIdle()
        assertNull(vm.uiState.value.removedShiftVehicleId)
    }

    @Test fun `duplicate or malformed shifts do not block ordinary vehicle actions`() = runTest(dispatcher) {
        val vm = model()
        every { sessions.load() } returns null
        coEvery { vehicles.invoke() } returns listOf(second)
        coEvery { store.currentShiftChecked("local", "android") } throws IllegalStateException()
        vm.refresh()
        advanceUntilIdle()
        assertNull(vm.uiState.value.removedShiftVehicleId)
        assertTrue(vm.isCurrentVehicle(second.id.value))
        coEvery { store.currentShiftChecked("local", "android") } returns openShift("local", "bad/route")
        vm.refresh()
        advanceUntilIdle()
        assertNull(vm.uiState.value.removedShiftVehicleId)
    }

    @Test fun `verified owner sees real vehicle actions`() = runTest(dispatcher) {
        every { sessions.load() } returns session
        coEvery { vehicles.invoke() } returns listOf(car)
        coEvery { premium.invoke() } returns PremiumStatusSnapshot("acct", active)
        val vm = model()
        vm.refresh()
        advanceUntilIdle()
        assertEquals(DriverHubAccess.VERIFIED, vm.uiState.value.access)
        assertEquals(1, vm.uiState.value.vehicles.size)
        assertEquals(car, vm.uiState.value.selectedVehicle)
        assertFalse(vm.uiState.value.loading)
    }

    private fun withTwoVehicles(): DriverHubViewModel {
        every { sessions.load() } returns session
        coEvery { vehicles.invoke() } returns listOf(car, second)
        coEvery { premium.invoke() } returns PremiumStatusSnapshot("acct", active)
        return model().apply { refresh() }
    }

    @Test fun `multiple vehicles require a choice and keep its id on resume after reorder and rename`() = runTest(dispatcher) {
        val vm = withTwoVehicles()
        advanceUntilIdle()
        assertNull(vm.uiState.value.selectedVehicle)
        vm.selectVehicle(second.id)
        assertEquals(second, vm.uiState.value.selectedVehicle)
        assertFalse(vm.isCurrentVehicle(car.id.value))
        val renamed = second.withDisplayName(car.displayName)
        coEvery { vehicles.invoke() } returns listOf(renamed, car)
        every { sessions.load() } returns session.copy(accessToken = "rotated")
        vm.refresh()
        advanceUntilIdle()
        assertEquals(renamed, vm.uiState.value.selectedVehicle)
        assertTrue(vm.isCurrentVehicle(second.id.value))
    }

    @Test fun `deleting the selected vehicle never silently redirects an expense to the remaining one`() = runTest(dispatcher) {
        val vm = withTwoVehicles()
        advanceUntilIdle()
        vm.selectVehicle(second.id)
        coEvery { vehicles.invoke() } returns listOf(car)
        vm.refresh()
        advanceUntilIdle()
        vm.selectVehicle(second.id)
        vm.refresh()
        advanceUntilIdle()
        assertNull(vm.uiState.value.selectedVehicle)
        assertFalse(vm.isCurrentVehicle(second.id.value))
        assertFalse(vm.isCurrentVehicle(car.id.value))
        vm.selectVehicle(car.id)
        assertTrue(vm.isCurrentVehicle(car.id.value))
    }

    @Test fun `a vehicle deleted while Premium is pending is absent when the hub opens`() = runTest(dispatcher) {
        val vm = withTwoVehicles()
        advanceUntilIdle()
        vm.selectVehicle(second.id)
        val status = CompletableDeferred<PremiumStatusSnapshot>()
        coEvery { premium.invoke() } coAnswers { status.await() }
        vm.refresh()
        advanceUntilIdle()
        assertTrue(vm.uiState.value.loading)
        coEvery { vehicles.invoke() } returns listOf(car)
        status.complete(PremiumStatusSnapshot("acct", active))
        advanceUntilIdle()
        assertEquals(listOf(car), vm.uiState.value.vehicles)
        assertNull(vm.uiState.value.selectedVehicle)
        assertFalse(vm.isCurrentVehicle(second.id.value))
        assertFalse(vm.isCurrentVehicle(car.id.value))
    }

    @Test fun `a new session and a deleted selection require a choice before opening the remaining vehicle`() = runTest(dispatcher) {
        val vm = withTwoVehicles()
        advanceUntilIdle()
        vm.selectVehicle(second.id)
        every { sessions.load() } returns session.copy(familyId = "new")
        coEvery { vehicles.invoke() } returns listOf(car)
        vm.refresh()
        advanceUntilIdle()
        assertEquals(listOf(car), vm.uiState.value.vehicles)
        assertNull(vm.uiState.value.selectedVehicle)
        assertFalse(vm.isCurrentVehicle(car.id.value))
        vm.selectVehicle(car.id)
        assertTrue(vm.isCurrentVehicle(car.id.value))
    }

    @Test fun `an account switch during the vehicle read discards the result and retry cannot redirect an expense`() = runTest(dispatcher) {
        val vm = withTwoVehicles()
        advanceUntilIdle()
        vm.selectVehicle(second.id)
        val garage = CompletableDeferred<List<Vehicle>>()
        coEvery { vehicles.invoke() } coAnswers { garage.await() }
        vm.refresh()
        advanceUntilIdle()
        every { sessions.load() } returns session.copy(accountId = "other")
        garage.complete(listOf(car))
        advanceUntilIdle()
        assertTrue(vm.uiState.value.vehicles.isEmpty())
        assertEquals(DriverHubAccess.SIGNED_OUT, vm.uiState.value.access)
        coEvery { premium.invoke() } returns PremiumStatusSnapshot("other", active)
        vm.refresh()
        advanceUntilIdle()
        assertEquals(listOf(car), vm.uiState.value.vehicles)
        assertNull(vm.uiState.value.selectedVehicle)
        assertFalse(vm.isCurrentVehicle(car.id.value))
    }

    @Test fun `account changes and new sessions invalidate an old selection even before resume`() = runTest(dispatcher) {
        val vm = withTwoVehicles()
        advanceUntilIdle()
        for (next in listOf(session.copy(familyId = "new"), session.copy(accountId = "other"), null, session)) {
            vm.selectVehicle(second.id)
            assertTrue(vm.isCurrentVehicle(second.id.value))
            every { sessions.load() } returns next
            if (next != null) coEvery { premium.invoke() } returns PremiumStatusSnapshot(next.accountId, active)
            assertFalse(vm.isCurrentVehicle(second.id.value))
            vm.refresh()
            advanceUntilIdle()
            assertNull(vm.uiState.value.selectedVehicle)
        }
    }

    @Test fun `offline and lapsed access retain the same local vehicle without a premium grant`() = runTest(dispatcher) {
        val vm = withTwoVehicles()
        advanceUntilIdle()
        vm.selectVehicle(second.id)
        coEvery { premium.invoke() } throws IOException("offline")
        vm.refresh()
        advanceUntilIdle()
        assertEquals(DriverHubAccess.OFFLINE, vm.uiState.value.access)
        assertTrue(vm.isCurrentVehicle(second.id.value))
        coEvery { premium.invoke() } returns PremiumStatusSnapshot("acct", expired)
        vm.refresh()
        advanceUntilIdle()
        assertEquals(DriverHubAccess.LAPSED, vm.uiState.value.access)
        assertEquals(second, vm.uiState.value.selectedVehicle)
    }

    @Test fun `a late refresh cannot revive an old vehicle or access after a session switch`() = runTest(dispatcher) {
        val vm = withTwoVehicles()
        advanceUntilIdle()
        vm.selectVehicle(second.id)
        val oldResult = CompletableDeferred<PremiumStatusSnapshot>()
        coEvery { premium.invoke() } coAnswers { oldResult.await() }
        vm.refresh()
        advanceUntilIdle()
        assertFalse(vm.isCurrentVehicle(second.id.value))
        every { sessions.load() } returns null
        coEvery { vehicles.invoke() } returns listOf(car)
        vm.refresh()
        advanceUntilIdle()
        oldResult.complete(PremiumStatusSnapshot("acct", active))
        advanceUntilIdle()
        assertEquals(DriverHubAccess.SIGNED_OUT, vm.uiState.value.access)
        assertEquals(listOf(car), vm.uiState.value.vehicles)
        assertFalse(vm.isCurrentVehicle(second.id.value))
    }

    @Test fun `a sign out during status lookup cannot publish the old owner or selection`() = runTest(dispatcher) {
        val vm = withTwoVehicles()
        advanceUntilIdle()
        vm.selectVehicle(second.id)
        coEvery { premium.invoke() } coAnswers {
            every { sessions.load() } returns null
            PremiumStatusSnapshot("acct", active)
        }
        vm.refresh()
        advanceUntilIdle()
        assertEquals(DriverHubAccess.SIGNED_OUT, vm.uiState.value.access)
        assertNull(vm.uiState.value.selectedVehicle)
    }

    @Test fun `lapse keeps retained data state without local grant`() = runTest(dispatcher) {
        every { sessions.load() } returns session
        coEvery { vehicles.invoke() } returns listOf(car)
        coEvery { premium.invoke() } returns PremiumStatusSnapshot("acct", expired)
        val vm = model()
        vm.refresh()
        advanceUntilIdle()
        assertEquals(DriverHubAccess.LAPSED, vm.uiState.value.access)
        assertEquals(1, vm.uiState.value.vehicles.size)
    }

    @Test fun `offline unavailable signed-out and vehicle failure are distinct`() = runTest(dispatcher) {
        every { sessions.load() } returns session
        coEvery { vehicles.invoke() } returns emptyList()
        coEvery { premium.invoke() } throws PremiumStatusException.Unavailable("down")
        val vm = model()
        vm.refresh()
        advanceUntilIdle()
        assertEquals(DriverHubAccess.OFFLINE, vm.uiState.value.access)

        coEvery { premium.invoke() } throws PremiumStatusException.Invalid("bad")
        vm.refresh()
        advanceUntilIdle()
        assertEquals(DriverHubAccess.UNAVAILABLE, vm.uiState.value.access)

        every { sessions.load() } returns null
        vm.refresh()
        advanceUntilIdle()
        assertEquals(DriverHubAccess.SIGNED_OUT, vm.uiState.value.access)

        every { sessions.load() } returns session
        coEvery { vehicles.invoke() } throws IllegalStateException("db")
        coEvery { premium.invoke() } returns PremiumStatusSnapshot("acct", active)
        vm.refresh()
        advanceUntilIdle()
        assertTrue(vm.uiState.value.vehicleLoadFailed)
        assertTrue(vm.uiState.value.vehicles.isEmpty())
    }
}
