package com.anpfuel.data.local.preferences

import com.anpfuel.domain.driver.DayInput
import java.time.LocalDate
import java.util.concurrent.ConcurrentHashMap
import kotlinx.coroutines.async
import kotlinx.coroutines.awaitAll
import kotlinx.coroutines.runBlocking
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

class DriverDayStoreTest {
    private val values = ConcurrentHashMap<String, String>()
    private val date = LocalDate.of(2026, 12, 31)
    private val input = DayInput("100", "5", "0", "1", "100", "0.25", "80")
    private fun open(owner: String, car: String, valid: () -> Boolean = { true }) = DriverDayStore(
        read = values::get, write = { key, raw ->
            if (raw == null) values.remove(key) else values[key] = raw
            true
        },
        account = owner, vehicle = car, current = valid,
    )

    @Test fun concurrentVehiclesAndOwnersAreIsolatedAfterReopening() = runBlocking {
        val first = open("guest", "first")
        val second = open("guest", "second")
        val other = open("account", "first")
        listOf(first, second, other).mapIndexed { index, store ->
            async { assertTrue(store.save(date, '.', input.copy(earned = (100 + index).toString()))) }
        }.awaitAll()
        assertEquals("100,00", open("guest", "first").load(date, ',')?.earned)
        assertEquals("101.00", second.load(date, '.')?.earned)
        assertEquals("102.00", other.load(date, '.')?.earned)
        assertTrue(first.save(date, '.', null))
        assertNull(first.load(date, '.'))
        assertEquals(2, values.size)
        assertTrue(values.keys.none { "account" in it || "guest" in it })
    }

    @Test fun erasingAnAccountRemovesAllItsVehiclesAndNobodyElse() = runBlocking {
        val memory = MemoryPreferences()
        fun saved(owner: String, car: String) = DriverDayStore(
            read = { memory.prefs.getString(it, null) },
            write = { key, raw -> memory.prefs.edit().putString(key, raw).commit() },
            account = owner, vehicle = car, current = { true },
        )
        // The first two pairs join into the same text, and one account id starts with the other.
        val everyone = listOf("a" to "bc", "ab" to "c", "a" to "second", "local" to "bc")
        everyone.forEach { (owner, car) -> assertTrue(saved(owner, car).save(date, '.', input)) }

        memory.writable = false
        assertFalse(DriverDayStore.erase(memory.prefs, "a"))
        memory.writable = true
        assertTrue(DriverDayStore.erase(memory.prefs, "a"))

        assertEquals(listOf(null, input, null, input).map { it?.earned?.toBigDecimal()?.toInt() },
            everyone.map { (owner, car) -> saved(owner, car).load(date, '.')?.earned?.toBigDecimal()?.toInt() })
        assertTrue(DriverDayStore.erase(memory.prefs, "a"))
        assertTrue(memory.stored.keys.none { "local" in it })
    }

    @Test fun refusesInvalidInputOwnerChangeOrDiskFailure() = runBlocking {
        var valid = true
        val first = open("guest", "first") { valid }
        assertFalse(first.save(date, '.', input.copy(fuel = "-5")))
        assertTrue(first.save(date, '.', input))
        valid = false
        assertFalse(first.save(date, '.', null))
        assertNull(first.load(date, '.'))
        assertEquals("100.00", open("guest", "first").load(date, '.')?.earned)
        val full = DriverDayStore({ null }, { _, _ -> false }, "guest", "first") { true }
        assertFalse(full.save(date, '.', input))
    }
}
