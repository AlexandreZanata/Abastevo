package com.anpfuel.data.local.notifications

import android.app.NotificationManager
import android.content.Context
import android.content.SharedPreferences
import com.anpfuel.application.port.InboxArrivals
import com.anpfuel.application.portable.AuthFlow
import com.anpfuel.data.remote.ApiEnvironment
import com.anpfuel.domain.notification.AccountNotificationCache
import com.anpfuel.domain.notification.AccountNotificationShownStore
import com.anpfuel.domain.notification.AppNotification
import com.anpfuel.domain.notification.LocalNotificationInbox
import com.anpfuel.domain.notification.NotificationFeedRule
import com.anpfuel.domain.notification.NotificationOwner
import com.anpfuel.domain.portable.PortableAuth
import dagger.hilt.android.qualifiers.ApplicationContext
import java.security.MessageDigest
import javax.inject.Named
import javax.inject.Inject
import javax.inject.Singleton
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.channels.BufferOverflow
import kotlinx.coroutines.flow.Flow
import kotlinx.coroutines.flow.MutableSharedFlow
import kotlinx.coroutines.sync.Mutex
import kotlinx.coroutines.sync.withLock
import kotlinx.coroutines.withContext

/** Opaque local namespace, stable through access-token refresh. */
internal fun PortableAuth.Session.notificationOwner(origin: String): NotificationOwner {
    val scope = listOf(origin, accountId, familyId).joinToString("") { "${it.length}:$it" }
    val digest = MessageDigest.getInstance("SHA-256").digest(scope.toByteArray(Charsets.UTF_8))
    return NotificationOwner(digest.joinToString("") { "%02x".format(it) })
}

/**
 * Device storage for B-BR-NOTIF-01/04/05: the local alert inbox (bounded to
 * 100 items and 30 days), the last account page read (shown offline) and the
 * ids of account items already posted. Private app storage; nothing here is
 * sent to the server.
 */
@Singleton
class LocalNotificationStore internal constructor(
    private val prefs: SharedPreferences,
    private val owner: () -> NotificationOwner?,
    private val dismissAccountNotices: () -> Unit,
    private val nowMillis: () -> Long,
) : LocalNotificationInbox, AccountNotificationCache, AccountNotificationShownStore,
    com.anpfuel.domain.notification.LocalAlertBaseline, InboxArrivals {

    @Inject constructor(
        @ApplicationContext context: Context,
        auth: AuthFlow,
        @Named("apiOrigin") environment: ApiEnvironment,
    ) : this(
        context.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE),
        {
            when (val state = auth.rehydrate()) {
                is AuthFlow.AuthState.Active -> state.session
                is AuthFlow.AuthState.NeedsRefresh -> state.session
                else -> null
            }?.notificationOwner(environment.origin)
        },
        {
            val manager = context.getSystemService(NotificationManager::class.java)
            manager.activeNotifications.filter { it.notification.channelId == ACCOUNT_CHANNEL_ID }
                .forEach { manager.cancel(it.tag, it.id) }
        },
        System::currentTimeMillis,
    )

    private val mutex = Mutex()
    private val added = MutableSharedFlow<Unit>(extraBufferCapacity = 1, onBufferOverflow = BufferOverflow.DROP_OLDEST)
    override val arrivals: Flow<Unit> = added

    override suspend fun list(): List<AppNotification> = locked {
        NotificationFeedRule.boundLocal(NotificationJsonCodec.decodeList(prefs.getString(KEY_LOCAL, null)), nowMillis())
    }

    override suspend fun add(notification: AppNotification) = locked {
        val current = NotificationJsonCodec.decodeList(prefs.getString(KEY_LOCAL, null)).filterNot { it.id == notification.id }
        writeLocal(NotificationFeedRule.boundLocal(current + notification, nowMillis()))
        added.tryEmit(Unit)
        Unit
    }

    override suspend fun remove(ids: Set<String>) = locked {
        writeLocal(NotificationJsonCodec.decodeList(prefs.getString(KEY_LOCAL, null)).filterNot { it.id in ids })
    }

    override suspend fun markRead(ids: Set<String>) = locked {
        val current = NotificationJsonCodec.decodeList(prefs.getString(KEY_LOCAL, null))
        writeLocal(current.map { if (it.id in ids) it.copy(read = true) else it })
    }

    override suspend fun markAllRead() = locked {
        writeLocal(NotificationJsonCodec.decodeList(prefs.getString(KEY_LOCAL, null)).map { it.copy(read = true) })
    }

    private val changed = MutableSharedFlow<Unit>(extraBufferCapacity = 1, onBufferOverflow = BufferOverflow.DROP_OLDEST)
    override val accountChanges: Flow<Unit> = changed

    /** The auth store has committed a login, sign-out or account erasure. */
    suspend fun accountChanged() {
        try {
            currentOwner()
        } finally {
            changed.tryEmit(Unit)
        }
    }

    // Check ownership inside the same critical section as the read, write or OS handoff.
    private fun reconcile(): NotificationOwner? {
        val current = owner()
        val recorded = prefs.getString(KEY_OWNER, null)
        val legacy = recorded == null && (prefs.contains(KEY_ACCOUNT_CACHE) || prefs.contains(KEY_SHOWN))
        if (recorded != current?.scope || legacy) {
            val edit = prefs.edit().remove(KEY_ACCOUNT_CACHE).remove(KEY_SHOWN)
            if (current == null) edit.remove(KEY_OWNER) else edit.putString(KEY_OWNER, current.scope)
            edit.commit()
            if (recorded != null || legacy) runCatching(dismissAccountNotices)
        }
        return current
    }

    override suspend fun currentOwner(): NotificationOwner? = locked { reconcile() }

    private fun accountPage() = NotificationJsonCodec.decodeList(prefs.getString(KEY_ACCOUNT_CACHE, null))

    override suspend fun load(owner: NotificationOwner): List<AppNotification> = locked {
        if (reconcile() == owner) accountPage() else emptyList()
    }

    override suspend fun save(owner: NotificationOwner, items: List<AppNotification>): List<AppNotification>? = locked {
        if (reconcile() != owner) return@locked null
        val read = accountPage().filter { it.read }.map { it.id }.toSet()
        val page = items.map { if (it.id in read) it.copy(read = true) else it }
        prefs.edit().putString(KEY_ACCOUNT_CACHE, NotificationJsonCodec.encode(page)).apply()
        page
    }

    override suspend fun mark(owner: NotificationOwner, ids: Set<String>?) = locked {
        if (reconcile() != owner) return@locked
        val page = accountPage().map { if (ids == null || it.id in ids) it.copy(read = true) else it }
        prefs.edit().putString(KEY_ACCOUNT_CACHE, NotificationJsonCodec.encode(page)).apply()
    }

    override suspend fun remember(owner: NotificationOwner, ids: Collection<String>) = locked {
        if (reconcile() != owner) return@locked
        val current = prefs.getString(KEY_SHOWN, null).orEmpty().split(',').filter { it.isNotBlank() }
        val merged = (current.filterNot { it in ids } + ids).takeLast(NotificationFeedRule.SHOWN_IDS_MAX)
        prefs.edit().putString(KEY_SHOWN, merged.joinToString(",")).apply()
    }

    override suspend fun shownIds(owner: NotificationOwner): Set<String> = locked {
        if (reconcile() != owner) return@locked emptySet()
        prefs.getString(KEY_SHOWN, null).orEmpty().split(',').filter { it.isNotBlank() }.toSet()
    }

    override suspend fun postIfCurrent(owner: NotificationOwner, post: () -> Unit) = locked {
        if (reconcile() == owner) post()
    }

    override suspend fun newestWeekEnd(): String? = locked { prefs.getString(KEY_NEWEST_WEEK, null) }

    override suspend fun setNewestWeekEnd(endIso: String) = locked {
        prefs.edit().putString(KEY_NEWEST_WEEK, endIso).apply()
    }

    /** On the disk before it returns: the alerts remember what they announced right after this. */
    private fun writeLocal(items: List<AppNotification>) {
        prefs.edit().putString(KEY_LOCAL, NotificationJsonCodec.encode(items)).commit()
    }

    private suspend fun <T> locked(block: () -> T): T = withContext(Dispatchers.IO) { mutex.withLock { block() } }

    companion object {
        const val PREFS_NAME = "notifications"
        const val ACCOUNT_CHANNEL_ID = "account_updates"
        private const val KEY_OWNER = "account_inbox_owner"
        private const val KEY_LOCAL = "local_inbox"
        private const val KEY_ACCOUNT_CACHE = "account_page"
        private const val KEY_SHOWN = "account_shown_ids"
        private const val KEY_NEWEST_WEEK = "local_newest_week_end"
    }
}
