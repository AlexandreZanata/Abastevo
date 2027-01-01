package com.anpfuel.app.ui.driver.work

import androidx.activity.ComponentActivity
import android.os.SystemClock
import android.provider.Settings
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.platform.LocalDensity
import androidx.compose.ui.test.assertCountEquals
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.junit4.StateRestorationTester
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.unit.Density
import androidx.compose.ui.test.onAllNodesWithText
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.lifecycle.viewModelScope
import androidx.room.Room
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.anpfuel.app.ui.driver.driverTestVehicle
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.app.ui.typeWithoutKeyboard
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.application.usecase.driver.DriverPayoutRecord
import com.anpfuel.application.usecase.driver.DriverShiftRecord
import com.anpfuel.data.local.AnpFuelDatabase
import com.anpfuel.data.local.entity.DriverPayoutEntity
import com.anpfuel.data.local.entity.DriverShiftEntity
import com.anpfuel.data.local.entity.DriverShiftGapEntity
import com.anpfuel.data.repository.DriverLocalStore
import com.anpfuel.data.repository.LocalDriverWork
import com.anpfuel.domain.portable.PortableAuth
import kotlinx.coroutines.cancel
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertNotEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** Actual screen, ViewModel and Room, with only synthetic sessions and data. */
@RunWith(AndroidJUnit4::class)
class DriverWorkScreenRoomTest {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val context get() = InstrumentationRegistry.getInstrumentation().targetContext
    private val databaseName = "driver-work-screen-room-test"
    private lateinit var database: AnpFuelDatabase
    private lateinit var store: DriverLocalStore
    private val sessions = TestSessions()
    private val models = mutableListOf<DriverWorkViewModel>()
    private val vehicle = "synthetic-car"

    private class TestSessions : AuthSessionStore {
        @Volatile private var current: PortableAuth.Session? = session("owner-a")
        override fun save(session: PortableAuth.Session) { current = session }
        override fun load(): PortableAuth.Session? = current
        override fun clear() { current = null }
        companion object {
            fun session(owner: String) = PortableAuth.Session("family", owner, "synthetic", "synthetic", 0, 0)
        }
    }

    @Before fun setup() {
        context.deleteDatabase(databaseName)
        database = Room.databaseBuilder(context, AnpFuelDatabase::class.java, databaseName).build()
        store = DriverLocalStore(database.driverLocalDao())
        runBlocking {
            listOf(vehicle, "car-b", "synthetic-car-b").forEach { database.vehicleDao().upsert(driverTestVehicle(it)) }
        }
    }

    @After fun cleanup() {
        models.forEach { it.viewModelScope.cancel() }
        database.close()
        context.deleteDatabase(databaseName)
    }

    // Derive expected values directly from the Room fixtures, independently of the adapter under test.
    private fun DriverPayoutEntity.expectedPayout() = DriverPayoutRecord(
        ownerAccount, origin, payoutId, vehicleId, occurredAtMillis, amountCentavos, kind, source, note, createdAtMillis,
    )

    private fun DriverShiftEntity.expectedShift() = DriverShiftRecord(
        ownerAccount, origin, shiftId, vehicleId, timezone, state, version, lastBootId, lastElapsedMillis, lastUtcMillis,
        activeMillis, manuallyReviewedMillis, startOdometerMetres, endOdometerMetres, createdAtMillis, updatedAtMillis,
    )

    private fun model(): DriverWorkViewModel = DriverWorkViewModel(LocalDriverWork(store), sessions, context).also { models.add(it) }
    private fun render(vm: DriverWorkViewModel, fontScale: Float = 1f) {
        compose.setContent {
            val density = LocalDensity.current
            CompositionLocalProvider(LocalDensity provides Density(density.density, fontScale)) {
                AnpFuelTheme(dynamicColor = false) {
                    DriverWorkScreen(vehicle, {}, viewModel = vm)
                }
            }
        }
        compose.waitUntil(10_000) { !vm.uiState.value.loading }
    }
    private fun waitFor(vm: DriverWorkViewModel, condition: (DriverWorkState) -> Boolean) {
        compose.waitUntil(10_000) { condition(vm.uiState.value) }
    }
    private fun shiftCount(owner: String): Int = database.openHelper.readableDatabase.query(
        "SELECT count(*) FROM driver_shift WHERE owner_account = ?", arrayOf(owner),
    ).use { cursor -> cursor.moveToFirst(); cursor.getInt(0) }

    @Test fun duplicateStartPauseResumeAndTwoShiftsUseRealRoom() {
        val vm = model()
        render(vm)
        compose.runOnIdle { vm.start(vehicle, "100"); vm.start(vehicle, "100") }
        waitFor(vm) { it.shift?.state == "RUNNING" }
        compose.waitUntil(10_000) { shiftCount("owner-a") == 1 }
        Thread.sleep(1_000)
        assertEquals(1, shiftCount("owner-a"))
        val first = vm.uiState.value.shift!!
        compose.onNodeWithText("Pausar").performScrollTo().performClick()
        waitFor(vm) { it.shift?.state == "PAUSED" }
        val paused = vm.uiState.value.shift!!
        assertEquals(first.shiftId, paused.shiftId)
        assertTrue(paused.activeMillis >= 0)
        Thread.sleep(1_100)
        compose.onNodeWithText("Retomar").performScrollTo().performClick()
        waitFor(vm) { it.shift?.state == "RUNNING" && (it.shift?.version ?: 0) > paused.version }
        val resumed = vm.uiState.value.shift!!
        assertEquals(paused.activeMillis, resumed.activeMillis)
        compose.onNodeWithText("Hodômetro final (km)").performScrollTo().typeWithoutKeyboard("101")
        compose.onNodeWithText("Encerrar turno").performScrollTo().performClick()
        waitFor(vm) { it.shift == null && !it.loading }
        val closed = runBlocking { store.findShift("owner-a", "android", first.shiftId) }
        assertEquals("CLOSED", closed?.state)
        assertEquals(100_000L, closed?.startOdometerMetres)
        assertEquals(101_000L, closed?.endOdometerMetres)
        compose.onNodeWithText("Hodômetro inicial (km)").performScrollTo().typeWithoutKeyboard("101")
        compose.onNodeWithText("Iniciar turno").performScrollTo().performClick()
        waitFor(vm) { it.shift?.state == "RUNNING" }
        assertNotEquals(first.shiftId, vm.uiState.value.shift!!.shiftId)
        assertEquals(2, shiftCount("owner-a"))
    }

    @Test fun earningsCanBeSavedAtLargeFontWithOnlyRequiredFields() {
        val vm = model()
        render(vm, fontScale = 2f)
        compose.onNodeWithText("Salvar ganho").performScrollTo().assertIsNotEnabled()
        compose.onNodeWithText("Valor líquido (R$)").performScrollTo().typeWithoutKeyboard("12,50")
        compose.onNodeWithText("Salvar ganho").performScrollTo().performClick()
        waitFor(vm) { it.earnings.size == 1 }
        val earning = vm.uiState.value.earnings.single()
        assertEquals(1250L, earning.netCentavos)
        assertNull(earning.tipsCentavos)
        assertNull(earning.feesCentavos)
    }

    @Test fun payoutsStayWithTheirVehicleAndAccountWithoutChangingUnassignedRows() {
        val first = DriverPayoutEntity(
            ownerAccount = "owner-a", origin = "android", payoutId = "first", vehicleId = vehicle,
            occurredAtMillis = 1, amountCentavos = 10_000, kind = "PAYOUT", source = "manual",
            note = null, createdAtMillis = 1,
        )
        val second = first.copy(payoutId = "second", vehicleId = "car-b", amountCentavos = 4_000)
        val unassigned = first.copy(payoutId = "legacy", vehicleId = "")
        val otherOwner = first.copy(ownerAccount = "owner-b")
        runBlocking {
            listOf(first, second, unassigned, otherOwner, first.copy(origin = "other")).forEach { store.savePayout(it) }
        }
        val vm = model()
        render(vm)
        assertEquals(listOf(first.expectedPayout()), vm.uiState.value.payouts)
        compose.runOnIdle { vm.load(second.vehicleId) }
        waitFor(vm) { it.payouts == listOf(second.expectedPayout()) }
        sessions.save(TestSessions.session("owner-b"))
        compose.runOnIdle { vm.load(vehicle) }
        waitFor(vm) { it.payouts == listOf(otherOwner.expectedPayout()) }
        assertTrue(runBlocking { unassigned in store.listPayouts("owner-a", "android") })
    }

    @Test fun recreatedViewModelRequiresReviewAndPreservesPersistedKnownTime() {
        val original = model()
        render(original)
        compose.runOnIdle { original.start(vehicle, "100") }
        waitFor(original) { it.shift?.state == "RUNNING" }
        val before = original.uiState.value.shift!!
        original.viewModelScope.cancel()
        val reopened = model()
        compose.runOnIdle { reopened.load(vehicle) }
        waitFor(reopened) { it.shift?.state == "RECOVERY_REQUIRED" }
        assertEquals(before.shiftId, reopened.uiState.value.shift!!.shiftId)
        assertEquals(before.activeMillis, reopened.uiState.value.shift!!.activeMillis)
        assertEquals(1, reopened.uiState.value.gaps.size)
        assertFalse(reopened.uiState.value.gaps.single().reviewed)
        assertNull(reopened.uiState.value.gaps.single().reviewedWorkMillis)
        assertEquals("process-recovery", reopened.uiState.value.gaps.single().reason)
    }

    @Test fun explicitReloadForAnotherOwnerDoesNotShowOrChangeTheFirstOwnerShift() {
        val vm = model()
        render(vm)
        compose.runOnIdle { vm.start(vehicle, "100") }
        waitFor(vm) { it.shift?.state == "RUNNING" }
        val ownerAShift = vm.uiState.value.shift!!
        sessions.save(TestSessions.session("owner-b"))
        compose.runOnIdle { vm.load(vehicle) }
        waitFor(vm) { it.shift == null && !it.loading }
        assertNull(runBlocking { store.currentShiftChecked("owner-b", "android") })
        assertEquals(ownerAShift, runBlocking { store.findShift("owner-a", "android", ownerAShift.shiftId)?.expectedShift() })
        compose.runOnIdle { vm.start(vehicle, "200") }
        waitFor(vm) { it.shift?.ownerAccount == "owner-b" }
        assertNotNull(runBlocking { store.findShift("owner-b", "android", vm.uiState.value.shift!!.shiftId) })
        assertEquals(ownerAShift, runBlocking { store.findShift("owner-a", "android", ownerAShift.shiftId)?.expectedShift() })
    }

    @Test fun changingOwnerRecoversThatOwnersPersistedRunningShift() {
        val now = System.currentTimeMillis()
        val elapsed = SystemClock.elapsedRealtime()
        val boot = "boot-" + Settings.Global.getInt(context.contentResolver, Settings.Global.BOOT_COUNT, 0)
        val b = DriverShiftEntity(
            ownerAccount = "owner-b", origin = "android", shiftId = "persisted-b", vehicleId = vehicle,
            timezone = "America/Cuiaba", state = "RUNNING", version = 1,
            lastBootId = boot, lastElapsedMillis = elapsed, lastUtcMillis = now,
            activeMillis = 1234, manuallyReviewedMillis = 0, createdAtMillis = now, updatedAtMillis = now,
        )
        runBlocking { store.startShift(b) }
        val vm = model()
        render(vm)
        assertNull(vm.uiState.value.shift)
        sessions.save(TestSessions.session("owner-b"))
        compose.runOnIdle { vm.load(vehicle) }
        waitFor(vm) { it.shift?.state == "RECOVERY_REQUIRED" && it.shift?.ownerAccount == "owner-b" }
        assertEquals(1234L, vm.uiState.value.shift!!.activeMillis)
        assertEquals("process-recovery", vm.uiState.value.gaps.single().reason)
        assertNull(vm.uiState.value.gaps.single().reviewedWorkMillis)
        assertEquals("RECOVERY_REQUIRED", runBlocking { store.findShift("owner-b", "android", "persisted-b") }?.state)
    }

    @Test fun legacyReviewedFlagWithoutWorkAmountStillRequiresExplicitReview() {
        val now = System.currentTimeMillis()
        val elapsed = SystemClock.elapsedRealtime()
        val boot = "boot-" + Settings.Global.getInt(context.contentResolver, Settings.Global.BOOT_COUNT, 0)
        val initial = DriverShiftEntity(
            ownerAccount = "owner-a", origin = "android", shiftId = "legacy", vehicleId = vehicle,
            timezone = "America/Cuiaba", state = "RUNNING", version = 1,
            lastBootId = boot, lastElapsedMillis = elapsed, lastUtcMillis = now,
            activeMillis = 1234, manuallyReviewedMillis = 0, startOdometerMetres = 100_000,
            createdAtMillis = now, updatedAtMillis = now,
        )
        val gap = DriverShiftGapEntity(
            ownerAccount = "owner-a", origin = "android", shiftId = "legacy", gapId = "old-gap",
            reason = "process-recovery", previousBootId = boot, previousElapsedMillis = elapsed,
            previousUtcMillis = now, nextBootId = boot, nextElapsedMillis = elapsed,
            nextUtcMillis = now, reviewed = true, reviewedWorkMillis = null, createdAtMillis = now,
        )
        runBlocking {
            store.startShift(initial)
            store.updateShift(initial.copy(state = "RECOVERY_REQUIRED", version = 2), listOf(gap), 1)
        }
        val vm = model()
        render(vm)
        assertEquals(true, vm.uiState.value.gaps.single().reviewed)
        assertNull(vm.uiState.value.gaps.single().reviewedWorkMillis)
        compose.onNodeWithText("Lacuna pendente:", substring = true).performScrollTo().assertExists()
        compose.onNodeWithText("Hodômetro final (km)").performScrollTo().typeWithoutKeyboard("101")
        compose.onNodeWithText("Encerrar turno").performScrollTo().performClick()
        waitFor(vm) { it.message?.contains("Revise todas as lacunas") == true }
        assertEquals("RECOVERY_REQUIRED", runBlocking { store.findShift("owner-a", "android", "legacy") }?.state)
        compose.onNodeWithText("Minutos trabalhados confirmados").performScrollTo().typeWithoutKeyboard("0")
        compose.onNodeWithText("Confirmar revisão da lacuna").performScrollTo().performClick()
        waitFor(vm) { it.shift?.state == "PAUSED" && it.gaps.singleOrNull()?.reviewedWorkMillis == 0L }
        assertEquals(1234L, vm.uiState.value.shift!!.activeMillis)
        assertEquals(0L, runBlocking { store.listShiftGaps("owner-a", "android", "legacy").single().reviewedWorkMillis })
    }


    @Test fun checkpointUsesCurrentVehicleAfterSameViewModelChangesVehicle() {
        val vm = model()
        render(vm)
        compose.runOnIdle { vm.start(vehicle, "100") }
        waitFor(vm) { it.shift?.state == "RUNNING" }
        compose.runOnIdle { vm.end(vehicle, "101") }
        waitFor(vm) { it.shift == null && !it.loading }

        val now = System.currentTimeMillis()
        val elapsed = SystemClock.elapsedRealtime()
        val boot = "boot-" + Settings.Global.getInt(context.contentResolver, Settings.Global.BOOT_COUNT, 0)
        val otherVehicle = "synthetic-car-b"
        val other = DriverShiftEntity(
            ownerAccount = "owner-a", origin = "android", shiftId = "vehicle-b-shift", vehicleId = otherVehicle,
            timezone = "America/Cuiaba", state = "RUNNING", version = 1, lastBootId = boot,
            lastElapsedMillis = elapsed, lastUtcMillis = now, activeMillis = 0, manuallyReviewedMillis = 0,
            createdAtMillis = now, updatedAtMillis = now,
        )
        runBlocking {
            store.startShift(other)
            store.updateShift(other.copy(state = "PAUSED", version = 2), emptyList(), 1)
        }
        compose.runOnIdle { vm.load(otherVehicle) }
        waitFor(vm) { it.shift?.shiftId == "vehicle-b-shift" && it.shift?.state == "PAUSED" }
        compose.runOnIdle { vm.resume(otherVehicle) }
        waitFor(vm) { it.shift?.state == "RUNNING" && it.shift?.vehicleId == otherVehicle }
        val versionBefore = vm.uiState.value.shift!!.version
        compose.runOnIdle { vm.checkpointActiveShift() }
        waitFor(vm) { (it.shift?.version ?: 0) > versionBefore || it.shiftBlocked }
        assertFalse(vm.uiState.value.shiftBlocked)
        assertEquals(otherVehicle, vm.uiState.value.shift?.vehicleId)
        assertEquals("RUNNING", vm.uiState.value.shift?.state)
        assertTrue((vm.uiState.value.shift?.version ?: 0) > versionBefore)
    }

    @Test fun typedEstimateSurvivesRotationAndBackButNotAnotherAccount() {
        val drafts = DayEstimateDrafts()
        fun page() = DriverWorkViewModel(LocalDriverWork(store), sessions, context, drafts).also { models.add(it) }
        val earned = context.getString(com.anpfuel.app.R.string.estimate_earned)
        val open = context.getString(com.anpfuel.app.R.string.estimate_today)
        var shown by mutableStateOf<DriverWorkViewModel?>(page())
        val restoration = StateRestorationTester(compose)
        restoration.setContent {
            AnpFuelTheme(dynamicColor = false) {
                shown?.let { DriverWorkScreen(vehicle, {}, viewModel = it) }
            }
        }
        fun waitUntilTyped() = compose.waitUntil(10_000) {
            compose.onAllNodesWithText("123,45").fetchSemanticsNodes().size == 1
        }
        compose.waitUntil(10_000) { compose.onAllNodesWithText(open).fetchSemanticsNodes().isNotEmpty() }
        compose.onNodeWithText(open).performScrollTo().performClick()
        compose.waitUntil(10_000) { compose.onAllNodesWithText(earned).fetchSemanticsNodes().isNotEmpty() }
        compose.onNodeWithText(earned).performScrollTo().typeWithoutKeyboard("123,45")
        waitUntilTyped()

        restoration.emulateSavedInstanceStateRestore()
        waitUntilTyped()

        compose.runOnIdle { shown = null }
        compose.waitForIdle()
        compose.runOnIdle { models.last().viewModelScope.cancel(); shown = page() }
        waitUntilTyped()

        sessions.save(TestSessions.session("owner-b"))
        compose.runOnIdle { shown = null }
        compose.waitForIdle()
        compose.runOnIdle { shown = page() }
        compose.waitUntil(10_000) { compose.onAllNodesWithText(open).fetchSemanticsNodes().isNotEmpty() }
        compose.onAllNodesWithText("123,45").assertCountEquals(0)
        compose.onAllNodesWithText(earned).assertCountEquals(0)
    }

    private fun seedRemovedShift(state: String): DriverShiftEntity {
        val now = System.currentTimeMillis()
        val row = DriverShiftEntity(
            ownerAccount = "owner-a", origin = "android", shiftId = "before-removal", vehicleId = "removed-car",
            timezone = "America/Cuiaba", state = state, version = 4,
            lastBootId = "boot-" + Settings.Global.getInt(context.contentResolver, Settings.Global.BOOT_COUNT, 0),
            lastElapsedMillis = SystemClock.elapsedRealtime(), lastUtcMillis = now, activeMillis = 1_234,
            manuallyReviewedMillis = 0, startOdometerMetres = 100_000, createdAtMillis = now, updatedAtMillis = now,
        )
        runBlocking { store.saveShift(row, emptyList()) }
        return row
    }

    @Test fun removedRunningVehicleAllowsOnlyReviewClosureAndReturnToTheHub() {
        val row = seedRemovedShift("RUNNING")
        val vm = model()
        var returned = false
        compose.setContent {
            AnpFuelTheme(dynamicColor = false) {
                DriverWorkScreen(row.vehicleId, { returned = true }, viewModel = vm)
            }
        }
        waitFor(vm) { it.shift?.state == "RECOVERY_REQUIRED" }
        val gap = vm.uiState.value.gaps.single()
        compose.runOnIdle { vm.load(row.vehicleId) }
        waitFor(vm) { !it.loading && it.shift?.version == 5L }
        assertEquals(gap, vm.uiState.value.gaps.single())
        listOf("Retomar", "Iniciar turno", "Iniciar registro por GPS", "Registrar ganhos", "Repasse recebido", "Metas").forEach {
            compose.onNodeWithText(it).assertDoesNotExist()
        }
        compose.runOnIdle { vm.end(row.vehicleId, "101") }
        assertEquals("RECOVERY_REQUIRED", runBlocking { store.findShift("owner-a", "android", row.shiftId) }?.state)
        compose.onNodeWithText("Minutos trabalhados confirmados").performScrollTo().typeWithoutKeyboard("0")
        compose.onNodeWithText("Confirmar revisão da lacuna").performScrollTo().performClick()
        waitFor(vm) { it.shift?.state == "PAUSED" }
        compose.onNodeWithText("Retomar").assertDoesNotExist()
        compose.runOnIdle { vm.end(row.vehicleId, "99") }
        assertEquals("PAUSED", runBlocking { store.findShift("owner-a", "android", row.shiftId) }?.state)
        compose.onNodeWithText("Hodômetro final (km)").performScrollTo().typeWithoutKeyboard("101")
        compose.onNodeWithText("Encerrar turno").performScrollTo().performClick()
        waitFor(vm) { !it.loading && it.shift == null }
        val closed = runBlocking { store.findShift("owner-a", "android", row.shiftId) }
        assertEquals("CLOSED", closed?.state)
        assertEquals(7L, closed?.version)
        assertEquals(101_000L, closed?.endOdometerMetres)
        assertEquals(1_234L, closed?.activeMillis)
        compose.onNodeWithText("Iniciar turno").assertDoesNotExist()
        compose.onNodeWithText(compose.activity.getString(com.anpfuel.app.R.string.driver_removed_return))
            .performScrollTo().performClick()
        assertTrue(returned)
        compose.runOnIdle { vm.load(vehicle) }
        waitFor(vm) { !it.loading && !it.shiftBlocked }
        compose.runOnIdle { vm.start(vehicle, "200") }
        waitFor(vm) { it.shift?.vehicleId == vehicle && it.shift?.state == "RUNNING" }
    }

    @Test fun removedPausedVehicleRejectsResumeNewEntriesAndAnotherOwnersClosure() {
        val row = seedRemovedShift("PAUSED")
        val vm = model()
        compose.runOnIdle { vm.load(row.vehicleId) }
        waitFor(vm) { it.shift == row.expectedShift() }
        compose.runOnIdle {
            vm.resume(row.vehicleId)
            vm.startGps()
            vm.start(row.vehicleId, "200")
            vm.savePayout(row.vehicleId, "10,00", "PAYOUT")
            vm.saveEarning(row.vehicleId, "TEST", "10,00", "", "")
            vm.end(vehicle, "101")
            vm.load(row.vehicleId)
        }
        waitFor(vm) { !it.loading && it.shift == row.expectedShift() }
        assertTrue(runBlocking { store.listPayouts("owner-a", "android").isEmpty() })
        assertTrue(runBlocking { store.listEarnings("owner-a", "android", row.vehicleId).isEmpty() })
        sessions.save(TestSessions.session("owner-b"))
        compose.runOnIdle { vm.end(row.vehicleId, "101") }
        waitFor(vm) { it.shiftBlocked && it.shift == null }
        assertEquals(row, runBlocking { store.findShift("owner-a", "android", row.shiftId) })
    }

    @Test fun choicesAreMadeAndReadInWordsAndStoredAsTheirCodes() {
        val vm = model()
        render(vm)
        compose.onNodeWithText("Alugado").performScrollTo().performClick()
        compose.onNodeWithText("Salvar configuração").performScrollTo().performClick()
        waitFor(vm) { it.cost?.ownership == "LEASED" }
        compose.onNodeWithText("Semanal").performScrollTo().performClick()
        compose.onNodeWithText("Meta (R$)").performScrollTo().typeWithoutKeyboard("500")
        compose.onNodeWithText("Salvar meta").performScrollTo().performClick()
        waitFor(vm) { it.goals.singleOrNull()?.period == "WEEKLY" }
        compose.onNodeWithText("Semanal: R$ 500,00", substring = true).performScrollTo()
        compose.onNodeWithText("Pneus").performScrollTo().performClick()
        compose.onNodeWithText("Intervalo (km)").performScrollTo().typeWithoutKeyboard("10000")
        compose.onNodeWithText("Salvar plano").performScrollTo().performClick()
        waitFor(vm) { it.maintenance.singleOrNull()?.kind == "TIRES" }
        compose.onNodeWithText("Pneus: próximo", substring = true).performScrollTo()
        listOf("OWNED", "LEASED", "ODOMETER", "GPS_ESTIMATE", "DAILY", "WEEKLY", "OIL", "TIRES", "UBER").forEach { code ->
            compose.onAllNodesWithText(code, substring = true).assertCountEquals(0)
        }
    }
}
