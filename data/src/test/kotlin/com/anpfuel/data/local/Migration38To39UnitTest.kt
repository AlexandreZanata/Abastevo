package com.anpfuel.data.local

import androidx.sqlite.db.SupportSQLiteDatabase
import io.mockk.every
import io.mockk.mockk
import io.mockk.slot
import java.io.File
import org.json.JSONObject
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class Migration38To39UnitTest {

    @Test
    fun `migration only adds the nullable consumption columns of the exported schema`() {
        val db = mockk<SupportSQLiteDatabase>(relaxed = true)
        val statements = mutableListOf<String>()
        val sql = slot<String>()
        every { db.execSQL(capture(sql)) } answers { statements.add(sql.captured); Unit }

        AnpFuelDatabaseMigrations.MIGRATION_38_39.migrate(db)

        val added = statements.associate { statement ->
            val match = requireNotNull(Regex("ALTER TABLE vehicle ADD COLUMN (\\w+) (INTEGER|TEXT)").matchEntire(statement)) { statement }
            match.groupValues[1] to match.groupValues[2]
        }
        val before = vehicleColumns(38)
        val after = vehicleColumns(39)
        assertEquals(after - before.keys, added)
        assertEquals(before, after - added.keys)
        assertEquals(39, AnpFuelDatabaseMigrations.all().last().endVersion)
        assertTrue(added.isNotEmpty())
    }

    /** Column to affinity; a NOT NULL column keeps a marker so it can never match a plain added one. */
    private fun vehicleColumns(version: Int): Map<String, String> {
        val schema = File("schemas/com.anpfuel.data.local.AnpFuelDatabase/$version.json").readText()
        val entities = JSONObject(schema).getJSONObject("database").getJSONArray("entities")
        val vehicle = (0 until entities.length()).map(entities::getJSONObject).single { it.getString("tableName") == "vehicle" }
        val fields = vehicle.getJSONArray("fields")
        return (0 until fields.length()).map(fields::getJSONObject).associate {
            it.getString("columnName") to it.getString("affinity") + if (it.optBoolean("notNull")) " NOT NULL" else ""
        }
    }
}
