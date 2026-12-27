package com.anpfuel.data.local.preferences

import android.content.Context
import android.content.SharedPreferences
import com.anpfuel.domain.driver.DayInput
import java.security.MessageDigest
import java.time.LocalDate
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/** Private, excluded from OS backup. A write is always pinned to the opening scope. */
class DriverDayStore internal constructor(
    private val read: (String) -> String?,
    private val write: (String, String?) -> Boolean,
    account: String,
    vehicle: String,
    private val current: () -> Boolean,
) {
    constructor(context: Context, account: String, vehicle: String, current: () -> Boolean) : this(
        read = { key -> estimates(context).getString(key, null) },
        write = { key, value -> estimates(context).edit().putString(key, value).commit() },
        account, vehicle, current,
    )

    private val key = accountPrefix(account) + sha256(vehicle)

    suspend fun load(day: LocalDate, mark: Char): DayInput? {
        val raw = withContext(Dispatchers.IO) { read(key) }
        return if (current()) DayInput.decode(raw, day, mark) else null
    }

    suspend fun save(day: LocalDate, mark: Char, value: DayInput?): Boolean {
        if (!current()) return false
        val raw = if (value == null) null else value.encode(day, mark) ?: return false
        return withContext(Dispatchers.IO) { write(key, raw) } && current()
    }

    companion object {
        /** Removes the estimates of every vehicle of [account] and of nobody else. False when the device kept them. */
        fun erase(context: Context, account: String): Boolean = erase(estimates(context), account)

        internal fun erase(prefs: SharedPreferences, account: String): Boolean {
            val keys = prefs.all.keys.filter { it.startsWith(accountPrefix(account)) }
            return keys.isEmpty() || prefs.edit().apply { keys.forEach(::remove) }.commit()
        }

        private fun estimates(context: Context): SharedPreferences {
            // The first file mixed account and vehicle in one hash, so nobody can tell whose rows it holds.
            context.deleteSharedPreferences("driver_day_v1")
            return context.getSharedPreferences("driver_day_v2", Context.MODE_PRIVATE)
        }

        private fun accountPrefix(account: String) = sha256(account) + ":"

        private fun sha256(text: String): String =
            MessageDigest.getInstance("SHA-256").digest(text.toByteArray()).joinToString("") { "%02x".format(it) }
    }
}
