package com.anpfuel.domain.portable

import com.anpfuel.domain.portable.FuelBoardOcr.Token
import com.anpfuel.domain.portable.FuelBoardOcr.normalize
import kotlin.math.abs

/** Restore a complete caption only from words that share the same price row. */
internal object FuelBoardRows {
    private val amount = Regex("""(?:R\$\s*)?[1-9]\d?[.,]\d{2,3}""")

    fun explicitPrice(token: Token): Boolean = amount.matches(token.text.trim())

    fun wrap(tokens: List<Token>): List<Token> {
        val starts = tokens.filter { it.text.length in 3..8 && normalize(it.text) in startsOfNames }
        if (starts.size !in 1..12) return tokens
        val prices = tokens.filter(::explicitPrice)
        if (prices.size !in 2..48) return tokens
        val used = mutableSetOf<Token>()
        val captions = mutableListOf<Token>()
        val ends = tokens.filter { it.text.length in 2..7 }
        for (head in starts) {
            val name = normalize(head.text)
            val common = name == "DIESEL"
            val gas = name == "GAS"
            val end = ends.singleOrNull {
                val suffix = normalize(it.text)
                when {
                    common -> suffix == "COMUM" && it.left - head.right in 0..head.height &&
                        abs(it.cy - head.cy) < head.height * 0.35
                    gas -> suffix == "NATURAL" && wraps(head, it)
                    else -> (suffix == "10" || suffix == "500") && wraps(head, it)
                }
            } ?: continue
            if (end in used || head in used) continue
            val left = minOf(head.left, end.left)
            val right = maxOf(head.right, end.right)
            val bottom = maxOf(head.bottom, end.bottom)
            val caption = head.copy(left = left, right = right, bottom = bottom,
                text = name + (if (common || gas) " " else "") + end.text)
            val adjacent = prices.filter {
                abs(it.cy - caption.cy) <= maxOf(caption.height, it.height) * 0.55 &&
                    maxOf(it.left - right, left - it.right) in 0..6 * it.height
            }
            if (adjacent.isEmpty()) continue
            if (common) {
                if (tokens.none { line ->
                        normalize(line.text).endsWith(" DIESEL COMUM") && contains(line, head) &&
                            contains(line, end) && adjacent.any { contains(line, it) && line.text.startsWith(it.text + " ") }
                    }) continue
            } else if (tokens.any { it != end && abs(it.cy - end.cy) < end.height * 0.55 &&
                    it.left <= right + end.height && it.right >= left - end.height && it !in adjacent
                }) continue
            used += head
            used += end
            if (!common) used += tokens.filter { contains(head, it) && normalize(it.text) in childWords }
            captions += caption
        }
        return if (captions.isEmpty()) tokens else tokens.filterNot { it in used } + captions
    }

    /** A total on its own row can appear directly below a fuel instead of after its heading. */
    fun purchaseTotals(
        headings: List<Token>,
        tokens: List<Token>,
        fuels: List<Token>,
        amounts: List<Token>,
    ): Set<Token> {
        val totals = headings.filter { normalize(it.text) == "TOTAL DA" }
        if (totals.size !in 1..8 || amounts.size !in 1..48) return emptySet()
        val purchases = tokens.filter { normalize(it.text.trim('|')) == "COMPRA" }
        if (purchases.size !in 1..8) return emptySet()
        val slope = FuelBoardOcr.boardSlope(tokens)
        val excluded = mutableSetOf<Token>()
        val anchors = fuels + amounts
        for (heading in totals) {
            val end = purchases.singleOrNull {
                it.top - heading.bottom in -heading.height / 2..heading.height &&
                    it.left < heading.right && it.right > heading.left
            } ?: continue
            val left = minOf(heading.left, end.left)
            val right = maxOf(heading.right, end.right)
            val cx = (left + right) * 0.5
            val cy = (heading.top + end.bottom) * 0.5
            for (value in amounts) {
                val h = maxOf(value.height, heading.height)
                fun aligned(t: Token) = abs(t.cy - cy - slope * (t.cx - cx)) <= h * 0.55
                if (maxOf(left - value.right, value.left - right) !in 0..6 * h || !aligned(value)) continue
                if (anchors.any { other ->
                        other.left >= minOf(right, value.right) && other.right <= maxOf(left, value.left) &&
                            aligned(other)
                    }) continue
                // A separate offer in the previous column has its own name before the digits.
                if (value.right <= left && fuels.any { fuel ->
                        fuel.right <= value.left && aligned(fuel) &&
                            amounts.none { it.left >= fuel.right && it.right <= value.left && aligned(it) }
                    }) continue
                excluded += value
                // The recognizer may also return the bottom word and price as a line.
                val echo = if (value.cx < cx) "${value.text} ${end.text}" else "${end.text} ${value.text}"
                excluded += amounts.filter {
                    it.text == echo && value.cx.toInt() in it.left..it.right && end.cx.toInt() in it.left..it.right &&
                        value.cy.toInt() in it.top..it.bottom && end.cy.toInt() in it.top..it.bottom
                }
            }
        }
        return excluded
    }

    private val startsOfNames = setOf("GAS", "DIESEL", "DIESEL S")
    private val childWords = setOf("DIESEL", "S")

    private fun contains(parent: Token, child: Token) =
        child.left >= parent.left - 2 && child.right <= parent.right + 2 &&
            child.top >= parent.top - 2 && child.bottom <= parent.bottom + 2

    private fun wraps(head: Token, end: Token): Boolean =
        end.top - head.bottom in 0..head.height && end.height in head.height / 2..head.height * 2 &&
            minOf(abs(head.left - end.left), abs(head.right - end.right)) <= head.height / 2
}
