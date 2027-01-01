package com.anpfuel.app.ui.driver.work

import androidx.lifecycle.viewModelScope
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.application.usecase.driver.DriverMaintenanceRecord
import com.anpfuel.application.usecase.driver.DriverPayoutRecord
import com.anpfuel.application.usecase.driver.DriverShiftRecord
import com.anpfuel.application.usecase.driver.DriverWork
import com.anpfuel.domain.driver.DayInput
import com.anpfuel.domain.portable.PortableAuth
import io.mockk.coEvery
import io.mockk.coVerify
import io.mockk.every
import io.mockk.mockk
import java.time.LocalDate
import kotlinx.coroutines.CompletableDeferred
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.ExperimentalCoroutinesApi
import kotlinx.coroutines.cancel
import kotlinx.coroutines.test.StandardTestDispatcher
import kotlinx.coroutines.test.resetMain
import kotlinx.coroutines.test.setMain
import org.junit.jupiter.api.AfterEach
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.BeforeEach
import org.junit.jupiter.api.Test

@OptIn(ExperimentalCoroutinesApi::class)
class DriverWorkViewModelTest {
    private val dispatcher = StandardTestDispatcher()
    private val store = mockk<DriverWork>()
    private val sessions = mockk<AuthSessionStore>()
    private val session = PortableAuth.Session("family", "owner-a", "synthetic", "synthetic", 0, 0)
    private val payout = DriverPayoutRecord(
        ownerAccount = "owner-a", origin = "android", payoutId = "first", vehicleId = "car-a",
        occurredAtMillis = 1, amountCentavos = 10_000, kind = "PAYOUT", source = "manual",
        note = null, createdAtMillis = 1,
    )
    private lateinit var vm: DriverWorkViewModel
    private val removedShift = DriverShiftRecord(
        ownerAccount = "owner-a", origin = "android", shiftId = "old", vehicleId = "removed",
        timezone = "America/Cuiaba", state = "PAUSED", version = 2, lastBootId = "boot",
        lastElapsedMillis = 100, lastUtcMillis = 100, activeMillis = 100, manuallyReviewedMillis = 0,
        startOdometerMetres = 100_000, createdAtMillis = 0, updatedAtMillis = 100,
    )

    @BeforeEach fun setup() {
        Dispatchers.setMain(dispatcher)
        every { sessions.load() } returns session
        coEvery { store.vehicleExists(any()) } returns true
        coEvery { store.vehicleExists("removed") } returns false
        coEvery { store.listShiftGaps(any(), any(), any()) } returns emptyList()
        coEvery { store.currentShiftChecked(any(), any()) } returns null
        coEvery { store.listEarnings(any(), any(), any()) } returns emptyList()
        coEvery { store.listPayouts(any(), any()) } returns emptyList()
        coEvery { store.listDistances(any(), any(), any()) } returns emptyList()
        coEvery { store.findCostSetting(any(), any(), any()) } returns null
        coEvery { store.listReconciliations(any(), any(), any()) } returns emptyList()
        coEvery { store.listGoals(any(), any(), any()) } returns emptyList()
        coEvery { store.listMaintenance(any(), any(), any()) } returns emptyList()
        coEvery { store.savePayout(any()) } returns Unit
        vm = DriverWorkViewModel(store, sessions, mockk())
    }

    @AfterEach fun teardown() {
        vm.viewModelScope.cancel()
        Dispatchers.resetMain()
    }

    // The running ViewModel schedules a checkpoint every 30 seconds. Advance only the immediate work.
    private fun load(vehicleId: String) {
        vm.load(vehicleId)
        dispatcher.scheduler.runCurrent()
    }

    @Test fun `an unsaved estimate waits for its own vehicle and account after rotation and Back`() {
        val drafts = DayEstimateDrafts()
        fun page() = DriverWorkViewModel(store, sessions, mockk(), drafts).also { vm = it }
        page()
        load("car-a")
        assertNull(vm.estimate)
        vm.openEstimate("car-a")
        val typed = DayInput(earned = "200")
        val yesterday = LocalDate.now().minusDays(1)
        requireNotNull(vm.estimate).draft.run { choose(yesterday); type(typed) }

        // Rotation keeps the page's model and reads the vehicle again.
        load("car-a")
        assertEquals(typed, vm.estimate?.draft?.input('.'))
        load("car-b")
        assertNull(vm.estimate)

        // Back ends the page and its model.
        vm.viewModelScope.cancel()
        page()
        load("car-a")
        assertEquals(yesterday, vm.estimate?.draft?.day)
        assertEquals(typed, vm.estimate?.draft?.input('.'))

        // Once saved there is nothing to bring back: the button opens a new form that reads the stored estimate.
        requireNotNull(vm.estimate).draft.saved()
        vm.viewModelScope.cancel()
        page()
        load("car-a")
        assertNull(vm.estimate)
        vm.openEstimate("car-a")
        assertEquals(LocalDate.now(), vm.estimate?.draft?.day)
        assertNull(vm.estimate?.draft?.input('.'))
        requireNotNull(vm.estimate).draft.type(typed)

        // Another account never receives it, not even when the first one returns.
        every { sessions.load() } returns session.copy(accountId = "owner-b")
        load("car-a")
        assertNull(vm.estimate)
        vm.openEstimate("car-a")
        assertNull(vm.estimate?.draft?.input('.'))
        every { sessions.load() } returns session
        load("car-a")
        assertNull(vm.estimate)
    }

    @Test fun `another date or decimal mark starts without the typed text`() {
        val today = LocalDate.now()
        val draft = DayEstimateDraft(today)
        assertNull(draft.input(','))
        draft.show(DayInput(earned = "10,00"), ',')
        assertFalse(draft.unsaved)
        draft.type(DayInput(earned = "12,50"))
        assertTrue(draft.unsaved)
        draft.choose(today)
        assertEquals("12,50", draft.input(',')?.earned)
        assertNull(draft.input('.'))
        draft.choose(today.minusDays(1))
        assertNull(draft.input(','))
        assertFalse(draft.unsaved)
    }

    @Test fun `removed vehicle with one paused shift retains only the shift and its review data`() {
        coEvery { store.currentShiftChecked("owner-a", "android") } returns removedShift
        load("removed")
        assertEquals(removedShift, vm.uiState.value.shift)
        assertTrue(vm.uiState.value.vehicleRemoved)
        coVerify(exactly = 0) { store.listEarnings(any(), any(), any()) }
        coVerify(exactly = 0) { store.listPayouts(any(), any()) }
        vm.savePayout("removed", "1,23", "PAYOUT")
        vm.saveEarning("removed", "TEST", "10", "", "")
        vm.saveGoal("removed", "DAILY", "RESULT", "10")
        vm.saveCost("removed", "OWNED", "100", "10")
        vm.saveMaintenance("removed", "OIL", "10", "", "")
        vm.saveReconciliation("removed", "ODOMETER", "100", "", "10", "")
        vm.start("removed", "100")
        vm.resume("removed")
        vm.startGps()
        dispatcher.scheduler.runCurrent()
        coVerify(exactly = 0) { store.startShift(any()) }
        coVerify(exactly = 0) { store.updateShift(any(), any(), any()) }
        coVerify(exactly = 0) { store.savePayout(any()) }
        coVerify(exactly = 0) { store.saveEarning(any(), any(), any()) }
        coVerify(exactly = 0) { store.saveGoal(any()) }
        coVerify(exactly = 0) { store.saveCostSetting(any()) }
        coVerify(exactly = 0) { store.saveMaintenance(any()) }
        coVerify(exactly = 0) { store.saveReconciliation(any()) }
    }

    @Test fun `each plan records its own service and refuses a reading that is not a number`() {
        fun plan(id: String, kind: String) = DriverMaintenanceRecord(
            "owner-a", "android", "car-a", id, kind, 10_000_000, null, 42_000_000, null, 52_000_000, null, 42_000_000, null, 1,
        )
        val saved = mutableListOf<DriverMaintenanceRecord>()
        coEvery { store.listMaintenance("owner-a", "android", "car-a") } returns listOf(plan("1", "OIL"), plan("2", "TIRES"))
        coEvery { store.saveMaintenance(capture(saved)) } returns Unit
        load("car-a")
        val tires = vm.uiState.value.maintenance.last()
        vm.markService("car-a", tires, "50 mil")
        dispatcher.scheduler.runCurrent()
        assertEquals(emptyList<DriverMaintenanceRecord>(), saved)
        assertEquals("Km do serviço inválido.", vm.uiState.value.message)
        vm.markService("car-a", tires, "51000")
        dispatcher.scheduler.runCurrent()
        assertEquals(listOf("2" to 61_000_000L), saved.map { it.itemId to it.nextDueKm })
        vm.markService("car-a", tires, "")
        dispatcher.scheduler.runCurrent()
        assertEquals(52_000_000L, saved.last().nextDueKm)
    }

    @Test fun `a missing vehicle without a matching shift never opens a new work session`() {
        load("removed")
        assertTrue(vm.uiState.value.shiftBlocked)
        assertNull(vm.uiState.value.shift)
        coVerify(exactly = 0) { store.listPayouts(any(), any()) }
    }

    @Test fun `foreign or ambiguous shifts never expose removed vehicle details`() {
        for (row in listOf(removedShift.copy(ownerAccount = "other"), removedShift.copy(origin = "other"))) {
            coEvery { store.currentShiftChecked("owner-a", "android") } returns row
            load("removed")
            assertTrue(vm.uiState.value.shiftBlocked)
            assertNull(vm.uiState.value.shift)
        }
        coEvery { store.currentShiftChecked("owner-a", "android") } throws IllegalStateException("duplicate")
        load("removed")
        assertTrue(vm.uiState.value.shiftBlocked)
        assertNull(vm.uiState.value.shift)
        coVerify(exactly = 0) { store.listShiftGaps(any(), any(), any()) }
    }

    @Test fun `a late result cannot replace the new account with a removed vehicle shift`() {
        val result = CompletableDeferred<DriverShiftRecord?>()
        coEvery { store.currentShiftChecked("owner-a", "android") } coAnswers { result.await() }
        load("removed")
        every { sessions.load() } returns session.copy(accountId = "owner-b")
        coEvery { store.listPayouts("owner-b", "android") } returns listOf(payout.copy(ownerAccount = "owner-b"))
        load("car-a")
        result.complete(removedShift)
        dispatcher.scheduler.runCurrent()
        assertEquals("owner-b", vm.uiState.value.payouts.single().ownerAccount)
        assertNull(vm.uiState.value.shift)
    }

    @Test fun `the summary includes only payouts for this vehicle and never adds them to earnings`() {
        val other = payout.copy(payoutId = "second", vehicleId = "car-b", amountCentavos = 4_000)
        val unassigned = payout.copy(payoutId = "legacy", vehicleId = "")
        coEvery { store.listPayouts("owner-a", "android") } returns listOf(other, unassigned, payout)
        load("car-a")
        assertEquals(listOf(payout), vm.uiState.value.payouts)
        assertEquals(0L, vm.recordedResult())
        load("car-b")
        assertEquals(listOf(other), vm.uiState.value.payouts)
    }

    @Test fun `a missing vehicle id cannot claim unassigned payouts`() {
        coEvery { store.listPayouts("owner-a", "android") } returns listOf(payout.copy(vehicleId = ""))
        load("")
        assertTrue(vm.uiState.value.payouts.isEmpty())
    }

    @Test fun `the same vehicle id does not carry payouts across accounts or into guest mode`() {
        val other = payout.copy(ownerAccount = "owner-b", amountCentavos = 4_000)
        coEvery { store.listPayouts("owner-a", "android") } returns listOf(payout)
        coEvery { store.listPayouts("owner-b", "android") } returns listOf(other)
        load("car-a")
        assertEquals(listOf(payout), vm.uiState.value.payouts)
        every { sessions.load() } returns session.copy(accountId = "owner-b")
        load("car-a")
        assertEquals(listOf(other), vm.uiState.value.payouts)
        every { sessions.load() } returns null
        load("car-a")
        assertTrue(vm.uiState.value.payouts.isEmpty())
    }

    @Test fun `a queued payout cannot follow a session switch into another account`() {
        load("car-a")
        vm.savePayout("car-a", "100,00", "PAYOUT")
        every { sessions.load() } returns session.copy(accountId = "owner-b")
        dispatcher.scheduler.runCurrent()
        coVerify(exactly = 0) { store.savePayout(any()) }
    }

    @Test fun `saving a payout refreshes only the matching vehicle and preserves exact centavos`() {
        load("car-a")
        coEvery { store.savePayout(any()) } coAnswers {
            val saved = firstArg<DriverPayoutRecord>()
            coEvery { store.listPayouts("owner-a", "android") } returns listOf(saved, payout.copy(vehicleId = "car-b"))
        }
        vm.savePayout("car-a", "12,34", "PAYOUT")
        dispatcher.scheduler.runCurrent()
        val saved = vm.uiState.value.payouts.single()
        assertEquals(1_234L, saved.amountCentavos)
        assertEquals("owner-a", saved.ownerAccount)
        assertEquals("car-a", saved.vehicleId)
    }
}
