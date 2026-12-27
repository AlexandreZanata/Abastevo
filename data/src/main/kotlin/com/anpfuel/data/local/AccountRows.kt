package com.anpfuel.data.local

import androidx.room.withTransaction
import androidx.sqlite.db.SupportSQLiteDatabase

/** The tables whose rows belong to one account. The store of saved places and trips erases its own. */
internal object AccountRows {
    /** The driver screens keep this fixed origin instead of the address of the API. */
    private const val DRIVER_ORIGIN = "android"

    val tables = listOf(
        "driver_shift", "driver_shift_gap", "driver_earning", "driver_earning_revision", "driver_distance",
        "driver_local_command", "driver_draft", "driver_payout", "driver_cost_setting", "driver_gps_observation",
        "driver_reconciliation", "driver_goal", "driver_maintenance", "ledger_draft", "ledger_erased",
        "premium_outbox", "premium_cursor", "vehicle_capability_lease",
    )

    suspend fun erase(database: AnpFuelDatabase, account: String, origin: String) =
        database.withTransaction { erase(database.openHelper.writableDatabase, account, origin) }

    fun erase(rows: SupportSQLiteDatabase, account: String, origin: String) = tables.forEach { table ->
        rows.execSQL("DELETE FROM $table WHERE owner_account = ? AND origin IN (?, ?)", arrayOf(account, origin, DRIVER_ORIGIN))
    }
}
