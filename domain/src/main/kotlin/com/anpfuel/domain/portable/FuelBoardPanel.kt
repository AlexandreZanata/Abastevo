package com.anpfuel.domain.portable

import com.anpfuel.domain.portable.FuelBoardOcr.Token

/** A validated stack is a single reading, with distinct sources for the captions and digits. */
object FuelBoardPanel {
    class Reading(val tokens: List<Token>, val result: FuelBoardOcr.Result) {
        /** Two clear prices in a larger stack may guide image retries but are never a complete reading. */
        val needsConfirmation get() = result.rows.size < 3

        /** Every pair, including the exact grade, must have appeared together in the next crop. */
        fun confirmedBy(crop: FuelBoardOcr.Result): Boolean =
            needsConfirmation && !crop.bareDieselOnly && crop.conflictingProducts.isEmpty() &&
                crop.orphans.none(FuelBoardOcr::plausible) && crop.rows.containsAll(result.rows)

        /** A disagreement outside the two verified displays must survive replacing the raw view. */
        fun corroborated(raw: FuelBoardOcr.Result, crop: FuelBoardOcr.Result): FuelBoardOcr.Result {
            require(confirmedBy(crop) && raw.conflictingProducts.isEmpty())
            val disputed = raw.rows.filter { row ->
                result.rows.none { it.product == row.product } && row !in crop.rows
            }.map { it.product }.toSet()
            return result.copy(conditional = raw.conditional || result.conditional, unresolved = true,
                conflictingProducts = disputed)
        }
    }

    fun read(
        width: Int,
        height: Int,
        tokens: List<Token>,
        pixels: (x: Int, y: Int, w: Int, h: Int) -> IntArray,
    ): Reading? {
        val panel = FuelBoardSegments.analyze(width, height, tokens, pixels)
        return resolve(tokens, panel.prices, panel.uncertain)
            ?: FuelBoardDisplay.read(width, height, tokens, pixels)
    }

    /** A dot-matrix retry can only fill gaps with actual, individually decoded prices. */
    fun readDots(raw: List<Token>, prices: List<Token>): Reading? {
        if (prices.size !in 2..6 || raw.size + prices.size > 512) return null
        val tokens = raw + prices
        val result = FuelBoardOcr.associate(tokens)
        if (result.bareDieselOnly || result.conflictingProducts.isNotEmpty() || result.nonOfferDocument) return null
        val amounts = prices.mapNotNull { PortablePriceOcr.parseCandidates(it.text).singleOrNull()?.priceMilli }
        if (amounts.size != prices.size || result.rows.size < 2 || result.rows.any { it.amountMilli !in amounts }) return null
        return Reading(tokens, result)
    }

    private val numeric = Regex("""[0-9., ]+""")
    private const val RAISED_DIGITS = "⁰¹²³⁴⁵⁶⁷⁸⁹"

    internal fun resolve(raw: List<Token>, prices: List<Token>, uncertain: List<Token>): Reading? {
        if (prices.size < 2 || prices.size + uncertain.size < 3 || raw.size + prices.size > 512) return null
        val regions = (prices + uncertain).sortedBy { it.top }
        if (regions.zipWithNext().any { (a, b) -> a.bottom > b.top }) return null
        // A generic OCR token covering those same segments is not a second independent price.
        // Never erase a separate offer, third decimal, sold-out display or payment wording.
        val remaining = raw.filterNot { token ->
            val text = token.text.trim()
            if (text.none { it.isDigit() || it in RAISED_DIGITS }) return@filterNot false
            val region = regions.firstOrNull {
                token.cx in it.left.toDouble()..it.right.toDouble() &&
                    token.cy in it.top.toDouble()..it.bottom.toDouble()
            }
            if (region == null) {
                // A detached, raised thousandth just beyond the final lamp also vetoes this path.
                if (text.length == 1 && regions.any {
                        token.left - it.right in -2..it.height / 3 &&
                            token.bottom >= it.top && token.cy <= it.cy && token.height < it.height
                    }) return null
                return@filterNot false
            }
            // A superscript can be smaller than an ordinary numeric fragment.
            if (text.length == 1 && token.cy < region.cy && token.height < region.height * 0.75) return null
            if (token.height < region.height * 0.35) return@filterNot false
            if (text.any { it in RAISED_DIGITS || it == '%' } || text.none { it in '1'..'9' } ||
                text.count(Char::isDigit) > 3 || text.count { it == ',' || it == '.' } > 1
            ) return null
            if (!numeric.matches(text)) return@filterNot false
            if (text.replace('.', ',') == region.text) return@filterNot true
            val margin = region.height / 2
            if (token.left < region.left - margin || token.right > region.right + margin) return null
            true
        }
        val tokens = remaining + prices
        val result = FuelBoardOcr.associate(tokens)
        if (result.bareDieselOnly || result.conflictingProducts.isNotEmpty()) return null
        // Out-of-range background text may coexist with a retry hint, never with a complete reading.
        if (result.orphans.any { prices.size >= 3 || FuelBoardOcr.plausible(it) }) return null
        val amounts = prices.map { price ->
            PortablePriceOcr.parseCandidates(price.text).singleOrNull()?.priceMilli ?: return null
        }
        if (result.rows.map { it.amountMilli }.sorted() != amounts.sorted()) return null
        return Reading(tokens, if (uncertain.isEmpty()) result else result.copy(unresolved = true))
    }
}
