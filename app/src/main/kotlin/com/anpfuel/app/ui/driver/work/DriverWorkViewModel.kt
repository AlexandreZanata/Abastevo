package com.anpfuel.app.ui.driver.work

import android.content.Context
import android.provider.Settings
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.application.portable.AuthSessionStore
import com.anpfuel.application.usecase.driver.DriverCostSettingRecord
import com.anpfuel.application.usecase.driver.DriverDistanceRecord
import com.anpfuel.application.usecase.driver.DriverEarningRecord
import com.anpfuel.application.usecase.driver.DriverEarningRevisionRecord
import com.anpfuel.application.usecase.driver.DriverGoalRecord
import com.anpfuel.application.usecase.driver.DriverLocalCommandRecord
import com.anpfuel.application.usecase.driver.DriverMaintenanceRecord
import com.anpfuel.application.usecase.driver.DriverReconciliationRecord
import com.anpfuel.application.usecase.driver.DriverPayoutRecord
import com.anpfuel.application.usecase.driver.DriverShiftRecord
import com.anpfuel.application.usecase.driver.DriverShiftGapRecord
import com.anpfuel.data.local.preferences.DriverDayStore
import com.anpfuel.application.usecase.driver.DriverWork
import com.anpfuel.domain.driver.DriverClock
import com.anpfuel.domain.driver.DriverDayEarnings
import com.anpfuel.domain.driver.DriverShiftAction
import com.anpfuel.domain.driver.DriverWorkInput
import dagger.hilt.android.lifecycle.HiltViewModel
import dagger.hilt.android.qualifiers.ApplicationContext
import java.text.DecimalFormatSymbols
import java.time.Instant
import java.time.LocalDate
import java.time.ZoneId
import java.util.Locale
import java.util.UUID
import javax.inject.Inject
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.launch
import kotlinx.coroutines.delay

data class DriverWorkState(
    val loading: Boolean = true,
    val shift: DriverShiftRecord? = null,
    val shiftBlocked: Boolean = false,
    val vehicleRemoved: Boolean = false,
    val removedShiftClosed: Boolean = false,
    val gaps: List<DriverShiftGapRecord> = emptyList(),
    val earnings: List<DriverEarningRecord> = emptyList(),
    val payouts: List<DriverPayoutRecord> = emptyList(),
    val distances: List<DriverDistanceRecord> = emptyList(),
    val cost: DriverCostSettingRecord? = null,
    val reconciliations: List<DriverReconciliationRecord> = emptyList(),
    val goals: List<DriverGoalRecord> = emptyList(),
    val maintenance: List<DriverMaintenanceRecord> = emptyList(),
    val message: String? = null,
    val activeMillis: Long = 0,
)

/** Net earnings per km of [day], in centavos. */
data class DriverDayRate(val day: LocalDate, val centavosPerKm: Long)

@HiltViewModel
class DriverWorkViewModel @Inject constructor(
    private val store: DriverWork,
    private val sessions: AuthSessionStore,
    @ApplicationContext private val context: Context,
    private val drafts: DayEstimateDrafts = DayEstimateDrafts(),
) : ViewModel() {
    private val state = MutableStateFlow(DriverWorkState())
    val uiState = state.asStateFlow()
    private val origin = "android"
    private val owner: String get() = sessions.load()?.accountId ?: "local"

    /** The open estimate of the loaded vehicle and account. Null until the driver opens it. */
    internal var estimate by mutableStateOf<DayEstimate?>(null)
        private set
    private var initializedOwner: String? = null
    private var loadedVehicleId: String? = null
    private var loadJob: Job? = null
    private var transitionJob: Job? = null
    private var checkpointStarted = false

    fun load(vehicleId: String) {
        val ownerAtStart = owner
        loadJob?.cancel()
        if (vehicleId != loadedVehicleId || initializedOwner != ownerAtStart) {
            estimate = null
            state.value = DriverWorkState()
        }
        loadedVehicleId = vehicleId
        loadJob = viewModelScope.launch {
            try {
                refresh(vehicleId, ownerAtStart, opening = true)
                if (estimate == null && drafts.unsaved(ownerAtStart, vehicleId) != null) openEstimate(vehicleId)
                if (!checkpointStarted && !state.value.vehicleRemoved && !state.value.shiftBlocked) {
                    checkpointStarted = true
                    viewModelScope.launch {
                        while (true) {
                            delay(30_000)
                            checkpointActiveShift()
                        }
                    }
                }
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (error: RuntimeException) {
                if (error !is IllegalStateException && error !is IllegalArgumentException) throw error
                initializedOwner = null
                state.value = DriverWorkState(loading = false, shiftBlocked = true, message = "Não foi possível recuperar o turno. Os dados permanecem salvos para revisão.")
            }
        }
    }

    internal fun checkpointActiveShift() {
        val active = state.value.shift ?: return
        if (active.state == "RUNNING") transition(active.vehicleId, DriverShiftAction.CHECKPOINT)
    }

    private suspend fun checkScope(vehicleId: String, ownerAtStart: String) {
        currentCoroutineContext().ensureActive()
        check(owner == ownerAtStart && vehicleId == loadedVehicleId)
    }

    private suspend fun refresh(
        vehicleId: String,
        ownerAtStart: String,
        opening: Boolean = false,
        closed: Boolean = false,
    ) {
        checkScope(vehicleId, ownerAtStart)
        val removed = vehicleId.isBlank() || !store.vehicleExists(vehicleId)
        checkScope(vehicleId, ownerAtStart)
        var shift = store.currentShiftChecked(ownerAtStart, origin)
        checkScope(vehicleId, ownerAtStart)
        check(shift == null || (shift.ownerAccount == ownerAtStart && shift.origin == origin))
        if (shift != null && shift.vehicleId != vehicleId) {
            initializedOwner = null
            state.value = DriverWorkState(loading = false, shiftBlocked = true, message = "Existe um turno ativo em outro veículo. Abra esse veículo para continuar.")
            return
        }
        val shiftId = shift?.shiftId
        var gaps = shiftId?.let { store.listShiftGaps(ownerAtStart, origin, it) }.orEmpty()
        checkScope(vehicleId, ownerAtStart)
        check(gaps.all { it.ownerAccount == ownerAtStart && it.origin == origin && it.shiftId == shiftId })
        if (shift?.state == "RUNNING" && (removed || (opening && initializedOwner != ownerAtStart))) {
            val (recovered, nextGaps) = DriverWorkShiftTransition.apply(
                shift, gaps, DriverShiftAction.RECOVER, clock(), UUID.randomUUID().toString(),
            )
            checkScope(vehicleId, ownerAtStart)
            store.updateShift(recovered, nextGaps, shift.version)
            checkScope(vehicleId, ownerAtStart)
            DriverGpsService.stop(context)
            shift = recovered
            gaps = nextGaps
        }
        initializedOwner = ownerAtStart
        if (removed) {
            // A historical shift is reviewable, but it is never a replacement vehicle.
            state.value = DriverWorkState(
                loading = false, shift = shift, gaps = gaps, shiftBlocked = shift == null,
                vehicleRemoved = true, removedShiftClosed = shift == null && (closed || state.value.removedShiftClosed),
                activeMillis = shift?.activeMillis ?: 0,
            )
            return
        }
        val next = DriverWorkState(
            loading = false, shift = shift, gaps = gaps,
            earnings = store.listEarnings(ownerAtStart, origin, vehicleId),
            // The store lists all vehicles for this owner and origin. Never assign an unlinked payout.
            payouts = store.listPayouts(ownerAtStart, origin).filter { it.vehicleId.isNotBlank() && it.vehicleId == vehicleId },
            distances = store.listDistances(ownerAtStart, origin, vehicleId),
            cost = store.findCostSetting(ownerAtStart, origin, vehicleId),
            reconciliations = store.listReconciliations(ownerAtStart, origin, vehicleId),
            goals = store.listGoals(ownerAtStart, origin, vehicleId),
            maintenance = store.listMaintenance(ownerAtStart, origin, vehicleId),
            activeMillis = shift?.activeMillis ?: 0,
        )
        checkScope(vehicleId, ownerAtStart)
        state.value = next
    }

    private fun canRecord(vehicleId: String, account: String): Boolean =
        !state.value.loading && !state.value.shiftBlocked && !state.value.vehicleRemoved &&
            loadedVehicleId == vehicleId && initializedOwner == account && owner == account

    internal fun openEstimate(vehicleId: String) {
        val account = initializedOwner ?: return
        if (!canRecord(vehicleId, account)) return
        estimate = DayEstimate(
            DriverDayStore(context, account, vehicleId) { canRecord(vehicleId, account) },
            drafts.open(account, vehicleId),
        )
    }

    private fun clock(): DriverClock = DriverClock(
        "boot-" + Settings.Global.getInt(context.contentResolver, Settings.Global.BOOT_COUNT, 0),
        android.os.SystemClock.elapsedRealtime(), System.currentTimeMillis(),
    )

    fun start(vehicleId: String, startKm: String) {
        val metres = parseKm(startKm)?.takeIf { it >= 0 } ?: return fail("Odômetro inicial inválido.")
        val ownerAtStart = owner
        if (!canRecord(vehicleId, ownerAtStart)) return
        viewModelScope.launch {
            try {
                if (!canRecord(vehicleId, ownerAtStart)) return@launch
                val now = clock()
                val id = UUID.randomUUID().toString()
                val row = DriverShiftRecord(
                    ownerAtStart, origin, id, vehicleId, ZoneId.systemDefault().id, "RUNNING", 1,
                    now.bootId, now.elapsedMillis, now.utcMillis, 0, 0, null, null, now.utcMillis, now.utcMillis,
                ).copy(startOdometerMetres = metres)
                check(owner == ownerAtStart)
                store.startShift(row)
                refresh(vehicleId, ownerAtStart)
            } catch (_: IllegalStateException) {
                if (owner != ownerAtStart) {
                    initializedOwner = null
                    state.value = DriverWorkState(loading = false, shiftBlocked = true)
                }
                fail("Já existe um turno ativo ou houve conflito. Reabra a tela para revisar.")
            }
        }
    }

    fun pause(vehicleId: String) = transition(vehicleId, DriverShiftAction.PAUSE)
    fun resume(vehicleId: String) = transition(vehicleId, DriverShiftAction.RESUME)
    fun end(vehicleId: String, endKm: String) {
        val metres = parseKm(endKm)?.takeIf { it >= 0 } ?: return fail("Odômetro final inválido.")
        val row = state.value.shift ?: return fail("Nenhum turno ativo.")
        val startMetres = row.startOdometerMetres
        if (startMetres != null && metres < startMetres) return fail("Odômetro final menor que o inicial.")
        if (state.value.gaps.any { !it.reviewed || it.reviewedWorkMillis == null }) return fail("Revise todas as lacunas antes de encerrar o turno.")
        transition(vehicleId, DriverShiftAction.END, endMetres = metres)
    }

    private fun transition(vehicleId: String, action: DriverShiftAction, endMetres: Long? = null, gapId: String? = null, reviewedWorkMillis: Long? = null) {
        val row = state.value.shift ?: return
        if (row.origin != origin || row.vehicleId != vehicleId || loadedVehicleId != vehicleId) return
        if (state.value.vehicleRemoved && action != DriverShiftAction.END && action != DriverShiftAction.REVIEW_GAP) return
        if (transitionJob?.isActive == true) return
        val gaps = state.value.gaps
        val ownerAtStart = owner
        transitionJob = viewModelScope.launch {
            try {
                checkScope(vehicleId, ownerAtStart)
                check(row.ownerAccount == ownerAtStart && initializedOwner == ownerAtStart)
                val (candidate, nextGaps) = DriverWorkShiftTransition.apply(row, gaps, action, clock(), UUID.randomUUID().toString(), gapId, reviewedWorkMillis)
                val updated = if (candidate.state == "CLOSED") candidate.copy(endOdometerMetres = endMetres) else candidate
                checkScope(vehicleId, ownerAtStart)
                store.updateShift(updated, nextGaps, row.version)
                checkScope(vehicleId, ownerAtStart)
                if (updated.state != "RUNNING") DriverGpsService.stop(context)
                refresh(vehicleId, ownerAtStart, closed = updated.state == "CLOSED")
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (error: RuntimeException) {
                if (error !is IllegalStateException && error !is IllegalArgumentException) throw error
                if (loadedVehicleId != vehicleId || initializedOwner != row.ownerAccount) return@launch
                if (row.ownerAccount == ownerAtStart && owner == ownerAtStart) {
                    try {
                        refresh(vehicleId, ownerAtStart)
                    } catch (cancelled: CancellationException) {
                        throw cancelled
                    } catch (_: IllegalStateException) {
                        initializedOwner = null
                        state.value = DriverWorkState(loading = false, shiftBlocked = true)
                    }
                } else {
                    initializedOwner = null
                    state.value = DriverWorkState(loading = false, shiftBlocked = true)
                }
                fail("O turno mudou ou não pôde ser recuperado. Os dados permanecem salvos para revisão.")
            }
        }
    }

    fun startGps() {
        val shift = state.value.shift ?: return fail("Inicie um turno antes do GPS.")
        if (shift.origin != origin || !canRecord(shift.vehicleId, shift.ownerAccount) || shift.state != "RUNNING") {
            return fail("O GPS exige um turno em andamento.")
        }
        DriverGpsService.start(context, shift.shiftId)
    }
    fun stopGps() = DriverGpsService.stop(context)

    fun reviewGap(vehicleId: String, gapId: String, minutes: String) {
        val gap = state.value.gaps.singleOrNull { it.gapId == gapId && (!it.reviewed || it.reviewedWorkMillis == null) } ?: return fail("Lacuna não encontrada.")
        val amount = minutes.toLongOrNull()?.takeIf { it >= 0 && it <= Long.MAX_VALUE / 60_000 }?.times(60_000)
            ?: return fail("Informe os minutos trabalhados na lacuna, inclusive zero quando confirmado.")
        val wallGap = gap.nextUtcMillis - gap.previousUtcMillis
        if (amount > 0 && (wallGap < 0 || amount > wallGap)) return fail("Duração não verificável; mantenha a lacuna pendente.")
        transition(vehicleId, DriverShiftAction.REVIEW_GAP, gapId = gapId, reviewedWorkMillis = amount)
    }

    private fun saveForVehicle(vehicleId: String, save: suspend (String) -> Boolean) {
        val account = owner
        if (!canRecord(vehicleId, account)) return
        viewModelScope.launch {
            if (!canRecord(vehicleId, account)) return@launch
            if (!store.vehicleExists(vehicleId)) {
                if (canRecord(vehicleId, account)) load(vehicleId)
                return@launch
            }
            if (!canRecord(vehicleId, account)) return@launch
            if (save(account) && canRecord(vehicleId, account)) load(vehicleId)
        }
    }

    fun saveEarning(vehicleId: String, platform: String, netInput: String, tipsInput: String, feesInput: String) {
        val net = parseMoney(netInput) ?: return fail("Ganho inválido.")
        val tips = tipsInput.takeIf { it.isNotBlank() }?.let { parseMoney(it) ?: return fail("Gorjeta inválida.") }
        val fees = feesInput.takeIf { it.isNotBlank() }?.let { parseMoney(it) ?: return fail("Taxa inválida.") }
        saveForVehicle(vehicleId) { account ->
            val day = LocalDate.now().atStartOfDay(ZoneId.systemDefault()).toInstant().toEpochMilli()
            val end = day + 86_400_000
            val overlap = store.overlapCount(account, origin, vehicleId, platform, day, end)
            if (!canRecord(vehicleId, account)) return@saveForVehicle false
            if (overlap > 0) {
                fail("Já existe ganho nessa janela.")
                return@saveForVehicle false
            }
            val id = UUID.randomUUID().toString()
            val revision = DriverEarningRevisionRecord(account, origin, id, 1, "{}", "a".repeat(64), System.currentTimeMillis())
            val earning = DriverEarningRecord(
                account, origin, id, vehicleId, platform, "SUMMARY", "BRL", day, end, ZoneId.systemDefault().id,
                "DETAILED", null, fees, tips, null, null, net, 1, "a".repeat(64), System.currentTimeMillis(),
            )
            val command = DriverLocalCommandRecord(account, origin, UUID.randomUUID().toString(), "EARNING_SAVE", "a".repeat(64), 0, "PENDING", 0, 0, null, 0, System.currentTimeMillis())
            store.saveEarning(earning, revision, command)
            true
        }
    }

    fun savePayout(vehicleId: String, amountInput: String, kind: String) {
        if (vehicleId.isBlank()) return
        val amount = parseMoney(amountInput) ?: return fail("Repasse inválido.")
        saveForVehicle(vehicleId) { account ->
            val now = System.currentTimeMillis()
            store.savePayout(
                DriverPayoutRecord(account, origin, UUID.randomUUID().toString(), vehicleId, now, amount, kind, "manual", null, now),
            )
            true
        }
    }

    fun saveCost(vehicleId: String, ownership: String, amountInput: String, personalInput: String) {
        val amount = amountInput.takeIf { it.isNotBlank() }?.let { parseMoney(it) ?: return fail("Custo inválido.") }
        val personal = personalInput.toIntOrNull()?.takeIf { it in 0..100 } ?: return fail("Fração pessoal inválida.")
        saveForVehicle(vehicleId) { account ->
            store.saveCostSetting(DriverCostSettingRecord(account, origin, vehicleId, ownership, amount, personal, LocalDate.now().toString(), System.currentTimeMillis()))
            true
        }
    }


    fun saveReconciliation(vehicleId: String, basis: String, odometerKm: String, gpsKm: String, paidKm: String, personalKm: String) {
        val odo = parseKm(odometerKm) ?: return fail("Odômetro inválido.")
        val gps = gpsKm.takeIf { it.isNotBlank() }?.let { parseKm(it) ?: return fail("GPS inválido.") }
        val paid = parseKm(paidKm) ?: return fail("Km pago inválido.")
        val personal = personalKm.takeIf { it.isNotBlank() }?.let { parseKm(it) ?: return fail("Km pessoal inválido.") }
        val empty = if (personal != null && paid <= odo && (paid + personal) <= odo) odo - paid - personal else null
        saveForVehicle(vehicleId) { account ->
            store.saveReconciliation(DriverReconciliationRecord(
                account, origin, vehicleId, LocalDate.now().toString(), basis, odo, gps, paid, empty, personal,
                empty != null, System.currentTimeMillis(),
            ))
            true
        }
    }

    fun saveGoal(vehicleId: String, period: String, metric: String, targetInput: String) {
        val target = parseMoney(targetInput) ?: return fail("Meta inválida.")
        saveForVehicle(vehicleId) { account ->
            store.saveGoal(DriverGoalRecord(account, origin, vehicleId, UUID.randomUUID().toString(), period, metric, target, true, System.currentTimeMillis()))
            true
        }
    }

    fun saveMaintenance(vehicleId: String, kind: String, intervalKmInput: String, intervalDaysInput: String, baselineKmInput: String) {
        val intervalKm = intervalKmInput.takeIf { it.isNotBlank() }?.let { parseKm(it) ?: return fail("Intervalo inválido.") }
        val intervalDays = intervalDaysInput.takeIf { it.isNotBlank() }?.toLongOrNull() ?: if (intervalDaysInput.isBlank()) null else return fail("Dias inválidos.")
        val baseline = baselineKmInput.takeIf { it.isNotBlank() }?.let { parseKm(it) ?: return fail("Base inválida.") }
        if (intervalKm == null && intervalDays == null) return fail("Informe km ou dias.")
        val today = LocalDate.now()
        saveForVehicle(vehicleId) { account ->
            store.saveMaintenance(DriverMaintenanceRecord(
                account, origin, vehicleId, UUID.randomUUID().toString(), kind, intervalKm, intervalDays,
                baseline, today.toString(), baseline?.let { intervalKm?.let { km -> it + km } }, intervalDays?.let { today.plusDays(it).toString() },
                baseline, today.toString(), System.currentTimeMillis(),
            ))
            true
        }
    }

    fun markService(vehicleId: String, item: DriverMaintenanceRecord, kmInput: String) {
        val km = if (kmInput.isBlank()) item.lastServiceKm else parseKm(kmInput) ?: return fail("Km do serviço inválido.")
        val today = LocalDate.now()
        saveForVehicle(vehicleId) { account ->
            if (item.ownerAccount != account || item.origin != origin || item.vehicleId != vehicleId) return@saveForVehicle false
            store.saveMaintenance(item.copy(lastServiceKm = km ?: item.lastServiceKm, lastServiceDay = today.toString(),
                nextDueKm = km?.let { v -> item.intervalKm?.let { v + it } } ?: item.nextDueKm,
                nextDueDay = item.intervalDays?.let { today.plusDays(it).toString() } ?: item.nextDueDay,
                updatedAtMillis = System.currentTimeMillis()))
            true
        }
    }

    fun recordedResult(): Long {
        val earned = state.value.earnings.sumOf { it.netCentavos ?: 0L }
        val cost = state.value.cost?.let { recordedCost(it.monthlyAmountCentavos, it.personalFractionPercent) } ?: 0L
        return recordedResult(earned, cost)
    }

    private fun fail(message: String) { state.value = state.value.copy(message = message) }
    fun clearMessage() { state.value = state.value.copy(message = null) }

    companion object {
        private fun decimalMark(): Char = DecimalFormatSymbols.getInstance().decimalSeparator
        fun parseMoney(raw: String, decimalMark: Char = decimalMark()): Long? = DriverWorkInput.centavos(raw, decimalMark)
        fun parseKm(raw: String, decimalMark: Char = decimalMark()): Long? = DriverWorkInput.metres(raw, decimalMark)
        fun recordedCost(monthlyCentavos: Long?, personalPercent: Int): Long =
            monthlyCentavos?.let { it * (100 - personalPercent) / 100 } ?: 0L
        fun recordedResult(earned: Long, cost: Long): Long = earned - cost

        /** Earnings per km of the day of the last saved distance (B-BR-DRV-15). */
        fun dayEarnings(earnings: List<DriverEarningRecord>, distance: DriverReconciliationRecord?): DriverDayRate? {
            val day = distance?.let { runCatching { LocalDate.parse(it.day) }.getOrNull() } ?: return null
            val net = earnings.filter { row ->
                runCatching { Instant.ofEpochMilli(row.fromMillis).atZone(ZoneId.of(row.timezone)).toLocalDate() }.getOrNull() == day
            }.mapNotNull { it.netCentavos }
            val rate = DriverDayEarnings.centavosPerKm(
                net.takeIf { it.isNotEmpty() }?.sum(), distance.odometerMetres ?: distance.gpsMetres,
            ) ?: return null
            return DriverDayRate(day, rate)
        }
    }
}
