package com.anpfuel.data.local.auth

import android.content.Context
import dagger.hilt.android.qualifiers.ApplicationContext
import javax.inject.Inject
import javax.inject.Singleton
import org.json.JSONObject

/**
 * The contributor the server gave to each device key, so a process start does
 * not register a known key again. Every account and origin has its own key, so
 * the fingerprint also separates accounts, and a new key never finds an old
 * record. This is a hint and never proof: the server decides on every request.
 * App backups leave it out, and anything unreadable loads as no record.
 */
@Singleton
class DeviceRegistrationStore internal constructor(
    private val readValue: () -> String?,
    private val writeValue: (String) -> Unit,
) {
    @Inject constructor(@ApplicationContext context: Context) : this(
        readValue = { context.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE).getString(KEY_RECORDS, null) },
        writeValue = { context.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE).edit().putString(KEY_RECORDS, it).apply() },
    )

    @Synchronized
    fun contributorOf(origin: String, fingerprint: String): String? =
        (records().opt(recordKey(origin, fingerprint)) as? String)?.takeIf { it.isNotBlank() }

    @Synchronized
    fun save(origin: String, fingerprint: String, contributorId: String) {
        // A phone holds at most 32 account keys; starting afresh only costs one registration for each.
        val records = records().takeIf { it.length() < MAX_RECORDS } ?: JSONObject()
        write(records.put(recordKey(origin, fingerprint), contributorId))
    }

    @Synchronized
    fun forget(origin: String, fingerprint: String) =
        write(records().apply { remove(recordKey(origin, fingerprint)) })

    private fun records(): JSONObject = runCatching { JSONObject(readValue() ?: "{}") }.getOrDefault(JSONObject())

    private fun write(records: JSONObject) {
        runCatching { writeValue(records.toString()) }
    }

    private fun recordKey(origin: String, fingerprint: String) = "$origin $fingerprint"

    companion object {
        const val PREFS_NAME = "device_registrations"
        const val KEY_RECORDS = "records"
        private const val MAX_RECORDS = 64

        /** Forgets everything with the process, for tests that build the transport by hand. */
        internal fun inMemory(): DeviceRegistrationStore {
            var value: String? = null
            return DeviceRegistrationStore({ value }, { value = it })
        }
    }
}
