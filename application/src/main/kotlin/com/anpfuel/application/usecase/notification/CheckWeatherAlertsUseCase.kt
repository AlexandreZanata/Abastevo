package com.anpfuel.application.usecase.notification

import com.anpfuel.domain.notification.AppNotification
import com.anpfuel.domain.notification.AppNotificationContent
import com.anpfuel.domain.notification.AppNotificationSource
import com.anpfuel.domain.notification.LocalNotificationInbox
import com.anpfuel.domain.notification.SystemNotificationPoster
import com.anpfuel.domain.repository.MunicipalityCatalogRepository
import com.anpfuel.domain.repository.UserPreferencesRepository
import com.anpfuel.domain.weather.WeatherAlert
import com.anpfuel.domain.weather.WeatherAlertGateway
import com.anpfuel.domain.weather.WeatherAlertRule
import com.anpfuel.domain.weather.WeatherAlertSwitch
import java.time.Instant

/**
 * B-BR-NOTIF-10: INMET alerts of the municipality the person chose become
 * device notices, once per alert id. Device location is never read.
 */
class CheckWeatherAlertsUseCase(
    private val switch: WeatherAlertSwitch,
    private val preferences: UserPreferencesRepository,
    private val municipalities: MunicipalityCatalogRepository,
    private val gateway: WeatherAlertGateway,
    private val inbox: LocalNotificationInbox,
    private val poster: SystemNotificationPoster,
    private val now: () -> Instant = Instant::now,
) {
    suspend operator fun invoke() {
        if (!switch.isOn()) return
        val chosen = preferences.getPreferences()
        val state = chosen.preferredState ?: return
        val municipality = chosen.preferredMunicipality ?: return
        val code = municipalities.findCatalogEntry(state, municipality)?.ibgeCode ?: return
        val alerts = gateway.alerts(code)
        // The person may have turned the alerts off during the read.
        if (!switch.isOn()) return

        val instant = now()
        val told = inbox.list().filter { it.content is AppNotificationContent.WeatherWarning }
        updateTold(told, alerts.filterNot { it.isOver(instant) }.associateBy { it.id })
        val knownIds = told.mapTo(mutableSetOf()) { (it.content as AppNotificationContent.WeatherWarning).alert.id }
        WeatherAlertRule.toNotify(alerts, knownIds, instant).forEach { alert ->
            val notice = AppNotification(
                id = "weather-${alert.id}",
                source = AppNotificationSource.LOCAL,
                content = AppNotificationContent.WeatherWarning(alert, municipality, state.abbreviation),
                createdAtMillis = instant.toEpochMilli(),
                read = false,
            )
            inbox.add(notice)
            poster.postLocal(notice)
        }
    }

    /** INMET may extend or correct an alert: the notice follows it without ringing again. */
    private suspend fun updateTold(told: List<AppNotification>, current: Map<String, WeatherAlert>) {
        told.forEach { notice ->
            val content = notice.content as AppNotificationContent.WeatherWarning
            val latest = current[content.alert.id]
            if (latest != null && latest != content.alert) inbox.add(notice.copy(content = content.copy(alert = latest)))
        }
    }
}
