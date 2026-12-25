package com.anpfuel.app.ui.notifications

import android.content.Context
import androidx.annotation.StringRes
import com.anpfuel.app.R
import com.anpfuel.app.mapper.FuelProductI18n
import com.anpfuel.app.mapper.LastSyncFormatter
import com.anpfuel.app.mapper.PriceFormatter
import com.anpfuel.app.mapper.SurveyWeekFormatter
import com.anpfuel.domain.notification.AppNotificationContent
import com.anpfuel.domain.radar.PriceRadarRule
import com.anpfuel.domain.radar.RadarFuelPrices
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.PriceAmount
import com.anpfuel.domain.valueobject.SurveyWeek
import java.math.BigDecimal
import java.text.NumberFormat
import java.time.LocalDate
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle
import java.util.Locale

/** Localized title and body of one notification kind. */
data class NotificationText(val title: String, val body: String)

/**
 * One wording per B-BR-NOTIF kind, shared by the Notifications screen and the
 * Android notifications, so both always say the same thing.
 */
object NotificationTextFormatter {

    private const val MAX_FUELS_IN_BODY = 3

    fun format(context: Context, content: AppNotificationContent, locale: Locale): NotificationText = when (content) {
        is AppNotificationContent.ForumReply -> NotificationText(
            context.getString(R.string.notifications_forum_reply_title),
            // Replies without a public alias carry an empty author name.
            if (content.authorName.isBlank()) {
                context.getString(R.string.notifications_forum_reply_body_anonymous, content.topicTitle)
            } else {
                context.getString(R.string.notifications_forum_reply_body, content.authorName, content.topicTitle)
            },
        )
        is AppNotificationContent.ContributionDecided -> {
            val fuel = content.fuel?.let { context.getString(FuelProductI18n.toStringRes(it)) }
            val what = listOfNotNull(fuel, content.stationName).joinToString(" · ")
            if (content.validated) {
                NotificationText(
                    context.getString(R.string.notifications_contribution_validated_title),
                    context.getString(R.string.notifications_contribution_validated_body, what),
                )
            } else {
                NotificationText(
                    context.getString(R.string.notifications_contribution_rejected_title),
                    context.getString(R.string.notifications_contribution_rejected_body, what),
                )
            }
        }
        is AppNotificationContent.HelpdeskReply -> NotificationText(
            context.getString(R.string.helpdesk_notification_title, content.number),
            content.subject,
        )
        is AppNotificationContent.CityAverageDrop -> NotificationText(
            context.getString(R.string.notifications_city_drop_title, content.municipality, content.stateAbbreviation),
            content.drops.take(MAX_FUELS_IN_BODY).joinToString(", ") { drop ->
                context.getString(
                    R.string.notifications_city_drop_fuel,
                    context.getString(FuelProductI18n.toStringRes(drop.fuel)),
                    milliBrl(drop.currentMilli, locale),
                    milliBrl(drop.dropMilli, locale),
                )
            },
        )
        is AppNotificationContent.VehiclePriceDrop -> NotificationText(
            context.getString(R.string.notifications_vehicle_drop_title),
            context.getString(R.string.notifications_vehicle_drop_body, content.vehicleName, content.priceFormatted),
        )
        is AppNotificationContent.NewSurveyWeek -> NotificationText(
            context.getString(R.string.notifications_new_week_title),
            context.getString(
                R.string.notifications_new_week_body,
                runCatching { SurveyWeekFormatter.formatRange(SurveyWeek.fromIsoDates(content.startIso, content.endIso), locale) }
                    .getOrDefault("${content.startIso} – ${content.endIso}"),
            ),
        )
        is AppNotificationContent.WeatherWarning -> weatherText(context, content, locale)
        is AppNotificationContent.RadarSurveyPrices -> NotificationText(
            content.fuels.singleOrNull()?.let {
                context.getString(
                    R.string.radar_official_title,
                    context.getString(FuelProductI18n.toStringRes(it.fuel)),
                    fuelPrice(context, it.fuel, it.limitMilliBrl),
                    content.municipality,
                )
            } ?: context.getString(R.string.radar_official_title_many, content.municipality),
            context.getString(
                R.string.radar_official_body,
                radarStations(context, content.fuels),
                mediumDate(content.survey.startDate, locale),
                mediumDate(content.survey.endDate, locale),
            ),
        )
        is AppNotificationContent.RadarCommunityPrices -> NotificationText(
            context.getString(R.string.radar_community_title, content.municipality),
            context.getString(
                R.string.radar_community_body,
                // The title of this notice has no room for the fuel.
                radarStations(context, content.fuels).let { stations ->
                    content.fuels.singleOrNull()?.let {
                        context.getString(R.string.radar_station_price, context.getString(FuelProductI18n.toStringRes(it.fuel)), stations)
                    } ?: stations
                },
                LastSyncFormatter.format(content.fuels.flatMap { it.stations }.maxOf { it.reportedAt }, locale).orEmpty(),
            ),
        )
    }

    /** Three stations of one fuel, or the cheapest station of each of three fuels, always the cheapest first. */
    private fun radarStations(context: Context, fuels: List<RadarFuelPrices<*>>): String {
        fun RadarFuelPrices<*>.lines() = stations.map {
            context.getString(R.string.radar_station_price, it.stationName, fuelPrice(context, fuel, it.amountMilliBrl))
        }
        val lines = fuels.singleOrNull()?.lines() ?: fuels.sortedBy { it.stations.first().amountMilliBrl }.map {
            context.getString(R.string.radar_station_price, context.getString(FuelProductI18n.toStringRes(it.fuel)), it.lines().first())
        }
        return lines.take(PriceRadarRule.NOTICE_STATIONS).joinToString("; ")
    }

    /** A price with the unit of its fuel: litre, m³ or cylinder. A limit of R$ 5,999 never reads as R$ 6,00. */
    internal fun fuelPrice(context: Context, fuel: FuelProduct, milli: Long): String = unitPrice(
        context,
        when (fuel) {
            FuelProduct.CNG -> R.string.notice_cubic
            FuelProduct.LPG_P13 -> R.string.notice_cylinder
            else -> R.string.notice_litre
        },
        milli,
    )

    internal fun unitPrice(context: Context, @StringRes unit: Int, milli: Long): String = context.getString(
        unit,
        NumberFormat.getCurrencyInstance(Locale.forLanguageTag("pt-BR")).apply {
            minimumFractionDigits = 2
            maximumFractionDigits = 3
        }.format(BigDecimal.valueOf(milli, 3)),
    )

    internal fun mediumDate(date: LocalDate, locale: Locale): String =
        date.format(DateTimeFormatter.ofLocalizedDate(FormatStyle.MEDIUM).withLocale(locale))

    internal fun milliBrl(milli: Long, locale: Locale): String =
        PriceFormatter.formatAmount(PriceAmount.of(BigDecimal.valueOf(milli).movePointLeft(3)), locale).orEmpty()
}
