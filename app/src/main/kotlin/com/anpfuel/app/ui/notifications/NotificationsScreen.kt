package com.anpfuel.app.ui.notifications

import android.Manifest
import android.os.Build
import android.text.format.DateUtils
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.BorderStroke
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.LazyColumn
import androidx.compose.foundation.lazy.items
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.automirrored.outlined.TrendingDown
import androidx.compose.material.icons.filled.DoneAll
import androidx.compose.material.icons.outlined.CalendarMonth
import androidx.compose.material.icons.outlined.CheckCircle
import androidx.compose.material.icons.outlined.Forum
import androidx.compose.material.icons.outlined.SupportAgent
import androidx.compose.material.icons.outlined.HighlightOff
import androidx.compose.material.icons.outlined.NotificationsActive
import androidx.compose.material.icons.outlined.NotificationsNone
import androidx.compose.material.icons.outlined.Settings
import androidx.compose.material3.Icon
import androidx.compose.material3.IconButton
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Surface
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableLongStateOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.Color
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.text.style.TextOverflow
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import com.anpfuel.app.R
import com.anpfuel.app.notification.NotificationPermissionHandler
import com.anpfuel.app.notification.WeeklyAlertAccess
import com.anpfuel.app.ui.accessibility.headingSemantics
import com.anpfuel.app.ui.components.AnpScaffold
import com.anpfuel.app.ui.components.AnpTopAppBar
import com.anpfuel.app.ui.components.EmptyState
import com.anpfuel.app.ui.components.SkeletonGroup
import com.anpfuel.app.ui.components.SkeletonText
import com.anpfuel.app.ui.components.skeletonShimmer
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.app.ui.designsystem.TextButton
import com.anpfuel.app.ui.theme.AnpContainerDefaults
import com.anpfuel.application.usecase.notification.AccountFeedState
import com.anpfuel.domain.notification.AppNotification
import com.anpfuel.domain.notification.AppNotificationContent
import kotlinx.coroutines.delay

/**
 * B-BR-NOTIF-01 — Notifications: account notifications and local alerts in one
 * list, newest first, with an unread dot, mark-all-read and a settings action.
 */
@Composable
fun NotificationsScreen(
    onNavigateBack: () -> Unit,
    onOpenTarget: (NotificationTarget) -> Unit,
    onOpenSettings: () -> Unit,
    onSignIn: () -> Unit,
    onOpenPremium: () -> Unit,
    viewModel: NotificationsViewModel = hiltViewModel(),
    radarViewModel: PriceRadarViewModel = hiltViewModel(),
) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    val radar by radarViewModel.state.collectAsStateWithLifecycle()
    val context = LocalContext.current
    val handler = remember(context) { NotificationPermissionHandler(context.applicationContext) }
    var access by remember(handler) { mutableStateOf(handler.weeklyAlertAccess(context)) }
    var settingsMissing by remember { mutableStateOf(false) }
    val permission = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) {
        access = handler.weeklyAlertAccess(context)
        radarViewModel.checkSoon()
    }
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) {
        access = handler.weeklyAlertAccess(context)
        settingsMissing = false
        viewModel.refresh()
        radarViewModel.refresh()
    }
    val asksHere = access == WeeklyAlertAccess.REQUEST_PERMISSION && Build.VERSION.SDK_INT >= 33
    fun allow() {
        if (asksHere) {
            handler.recordNotificationRequest()
            permission.launch(Manifest.permission.POST_NOTIFICATIONS)
        } else {
            settingsMissing = !handler.openWeeklyAlertSettings(context, access)
        }
    }
    LaunchedEffect(radar.askPermission) {
        if (!radar.askPermission) return@LaunchedEffect
        radarViewModel.permissionAsked()
        // The radar is already saved, so a refusal only leaves its notices in the inbox.
        if (access == WeeklyAlertAccess.REQUEST_PERMISSION) allow()
        if (!asksHere) radarViewModel.checkSoon()
    }
    NotificationsContent(
        state = state,
        access = access,
        settingsMissing = settingsMissing,
        onAccessClick = ::allow,
        onNavigateBack = onNavigateBack,
        onMarkAllRead = viewModel::markAllRead,
        onOpenSettings = onOpenSettings,
        onSignIn = onSignIn,
        onRefresh = viewModel::refresh,
        onOpenItem = { viewModel.open(it)?.let(onOpenTarget) },
        reminders = {
            Column(verticalArrangement = Arrangement.spacedBy(10.dp)) {
                if (radar.loaded) {
                    PriceRadarCard(
                        state = radar,
                        access = access,
                        settingsMissing = settingsMissing,
                        onAllow = ::allow,
                        onCreate = radarViewModel::create,
                        onEdit = radarViewModel::edit,
                    )
                }
                WeatherAlertCard()
                DriverReminderAction()
            }
        },
    )
    state.detail?.let { detail ->
        WeeklyNoticeSheet(
            detail,
            onClose = viewModel::closeDetail,
            onRetry = viewModel::retryDetail,
            onOpenStation = { station, fuel ->
                viewModel.closeDetail()
                onOpenTarget(NotificationTarget.Station(station, fuel))
            },
        )
    }
    // The draft stays while Premium is open, and the sheet is back with it when the person returns.
    var leaving by remember { mutableStateOf(false) }
    radar.draft?.takeUnless { leaving }?.let { draft ->
        PriceRadarSheet(
            radar,
            draft,
            PriceRadarActions(
                onClose = radarViewModel::close,
                onLoadCities = radarViewModel::loadCities,
                onCity = radarViewModel::selectCity,
                onFuel = radarViewModel::selectFuel,
                onPrice = radarViewModel::changePrice,
                onReadCoverage = radarViewModel::readCoverage,
                onSave = radarViewModel::save,
                onRemove = radarViewModel::remove,
                onOpenPremium = {
                    leaving = true
                    onOpenPremium()
                },
            ),
        )
    }
}

@OptIn(androidx.compose.material3.ExperimentalMaterial3Api::class)
@Composable
internal fun NotificationsContent(
    state: NotificationsUiState,
    access: WeeklyAlertAccess,
    settingsMissing: Boolean,
    onAccessClick: () -> Unit,
    onNavigateBack: () -> Unit,
    onMarkAllRead: () -> Unit,
    onOpenSettings: () -> Unit,
    onSignIn: () -> Unit,
    onRefresh: () -> Unit,
    onOpenItem: (AppNotification) -> Unit,
    reminders: (@Composable () -> Unit)? = null,
) {
    var now by remember { mutableLongStateOf(System.currentTimeMillis()) }
    if (state.items.isNotEmpty()) {
        LaunchedEffect(state.items) {
            while (true) {
                now = System.currentTimeMillis()
                delay(DateUtils.MINUTE_IN_MILLIS)
            }
        }
    }
    AnpScaffold(
        modifier = Modifier.fillMaxSize(),
        topBar = {
            AnpTopAppBar(
                title = { Text(stringResource(R.string.notifications_screen_title)) },
                onNavigateUp = onNavigateBack,
                actions = {
                    if (state.unread > 0) {
                        IconButton(onClick = onMarkAllRead) {
                            Icon(Icons.Default.DoneAll, contentDescription = stringResource(R.string.notifications_mark_all_read))
                        }
                    }
                    IconButton(onClick = onOpenSettings) {
                        Icon(Icons.Outlined.Settings, contentDescription = stringResource(R.string.settings_title))
                    }
                },
            )
        },
    ) { padding ->
        LazyColumn(
            modifier = Modifier.fillMaxSize().padding(padding),
            contentPadding = PaddingValues(16.dp),
            verticalArrangement = Arrangement.spacedBy(10.dp),
        ) {
            if (state.accountState == AccountFeedState.NOT_REFRESHED) {
                item(key = "stale") {
                    NoticeRow(stringResource(R.string.notifications_not_refreshed), stringResource(R.string.action_retry), onRefresh)
                }
            }
            if (state.markFailed) {
                item(key = "mark-failed") {
                    Text(
                        stringResource(R.string.notifications_mark_failed),
                        style = MaterialTheme.typography.bodySmall,
                        color = MaterialTheme.colorScheme.error,
                    )
                }
            }
            if (!state.loading && reminders != null) item(key = "driver-reminders") { reminders() }
            when {
                state.loading -> items(4) { NotificationRowSkeleton() }
                state.items.isEmpty() && access == WeeklyAlertAccess.READY -> item(key = "empty") {
                    EmptyState(
                        message = stringResource(
                            if (settingsMissing) R.string.notifications_empty_title else R.string.weekly_alert_ready,
                        ),
                        hint = stringResource(
                            if (settingsMissing) R.string.weekly_alert_settings_missing else R.string.notifications_empty_hint,
                        ),
                        icon = Icons.Outlined.NotificationsActive,
                        actionLabel = if (settingsMissing) null else stringResource(R.string.notifications_settings),
                        onAction = onAccessClick,
                    )
                }
                else -> items(state.items, key = { "${it.source}:${it.id}" }) { item ->
                    NotificationRow(item, now) { onOpenItem(item) }
                }
            }
            if (!state.loading && access != WeeklyAlertAccess.READY) {
                item(key = "weekly-alerts") {
                    WeeklyAlertCard(access, settingsMissing, onAccessClick)
                }
            }
            if (!state.loading && state.accountState == AccountFeedState.SIGNED_OUT) {
                item(key = "sign-in") {
                    NoticeRow(stringResource(R.string.notifications_sign_in_hint), stringResource(R.string.notifications_sign_in_action), onSignIn)
                }
            }
        }
    }
}

@Composable
private fun WeeklyAlertCard(access: WeeklyAlertAccess, settingsMissing: Boolean, onClick: () -> Unit) {
    val scheme = MaterialTheme.colorScheme
    val request = access == WeeklyAlertAccess.REQUEST_PERMISSION
    val description = when {
        settingsMissing -> R.string.weekly_alert_settings_missing
        request -> R.string.weekly_alert_intro
        access == WeeklyAlertAccess.CHANNEL_SETTINGS -> R.string.weekly_alert_channel_blocked
        else -> R.string.weekly_alert_app_blocked
    }
    Surface(
        modifier = Modifier.fillMaxWidth(),
        color = scheme.surfaceContainerLow,
        border = AnpContainerDefaults.borderStroke(scheme.surfaceContainerLow),
        shape = AnpContainerDefaults.containerShape(),
    ) {
        Column(Modifier.padding(20.dp), verticalArrangement = Arrangement.spacedBy(14.dp)) {
            AlertCardTitle(
                if (request) Icons.AutoMirrored.Outlined.TrendingDown else Icons.Outlined.NotificationsNone,
                stringResource(R.string.weekly_alert_title),
            )
            Text(stringResource(description), style = MaterialTheme.typography.bodyMedium, color = scheme.onSurfaceVariant)
            if (!settingsMissing) AlertAccessButton(access, onClick)
        }
    }
}

@Composable
internal fun AlertCardTitle(icon: ImageVector, title: String) {
    Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(12.dp)) {
        Surface(shape = CircleShape, color = MaterialTheme.colorScheme.primary, modifier = Modifier.size(44.dp)) {
            Box(contentAlignment = Alignment.Center) { Icon(icon, null) }
        }
        Text(
            title,
            modifier = Modifier.headingSemantics(),
            style = MaterialTheme.typography.titleMedium,
            fontWeight = FontWeight.Bold,
        )
    }
}

/** Asks for the permission, or opens the Android settings when only they can turn the notifications on. */
@Composable
internal fun AlertAccessButton(access: WeeklyAlertAccess, onClick: () -> Unit) {
    if (access == WeeklyAlertAccess.REQUEST_PERMISSION) {
        Button(onClick = onClick, modifier = Modifier.fillMaxWidth()) {
            Text(stringResource(R.string.weekly_alert_allow), textAlign = TextAlign.Center)
        }
    } else {
        OutlinedButton(onClick = onClick, modifier = Modifier.fillMaxWidth()) {
            Text(stringResource(R.string.weekly_alert_settings), textAlign = TextAlign.Center)
        }
    }
}

@Composable
private fun NotificationRow(item: AppNotification, now: Long, onClick: () -> Unit) {
    val context = LocalContext.current
    val locale = LocalConfiguration.current.locales[0]
    val text = NotificationTextFormatter.format(context, item.content, locale)
    val time = if (item.createdAtMillis > now - DateUtils.MINUTE_IN_MILLIS) {
        stringResource(R.string.notifications_just_now)
    } else {
        DateUtils.getRelativeTimeSpanString(item.createdAtMillis, now, DateUtils.MINUTE_IN_MILLIS).toString()
    }
    val unreadLabel = stringResource(R.string.notifications_unread)
    val scheme = MaterialTheme.colorScheme
    val container = scheme.surfaceContainerLow
    Surface(
        shape = AnpContainerDefaults.containerShape(),
        color = container,
        border = AnpContainerDefaults.borderStroke(container),
        modifier = Modifier
            .fillMaxWidth()
            .clickable(onClick = onClick)
            .semantics { if (!item.read) contentDescription = "$unreadLabel. ${text.title}. ${text.body}. $time" },
    ) {
        Row(Modifier.padding(16.dp), horizontalArrangement = Arrangement.spacedBy(12.dp), verticalAlignment = Alignment.Top) {
            Surface(
                shape = CircleShape,
                color = if (item.read) Color.Transparent else scheme.primary,
                contentColor = if (item.read) scheme.onSurface else scheme.onPrimary,
                border = if (item.read) BorderStroke(1.dp, scheme.outlineVariant) else null,
                modifier = Modifier.size(40.dp),
            ) {
                Box(contentAlignment = Alignment.Center) { Icon(iconOf(item.content), null, Modifier.size(20.dp)) }
            }
            Column(Modifier.weight(1f), verticalArrangement = Arrangement.spacedBy(2.dp)) {
                Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(8.dp)) {
                    Text(
                        text.title,
                        style = MaterialTheme.typography.titleSmall,
                        fontWeight = if (item.read) FontWeight.SemiBold else FontWeight.Bold,
                        color = scheme.onSurface,
                        maxLines = 2,
                        overflow = TextOverflow.Ellipsis,
                        modifier = Modifier.weight(1f, fill = false),
                    )
                    if (!item.read) Box(Modifier.size(8.dp).background(scheme.secondary, CircleShape))
                }
                Text(
                    text.body,
                    style = MaterialTheme.typography.bodyMedium,
                    color = scheme.onSurfaceVariant,
                    maxLines = bodyLines(item.content),
                    overflow = TextOverflow.Ellipsis,
                )
                Text(time, style = MaterialTheme.typography.labelMedium, color = scheme.onSurfaceVariant)
            }
        }
    }
}

/** The source and the dates of a radar notice come last, and without them its prices would read as today's. */
private fun bodyLines(content: AppNotificationContent): Int = when (content) {
    is AppNotificationContent.RadarSurveyPrices, is AppNotificationContent.RadarCommunityPrices -> Int.MAX_VALUE
    else -> 3
}

@Composable
private fun NoticeRow(message: String, action: String, onAction: () -> Unit) {
    val container = MaterialTheme.colorScheme.surfaceContainerLow
    Surface(
        shape = AnpContainerDefaults.containerShape(),
        color = container,
        border = AnpContainerDefaults.borderStroke(container),
        modifier = Modifier.fillMaxWidth(),
    ) {
        Row(
            Modifier.padding(start = 16.dp, end = 8.dp, top = 8.dp, bottom = 8.dp),
            verticalAlignment = Alignment.CenterVertically,
            horizontalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Text(message, style = MaterialTheme.typography.bodyMedium, modifier = Modifier.weight(1f))
            TextButton(onClick = onAction) { Text(action) }
        }
    }
}

/** Mirrors [NotificationRow]: badge, title, body and time lines with the same paddings. */
@Composable
private fun NotificationRowSkeleton() {
    val container = MaterialTheme.colorScheme.surfaceContainerLow
    SkeletonGroup {
        Surface(
            shape = AnpContainerDefaults.containerShape(),
            color = container,
            border = AnpContainerDefaults.borderStroke(container),
            modifier = Modifier.fillMaxWidth(),
        ) {
            Row(Modifier.padding(16.dp), horizontalArrangement = Arrangement.spacedBy(12.dp)) {
                Box(Modifier.size(40.dp).then(skeletonShimmer(cornerRadius = 20.dp)))
                Column(verticalArrangement = Arrangement.spacedBy(2.dp)) {
                    SkeletonText(MaterialTheme.typography.titleSmall, width = 180.dp)
                    SkeletonText(MaterialTheme.typography.bodyMedium, width = 240.dp)
                    SkeletonText(MaterialTheme.typography.labelMedium, width = 72.dp)
                }
            }
        }
    }
}

private fun iconOf(content: AppNotificationContent): ImageVector = when (content) {
    is AppNotificationContent.ForumReply -> Icons.Outlined.Forum
    is AppNotificationContent.HelpdeskReply -> Icons.Outlined.SupportAgent
    is AppNotificationContent.ContributionDecided -> if (content.validated) Icons.Outlined.CheckCircle else Icons.Outlined.HighlightOff
    is AppNotificationContent.CityAverageDrop, is AppNotificationContent.VehiclePriceDrop,
    is AppNotificationContent.RadarSurveyPrices, is AppNotificationContent.RadarCommunityPrices -> Icons.AutoMirrored.Outlined.TrendingDown
    is AppNotificationContent.NewSurveyWeek -> Icons.Outlined.CalendarMonth
    is AppNotificationContent.WeatherWarning -> weatherIcon(content.alert.severity)
}
