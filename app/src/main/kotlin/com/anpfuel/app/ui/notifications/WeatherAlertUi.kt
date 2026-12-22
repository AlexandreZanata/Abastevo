package com.anpfuel.app.ui.notifications

import android.Manifest
import android.content.Context
import android.os.Build
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.outlined.Report
import androidx.compose.material.icons.outlined.Thunderstorm
import androidx.compose.material.icons.outlined.Warning
import androidx.compose.material.icons.outlined.WarningAmber
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.vector.ImageVector
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.platform.LocalUriHandler
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import androidx.hilt.navigation.compose.hiltViewModel
import androidx.lifecycle.Lifecycle
import androidx.lifecycle.ViewModel
import androidx.lifecycle.compose.LifecycleEventEffect
import androidx.lifecycle.compose.collectAsStateWithLifecycle
import androidx.lifecycle.viewModelScope
import com.anpfuel.app.R
import com.anpfuel.app.notification.NotificationPermissionHandler
import com.anpfuel.app.notification.WeatherAlertChannel
import com.anpfuel.app.notification.WeeklyAlertAccess
import com.anpfuel.app.ui.accessibility.headingSemantics
import com.anpfuel.app.ui.components.SettingsGroup
import com.anpfuel.app.ui.components.SettingsSwitchRow
import com.anpfuel.app.ui.designsystem.Button
import com.anpfuel.app.ui.designsystem.OutlinedButton
import com.anpfuel.domain.notification.AppNotificationContent
import com.anpfuel.domain.repository.UserPreferencesRepository
import com.anpfuel.domain.weather.WeatherAlertSwitch
import com.anpfuel.domain.weather.WeatherSeverity
import dagger.hilt.android.lifecycle.HiltViewModel
import java.time.Instant
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle
import java.util.Locale
import javax.inject.Inject
import kotlinx.coroutines.flow.MutableStateFlow
import kotlinx.coroutines.flow.StateFlow
import kotlinx.coroutines.flow.asStateFlow
import kotlinx.coroutines.flow.update
import kotlinx.coroutines.launch

data class WeatherAlertUiState(val on: Boolean = false, val hasCity: Boolean = true)

/** B-BR-NOTIF-10 switch, shown in Notifications and in Settings. */
@HiltViewModel
class WeatherAlertViewModel @Inject constructor(
    private val switch: WeatherAlertSwitch,
    private val preferences: UserPreferencesRepository,
) : ViewModel() {
    private val _state = MutableStateFlow(WeatherAlertUiState(on = switch.isOn()))
    val state: StateFlow<WeatherAlertUiState> = _state.asStateFlow()

    fun refresh() {
        viewModelScope.launch {
            val chosen = preferences.getPreferences()
            _state.update {
                it.copy(on = switch.isOn(), hasCity = chosen.preferredState != null && chosen.preferredMunicipality != null)
            }
        }
    }

    fun set(on: Boolean) {
        switch.set(on)
        _state.update { it.copy(on = on) }
    }
}

@Composable
internal fun WeatherAlertCard(title: String? = null, viewModel: WeatherAlertViewModel = hiltViewModel()) {
    val state by viewModel.state.collectAsStateWithLifecycle()
    val context = LocalContext.current
    val handler = remember(context) { NotificationPermissionHandler(context.applicationContext) }
    var access by remember(handler) { mutableStateOf(handler.alertAccess(context, WeatherAlertChannel.ID)) }
    var settingsMissing by remember { mutableStateOf(false) }
    val permission = rememberLauncherForActivityResult(ActivityResultContracts.RequestPermission()) {
        access = handler.alertAccess(context, WeatherAlertChannel.ID)
    }
    LaunchedEffect(viewModel) { viewModel.refresh() }
    LifecycleEventEffect(Lifecycle.Event.ON_RESUME) {
        access = handler.alertAccess(context, WeatherAlertChannel.ID)
        settingsMissing = false
        viewModel.refresh()
    }
    fun allow() {
        if (access == WeeklyAlertAccess.REQUEST_PERMISSION && Build.VERSION.SDK_INT >= Build.VERSION_CODES.TIRAMISU) {
            handler.recordNotificationRequest()
            permission.launch(Manifest.permission.POST_NOTIFICATIONS)
        } else {
            settingsMissing = !handler.openAlertSettings(context, access, WeatherAlertChannel.ID)
        }
    }
    WeatherAlertCardContent(
        title = title,
        state = state,
        access = access,
        settingsMissing = settingsMissing,
        onSwitch = { on ->
            viewModel.set(on)
            // The tap that turns the alerts on is also the moment to ask for the permission.
            if (on && access == WeeklyAlertAccess.REQUEST_PERMISSION) allow()
        },
        onAllow = ::allow,
    )
}

@Composable
internal fun WeatherAlertCardContent(
    title: String?,
    state: WeatherAlertUiState,
    access: WeeklyAlertAccess,
    settingsMissing: Boolean,
    onSwitch: (Boolean) -> Unit,
    onAllow: () -> Unit,
) {
    SettingsGroup(title = title, modifier = Modifier.testTag("weather_alerts")) {
        SettingsSwitchRow(
            icon = Icons.Outlined.Thunderstorm,
            title = stringResource(R.string.weather_switch_title),
            subtitle = stringResource(R.string.weather_switch_subtitle),
            checked = state.on,
            onCheckedChange = onSwitch,
        )
        if (!state.on) return@SettingsGroup
        val hint = when {
            !state.hasCity -> R.string.weather_needs_city
            settingsMissing -> R.string.weekly_alert_settings_missing
            access == WeeklyAlertAccess.READY -> null
            access == WeeklyAlertAccess.CHANNEL_SETTINGS -> R.string.weather_channel_blocked
            else -> R.string.weather_needs_permission
        }
        if (hint == null) return@SettingsGroup
        Column(
            Modifier.fillMaxWidth().padding(start = 16.dp, end = 16.dp, bottom = 16.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            Text(stringResource(hint), style = MaterialTheme.typography.bodyMedium)
            if (state.hasCity && !settingsMissing) {
                if (access == WeeklyAlertAccess.REQUEST_PERMISSION) {
                    Button(onClick = onAllow, modifier = Modifier.fillMaxWidth()) {
                        Text(stringResource(R.string.weekly_alert_allow))
                    }
                } else {
                    OutlinedButton(onClick = onAllow, modifier = Modifier.fillMaxWidth()) {
                        Text(stringResource(R.string.weekly_alert_settings))
                    }
                }
            }
        }
    }
}

internal fun weatherIcon(severity: WeatherSeverity): ImageVector = when (severity) {
    WeatherSeverity.POTENTIAL_DANGER -> Icons.Outlined.WarningAmber
    WeatherSeverity.DANGER -> Icons.Outlined.Warning
    WeatherSeverity.GREAT_DANGER -> Icons.Outlined.Report
}

internal fun weatherSeverityRes(severity: WeatherSeverity): Int = when (severity) {
    WeatherSeverity.POTENTIAL_DANGER -> R.string.weather_severity_potential
    WeatherSeverity.DANGER -> R.string.weather_severity_danger
    WeatherSeverity.GREAT_DANGER -> R.string.weather_severity_great
}

internal fun formatAlertTime(instant: Instant, locale: Locale): String =
    DateTimeFormatter.ofLocalizedDateTime(FormatStyle.SHORT).withLocale(locale).withZone(ZoneId.systemDefault()).format(instant)

internal fun weatherText(context: Context, content: AppNotificationContent.WeatherWarning, locale: Locale) = NotificationText(
    title = context.getString(
        R.string.weather_notice_title,
        context.getString(weatherSeverityRes(content.alert.severity)),
        content.alert.event,
    ),
    body = context.getString(
        R.string.weather_notice_body,
        content.municipality,
        content.stateAbbreviation,
        formatAlertTime(content.alert.endsAt, locale),
    ),
)

/** INMET's own risks and instructions, never rewritten. */
@Composable
internal fun WeatherAlertDetail(content: AppNotificationContent.WeatherWarning) {
    val locale = LocalConfiguration.current.locales[0]
    val alert = content.alert
    val uriHandler = LocalUriHandler.current
    val ended = remember(alert) { alert.isOver(Instant.now()) }
    Column(verticalArrangement = Arrangement.spacedBy(14.dp)) {
        Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
            Text(
                stringResource(R.string.weather_notice_title, stringResource(weatherSeverityRes(alert.severity)), alert.event),
                style = MaterialTheme.typography.headlineSmall,
                fontWeight = FontWeight.Bold,
                modifier = Modifier.headingSemantics(),
            )
            Text("${content.municipality}, ${content.stateAbbreviation}", style = MaterialTheme.typography.bodyLarge)
            Text(
                stringResource(R.string.weather_period, formatAlertTime(alert.startsAt, locale), formatAlertTime(alert.endsAt, locale)),
                style = MaterialTheme.typography.bodyMedium,
            )
            if (ended) {
                Text(stringResource(R.string.weather_ended), style = MaterialTheme.typography.bodyMedium, fontWeight = FontWeight.Bold)
            }
        }
        InmetList(R.string.weather_risks, alert.risks)
        InmetList(R.string.weather_instructions, alert.instructions)
        Text(
            stringResource(R.string.weather_source),
            style = MaterialTheme.typography.bodySmall,
            color = MaterialTheme.colorScheme.onSurfaceVariant,
        )
        alert.sourceUrl?.let { url ->
            Button(onClick = { runCatching { uriHandler.openUri(url) } }, modifier = Modifier.fillMaxWidth()) {
                Text(stringResource(R.string.weather_open))
            }
        }
    }
}

@Composable
private fun InmetList(title: Int, lines: List<String>) {
    if (lines.isEmpty()) return
    Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
        Text(stringResource(title), style = MaterialTheme.typography.titleMedium, modifier = Modifier.headingSemantics())
        lines.forEach { Text(it, style = MaterialTheme.typography.bodyMedium) }
    }
}
