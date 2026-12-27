package com.anpfuel.data.repository

import android.content.Context
import androidx.room.Room
import androidx.test.core.app.ApplicationProvider
import androidx.test.ext.junit.runners.AndroidJUnit4
import com.anpfuel.data.local.AnpFuelDatabase
import com.anpfuel.data.local.preferences.LedgerSyncAckMemory
import com.anpfuel.data.local.saved.InterruptedRoutePlan
import com.anpfuel.data.local.saved.RoomSavedStore
import com.anpfuel.data.radar.PriceRadarPreferences
import com.anpfuel.data.remote.ApiEnvironment
import kotlinx.coroutines.runBlocking
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNotNull
import org.junit.Assert.assertNull
import org.junit.Assert.assertTrue
import org.junit.Test
import org.junit.runner.RunWith

/** B-BR-DRV-DAY on the real tables, with synthetic rows only. */
@RunWith(AndroidJUnit4::class)
class ErasedAccountDataDeviceTest {
    private val context: Context = ApplicationProvider.getApplicationContext()
    private val database = Room.inMemoryDatabaseBuilder(context, AnpFuelDatabase::class.java).build()
    private val sql get() = database.openHelper.writableDatabase

    @After fun close() = database.close()

    private fun texts(query: String, column: Int = 0): List<String> =
        sql.query(query).use { rows -> buildList { while (rows.moveToNext()) add(rows.getString(column)) } }

    /** One row that names the account in every text, so keys differ between accounts and a point finds its trip. */
    private fun insert(table: String, account: String, origin: String) {
        val columns = sql.query("PRAGMA table_info($table)").use { rows ->
            buildList { while (rows.moveToNext()) add(rows.getString(1) to rows.getString(2)) }
        }
        val values = columns.map { (name, type) ->
            when {
                name == "origin" -> origin
                type == "TEXT" -> account
                else -> 1
            }
        }
        sql.execSQL(
            "INSERT INTO $table (${columns.joinToString { "`${it.first}`" }}) VALUES (${columns.joinToString { "?" }})",
            values.toTypedArray<Any>(),
        )
    }

    @Test fun anErasedAccountLeavesNoRowAndTheOthersKeepTheirs() {
        val server = ApiEnvironment.STAGING.origin
        val tables = texts("SELECT name FROM sqlite_master WHERE type = 'table' AND sql LIKE '%owner_account%'")
            .sortedBy { it == "map_saved_trip_point" }
        assertTrue(tables.size > 10)
        for (table in tables) for (account in listOf("ana", "bia")) {
            insert(table, account, if (table.startsWith("driver_")) "android" else server)
        }

        val receipts = LedgerSyncAckMemory(context)
        runBlocking { for (account in listOf("ana", "bia")) receipts.recordAck(account, server, "costs", 3, 1) }
        val plan = context.getSharedPreferences(InterruptedRoutePlan.PREFS, Context.MODE_PRIVATE)
        plan.edit().putString(InterruptedRoutePlan.KEY, """{"owner":"ana"}""").commit()

        ErasedAccountData(
            context, ApiEnvironment.STAGING, PriceRadarPreferences(context), RoomSavedStore(database), database, receipts,
        ).erase("ana")

        for (table in tables) assertEquals(table, listOf("bia"), texts("SELECT owner_account FROM $table"))
        assertNull(runBlocking { receipts.lastAck("ana", server, "costs") })
        assertNotNull(runBlocking { receipts.lastAck("bia", server, "costs") })
        assertNull(plan.getString(InterruptedRoutePlan.KEY, null))
        runBlocking { receipts.clearOwner("bia", server) }
    }
}
