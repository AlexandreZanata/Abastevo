package com.anpfuel.data.local.preferences

import android.content.Context
import android.content.SharedPreferences
import com.anpfuel.domain.rule.DriverEngagement
import com.anpfuel.domain.rule.DriverEngagementRule
import dagger.hilt.android.qualifiers.ApplicationContext
import java.time.LocalDate
import javax.inject.Inject
import javax.inject.Singleton

/**
 * Device-only memory behind the alert offer and the Play rating request
 * (B-BR-NOTIF-06, B-BR-REVIEW-01). Synchronous, so Home knows before its
 * first frame whether the offer is due.
 */
@Singleton
class DriverEngagementStore @Inject constructor(
    @ApplicationContext context: Context,
) {

    private val prefs: SharedPreferences =
        context.getSharedPreferences(PREFS_NAME, Context.MODE_PRIVATE)

    /** A station list with prices was seen since Home last asked; kept only in memory. */
    private var visitPending = false

    @Synchronized
    fun get(): DriverEngagement = DriverEngagement(
        visitDays = prefs.getInt(KEY_VISIT_DAYS, 0),
        lastVisit = day(KEY_LAST_VISIT),
        alertOfferClosed = prefs.getBoolean(KEY_ALERT_CLOSED, false),
        reviewRequestedOn = day(KEY_REVIEW_REQUESTED),
    )

    @Synchronized
    fun recordStationVisit(today: LocalDate = LocalDate.now()) {
        visitPending = true
        val before = get()
        val after = DriverEngagementRule.recordStationVisit(before, today)
        if (after == before) return
        prefs.edit()
            .putInt(KEY_VISIT_DAYS, after.visitDays)
            .putLong(KEY_LAST_VISIT, today.toEpochDay())
            .apply()
    }

    /** True once per visit: the driver is coming back from a station list. */
    @Synchronized
    fun takeStationVisit(): Boolean = visitPending.also { visitPending = false }

    fun closeAlertOffer() {
        prefs.edit().putBoolean(KEY_ALERT_CLOSED, true).apply()
    }

    fun recordReviewRequest(today: LocalDate = LocalDate.now()) {
        prefs.edit().putLong(KEY_REVIEW_REQUESTED, today.toEpochDay()).apply()
    }

    private fun day(key: String): LocalDate? =
        if (prefs.contains(key)) LocalDate.ofEpochDay(prefs.getLong(key, 0)) else null

    private companion object {
        const val PREFS_NAME = "driver_engagement"
        const val KEY_VISIT_DAYS = "visit_days"
        const val KEY_LAST_VISIT = "last_visit"
        const val KEY_ALERT_CLOSED = "alert_offer_closed"
        const val KEY_REVIEW_REQUESTED = "review_requested"
    }
}
