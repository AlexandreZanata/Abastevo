package com.anpfuel.app.ui.coins

import android.text.format.DateFormat
import androidx.annotation.PluralsRes
import androidx.annotation.StringRes
import androidx.compose.runtime.Composable
import androidx.compose.ui.platform.LocalConfiguration
import androidx.compose.ui.res.pluralStringResource
import androidx.compose.ui.res.stringResource
import com.anpfuel.app.R
import com.anpfuel.app.mapper.DistanceFormatter
import com.anpfuel.domain.coins.CoinVisitReason
import com.anpfuel.domain.coins.CoinVisitStory
import com.anpfuel.domain.coins.CoinsFailure
import com.anpfuel.domain.coins.CommunityMission
import com.anpfuel.domain.coins.EarningLine
import com.anpfuel.domain.coins.EarningRoom
import com.anpfuel.domain.coins.coinDay
import java.text.NumberFormat
import java.time.Instant
import java.time.LocalDate
import java.time.YearMonth
import java.time.ZoneId
import java.time.format.DateTimeFormatter
import java.time.format.FormatStyle
import java.time.format.TextStyle
import java.time.temporal.ChronoUnit
import java.util.Locale

/** Words of the program for the values that the domain knows. */

internal val appLocale: Locale
    @Composable get() = LocalConfiguration.current.locales[0]

internal fun String.capitalized(locale: Locale): String = replaceFirstChar { it.titlecase(locale) }

/** 1234 as "1.234", "1,234" or "1 234". */
@Composable
internal fun coinsNumber(value: Int): String = NumberFormat.getIntegerInstance(appLocale).format(value)

/** A count of things; Portuguese says "0 moedas", although Android puts its zero with the singular. */
@Composable
internal fun countText(@PluralsRes text: Int, count: Int, vararg more: Any): String =
    pluralStringResource(text, if (count == 0 && appLocale.language == "pt") 2 else count, count, *more)

/** "sem preço há 9 dias" or "nunca teve preço". */
@Composable
internal fun missionAge(mission: CommunityMission, today: LocalDate): String =
    mission.daysWithoutPrice(today)?.let { pluralStringResource(R.plurals.coins_days_without_price, it, it) }
        ?: stringResource(R.string.coins_never_priced)

/** Null too when nobody can see on the map where the station is. */
@Composable
internal fun missionDistance(mission: CommunityMission): String? =
    mission.distanceMeters?.takeIf { mission.hasPin }?.let { DistanceFormatter.format(it, appLocale) }

@Composable
internal fun earningRoomText(room: EarningRoom): String = when (room) {
    is EarningRoom.Open -> pluralStringResource(R.plurals.coins_room_open, room.stations, room.stations)
    is EarningRoom.DayFull -> stringResource(R.string.coins_room_day_full)
    is EarningRoom.WeekFull -> stringResource(R.string.coins_room_week_full)
    EarningRoom.Suspended -> stringResource(R.string.coins_room_suspended)
}

@Composable
internal fun visitsInMonth(visits: Int, month: YearMonth): String {
    val locale = appLocale
    return countText(R.plurals.coins_visits_in_month, visits, month.month.getDisplayName(TextStyle.FULL_STANDALONE, locale))
}

/** Hoje, Ontem, the weekday of the last days, or the date. */
@Composable
internal fun coinDayLabel(at: Instant, today: LocalDate): String {
    val day = coinDay(at)
    val locale = appLocale
    return when (ChronoUnit.DAYS.between(day, today)) {
        0L -> stringResource(R.string.coins_today)
        1L -> stringResource(R.string.coins_yesterday)
        in 2L..6L -> day.dayOfWeek.getDisplayName(TextStyle.FULL_STANDALONE, locale).capitalized(locale)
        else -> day.format(DateTimeFormatter.ofPattern(DateFormat.getBestDateTimePattern(locale, "dMMM"), locale))
    }
}

@Composable
internal fun coinDate(at: Instant): String {
    val locale = appLocale
    return coinDay(at).format(DateTimeFormatter.ofPattern(DateFormat.getBestDateTimePattern(locale, "dMMMM"), locale))
}

/** When the shown numbers were read, on the phone's own clock. */
@Composable
internal fun readTime(at: Instant): String =
    DateTimeFormatter.ofLocalizedDateTime(FormatStyle.SHORT).withLocale(appLocale).withZone(ZoneId.systemDefault()).format(at)

@StringRes
internal fun storyText(story: CoinVisitStory): Int = when (story) {
    CoinVisitStory.Checking -> R.string.coins_reason_checking
    is CoinVisitStory.Earned -> when {
        story.inReview -> R.string.coins_reason_in_review
        story.held -> R.string.coins_reason_held
        story.line == EarningLine.STALE_STATION -> R.string.coins_reason_stale
        story.line == EarningLine.UPDATED_PRICE -> R.string.coins_reason_updated
        story.line == EarningLine.CONFIRMATION -> R.string.coins_reason_confirmed
        else -> R.string.coins_reason_partial
    }
    is CoinVisitStory.NoCoins -> reasonText(story.reason)
    CoinVisitStory.Unknown -> R.string.coins_reason_open_unknown
}

@StringRes
internal fun reasonText(reason: CoinVisitReason): Int = when (reason) {
    CoinVisitReason.PRICE_REMOVED -> R.string.coins_reason_price_removed
    CoinVisitReason.SUSPENDED -> R.string.coins_reason_suspended
    CoinVisitReason.BLOCKED -> R.string.coins_reason_blocked
    CoinVisitReason.OWN_STATION -> R.string.coins_reason_own_station
    CoinVisitReason.TOO_FAR -> R.string.coins_reason_too_far
    CoinVisitReason.NO_LOCATION -> R.string.coins_reason_no_location
    CoinVisitReason.RECENT_PRICE -> R.string.coins_reason_recent_price
    CoinVisitReason.DAILY_LIMIT -> R.string.coins_reason_daily_limit
    CoinVisitReason.STATION_LIMIT -> R.string.coins_reason_station_limit
    CoinVisitReason.WEEKLY_LIMIT -> R.string.coins_reason_weekly_limit
    CoinVisitReason.REVIEW_EXPIRED -> R.string.coins_reason_review_expired
    CoinVisitReason.REJECTED -> R.string.coins_reason_rejected
    CoinVisitReason.FRAUD -> R.string.coins_reason_fraud
    CoinVisitReason.EXPIRED -> R.string.coins_reason_expired
    CoinVisitReason.UNKNOWN -> R.string.coins_reason_unknown
}

@StringRes
internal fun failureText(failure: CoinsFailure): Int = when (failure) {
    CoinsFailure.DEVICE_IN_USE -> R.string.coins_error_device
    CoinsFailure.TERMS_OUTDATED -> R.string.coins_error_terms
    CoinsFailure.OFF -> R.string.coins_error_off
    CoinsFailure.OFFLINE -> R.string.coins_error_offline
    CoinsFailure.SESSION_REQUIRED -> R.string.coins_error_session
    CoinsFailure.SUSPENDED -> R.string.coins_step_suspended
    CoinsFailure.INSUFFICIENT_BALANCE -> R.string.coins_error_balance
    CoinsFailure.FIRST_EXCHANGE -> R.string.coins_error_first
    CoinsFailure.PREMIUM_ACTIVE -> R.string.coins_step_premium_active
    CoinsFailure.PREMIUM_BANK_FULL -> R.string.coins_step_bank_full
    CoinsFailure.NOT_JOINED, CoinsFailure.UNAVAILABLE -> R.string.coins_error_generic
}
