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
    /** Days on which Explorar showed the Premium offer (B-BR-STORE-15). */
    val premiumOfferDays: Int = 0,
    val premiumOfferLastDay: LocalDate? = null,
    val premiumOfferClosedOn: LocalDate? = null,
)

/** When the app may ask the driver for something (B-BR-NOTIF-06, B-BR-REVIEW-01, B-BR-STORE-15). */
object DriverEngagementRule {

    /** An offer ignored this long gives its place back and no longer holds the rating request. */
    const val ALERT_OFFER_MAX_VISIT_DAYS = 3
    const val REVIEW_MIN_VISIT_DAYS = 2
    const val REVIEW_INTERVAL_DAYS = 120L
    const val PREMIUM_OFFER_MIN_VISIT_DAYS = 4
    const val PREMIUM_OFFER_MAX_DAYS = 3
    const val PREMIUM_OFFER_REST_DAYS = 30L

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

    /**
     * The visit-day side of the Premium offer; who sees it (one vehicle, no
     * Premium, a Play plan) is decided by the caller.
     */
    fun mayOfferPremium(engagement: DriverEngagement, today: LocalDate): Boolean {
        if (engagement.visitDays < PREMIUM_OFFER_MIN_VISIT_DAYS || engagement.premiumOfferClosedOn == today) return false
        val last = engagement.premiumOfferLastDay ?: return true
        if (last == today) return true
        return engagement.premiumOfferDays < PREMIUM_OFFER_MAX_DAYS &&
            ChronoUnit.DAYS.between(last, today) >= PREMIUM_OFFER_REST_DAYS
    }

    fun recordPremiumOfferShown(engagement: DriverEngagement, today: LocalDate): DriverEngagement =
        if (engagement.premiumOfferLastDay == today) {
            engagement
        } else {
            engagement.copy(premiumOfferDays = engagement.premiumOfferDays + 1, premiumOfferLastDay = today)
        }

    fun closePremiumOffer(engagement: DriverEngagement, today: LocalDate): DriverEngagement =
        engagement.copy(premiumOfferClosedOn = today)
}
