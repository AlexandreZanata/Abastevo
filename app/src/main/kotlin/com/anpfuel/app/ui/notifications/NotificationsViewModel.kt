package com.anpfuel.app.ui.notifications

import androidx.lifecycle.ViewModel
import androidx.lifecycle.viewModelScope
import com.anpfuel.application.port.InboxArrivals
import com.anpfuel.application.usecase.notification.AccountFeedState
import com.anpfuel.application.usecase.notification.LoadNotificationsUseCase
import com.anpfuel.application.usecase.notification.MarkNotificationsReadUseCase
import com.anpfuel.application.usecase.notification.NoticeWeek
import com.anpfuel.application.usecase.notification.ReadNoticeWeekUseCase
import com.anpfuel.domain.notification.AppNotification
import com.anpfuel.domain.notification.AppNotificationContent
import com.anpfuel.domain.notification.AppNotificationSource
import com.anpfuel.domain.notification.NotificationOwner
import com.anpfuel.domain.valueobject.FuelProduct
import dagger.hilt.android.lifecycle.HiltViewModel
import javax.inject.Inject
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Job
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

data class NotificationsUiState(
    val loading: Boolean = true,
    val items: List<AppNotification> = emptyList(),
    val unread: Int = 0,
    val accountState: AccountFeedState = AccountFeedState.SIGNED_OUT,
    /** A mark-as-read call to the server failed; the items stay unread. */
    val markFailed: Boolean = false,
    val detail: NoticeDetail? = null,
    internal val owner: NotificationOwner? = null,
)

sealed interface NoticeDetail {
    data class Drop(val notice: AppNotificationContent.CityAverageDrop) : NoticeDetail
    data class Weather(val notice: AppNotificationContent.WeatherWarning) : NoticeDetail
    data class RadarSurvey(val notice: AppNotificationContent.RadarSurveyPrices) : NoticeDetail
    data class RadarCommunity(val notice: AppNotificationContent.RadarCommunityPrices) : NoticeDetail
    data object Loading : NoticeDetail
    data class Week(val data: NoticeWeek) : NoticeDetail
    data class Failed(val notice: AppNotificationContent.NewSurveyWeek) : NoticeDetail
}

/** Where tapping an item leads (B-BR-NOTIF-01). */
sealed interface NotificationTarget {
    data class ForumTopic(val topicId: String) : NotificationTarget
    data class HelpdeskReport(val reportId: String) : NotificationTarget
    data object Contributions : NotificationTarget
    data object Explore : NotificationTarget
    data class Station(val stationId: String, val fuel: FuelProduct) : NotificationTarget
}

/** B-BR-NOTIF-01 — the Notifications screen: one list, mark read, open the target. */
@HiltViewModel
class NotificationsViewModel @Inject constructor(
    private val load: LoadNotificationsUseCase,
    private val markRead: MarkNotificationsReadUseCase,
    private val readWeek: ReadNoticeWeekUseCase,
    inbox: InboxArrivals,
) : ViewModel() {

    private val _state = MutableStateFlow(NotificationsUiState())
    val state: StateFlow<NotificationsUiState> = _state.asStateFlow()
    private var refreshJob: Job? = null
    private var detailJob: Job? = null

    init {
        viewModelScope.launch { inbox.arrivals.collect { refresh() } }
        viewModelScope.launch {
            inbox.accountChanges.collect {
                _state.update { state ->
                    val local = state.items.filter { it.source == AppNotificationSource.LOCAL }
                    NotificationsUiState(items = local, unread = local.count { !it.read }, detail = state.detail)
                }
                refresh()
            }
        }
    }

    /** Only the first one shows the loading state: a notice may arrive while the person uses the page. */
    fun refresh() {
        refreshJob?.cancel()
        refreshJob = viewModelScope.launch {
            val feed = load()
            ensureActive()
            _state.update { current ->
                // A read is monotonic within a session unless the write failed and we are reconciling it.
                val read = if (current.markFailed || feed.owner != current.owner) emptySet()
                else current.items.filter { it.read }.toSet()
                val items = feed.items.map { item ->
                    if (!item.read && item.copy(read = true) in read) item.copy(read = true) else item
                }
                current.copy(
                    loading = false,
                    items = items,
                    unread = items.count { !it.read },
                    accountState = feed.accountState,
                    owner = feed.owner,
                    markFailed = current.markFailed && current.owner == feed.owner,
                )
            }
        }
    }

    /** Notices with a detail stay in the inbox. Only other kinds return a navigation target. */
    fun open(item: AppNotification): NotificationTarget? {
        val snapshot = _state.value
        if ((!snapshot.loading || item.source == AppNotificationSource.ACCOUNT) && item !in snapshot.items) return null
        closeDetail()
        if (!item.read) {
            applyRead { it.id == item.id && it.source == item.source }
            viewModelScope.launch { guarded(snapshot.owner) { markRead.mark(listOf(item), snapshot.owner) } }
        }
        return when (val notice = item.content) {
            is AppNotificationContent.ForumReply -> NotificationTarget.ForumTopic(notice.topicId)
            is AppNotificationContent.ContributionDecided -> NotificationTarget.Contributions
            is AppNotificationContent.HelpdeskReply -> NotificationTarget.HelpdeskReport(notice.reportId)
            is AppNotificationContent.VehiclePriceDrop -> NotificationTarget.Explore
            is AppNotificationContent.CityAverageDrop -> {
                _state.update { it.copy(detail = NoticeDetail.Drop(notice)) }
                null
            }
            is AppNotificationContent.NewSurveyWeek -> {
                showWeek(notice)
                null
            }
            is AppNotificationContent.WeatherWarning -> {
                _state.update { it.copy(detail = NoticeDetail.Weather(notice)) }
                null
            }
            is AppNotificationContent.RadarSurveyPrices -> {
                _state.update { it.copy(detail = NoticeDetail.RadarSurvey(notice)) }
                null
            }
            is AppNotificationContent.RadarCommunityPrices -> {
                _state.update { it.copy(detail = NoticeDetail.RadarCommunity(notice)) }
                null
            }
        }
    }

    fun closeDetail() {
        detailJob?.cancel()
        detailJob = null
        _state.update { it.copy(detail = null) }
    }

    fun retryDetail() {
        val failed = _state.value.detail as? NoticeDetail.Failed ?: return
        showWeek(failed.notice)
    }

    private fun showWeek(notice: AppNotificationContent.NewSurveyWeek) {
        _state.update { it.copy(detail = NoticeDetail.Loading) }
        detailJob = viewModelScope.launch {
            val detail = try {
                NoticeDetail.Week(readWeek(notice))
            } catch (cancelled: CancellationException) {
                throw cancelled
            } catch (_: Exception) {
                NoticeDetail.Failed(notice)
            }
            ensureActive()
            _state.update { it.copy(detail = detail) }
        }
    }

    fun markAllRead() {
        val snapshot = _state.value
        if (snapshot.items.none { !it.read }) return
        val hasAccountItems = snapshot.items.any { it.source == AppNotificationSource.ACCOUNT && !it.read }
        applyRead { true }
        viewModelScope.launch { guarded(snapshot.owner) { markRead.markAll(hasAccountItems, snapshot.owner) } }
    }

    private fun applyRead(predicate: (AppNotification) -> Boolean) {
        _state.update { state ->
            val items = state.items.map { if (predicate(it)) it.copy(read = true) else it }
            state.copy(items = items, unread = items.count { !it.read }, markFailed = false)
        }
    }

    private suspend fun guarded(owner: NotificationOwner?, block: suspend () -> Unit) {
        try {
            block()
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (_: Exception) {
            if (_state.value.owner != owner) return
            _state.update { it.copy(markFailed = true) }
            refresh()
        }
    }
}
