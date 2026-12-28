package com.anpfuel.domain.portable

import com.anpfuel.domain.valueobject.FuelProduct

/** Bounded retries for small captions when the first crop still leaves a price unnamed. */
object FuelBoardDetail {
    private val uncertainSeparator = Regex("[2-9][lI|][0-9]{2}")

    /** A stroke is a retry signal, never part of the amount grammar. */
    fun retryUnclear(views: List<FuelBoardOcr.Result>, tokens: List<List<FuelBoardOcr.Token>>): Boolean {
        if (views.size != 2 || tokens.size != 2 || views.any { it.conflictingProducts.isNotEmpty() }) return false
        val (first, crop) = views
        if (first.rows.intersect(crop.rows.toSet()).size < 2) return false
        val unassigned = first.orphans.filter(FuelBoardOcr::plausible).toSet() -
            first.rows.map { it.amountMilli }.toSet()
        val recovered = crop.rows.count { it.amountMilli in unassigned }
        if (recovered in 1 until unassigned.size) return true

        fun obscuredDigits(words: List<FuelBoardOcr.Token>) = words.mapNotNull { token ->
            token.text.trim().takeIf(uncertainSeparator::matches)?.filter(Char::isDigit)
        }.toSet()
        val strokes = obscuredDigits(tokens.first())
        return strokes.isNotEmpty() && obscuredDigits(tokens.last()).any { it in strokes }
    }

    /** Two consistent partial rows can still omit a clearly printed common diesel caption. */
    fun missingCommon(views: List<FuelBoardOcr.Result>, tokens: List<List<FuelBoardOcr.Token>>): Boolean =
        views.size == 2 && tokens.size == 2 && views.all { view ->
            view.rows.any { it.product == FuelProduct.DIESEL_S10 } &&
                view.rows.none { it.product == FuelProduct.DIESEL_S500 }
        } && tokens.all { words ->
            words.any { word ->
                val caption = word.text.trim()
                caption.equals("DIESEL COMUM", ignoreCase = true) || caption.equals("DIESEL S500", ignoreCase = true)
            }
        }

    /** Loss of an S10 suffix in the crop can obscure a second, explicitly named diesel row. */
    fun retryGrades(views: List<FuelBoardOcr.Result>): Boolean {
        if (views.size != 2 || views.any { it.conditional }) return false
        val (first, crop) = views
        val common = crop.explicitCommonPrice ?: return false
        val specific = first.rows.singleOrNull { it.product == FuelProduct.DIESEL_S10 } ?: return false
        return first.conflictingProducts.isEmpty() && common != specific.amountMilli &&
            crop.competingAmounts[FuelProduct.DIESEL_S500] == setOf(common, specific.amountMilli)
    }

    /** Two views see a common grade and a second, generic diesel offer at the same two prices. */
    fun retryColoredText(views: List<FuelBoardOcr.Result>): Boolean {
        if (views.size != 2 || views.any { it.conditional }) return false
        val (first, crop) = views
        val common = first.explicitCommonPrice ?: return false
        val offers = first.competingAmounts[FuelProduct.DIESEL_S500] ?: return false
        return crop.explicitCommonPrice == common && offers.size == 2 && common in offers &&
            offers.all(FuelBoardOcr::plausible) && crop.competingAmounts[FuelProduct.DIESEL_S500] == offers
    }

    /** Desaturate after interpolation while preserving contrast against white lettering. */
    fun minimumChannel(row: IntArray) {
        for (x in row.indices) {
            val pixel = row[x]
            val value = minOf(pixel shr 16 and 255, pixel shr 8 and 255, pixel and 255)
            row[x] = -0x1000000 or (value * 0x10101)
        }
    }

    /** Cap both axes after rotation and widening, even for very small or steep boards. */
    enum class Retry(private val targetHeight: Float, val stretchX: Float = 1f, val invert: Boolean = false) {
        WIDE_COLOR(98f, LETTER_WIDTH),
        WIDE_GRAY(95f, 1.38f),
        MIDTONES(76f),
        INVERTED_GRAY(106f, invert = true),
        INVERTED_PANEL(115f, invert = true),
        MIN_CHANNEL(136f),
        WIDE_MIN_CHANNEL(170f, 1.16f);

        fun scale(frame: FuelBoardFraming.Frame, maxSide: Int): Float =
            minOf((targetHeight / frame.priceHeight).coerceIn(0.38f, 9f),
                (maxSide / maxOf(frame.uprightWidth * stretchX, frame.uprightHeight)).toFloat())
    }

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
    fun stretch(row: IntArray, invert: Boolean = false) {
        for (x in row.indices) {
            val c = row[x]
            val luma = (3 * (c shr 16 and 255) + 6 * (c shr 8 and 255) + (c and 255)) / 10
            val value = if (invert) 255 - luma else (luma * 3 - 256).coerceIn(0, 255)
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
