package com.anpfuel.data.local

import android.database.sqlite.SQLiteDatabase
import androidx.room.Room
import androidx.room.migration.Migration
import androidx.room.testing.MigrationTestHelper
import androidx.sqlite.db.SupportSQLiteDatabase
import androidx.sqlite.db.framework.FrameworkSQLiteOpenHelperFactory
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import java.util.UUID
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** Read historical schema assets through the application's registered migrations. */
@RunWith(AndroidJUnit4::class)
class RoomUpgradeRecoveryTest {
    private val instrumentation = InstrumentationRegistry.getInstrumentation()
    private val context = instrumentation.targetContext
    @get:Rule val helper = MigrationTestHelper(
        instrumentation, AnpFuelDatabase::class.java, emptyList(), FrameworkSQLiteOpenHelperFactory(),
    )

    @Test fun earlyInstallUpgradesWithItsPriceAndSearchColumns() {
        LegacyFtsMigrationSupport.assumeLegacyFtsCreatable()
        exerciseUpgrade(1)
    }

    @Test fun upgradesBeforeAndAfterTheVehicleRebuildAndTheLatestSchema() {
        for (version in listOf(7, 15, 18, 25, 28, 38)) exerciseUpgrade(version)
    }

    @Test fun interruptionAfterAnAlterTableRollsBackTheWholeUpgrade() {
        exerciseUpgrade(18, interrupt = true)
    }

    private fun exerciseUpgrade(version: Int, interrupt: Boolean = false) {
        val name = "upgrade-$version-${UUID.randomUUID()}.db"
        try {
            helper.createDatabase(name, version).use { db ->
                db.execSQL("INSERT INTO survey_week VALUES ('week', '2026-10-25', '2026-10-31', 7, 8)")
                db.execSQL(
                    """INSERT INTO station_price
                        (id, survey_week_id, cnpj, address, municipality, state, brand, fuel_product, price)
                        VALUES ('station', 'week', 'synthetic', 'Address', 'City', 'SP', 'ÁRVORE', 'DIESEL_S10', 5)""",
                )
                if (version >= 7) {
                    val column = if (version >= 25) ", propulsion" else ""
                    val value = if (version >= 25) ", 'ICE'" else ""
                    db.execSQL(
                        """INSERT INTO vehicle(id, display_name, tank_capacity_liters, fuel_product,
                            price_source_mode, price_drop_alert_enabled, sort_order$column)
                            VALUES ('v', 'Synthetic', 40, 'DIESEL_S10', 'CHEAPEST_STATION', 0, 1$value)""",
                    )
                }
            }
            if (interrupt) checkInterruptedUpgrade(name, version)
            repeat(2) {
                val room = Room.databaseBuilder(context, AnpFuelDatabase::class.java, name)
                    .addMigrations(*AnpFuelDatabaseMigrations.all()).build()
                try {
                    val db = room.openHelper.writableDatabase
                    assertEquals(39, db.version)
                    db.query("SELECT brand, brand_search FROM station_price").use {
                        assertTrue(it.moveToFirst())
                        assertEquals("ÁRVORE", it.getString(0))
                        if (version < 16) assertEquals("árvore", it.getString(1))
                        assertFalse(it.moveToNext())
                    }
                    if (version >= 7) db.query("SELECT display_name, propulsion, official_model_id FROM vehicle").use {
                        assertTrue(it.moveToFirst())
                        assertEquals("Synthetic", it.getString(0))
                        assertEquals("ICE", it.getString(1))
                        assertTrue(it.isNull(2))
                        assertFalse(it.moveToNext())
                    }
                    db.query("PRAGMA foreign_key_check").use { assertFalse(it.moveToFirst()) }
                    db.query("PRAGMA integrity_check").use {
                        assertTrue(it.moveToFirst())
                        assertEquals("ok", it.getString(0))
                    }
                } finally {
                    room.close()
                }
            }
        } finally {
            context.deleteDatabase(name)
        }
    }

    private fun checkInterruptedUpgrade(name: String, version: Int) {
        val fail = object : Migration(38, 39) {
            override fun migrate(db: SupportSQLiteDatabase) {
                AnpFuelDatabaseMigrations.MIGRATION_38_39.migrate(db)
                error("fixture interrupted upgrade")
            }
        }
        val migrations = AnpFuelDatabaseMigrations.all().map { if (it.startVersion == 38) fail else it }
        val broken = Room.databaseBuilder(context, AnpFuelDatabase::class.java, name)
            .addMigrations(*migrations.toTypedArray()).build()
        try {
            val failure = runCatching { broken.openHelper.writableDatabase }.exceptionOrNull()
            assertTrue(generateSequence(failure) { it.cause }.any { it.message == "fixture interrupted upgrade" })
        } finally {
            broken.close()
        }
        SQLiteDatabase.openDatabase(context.getDatabasePath(name).path, null, SQLiteDatabase.OPEN_READONLY).use { db ->
            assertEquals(version, db.version)
            db.rawQuery("PRAGMA table_info(vehicle)", null).use { columns ->
                while (columns.moveToNext()) assertFalse(columns.getString(1) in setOf("propulsion", "official_model_id"))
            }
            db.rawQuery("SELECT display_name FROM vehicle", null).use {
                assertTrue(it.moveToFirst())
                assertEquals("Synthetic", it.getString(0))
            }
        }
    }
}
