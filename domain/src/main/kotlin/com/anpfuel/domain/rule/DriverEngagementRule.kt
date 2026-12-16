package com.anpfuel.domain.rule

import java.time.LocalDate
import java.time.temporal.ChronoUnit

/** What the device remembers about station visits; it never leaves the device. */
data class DriverEngagement(
    /** Distinct days on which the driver saw a station list with prices. */
    val visitDays: Int = 0,
    val lastVisit: LocalDate? = null,
    val alertOfferClosed: Boolean = false,
    val reviewRequestedOn: LocalDate? = null,
)

/** When the app may ask the driver for something (B-BR-NOTIF-06, B-BR-REVIEW-01). */
object DriverEngagementRule {

    /** An offer ignored this long gives its place back and no longer holds the rating request. */
    const val ALERT_OFFER_MAX_VISIT_DAYS = 3
    const val REVIEW_MIN_VISIT_DAYS = 2
    const val REVIEW_INTERVAL_DAYS = 120L

    fun recordStationVisit(engagement: DriverEngagement, today: LocalDate): DriverEngagement {
        val last = engagement.lastVisit
        if (last != null && !today.isAfter(last)) return engagement
        return engagement.copy(visitDays = engagement.visitDays + 1, lastVisit = today)
    }

    fun offersAlert(engagement: DriverEngagement): Boolean =
        engagement.visitDays in 1..ALERT_OFFER_MAX_VISIT_DAYS && !engagement.alertOfferClosed

    fun mayRequestReview(engagement: DriverEngagement, today: LocalDate): Boolean {
        if (engagement.visitDays < REVIEW_MIN_VISIT_DAYS) return false
        val last = engagement.reviewRequestedOn ?: return true
        return ChronoUnit.DAYS.between(last, today) >= REVIEW_INTERVAL_DAYS
    }
}
