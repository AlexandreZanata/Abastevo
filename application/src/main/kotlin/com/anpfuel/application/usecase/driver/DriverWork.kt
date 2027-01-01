package com.anpfuel.application.usecase.driver

/** Private local work. Every read stays scoped to the account and origin supplied by the caller. */
interface DriverWork {
    suspend fun saveEarning(
        earning: DriverEarningRecord,
        revision: DriverEarningRevisionRecord,
        command: DriverLocalCommandRecord,
    )
    suspend fun startShift(shift: DriverShiftRecord)
    suspend fun updateShift(shift: DriverShiftRecord, gaps: List<DriverShiftGapRecord>, expectedVersion: Long)
    suspend fun currentShiftChecked(owner: String, origin: String): DriverShiftRecord?
    suspend fun vehicleExists(id: String): Boolean
    suspend fun listShiftGaps(owner: String, origin: String, shiftId: String): List<DriverShiftGapRecord>
    suspend fun savePayout(payout: DriverPayoutRecord)
    suspend fun listPayouts(owner: String, origin: String): List<DriverPayoutRecord>
    suspend fun saveCostSetting(setting: DriverCostSettingRecord)
    suspend fun findCostSetting(owner: String, origin: String, vehicleId: String): DriverCostSettingRecord?
    suspend fun listEarnings(owner: String, origin: String, vehicleId: String): List<DriverEarningRecord>
    suspend fun overlapCount(owner: String, origin: String, vehicleId: String, platform: String, from: Long, to: Long): Int
    suspend fun listDistances(owner: String, origin: String, vehicleId: String): List<DriverDistanceRecord>
    suspend fun saveGpsObservation(observation: DriverGpsObservationRecord)
    suspend fun saveReconciliation(row: DriverReconciliationRecord)
    suspend fun listReconciliations(owner: String, origin: String, vehicleId: String): List<DriverReconciliationRecord>
    suspend fun saveGoal(goal: DriverGoalRecord)
    suspend fun listGoals(owner: String, origin: String, vehicleId: String): List<DriverGoalRecord>
    suspend fun saveMaintenance(item: DriverMaintenanceRecord)
    suspend fun listMaintenance(owner: String, origin: String, vehicleId: String): List<DriverMaintenanceRecord>
}

data class DriverShiftRecord(
    val ownerAccount: String,
    val origin: String,
    val shiftId: String,
    val vehicleId: String,
    val timezone: String,
    val state: String,
    val version: Long,
    val lastBootId: String?,
    val lastElapsedMillis: Long?,
    val lastUtcMillis: Long?,
    val activeMillis: Long,
    val manuallyReviewedMillis: Long,
    val startOdometerMetres: Long? = null,
    val endOdometerMetres: Long? = null,
    val createdAtMillis: Long,
    val updatedAtMillis: Long,
) {
    override fun toString(): String = "DriverShiftRecord(redacted)"
}

data class DriverShiftGapRecord(
    val ownerAccount: String,
    val origin: String,
    val shiftId: String,
    val gapId: String,
    val reason: String,
    val previousBootId: String,
    val previousElapsedMillis: Long,
    val previousUtcMillis: Long,
    val nextBootId: String,
    val nextElapsedMillis: Long,
    val nextUtcMillis: Long,
    val reviewed: Boolean,
    val reviewedWorkMillis: Long?,
    val createdAtMillis: Long,
) {
    override fun toString(): String = "DriverShiftGapRecord(redacted)"
}

data class DriverEarningRecord(
    val ownerAccount: String,
    val origin: String,
    val recordId: String,
    val vehicleId: String,
    val platform: String,
    val coverage: String,
    val currency: String,
    val fromMillis: Long,
    val toMillis: Long,
    val timezone: String,
    val basis: String,
    val grossCentavos: Long?,
    val feesCentavos: Long?,
    val tipsCentavos: Long?,
    val bonusCentavos: Long?,
    val refundCentavos: Long?,
    val netCentavos: Long?,
    val revision: Long,
    val contentSha256: String,
    val updatedAtMillis: Long,
) {
    override fun toString(): String = "DriverEarningRecord(redacted)"
}

data class DriverEarningRevisionRecord(
    val ownerAccount: String,
    val origin: String,
    val recordId: String,
    val revision: Long,
    val bodyJson: String,
    val contentSha256: String,
    val createdAtMillis: Long,
) {
    override fun toString(): String = "DriverEarningRevisionRecord(redacted)"
}

data class DriverDistanceRecord(
    val ownerAccount: String,
    val origin: String,
    val observationId: String,
    val vehicleId: String,
    val segment: String,
    val basis: String,
    val fromMillis: Long,
    val toMillis: Long,
    val timezone: String,
    val metres: Long?,
    val complete: Boolean,
    val hasGap: Boolean,
    val quality: String,
    val qualityVersion: Int?,
    val qualityNote: String?,
    val startOdometerMetres: Long?,
    val endOdometerMetres: Long?,
    val contentSha256: String,
    val updatedAtMillis: Long,
) {
    override fun toString(): String = "DriverDistanceRecord(redacted)"
}

data class DriverLocalCommandRecord(
    val ownerAccount: String,
    val origin: String,
    val operationId: String,
    val kind: String,
    val bodySha256: String,
    val expectedRevision: Long,
    val state: String,
    val attempts: Int,
    val nextEligibleMillis: Long,
    val lastError: String?,
    val leaseUntilMillis: Long = 0,
    val updatedAtMillis: Long,
) {
    override fun toString(): String = "DriverLocalCommandRecord(redacted)"
}

data class DriverPayoutRecord(
    val ownerAccount: String,
    val origin: String,
    val payoutId: String,
    val vehicleId: String,
    val occurredAtMillis: Long,
    val amountCentavos: Long,
    val kind: String,
    val source: String,
    val note: String?,
    val createdAtMillis: Long,
) {
    override fun toString(): String = "DriverPayoutRecord(redacted)"
}

data class DriverCostSettingRecord(
    val ownerAccount: String,
    val origin: String,
    val vehicleId: String,
    val ownership: String,
    val monthlyAmountCentavos: Long?,
    val personalFractionPercent: Int,
    val effectiveFrom: String,
    val updatedAtMillis: Long,
) {
    override fun toString(): String = "DriverCostSettingRecord(redacted)"
}

data class DriverGpsObservationRecord(
    val ownerAccount: String,
    val origin: String,
    val observationId: String,
    val shiftId: String,
    val fromAtMillis: Long,
    val toAtMillis: Long,
    val metres: Long?,
    val complete: Boolean,
    val hasGap: Boolean,
    val createdAtMillis: Long,
) {
    override fun toString(): String = "DriverGpsObservationRecord(redacted)"
}

data class DriverReconciliationRecord(
    val ownerAccount: String,
    val origin: String,
    val vehicleId: String,
    val day: String,
    val basis: String,
    val odometerMetres: Long?,
    val gpsMetres: Long?,
    val paidMetres: Long?,
    val emptyMetres: Long?,
    val personalMetres: Long?,
    val complete: Boolean,
    val updatedAtMillis: Long,
) {
    override fun toString(): String = "DriverReconciliationRecord(redacted)"
}

data class DriverGoalRecord(
    val ownerAccount: String,
    val origin: String,
    val vehicleId: String,
    val goalId: String,
    val period: String,
    val metric: String,
    val targetCentavos: Long,
    val active: Boolean,
    val updatedAtMillis: Long,
) {
    override fun toString(): String = "DriverGoalRecord(redacted)"
}

data class DriverMaintenanceRecord(
    val ownerAccount: String,
    val origin: String,
    val vehicleId: String,
    val itemId: String,
    val kind: String,
    val intervalKm: Long?,
    val intervalDays: Long?,
    val baselineKm: Long?,
    val baselineDay: String?,
    val nextDueKm: Long?,
    val nextDueDay: String?,
    val lastServiceKm: Long?,
    val lastServiceDay: String?,
    val updatedAtMillis: Long,
) {
    override fun toString(): String = "DriverMaintenanceRecord(redacted)"
}
