package com.anpfuel.data.coins

import android.content.Context
import android.content.SharedPreferences
import com.anpfuel.domain.coins.CoinsInstallation
import com.anpfuel.domain.coins.CoinsSnapshot
import com.anpfuel.domain.coins.CoinsSnapshotStore
import dagger.hilt.android.qualifiers.ApplicationContext
import java.time.Instant
import java.util.UUID
import javax.inject.Inject
import javax.inject.Singleton
import org.json.JSONObject

/**
 * The random installation identifier of B-BR-COIN-02. It says nothing about
 * the phone, belongs to the installation and not to an account, and so
 * outlives a logout. Backups leave it out with all preferences, and a new
 * installation makes a new one. The server keeps only its digest.
 */
@Singleton
class CoinsInstallationStore internal constructor(
    private val readValue: () -> String?,
    /** True only when the value is on disk. */
    private val writeValue: (String) -> Boolean,
    private val newId: () -> String = { UUID.randomUUID().toString() },
) : CoinsInstallation {
    @Inject constructor(@ApplicationContext context: Context) : this(
        readValue = { prefs(context).getString(KEY_ID, null) },
        writeValue = { prefs(context).edit().putString(KEY_ID, it).commit() },
    )

    /** An identifier that the phone cannot keep would let every account join, so it is no identifier. */
    @Synchronized
    override fun forJoining(): String? = runCatching {
        readValue()?.takeIf(ID::matches) ?: newId().takeIf(writeValue)
    }.getOrNull()

    companion object {
        const val PREFS_NAME = "coins_installation"
        const val KEY_ID = "id"
        private val ID = Regex("[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}")
        private fun prefs(context: Context): SharedPreferences = context.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)
    }
}

/** The last wallet numbers of one account. Anything unreadable loads as nothing. */
@Singleton
class CoinsSnapshotPreferences internal constructor(
    private val readValue: () -> String?,
    private val writeValue: (String?) -> Unit,
) : CoinsSnapshotStore {
    @Inject constructor(@ApplicationContext context: Context) : this(
        readValue = { context.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE).getString(KEY_SNAPSHOT, null) },
        writeValue = { context.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE).edit().putString(KEY_SNAPSHOT, it).apply() },
    )

    @Synchronized
    override fun load(accountId: String): CoinsSnapshot? = runCatching {
        val json = JSONObject(readValue() ?: return null)
        CoinsSnapshot(
            accountId = json.getString("account"),
            enabled = json.getBoolean("enabled"),
            joined = json.getBoolean("joined"),
            balance = json.getInt("balance"),
            pendingCoins = json.getInt("pending"),
            savedAt = Instant.ofEpochMilli(json.getLong("saved_at")),
        )
    }.getOrNull()?.takeIf { it.accountId == accountId }

    @Synchronized
    override fun save(snapshot: CoinsSnapshot) {
        val json = JSONObject().put("account", snapshot.accountId).put("enabled", snapshot.enabled).put("joined", snapshot.joined)
            .put("balance", snapshot.balance).put("pending", snapshot.pendingCoins).put("saved_at", snapshot.savedAt.toEpochMilli())
        runCatching { writeValue(json.toString()) }
    }

    @Synchronized
    override fun clear() {
        runCatching { writeValue(null) }
    }

    companion object {
        const val PREFS_NAME = "coins_snapshot"
        const val KEY_SNAPSHOT = "snapshot"
    }
}
