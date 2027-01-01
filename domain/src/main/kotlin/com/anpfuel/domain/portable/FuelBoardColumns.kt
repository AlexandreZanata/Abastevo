package com.anpfuel.domain.portable

import com.anpfuel.domain.portable.FuelBoardOcr.Row
import com.anpfuel.domain.portable.FuelBoardOcr.Token
import com.anpfuel.domain.valueobject.FuelProduct
import kotlin.math.abs

/** A single strip of prices with a separate caption per cell. Never infer a missing caption. */
internal object FuelBoardColumns {
    private data class Cell(val box: Token, val amount: Long, val exact: Boolean)

    /** The nearest words on one side of a price. [fuel] is true when they name a fuel, even with an unknown grade. */
    private class Caption(val product: FuelProduct?, val gap: Int, val fuel: Boolean)

    private val looseDigit = Regex("""[0-9][.,][0-9]{2}\s+[0-9](?![0-9.,])""")
    private val priceLike = Regex("""[0-9][,.][0-9]""")
    private val standalone = Regex("""([1-9])[.,]([0-9]{2,3})""")
    private val otherDisplay = Regex("""[0-9]{1,3}[.,]?|[0-9]{1,2} +[0-9]{2,3}""")
    private val bareDisplay = Regex("""[0-9]{3}|[0-9]{1,2} +[0-9]{2,3}""")
    private val whitespace = Regex("""\s+""")

    private fun cell(box: Token, text: String): Cell? {
        val (whole, fraction) = standalone.matchEntire(text)?.destructured ?: return null
        val amount = (whole + fraction.padEnd(3, '0')).toLong()
        return if (FuelBoardOcr.plausible(amount)) Cell(box, amount, fraction.length == 3) else null
    }

    /** A fused string must have a separator in every cell and one consistent precision. */
    private fun cells(box: Token): List<Cell>? {
        val text = box.text.replace("R$", "").replace(whitespace, "").trim('|')
        cell(box, text)?.let { return listOf(it) }
        val digits = text.replace("|", "")
        val count = digits.count { it == ',' || it == '.' }
        if (count !in 2..6 || digits.length % count != 0) return null
        val length = digits.length / count
        val width = box.right - box.left
        if (length !in 4..5 || width < count * box.height) return null
        fun edge(i: Int) = box.left + width * i / count
        return digits.chunked(length).mapIndexed { index, value ->
            cell(box.copy(text = value, left = edge(index), right = edge(index + 1)), value) ?: return null
        }
    }

    /** On a tilted strip the first and the last element stand a little above and below their line. */
    private fun contains(line: Token, part: Token): Boolean {
        val side = maxOf(3, line.height / 12)
        val edge = maxOf(3, line.height / 5)
        return line != part && part.left >= line.left - side && part.right <= line.right + side &&
            part.top >= line.top - edge && part.bottom <= line.bottom + edge
    }

    /** Lines give way to their elements. Two boxes around the same word keep one of them, never none. */
    private fun innermost(tokens: List<Token>): List<Token> {
        val order = tokens.sortedBy { it.text.trim().count(Char::isWhitespace) }
        return tokens.filterNot { line ->
            tokens.any { part -> contains(line, part) && (!contains(part, line) || order.indexOf(part) < order.indexOf(line)) }
        }
    }

    /** A line can miss the small raised digit that its own element shows. The opposite is a truncated element. */
    private fun agree(line: Cell, part: Cell) = line.amount == part.amount ||
        !line.exact && part.exact && line.amount / 10 == part.amount / 10

    private fun product(words: List<Token>): FuelProduct? {
        // Preserve reading order for a two-line name, including "Diesel S" followed by "10".
        if (words.isEmpty() || words.size > 4) return null
        val line = words.minOf { it.top }
        val height = words.minOf { it.height }
        val caption = words.sortedWith(compareBy({ (it.top - line) / height }, { it.left }))
            .joinToString("") { FuelBoardOcr.normalize(it.text).replace(whitespace, "") }
        return when (caption) {
            "GASOLINA", "GASOLINACOMUM", "GASOLINAREGULAR" -> FuelProduct.GASOLINE_REGULAR
            "GASOLINAADITIVADA" -> FuelProduct.GASOLINE_PREMIUM
            "GASOLINAPREMIUM", "GASOLINAPODIUM" -> FuelProduct.GASOLINE_PREMIUM_GRADE
            "ETANOL", "ETANOLCOMUM", "ALCOOL", "ALCOOLCOMUM" -> FuelProduct.ETHANOL
            "DIESELS10", "DIESELS-10" -> FuelProduct.DIESEL_S10
            "DIESELS500", "DIESELS-500", "DIESELCOMUM" -> FuelProduct.DIESEL_S500
            "GNV", "GASNATURAL" -> FuelProduct.CNG
            else -> null
        }
    }

    /**
     * [manual] are amounts of the strip without a certain fuel. Without [rows] the evidence conflicts
     * and every amount is left for manual choice. [below] marks names that stand under the prices.
     */
    data class Strip(val rows: List<Row>, val manual: List<Long> = emptyList(), val below: Boolean = false)

    /** Null leaves the board to the row reader, also when a display of the board is outside this strip. */
    fun read(input: List<Token>): Strip? {
        if (input.size !in 3..128) return null
        val tokens = input.distinctBy { listOf(it.text, it.left, it.top, it.right, it.bottom) }
        val money = tokens.filter { priceLike.containsMatchIn(it.text) }
        if (money.isEmpty() || money.size > 16) return null
        // Whole-line OCR can cut "6,474,50" into "6,474," and "50".
        // Recover only if the full strip decodes and each cell has its own caption.
        val outer = money.singleOrNull { line -> money.all { it == line || contains(line, it) } }
        val leaves = innermost(money)
        val parts = leaves.map { cells(it) }
        val childCells = parts.filterNotNull().flatten().sortedBy { it.box.cx }
        val lineCells = outer?.let(::cells)
        val prices = if (parts.any { it == null } || (lineCells?.size ?: 0) > childCells.size) {
            val entire = lineCells ?: return null
            // A line can preserve "3,29" while elements show "3," and "29".
            // Accept only when the remaining intact elements back the same positions and values.
            if (childCells.any { part -> entire.none { agree(it, part) } }) {
                return Strip(emptyList(), (childCells + entire).map { it.amount }.distinct())
            }
            // The cells of a line are estimated. With wide gaps between the prices only the elements have a place.
            if (childCells.any { part ->
                    entire.none { agree(it, part) && abs(it.box.cx - part.box.cx) <= maxOf(part.box.height, it.box.height) }
                }) return null
            entire
        } else childCells
        if (prices.size !in 2..6) return null
        val pitch = (prices.last().box.cx - prices.first().box.cx) / (prices.size - 1)
        if (pitch <= 0) return null
        val height = prices.maxOf { it.box.height }
        if (prices.any { it.box.height < height * 0.55 || it.box.right - it.box.left > pitch * 1.2 }) return null
        for ((a, b) in prices.zipWithNext()) {
            if (abs(b.box.cx - a.box.cx - pitch) > pitch * 0.24 ||
                abs(b.box.cy - a.box.cy) > height * 0.45 + pitch * 0.18) return null
        }
        // A display without its separator, or a piece of one, also belongs to the board. The row reader decides.
        // Inside a line of prices only a whole display counts, because its pieces can be damaged digits.
        if (tokens.any { t ->
                val text = t.text.trim()
                val inLine = money.any { contains(it, t) }
                (if (inLine) bareDisplay else otherDisplay).matches(text) &&
                    t.height >= height * (if (text.length == 1) 0.75 else 0.55) &&
                    !(inLine && prices.any { (box) -> t.cx in box.left.toDouble()..box.right.toDouble() })
            }) return null
        val doubt = Strip(emptyList(), prices.map { it.amount })
        if (leaves.any { looseDigit.containsMatchIn(it.text) }) return doubt
        val captions = innermost(tokens.filter { it !in money && it.text != "R$" && it.text.any(Char::isLetterOrDigit) }).filter { t ->
            !(outer != null && contains(outer, t) && t.text.none(Char::isLetter)) &&
                FuelBoardOcr.normalize(t.text) !in FuelBoardLabels.paymentWords
        }
        fun readSide(above: Boolean): List<Caption?> {
            fun gap(box: Token, t: Token) = if (above) box.top - t.bottom else t.top - box.bottom
            val columns = prices.map { (box) ->
                captions.filter { t ->
                    abs(t.cx - box.cx) < pitch * 0.46 && t.right - t.left < pitch * 1.12 &&
                        gap(box, t) >= -height * 0.24 && gap(box, t) <= maxOf(height * 2.75, minOf(height * 5.0, pitch * 1.1))
                }.sortedBy { gap(box, it) }
            }
            // On a long line a grade can end up between two columns.
            val stray = captions.filter { t -> columns.none { t in it } && product(listOf(t)) == null && FuelBoardOcr.isFuelLabel(t.text) }
            return columns.mapIndexed { index, nearby ->
                val box = prices[index].box
                // Use one contiguous caption, keeping a distant title out of the product name.
                val words = mutableListOf<Token>()
                for (part in nearby) {
                    val previous = words.lastOrNull()
                    if (previous != null) {
                        val space = if (above) previous.top - part.bottom else part.top - previous.bottom
                        if (space > maxOf(previous.height, part.height) * 1.1) break
                    }
                    words += part
                }
                // A grade or brand beside this name, or further down under a price, leaves the fuel unknown.
                val qualified = !above && nearby.any { it !in words && FuelBoardOcr.isFuelLabel(it.text) } ||
                    stray.any { next -> words.any {
                        abs(it.cy - next.cy) <= it.height * 0.4 && maxOf(next.left - it.right, it.left - next.right) <= it.height
                    } }
                nearby.firstOrNull()?.let { first ->
                    Caption(product(words).takeUnless { qualified }, gap(box, first), words.any { FuelBoardOcr.isFuelLabel(it.text) })
                }
            }
        }

        val above = readSide(true)
        val below = readSide(false)
        val under = below.any { it?.product != null } && (above.none { it?.fuel == true } || nearer(below, above, height))
        if (!under && above.any { it?.product != null } && below.any { it?.product != null } && !nearer(above, below, height)) return doubt
        val assigned = if (under) below else above
        val rows = assigned.mapIndexedNotNull { index, name -> name?.product?.let { Row(it, prices[index].amount) } }
        if (rows.size < 2 || rows.size * 2 <= prices.size || rows.distinctBy { it.product }.size != rows.size) return null
        for ((index, cell) in prices.withIndex()) {
            val box = cell.box
            val rival = captions.any { token ->
                val gap = box.left - token.right
                gap >= -height * 0.2 && gap <= pitch * 0.45 &&
                    abs(token.cy - box.cy) <= height * 0.65 &&
                    FuelBoardOcr.isFuelLabel(token.text) && product(listOf(token)) != assigned[index]?.product
            }
            if (rival) return doubt
        }
        // ML Kit returns whole lines and their elements. A smaller element can lose a digit.
        // Never turn that loss into an extra zero when the same line contains a different price.
        for (line in money) {
            if (line in leaves) continue
            val whole = cells(line) ?: continue
            val covered = prices.filter { contains(line, it.box) || contains(it.box, line) }
            if (covered.isEmpty() || whole.size == covered.size && whole.zip(covered).all { (a, b) -> agree(a, b) }) continue
            // Offer the longer of two readings of one price, and both when they differ.
            val longer = covered.filterNot { part -> whole.any { it.exact && !part.exact && it.amount / 10 == part.amount / 10 } }
            return Strip(emptyList(), (prices - covered.toSet() + longer + whole).map { it.amount }.distinct())
        }
        if (rows.size != prices.size && assigned.indices.any { index ->
                val box = prices[index].box
                assigned[index]?.product == null && captions.none { t ->
                    val gap = if (under) t.top - box.bottom else box.top - t.bottom
                    abs(t.cx - box.cx) < pitch * 0.46 && gap >= -height * 0.24 && gap <= height * 3.0 &&
                        t.text.any(Char::isLetter)
                }
            }) return null
        val manual = prices.filterIndexed { index, _ -> assigned[index]?.product == null }.map { it.amount }
        return Strip(rows, manual, under)
    }

    /** Names on both sides are two rows of the board. A price belongs to the row that is clearly closer to it. */
    private fun nearer(own: List<Caption?>, other: List<Caption?>, height: Int): Boolean = own.indices.all { index ->
        val near = own[index]?.gap?.coerceAtLeast(0) ?: return@all false
        val far = other[index]?.gap ?: return@all true
        far - near >= maxOf(near * 0.5, height * 0.08)
    }
}
