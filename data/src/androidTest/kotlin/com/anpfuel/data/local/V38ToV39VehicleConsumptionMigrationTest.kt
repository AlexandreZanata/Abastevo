package com.anpfuel.data.local

import androidx.room.testing.MigrationTestHelper
import androidx.sqlite.db.framework.FrameworkSQLiteOpenHelperFactory
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

@RunWith(AndroidJUnit4::class)
class V38ToV39VehicleConsumptionMigrationTest {
    @get:Rule val helper = MigrationTestHelper(
        InstrumentationRegistry.getInstrumentation(),
        AnpFuelDatabase::class.java.canonicalName,
        FrameworkSQLiteOpenHelperFactory(),
    )

    @Test fun upgradeKeepsTheVehicleAndInventsNoConsumption() {
        val name = "vehicle-consumption-38-39"
        val context = InstrumentationRegistry.getInstrumentation().targetContext
        context.deleteDatabase(name)
        try {
            helper.createDatabase(name, 38).use { db ->
                db.execSQL(
                    """
                    INSERT INTO vehicle
                    (id, display_name, tank_capacity_liters, fuel_product, price_source_mode, specific_station_cnpj,
                     price_drop_alert_enabled, sort_order, photo_path, propulsion, battery_wh, charge_connector)
                    VALUES ('11111111-1111-4111-8111-111111111111', 'Gol', 50.0, 'GASOLINE_REGULAR', 'CHEAPEST_STATION',
                            NULL, 1, 0, NULL, 'ICE', NULL, NULL)
                    """.trimIndent(),
                )
            }
            helper.runMigrationsAndValidate(name, 39, true, AnpFuelDatabaseMigrations.MIGRATION_38_39).use { db ->
                db.query(
                    "SELECT display_name, ethanol_city_tenths, gasoline_highway_tenths, kwh_100km_tenths, official_model_id FROM vehicle",
                ).use {
                    assertTrue(it.moveToFirst())
                    assertEquals("Gol", it.getString(0))
                    (1..4).forEach { column -> assertTrue(it.isNull(column)) }
                    assertEquals(1, it.count)
                }
            }
        } finally {
            context.deleteDatabase(name)
        }
    }
}
