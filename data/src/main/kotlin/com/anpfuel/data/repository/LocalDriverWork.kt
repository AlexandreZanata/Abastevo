package com.anpfuel.data.repository

import com.anpfuel.application.usecase.driver.DriverCostSettingRecord
import com.anpfuel.application.usecase.driver.DriverDistanceRecord
import com.anpfuel.application.usecase.driver.DriverEarningRecord
import com.anpfuel.application.usecase.driver.DriverEarningRevisionRecord
import com.anpfuel.application.usecase.driver.DriverGoalRecord
import com.anpfuel.application.usecase.driver.DriverGpsObservationRecord
import com.anpfuel.application.usecase.driver.DriverLocalCommandRecord
import com.anpfuel.application.usecase.driver.DriverMaintenanceRecord
import com.anpfuel.application.usecase.driver.DriverPayoutRecord
import com.anpfuel.application.usecase.driver.DriverReconciliationRecord
import com.anpfuel.application.usecase.driver.DriverShiftGapRecord
import com.anpfuel.application.usecase.driver.DriverShiftRecord
import com.anpfuel.application.usecase.driver.DriverWork
import com.anpfuel.data.local.entity.DriverCostSettingEntity
import com.anpfuel.data.local.entity.DriverDistanceEntity
import com.anpfuel.data.local.entity.DriverEarningEntity
import com.anpfuel.data.local.entity.DriverEarningRevisionEntity
import com.anpfuel.data.local.entity.DriverGoalEntity
import com.anpfuel.data.local.entity.DriverGpsObservationEntity
import com.anpfuel.data.local.entity.DriverLocalCommandEntity
import com.anpfuel.data.local.entity.DriverMaintenanceEntity
import com.anpfuel.data.local.entity.DriverPayoutEntity
import com.anpfuel.data.local.entity.DriverReconciliationEntity
import com.anpfuel.data.local.entity.DriverShiftEntity
import com.anpfuel.data.local.entity.DriverShiftGapEntity
import javax.inject.Inject

/** Keep Room records here and atomic owner and version checks in the store. */
class LocalDriverWork @Inject constructor(private val store: DriverLocalStore) : DriverWork {
    override suspend fun saveEarning(
        earning: DriverEarningRecord,
        revision: DriverEarningRevisionRecord,
        command: DriverLocalCommandRecord,
    ) =
        store.saveEarning(earning.toEntity(), revision.toEntity(), command.toEntity())

    override suspend fun startShift(shift: DriverShiftRecord) =
        store.startShift(shift.toEntity())

    override suspend fun updateShift(shift: DriverShiftRecord, gaps: List<DriverShiftGapRecord>, expectedVersion: Long) =
        store.updateShift(shift.toEntity(), gaps.map { it.toEntity() }, expectedVersion)

    override suspend fun currentShiftChecked(owner: String, origin: String): DriverShiftRecord? =
        store.currentShiftChecked(owner, origin)?.toRecord()

    override suspend fun vehicleExists(id: String): Boolean =
        store.vehicleExists(id)

    override suspend fun listShiftGaps(owner: String, origin: String, shiftId: String): List<DriverShiftGapRecord> =
        store.listShiftGaps(owner, origin, shiftId).map { it.toRecord() }

    override suspend fun savePayout(payout: DriverPayoutRecord) =
        store.savePayout(payout.toEntity())

    override suspend fun listPayouts(owner: String, origin: String): List<DriverPayoutRecord> =
        store.listPayouts(owner, origin).map { it.toRecord() }

    override suspend fun saveCostSetting(setting: DriverCostSettingRecord) =
        store.saveCostSetting(setting.toEntity())

    override suspend fun findCostSetting(owner: String, origin: String, vehicleId: String): DriverCostSettingRecord? =
        store.findCostSetting(owner, origin, vehicleId)?.toRecord()

    override suspend fun listEarnings(owner: String, origin: String, vehicleId: String): List<DriverEarningRecord> =
        store.listEarnings(owner, origin, vehicleId).map { it.toRecord() }

    override suspend fun overlapCount(owner: String, origin: String, vehicleId: String, platform: String, from: Long, to: Long): Int =
        store.overlapCount(owner, origin, vehicleId, platform, from, to)

    override suspend fun listDistances(owner: String, origin: String, vehicleId: String): List<DriverDistanceRecord> =
        store.listDistances(owner, origin, vehicleId).map { it.toRecord() }

    override suspend fun saveGpsObservation(observation: DriverGpsObservationRecord) =
        store.saveGpsObservation(observation.toEntity())

    override suspend fun saveReconciliation(row: DriverReconciliationRecord) =
        store.saveReconciliation(row.toEntity())

    override suspend fun listReconciliations(owner: String, origin: String, vehicleId: String): List<DriverReconciliationRecord> =
        store.listReconciliations(owner, origin, vehicleId).map { it.toRecord() }

    override suspend fun saveGoal(goal: DriverGoalRecord) =
        store.saveGoal(goal.toEntity())

    override suspend fun listGoals(owner: String, origin: String, vehicleId: String): List<DriverGoalRecord> =
        store.listGoals(owner, origin, vehicleId).map { it.toRecord() }

    override suspend fun saveMaintenance(item: DriverMaintenanceRecord) =
        store.saveMaintenance(item.toEntity())

    override suspend fun listMaintenance(owner: String, origin: String, vehicleId: String): List<DriverMaintenanceRecord> =
        store.listMaintenance(owner, origin, vehicleId).map { it.toRecord() }
}

private fun DriverShiftRecord.toEntity() = DriverShiftEntity(
    ownerAccount = ownerAccount,
    origin = origin,
    shiftId = shiftId,
    vehicleId = vehicleId,
    timezone = timezone,
    state = state,
    version = version,
    lastBootId = lastBootId,
    lastElapsedMillis = lastElapsedMillis,
    lastUtcMillis = lastUtcMillis,
    activeMillis = activeMillis,
    manuallyReviewedMillis = manuallyReviewedMillis,
    startOdometerMetres = startOdometerMetres,
    endOdometerMetres = endOdometerMetres,
    createdAtMillis = createdAtMillis,
    updatedAtMillis = updatedAtMillis,
)

private fun DriverShiftEntity.toRecord() = DriverShiftRecord(
    ownerAccount = ownerAccount,
    origin = origin,
    shiftId = shiftId,
    vehicleId = vehicleId,
    timezone = timezone,
    state = state,
    version = version,
    lastBootId = lastBootId,
    lastElapsedMillis = lastElapsedMillis,
    lastUtcMillis = lastUtcMillis,
    activeMillis = activeMillis,
    manuallyReviewedMillis = manuallyReviewedMillis,
    startOdometerMetres = startOdometerMetres,
    endOdometerMetres = endOdometerMetres,
    createdAtMillis = createdAtMillis,
    updatedAtMillis = updatedAtMillis,
)

private fun DriverShiftGapRecord.toEntity() = DriverShiftGapEntity(
    ownerAccount = ownerAccount,
    origin = origin,
    shiftId = shiftId,
    gapId = gapId,
    reason = reason,
    previousBootId = previousBootId,
    previousElapsedMillis = previousElapsedMillis,
    previousUtcMillis = previousUtcMillis,
    nextBootId = nextBootId,
    nextElapsedMillis = nextElapsedMillis,
    nextUtcMillis = nextUtcMillis,
    reviewed = reviewed,
    reviewedWorkMillis = reviewedWorkMillis,
    createdAtMillis = createdAtMillis,
)

private fun DriverShiftGapEntity.toRecord() = DriverShiftGapRecord(
    ownerAccount = ownerAccount,
    origin = origin,
    shiftId = shiftId,
    gapId = gapId,
    reason = reason,
    previousBootId = previousBootId,
    previousElapsedMillis = previousElapsedMillis,
    previousUtcMillis = previousUtcMillis,
    nextBootId = nextBootId,
    nextElapsedMillis = nextElapsedMillis,
    nextUtcMillis = nextUtcMillis,
    reviewed = reviewed,
    reviewedWorkMillis = reviewedWorkMillis,
    createdAtMillis = createdAtMillis,
)

private fun DriverEarningRecord.toEntity() = DriverEarningEntity(
    ownerAccount = ownerAccount,
    origin = origin,
    recordId = recordId,
    vehicleId = vehicleId,
    platform = platform,
    coverage = coverage,
    currency = currency,
    fromMillis = fromMillis,
    toMillis = toMillis,
    timezone = timezone,
    basis = basis,
    grossCentavos = grossCentavos,
    feesCentavos = feesCentavos,
    tipsCentavos = tipsCentavos,
    bonusCentavos = bonusCentavos,
    refundCentavos = refundCentavos,
    netCentavos = netCentavos,
    revision = revision,
    contentSha256 = contentSha256,
    updatedAtMillis = updatedAtMillis,
)

private fun DriverEarningEntity.toRecord() = DriverEarningRecord(
    ownerAccount = ownerAccount,
    origin = origin,
    recordId = recordId,
    vehicleId = vehicleId,
    platform = platform,
    coverage = coverage,
    currency = currency,
    fromMillis = fromMillis,
    toMillis = toMillis,
    timezone = timezone,
    basis = basis,
    grossCentavos = grossCentavos,
    feesCentavos = feesCentavos,
    tipsCentavos = tipsCentavos,
    bonusCentavos = bonusCentavos,
    refundCentavos = refundCentavos,
    netCentavos = netCentavos,
    revision = revision,
    contentSha256 = contentSha256,
    updatedAtMillis = updatedAtMillis,
)

private fun DriverEarningRevisionRecord.toEntity() = DriverEarningRevisionEntity(
    ownerAccount = ownerAccount,
    origin = origin,
    recordId = recordId,
    revision = revision,
    bodyJson = bodyJson,
    contentSha256 = contentSha256,
    createdAtMillis = createdAtMillis,
)

private fun DriverDistanceEntity.toRecord() = DriverDistanceRecord(
    ownerAccount = ownerAccount,
    origin = origin,
    observationId = observationId,
    vehicleId = vehicleId,
    segment = segment,
    basis = basis,
    fromMillis = fromMillis,
    toMillis = toMillis,
    timezone = timezone,
    metres = metres,
    complete = complete,
    hasGap = hasGap,
    quality = quality,
    qualityVersion = qualityVersion,
    qualityNote = qualityNote,
    startOdometerMetres = startOdometerMetres,
    endOdometerMetres = endOdometerMetres,
    contentSha256 = contentSha256,
    updatedAtMillis = updatedAtMillis,
)

private fun DriverLocalCommandRecord.toEntity() = DriverLocalCommandEntity(
    ownerAccount = ownerAccount,
    origin = origin,
    operationId = operationId,
    kind = kind,
    bodySha256 = bodySha256,
    expectedRevision = expectedRevision,
    state = state,
    attempts = attempts,
    nextEligibleMillis = nextEligibleMillis,
    lastError = lastError,
    leaseUntilMillis = leaseUntilMillis,
    updatedAtMillis = updatedAtMillis,
)

private fun DriverPayoutRecord.toEntity() = DriverPayoutEntity(
    ownerAccount = ownerAccount,
    origin = origin,
    payoutId = payoutId,
    vehicleId = vehicleId,
    occurredAtMillis = occurredAtMillis,
    amountCentavos = amountCentavos,
    kind = kind,
    source = source,
    note = note,
    createdAtMillis = createdAtMillis,
)

private fun DriverPayoutEntity.toRecord() = DriverPayoutRecord(
    ownerAccount = ownerAccount,
    origin = origin,
    payoutId = payoutId,
    vehicleId = vehicleId,
    occurredAtMillis = occurredAtMillis,
    amountCentavos = amountCentavos,
    kind = kind,
    source = source,
    note = note,
    createdAtMillis = createdAtMillis,
)

private fun DriverCostSettingRecord.toEntity() = DriverCostSettingEntity(
    ownerAccount = ownerAccount,
    origin = origin,
    vehicleId = vehicleId,
    ownership = ownership,
    monthlyAmountCentavos = monthlyAmountCentavos,
    personalFractionPercent = personalFractionPercent,
    effectiveFrom = effectiveFrom,
    updatedAtMillis = updatedAtMillis,
)

private fun DriverCostSettingEntity.toRecord() = DriverCostSettingRecord(
    ownerAccount = ownerAccount,
    origin = origin,
    vehicleId = vehicleId,
    ownership = ownership,
    monthlyAmountCentavos = monthlyAmountCentavos,
    personalFractionPercent = personalFractionPercent,
    effectiveFrom = effectiveFrom,
    updatedAtMillis = updatedAtMillis,
)

private fun DriverGpsObservationRecord.toEntity() = DriverGpsObservationEntity(
    ownerAccount = ownerAccount,
    origin = origin,
    observationId = observationId,
    shiftId = shiftId,
    fromAtMillis = fromAtMillis,
    toAtMillis = toAtMillis,
    metres = metres,
    complete = complete,
    hasGap = hasGap,
    createdAtMillis = createdAtMillis,
)

private fun DriverReconciliationRecord.toEntity() = DriverReconciliationEntity(
    ownerAccount = ownerAccount,
    origin = origin,
    vehicleId = vehicleId,
    day = day,
    basis = basis,
    odometerMetres = odometerMetres,
    gpsMetres = gpsMetres,
    paidMetres = paidMetres,
    emptyMetres = emptyMetres,
    personalMetres = personalMetres,
    complete = complete,
    updatedAtMillis = updatedAtMillis,
)

private fun DriverReconciliationEntity.toRecord() = DriverReconciliationRecord(
    ownerAccount = ownerAccount,
    origin = origin,
    vehicleId = vehicleId,
    day = day,
    basis = basis,
    odometerMetres = odometerMetres,
    gpsMetres = gpsMetres,
    paidMetres = paidMetres,
    emptyMetres = emptyMetres,
    personalMetres = personalMetres,
    complete = complete,
    updatedAtMillis = updatedAtMillis,
)

private fun DriverGoalRecord.toEntity() = DriverGoalEntity(
    ownerAccount = ownerAccount,
    origin = origin,
    vehicleId = vehicleId,
    goalId = goalId,
    period = period,
    metric = metric,
    targetCentavos = targetCentavos,
    active = active,
    updatedAtMillis = updatedAtMillis,
)

private fun DriverGoalEntity.toRecord() = DriverGoalRecord(
    ownerAccount = ownerAccount,
    origin = origin,
    vehicleId = vehicleId,
    goalId = goalId,
    period = period,
    metric = metric,
    targetCentavos = targetCentavos,
    active = active,
    updatedAtMillis = updatedAtMillis,
)

private fun DriverMaintenanceRecord.toEntity() = DriverMaintenanceEntity(
    ownerAccount = ownerAccount,
    origin = origin,
    vehicleId = vehicleId,
    itemId = itemId,
    kind = kind,
    intervalKm = intervalKm,
    intervalDays = intervalDays,
    baselineKm = baselineKm,
    baselineDay = baselineDay,
    nextDueKm = nextDueKm,
    nextDueDay = nextDueDay,
    lastServiceKm = lastServiceKm,
    lastServiceDay = lastServiceDay,
    updatedAtMillis = updatedAtMillis,
)

private fun DriverMaintenanceEntity.toRecord() = DriverMaintenanceRecord(
    ownerAccount = ownerAccount,
    origin = origin,
    vehicleId = vehicleId,
    itemId = itemId,
    kind = kind,
    intervalKm = intervalKm,
    intervalDays = intervalDays,
    baselineKm = baselineKm,
    baselineDay = baselineDay,
    nextDueKm = nextDueKm,
    nextDueDay = nextDueDay,
    lastServiceKm = lastServiceKm,
    lastServiceDay = lastServiceDay,
    updatedAtMillis = updatedAtMillis,
)
