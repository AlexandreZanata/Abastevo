package com.anpfuel.app.capture

import com.anpfuel.domain.valueobject.FuelProduct
import kotlin.math.abs

private val WHOLE_CENTS = Regex("""\d+,\d{2}0""")

/** Boards show cents; the third decimal only matters when it is not zero ("6,650" reads "6,65"). */
internal fun shownPrice(raw: String): String = if (WHOLE_CENTS.matches(raw)) raw.dropLast(1) else raw

/** The order most boards use: gasolines, ethanol, diesels, then gas. */
internal val REVIEW_ORDER = listOf(
    FuelProduct.GASOLINE_REGULAR, FuelProduct.GASOLINE_PREMIUM, FuelProduct.GASOLINE_PREMIUM_GRADE, FuelProduct.ETHANOL,
    FuelProduct.DIESEL_S10, FuelProduct.DIESEL_S500, FuelProduct.CNG, FuelProduct.LPG_P13,
)

internal fun reviewFuels(amounts: Map<FuelProduct, String>, removed: Set<FuelProduct>): List<FuelProduct> =
    REVIEW_ORDER.filter { it in amounts && it !in removed }

/**
 * Usual pump price of each fuel relative to regular gasoline, in the order they are most often on a
 * board. It only orders the shortcuts below a reading without a name; the contributor always chooses.
 */
private val USUAL_PRICE = linkedMapOf(
    FuelProduct.GASOLINE_REGULAR to 1.00,
    FuelProduct.ETHANOL to 0.70,
    FuelProduct.GASOLINE_PREMIUM to 1.04,
    FuelProduct.DIESEL_S10 to 0.98,
    FuelProduct.DIESEL_S500 to 0.95,
    FuelProduct.GASOLINE_PREMIUM_GRADE to 1.30,
    FuelProduct.CNG to 0.72,
)

/** One-tap candidates for a price read without a fuel name; every other option stays under "Other". */
internal fun likelyFuels(amount: String, known: Map<FuelProduct, String>, options: List<FuelProduct>): List<FuelProduct> {
    val candidates = USUAL_PRICE.keys.filter { it in options }
    val price = amount.toPrice()
    val gasoline = known.mapNotNull { (fuel, value) ->
        val ratio = USUAL_PRICE[fuel] ?: return@mapNotNull null
        value.toPrice()?.let { it / ratio }
    }.sorted().let { it.getOrNull(it.size / 2) }
    if (price == null || gasoline == null) return candidates.take(3)
    return candidates.sortedBy { abs(price - gasoline * USUAL_PRICE.getValue(it)) }.take(2)
}

private fun String.toPrice(): Double? = replace(',', '.').toDoubleOrNull()?.takeIf { it > 0.0 }
