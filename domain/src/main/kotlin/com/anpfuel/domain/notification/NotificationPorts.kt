package com.anpfuel.domain.notification

/** Device inbox of local alerts (B-BR-NOTIF-05); never leaves the device. */
interface LocalNotificationInbox {
    suspend fun list(): List<AppNotification>
    suspend fun add(notification: AppNotification)
    suspend fun remove(ids: Set<String>)
    suspend fun markRead(ids: Set<String>)
    suspend fun markAllRead()
}

/** Account inbox on the server (B-BR-NOTIF-03). */
interface AccountNotificationGateway {
    /** Null when no account is signed in. */
    suspend fun list(limit: Int, before: String? = null): AccountNotificationPage?
    suspend fun markRead(owner: NotificationOwner, ids: Set<String>)
    suspend fun markAllRead(owner: NotificationOwner)
}

/** Last account page read, shown offline as not refreshed (B-BR-NOTIF-01). */
interface AccountNotificationCache {
    /** Reconciles the device copy with the signed-in session, including sign-out. */
    suspend fun currentOwner(): NotificationOwner?
    suspend fun load(owner: NotificationOwner): List<AppNotification>
    /** Returns the accepted page, preserving reads already acknowledged for the same notices. */
    suspend fun save(owner: NotificationOwner, items: List<AppNotification>): List<AppNotification>?
    suspend fun mark(owner: NotificationOwner, ids: Set<String>?)
}

/** Posts Android notifications (B-BR-NOTIF-04/05); every call is a no-op without the OS permission. */
interface SystemNotificationPoster {
    fun canPost(): Boolean
    suspend fun postAccount(owner: NotificationOwner, notification: AppNotification)
    suspend fun postAccountSummary(owner: NotificationOwner, moreCount: Int)
    suspend fun postLocal(notification: AppNotification)
    /** Takes a posted local notice out of the notification shade. */
    fun cancelLocal(id: String)
}

/** Ids of account items already posted as Android notifications (B-BR-NOTIF-04). */
interface AccountNotificationShownStore {
    suspend fun shownIds(owner: NotificationOwner): Set<String>
    suspend fun remember(owner: NotificationOwner, ids: Collection<String>)
    /** Serialize the final OS handoff with sign-out and removal of posted account notices. */
    suspend fun postIfCurrent(owner: NotificationOwner, post: () -> Unit)
}

/** Newest imported ANP week already seen by the local alerts (B-BR-NOTIF-05), as its ISO end date. */
interface LocalAlertBaseline {
    suspend fun newestWeekEnd(): String?
    suspend fun setNewestWeekEnd(endIso: String)
}
