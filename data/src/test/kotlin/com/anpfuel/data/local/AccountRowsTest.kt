package com.anpfuel.data.local

import androidx.sqlite.db.SupportSQLiteDatabase
import io.mockk.mockk
import io.mockk.verify
import java.io.File
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/** B-BR-DRV-DAY: no table that names an account is forgotten when the server erased it. */
class AccountRowsTest {
    @Test
    fun `every table with an account is erased here or by the store of saved places`() {
        val schema = File("schemas/com.anpfuel.data.local.AnpFuelDatabase").listFiles().orEmpty()
            .maxBy { it.nameWithoutExtension.toInt() }.readText()
        val named = Regex("\"tableName\": \"(\\w+)\",\\s*\"createSql\": \"([^\"]*)\"").findAll(schema)
            .filter { "`owner_account`" in it.groupValues[2] }.map { it.groupValues[1] }.toSet()
        val (saved, others) = named.partition { it.startsWith("map_saved_") }
        assertTrue(saved.isNotEmpty())
        assertEquals(others.toSet(), AccountRows.tables.toSet())
    }

    @Test
    fun `only the rows of that account leave, at the server and at the driver origin`() {
        val rows = mockk<SupportSQLiteDatabase>(relaxed = true)
        AccountRows.erase(rows, "ana", "https://api.example.test")
        verify(exactly = 1) {
            rows.execSQL(
                "DELETE FROM driver_earning WHERE owner_account = ? AND origin IN (?, ?)",
                arrayOf("ana", "https://api.example.test", "android"),
            )
        }
    }
}
