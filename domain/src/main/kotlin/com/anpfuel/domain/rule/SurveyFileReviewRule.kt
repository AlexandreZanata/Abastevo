package com.anpfuel.domain.rule

import com.anpfuel.domain.valueobject.FuelProduct

/**
 * B-BR-APP-SURVEY-03 — Decides from its rows whether a file of the weekly survey may be stored.
 *
 * A row that is not certain is left out. A few of them are mistakes of the file; more than that means that the file
 * is not what it seems to be, and none of it is stored. The limits and the codes are the ones of
 * contracts/testdata/anp-source, shared with the server and the iPhone app.
 */
object SurveyFileReviewRule {

    const val NEW_FUEL = "new-fuel"
    const val OUTSIDE_WEEK = "outside-window"
    const val DATE_ORDER = "date-order"
    const val UNIT_MISMATCH = "unit-mismatch"
    const val AMBIGUOUS_FUEL = "ambiguous-product"
    const val IMPLAUSIBLE_PRICE = "implausible-price"
    const val PRICE_ORDER = "price-order"

    private const val EMPTY = "empty"
    private const val TOO_MANY_LEFT_OUT = "quarantine-share"

    /** Shares of the rows, in percent. A limit that is met exactly passes. */
    private const val MOST_LEFT_OUT = 1
    private const val MOST_OUTSIDE_WEEK = 50
    private const val USUAL_SIZE = 80

    /** With fewer rows than this, an ordinary week looks like a change. */
    private const val MIN_COMPARABLE_ROWS = 100

    /** Reasons that hold a file under a code of their own. */
    private val ownCodes = listOf(
        Triple("other-week", OUTSIDE_WEEK, MOST_OUTSIDE_WEEK),
        Triple("date-order", DATE_ORDER, MOST_LEFT_OUT),
        Triple("unit-mismatch", UNIT_MISMATCH, MOST_LEFT_OUT),
        Triple("ambiguous-product", AMBIGUOUS_FUEL, MOST_LEFT_OUT),
        Triple("price-range", IMPLAUSIBLE_PRICE, MOST_LEFT_OUT),
        Triple("price-order", PRICE_ORDER, MOST_LEFT_OUT),
    )

    /** The code that refuses the file, or null when its rows may be stored. */
    fun refusal(kept: Int, setAside: Map<String, Int>, fuelsKeepTheirSize: Boolean): String? {
        val counted = if (fuelsKeepTheirSize) setAside - NEW_FUEL else setAside
        val leftOut = counted.values.sum()
        val total = kept + leftOut
        fun over(rows: Int, percent: Int) = rows * 100L > total * percent.toLong()
        ownCodes.firstOrNull { (_, reason, percent) -> over(counted[reason] ?: 0, percent) }?.let { return it.first }
        return when {
            over(leftOut, MOST_LEFT_OUT) -> TOO_MANY_LEFT_OUT
            kept == 0 -> EMPTY
            else -> null
        }
    }

    /**
     * Tells whether an unknown label can only be a new fuel, and not another name of a [known] one: each fuel of the
     * last [stored] week has its usual number of rows in the [file]. Without such a week, every known fuel must be there.
     */
    fun fuelsKeepTheirSize(known: Set<FuelProduct>, stored: Map<FuelProduct, Int>, file: Map<FuelProduct, Int>): Boolean {
        val usual = stored.filterValues { it >= MIN_COMPARABLE_ROWS }
        if (usual.isEmpty()) return known.all { (file[it] ?: 0) > 0 }
        return usual.all { (fuel, rows) -> (file[fuel] ?: 0) * 100L >= rows * USUAL_SIZE.toLong() }
    }
}
