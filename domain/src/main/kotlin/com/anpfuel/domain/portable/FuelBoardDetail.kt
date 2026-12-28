package com.anpfuel.domain.portable

/** Bounded retries for small captions when the first crop still leaves a price unnamed. */
object FuelBoardDetail {
    fun retryCaptions(frame: FuelBoardFraming.Frame?, views: List<FuelBoardOcr.Result>): Boolean {
        if (frame == null || frame.priceHeight >= FuelBoardFraming.TARGET_PRICE_HEIGHT || views.size != 2) return false
        val (first, crop) = views
        if (first.conflictingProducts.isEmpty() || crop.conflictingProducts.isNotEmpty()) return false
        return crop.orphans.any { amount ->
            amount in first.orphans && FuelBoardOcr.plausible(amount) &&
                views.none { view -> view.rows.any { it.amountMilli == amount } }
        }
    }

    /** Stretch middle tones after geometric interpolation, before recognition. */
    fun stretch(row: IntArray) {
        for (x in row.indices) {
            val c = row[x]
            val luma = (3 * (c shr 16 and 255) + 6 * (c shr 8 and 255) + (c and 255)) / 10
            val value = (luma * 3 - 256).coerceIn(0, 255)
            row[x] = -0x1000000 or (value * 0x10101)
        }
    }

    /** Stabilize the sampling grid on the last retry without changing the original photo or frame. */
    fun contrastFrame(frame: FuelBoardFraming.Frame): FuelBoardFraming.Frame =
        frame.copy(angleDegrees = Math.round(frame.angleDegrees * 10.0) / 10.0)

    const val LETTER_WIDTH = 1.55f

    /** Preserve every corner when widening tightly spaced letters. */
    fun wideScale(frame: FuelBoardFraming.Frame): Float =
        minOf((92f / frame.priceHeight).coerceIn(1.2f, 5.5f),
            (1820 / maxOf(frame.uprightWidth * LETTER_WIDTH, frame.uprightHeight)).toFloat())
}
