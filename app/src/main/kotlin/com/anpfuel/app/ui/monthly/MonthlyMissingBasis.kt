package com.anpfuel.app.ui.monthly

import androidx.annotation.StringRes
import com.anpfuel.app.R

/**
 * B-BR-MEX-04: what keeps a monthly number from being calculated, in words that
 * tell the driver what to record. The domain reason codes stay in the CSV export.
 */
internal enum class MonthlyMissingBasis(@StringRes val text: Int) {
    REVIEW(R.string.monthly_review_required),
    RECORDS(R.string.monthly_missing_records),
    FULL_TANK(R.string.monthly_missing_full_tank),
    ODOMETER(R.string.monthly_missing_odometer),
    DISTANCE(R.string.monthly_missing_distance),
    FILL_GAP(R.string.monthly_missing_fill_gap),
    ODOMETER_RESET(R.string.monthly_missing_odometer_reset),
    MIXED(R.string.monthly_missing_mixed),
    CNG(R.string.monthly_missing_cng),
    CHARGE_ENERGY(R.string.monthly_missing_charge_energy),
    BATTERY_LEVEL(R.string.monthly_missing_battery_level),
    EARLIER(R.string.monthly_missing_earlier),
    CURRENT(R.string.monthly_missing_current),
    VALUES(R.string.monthly_missing_values),
    ;

    companion object {
        fun of(code: String): MonthlyMissingBasis = when {
            "odometer-unit-unverified" in code -> REVIEW
            code.startsWith("baseline-incomplete") || code == "comparison-baseline-zero" -> EARLIER
            code.startsWith("current-incomplete") -> CURRENT
            else -> when (code) {
                "no-records" -> RECORDS
                "full-anchors-required" -> FULL_TANK
                "odometer-missing" -> ODOMETER
                "distance-nonpositive" -> DISTANCE
                "declared-fill-gap" -> FILL_GAP
                "odometer-segment-boundary" -> ODOMETER_RESET
                "phev-shared-distance", "unsupported-mixed-method", "incompatible-unit" -> MIXED
                "unsupported-gnv-method" -> CNG
                "energy-unmeasured", "partial-measurement" -> CHARGE_ENERGY
                "soc-inconsistent" -> BATTERY_LEVEL
                else -> VALUES
            }
        }
    }
}
