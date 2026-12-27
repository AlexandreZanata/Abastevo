package com.anpfuel.domain.notification

import com.anpfuel.domain.radar.RadarFuelPrices
import com.anpfuel.domain.radar.ReportedPrice
import com.anpfuel.domain.radar.SurveyedPrice
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.SurveyWeek
import com.anpfuel.domain.weather.WeatherAlert

/** Where an item of the Notifications screen came from (B-BR-NOTIF-01). */
enum class AppNotificationSource { ACCOUNT, LOCAL }

/** What happened; each kind renders its own localized title and body on the device. */
sealed interface AppNotificationContent {
    /** `forum.reply`: someone replied to a topic of the account. */
    data class ForumReply(val topicId: String, val topicTitle: String, val authorName: String) : AppNotificationContent

    /** `contribution.validated` / `contribution.rejected`. */
    data class ContributionDecided(
        val stationName: String,
        val fuel: FuelProduct?,
        val validated: Boolean,
    ) : AppNotificationContent

    /** `helpdesk.reply`: support answered a problem report of the account (B-BR-HELP-07). */
    data class HelpdeskReply(val reportId: String, val number: Long, val subject: String) : AppNotificationContent

    /** `local.city_average_drop`: fuels whose weekly city average fell, largest drop first. */
    data class CityAverageDrop(
        val municipality: String,
        val stateAbbreviation: String,
        val drops: List<FuelDrop>,
        // Older inbox entries have no survey dates. Never infer them from the delivery time.
        val previousWeek: SurveyWeek? = null,
        val currentWeek: SurveyWeek? = null,
    ) : AppNotificationContent {
        init {
            require(
                (previousWeek == null && currentWeek == null) ||
                    (previousWeek != null && currentWeek != null && previousWeek.endDate.isBefore(currentWeek.startDate)),
            ) { "a city drop requires two ordered, non-overlapping survey periods or neither" }
        }
    }

    /** `local.vehicle_price_drop`: the UC-014 per-vehicle alert. */
    data class VehiclePriceDrop(val vehicleName: String, val priceFormatted: String) : AppNotificationContent

    /** `local.new_week`: a newer ANP survey week was imported. */
    data class NewSurveyWeek(val startIso: String, val endIso: String) : AppNotificationContent

    /** `local.weather_alert`: an INMET alert for the chosen municipality (B-BR-NOTIF-10). */
    data class WeatherWarning(
        val alert: WeatherAlert,
        val municipality: String,
        val stateAbbreviation: String,
    ) : AppNotificationContent

    /** `local.price_radar`: stations of one ANP survey within the limits of the radars of a city (B-BR-NOTIF-11). */
    data class RadarSurveyPrices(
        val municipality: String,
        val stateAbbreviation: String,
        val survey: SurveyWeek,
        val fuels: List<RadarFuelPrices<SurveyedPrice>>,
    ) : AppNotificationContent {
        init {
            require(fuels.isNotEmpty()) { "a radar notice has a fuel" }
        }
    }

    /** `local.price_radar_community`: community prices within the limits of the radars of a city (B-BR-NOTIF-11). */
    data class RadarCommunityPrices(
        val municipality: String,
        val stateAbbreviation: String,
        val fuels: List<RadarFuelPrices<ReportedPrice>>,
    ) : AppNotificationContent {
        init {
            require(fuels.isNotEmpty()) { "a radar notice has a fuel" }
        }
    }
}

/** One fuel that got cheaper: the new average and the drop, both in milli-BRL. */
data class FuelDrop(val fuel: FuelProduct, val currentMilli: Long, val dropMilli: Long) {
    init {
        require(currentMilli > 0 && dropMilli > 0) { "a drop needs a positive price and a positive fall" }
    }
}

data class AppNotification(
    val id: String,
    val source: AppNotificationSource,
    val content: AppNotificationContent,
    val createdAtMillis: Long,
    val read: Boolean,
)

/** Opaque identity for one signed-in inbox. It cannot authorize any request. */
data class NotificationOwner(val scope: String) {
    init { require(scope.isNotBlank()) }
    override fun toString(): String = "NotificationOwner"
}

/** One page of the account inbox and the server's unread count. */
data class AccountNotificationPage(
    val owner: NotificationOwner,
    val items: List<AppNotification>,
    val nextBefore: String?,
    val unread: Int,
)
