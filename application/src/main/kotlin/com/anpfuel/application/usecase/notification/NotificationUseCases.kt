package com.anpfuel.application.usecase.notification

import com.anpfuel.domain.notification.AccountNotificationCache
import com.anpfuel.domain.notification.AccountNotificationGateway
import com.anpfuel.domain.notification.AccountNotificationShownStore
import com.anpfuel.domain.notification.AppNotification
import com.anpfuel.domain.notification.AppNotificationSource
import com.anpfuel.domain.notification.LocalNotificationInbox
import com.anpfuel.domain.notification.NotificationFeedRule
import com.anpfuel.domain.notification.NotificationOwner
import com.anpfuel.domain.notification.SystemNotificationPoster
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive

/** How fresh the account part of the feed is (B-BR-NOTIF-01). */
enum class AccountFeedState { SIGNED_OUT, FRESH, NOT_REFRESHED }

data class NotificationFeed(
    val items: List<AppNotification>,
    val unread: Int,
    val accountState: AccountFeedState,
    val owner: NotificationOwner? = null,
)

/**
 * B-BR-NOTIF-01 — the Notifications screen list: local alerts plus, for a
 * signed account, the first account page. Offline (or on a server error) it
 * falls back to the last page read, marked as not refreshed.
 */
class LoadNotificationsUseCase(
    private val local: LocalNotificationInbox,
    private val account: AccountNotificationGateway,
    private val cache: AccountNotificationCache,
) {
    suspend operator fun invoke(): NotificationFeed {
        val page = try {
            account.list(limit = PAGE_SIZE)
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (_: Exception) {
            null
        }
        currentCoroutineContext().ensureActive()
        val fresh = page?.let { cache.save(it.owner, it.items) }
        val owner = cache.currentOwner()
        val currentPage = fresh?.takeIf { page?.owner == owner }
        val accountItems = currentPage ?: owner?.let { cache.load(it) }.orEmpty()
        // Local notices may arrive during the request. Check the account again after that wait.
        val localItems = local.list()
        val current = owner?.takeIf { cache.currentOwner() == it }
        val merged = NotificationFeedRule.merge(if (current != null) accountItems else emptyList(), localItems)
        val state = when {
            current == null -> AccountFeedState.SIGNED_OUT
            currentPage != null -> AccountFeedState.FRESH
            else -> AccountFeedState.NOT_REFRESHED
        }
        return NotificationFeed(merged, NotificationFeedRule.unreadCount(merged), state, current)
    }

    companion object {
        const val PAGE_SIZE = 30
    }
}

/** Marks items read in the store that owns each one (B-BR-NOTIF-01/03/05). */
class MarkNotificationsReadUseCase(
    private val local: LocalNotificationInbox,
    private val account: AccountNotificationGateway,
    private val cache: AccountNotificationCache,
) {
    /** Marks [items]; an account failure leaves local reads applied and is rethrown. */
    suspend fun mark(items: Collection<AppNotification>, owner: NotificationOwner?) {
        val unread = items.filter { !it.read }
        val localIds = unread.filter { it.source == AppNotificationSource.LOCAL }.map { it.id }.toSet()
        val accountIds = unread.filter { it.source == AppNotificationSource.ACCOUNT }.map { it.id }.toSet()
        if (localIds.isNotEmpty()) local.markRead(localIds)
        if (accountIds.isNotEmpty()) {
            check(owner != null && cache.currentOwner() == owner)
            account.markRead(owner, accountIds)
            cache.mark(owner, accountIds)
        }
    }

    suspend fun markAll(hasAccountItems: Boolean, owner: NotificationOwner?) {
        local.markAllRead()
        if (hasAccountItems) {
            check(owner != null && cache.currentOwner() == owner)
            account.markAllRead(owner)
            cache.mark(owner, null)
        }
    }
}

/**
 * B-BR-NOTIF-04 — background delivery of account notifications without a push
 * SDK: read the first page, post each unread item not shown before (at most
 * three, then one summary) and remember what was posted.
 */
class SyncAccountNotificationsUseCase(
    private val account: AccountNotificationGateway,
    private val cache: AccountNotificationCache,
    private val shown: AccountNotificationShownStore,
    private val poster: SystemNotificationPoster,
) {
    /** Number of Android notifications posted; 0 when signed out or nothing is new. */
    suspend operator fun invoke(): Int {
        val page = account.list(limit = LoadNotificationsUseCase.PAGE_SIZE) ?: run {
            cache.currentOwner()
            return 0
        }
        currentCoroutineContext().ensureActive()
        val owner = page.owner
        val items = cache.save(owner, page.items) ?: return 0
        if (!poster.canPost()) return 0
        val (post, more) = NotificationFeedRule.toPost(items, shown.shownIds(owner))
        if (cache.currentOwner() != owner) return 0
        post.forEach { poster.postAccount(owner, it) }
        if (more > 0) poster.postAccountSummary(owner, more)
        val fresh = items.filter { it.source == AppNotificationSource.ACCOUNT && !it.read }.map { it.id }
        if (fresh.isNotEmpty()) shown.remember(owner, fresh)
        return post.size + if (more > 0) 1 else 0
    }
}
