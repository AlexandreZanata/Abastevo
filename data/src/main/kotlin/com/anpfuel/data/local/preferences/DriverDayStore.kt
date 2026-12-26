package com.anpfuel.data.local.preferences

import android.content.Context
import com.anpfuel.domain.driver.DayInput
import java.security.MessageDigest
import java.time.LocalDate
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/** Private, excluded from OS backup. A write is always pinned to the opening scope. */
class DriverDayStore(
    context: Context,
    account: String,
    vehicle: String,
    private val current: () -> Boolean,
) {
    private val prefs = context.getSharedPreferences("driver_day_v1", Context.MODE_PRIVATE)
    private val key = MessageDigest.getInstance("SHA-256").digest("${account.length}:$account$vehicle".toByteArray())
        .joinToString("") { "%02x".format(it) }

    suspend fun load(day: LocalDate, mark: Char): DayInput? {
        val raw = withContext(Dispatchers.IO) { prefs.getString(key, null) }
        return if (current()) DayInput.decode(raw, day, mark) else null
    }

    suspend fun save(day: LocalDate, mark: Char, value: DayInput?): Boolean {
        if (!current()) return false
        val raw = if (value == null) null else value.encode(day, mark) ?: return false
        return withContext(Dispatchers.IO) { prefs.edit().putString(key, raw).commit() } && current()
    }
}
