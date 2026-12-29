package com.anpfuel.domain.portable

import com.anpfuel.domain.portable.FuelBoardOcr.Row
import com.anpfuel.domain.portable.FuelBoardOcr.Token
import com.anpfuel.domain.valueobject.FuelProduct
import kotlin.math.abs

/** A single strip of prices with a separate caption per cell. Never infer a missing caption. */
internal object FuelBoardColumns {
    private data class Cell(val box: Token, val amount: Long)

    private val looseDigit = Regex("""[0-9][.,][0-9]{2}\s+[0-9](?![0-9.,])""")
    private val priceLike = Regex("""[0-9][,.][0-9]""")
    private val standalone = Regex("""([1-9])[.,]([0-9]{2,3})""")
    private val whitespace = Regex("""\s+""")

    private fun amount(text: String): Long? {
        val (whole, fraction) = standalone.matchEntire(text)?.destructured ?: return null
        return (whole + fraction.padEnd(3, '0')).toLong().takeIf(FuelBoardOcr::plausible)
    }

    /** A fused string must have a separator in every cell and one consistent precision. */
    private fun cells(box: Token): List<Cell>? {
        val text = box.text.replace("R$", "").replace(whitespace, "").trim('|')
        amount(text)?.let { return listOf(Cell(box, it)) }
        val digits = text.replace("|", "")
        val count = digits.count { it == ',' || it == '.' }
        if (count !in 2..6 || digits.length % count != 0) return null
        val length = digits.length / count
        val width = box.right - box.left
        if (length !in 4..5 || width < count * box.height) return null
        fun edge(i: Int) = box.left + width * i / count
        return digits.chunked(length).mapIndexed { index, value ->
            Cell(box.copy(text = value, left = edge(index), right = edge(index + 1)), amount(value) ?: return null)
        }
    }

    private fun contains(line: Token, part: Token) =
        line != part && part.left >= line.left - 3 && part.right <= line.right + 3 &&
            part.top >= line.top - 3 && part.bottom <= line.bottom + 3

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

    data class Strip(val rows: List<Row>, val manual: List<Long> = emptyList())

    /** Null leaves other layouts to the row parser. An empty strip signals conflicting evidence. */
    fun read(tokens: List<Token>): Strip? {
        if (tokens.size !in 3..128) return null
        val money = tokens.filter { priceLike.containsMatchIn(it.text) }
        if (money.isEmpty() || money.size > 16) return null
        // Whole-line OCR can cut "6,474,50" into "6,474," and "50".
        // Recover only if the full strip decodes and each cell has its own caption.
        val outer = money.singleOrNull { line -> money.all { it == line || contains(line, it) } }
        val leaves = money.filterNot { line -> money.any { contains(line, it) } }
        val parts = leaves.map { cells(it) }
        val childCells = parts.filterNotNull().flatten().sortedBy { it.box.cx }
        val lineCells = outer?.let(::cells)
        val prices = if (parts.any { it == null } || (lineCells?.size ?: 0) > childCells.size) {
            val entire = lineCells ?: return null
            // A line can preserve "3,29" while elements show "3," and "29".
            // Accept only when the remaining intact elements back the same positions and values.
            if (childCells.any { part ->
                    entire.none { it.amount == part.amount && abs(it.box.cx - part.box.cx) <= maxOf(part.box.height, it.box.height) }
                }) return Strip(emptyList())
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
        if (money.any { looseDigit.containsMatchIn(it.text) }) return Strip(emptyList())
        val captions = tokens.filter { t ->
            t !in money && t.text != "R$" &&
                !(outer != null && contains(outer, t) && t.text.none(Char::isLetter)) && t.text.any(Char::isLetterOrDigit) &&
                FuelBoardOcr.normalize(t.text) !in FuelBoardLabels.paymentWords &&
                tokens.none { contains(t, it) && it.text.any(Char::isLetterOrDigit) }
        }
        fun readSide(above: Boolean): List<Row?> =
            prices.map { (box, value) ->
                val nearby = captions.filter { t ->
                    val gap = if (above) box.top - t.bottom else t.top - box.bottom
                    abs(t.cx - box.cx) < pitch * 0.46 && t.right - t.left < pitch * 1.12 &&
                        gap >= -height * 0.24 && gap <= maxOf(height * 2.75, minOf(height * 5.0, pitch * 1.1))
                }.sortedBy { if (above) -it.bottom else it.top }
                // Use one contiguous caption, keeping a distant title out of the product name.
                val words = mutableListOf<Token>()
                for (part in nearby) {
                    val previous = words.lastOrNull()
                    if (previous != null) {
                        val gap = if (above) previous.top - part.bottom else part.top - previous.bottom
                        if (gap > maxOf(previous.height, part.height) * 1.1) break
                    }
                    words += part
                }
                product(words)?.let { Row(it, value) }
            }

        val above = readSide(true)
        val below = readSide(false)
        if (above.any { it != null } && below.any { it != null }) return Strip(emptyList())
        val assigned = if (above.any { it != null }) above else below
        val rows = assigned.filterNotNull()
        if (rows.size < 2 || rows.size * 2 <= prices.size || rows.distinctBy { it.product }.size != rows.size) return null
        for ((index, cell) in prices.withIndex()) {
            val box = cell.box
            val rival = captions.any { token ->
                val gap = box.left - token.right
                gap >= -height * 0.2 && gap <= pitch * 0.45 &&
                    abs(token.cy - box.cy) <= height * 0.65 &&
                    FuelBoardOcr.isFuelLabel(token.text) && product(listOf(token)) != assigned[index]?.product
            }
            if (rival) return Strip(emptyList())
        }
        // ML Kit returns whole lines and their elements. A smaller element can lose a digit.
        // Never turn that loss into an extra zero when the same line contains a different price.
        for (line in money) {
            if (line in leaves) continue
            val amounts = cells(line)?.map { it.amount } ?: continue
            val covered = prices.filter { contains(line, it.box) }.map { it.amount }
            if (covered.isNotEmpty() && amounts != covered) return Strip(emptyList())
        }
        if (rows.size != prices.size && assigned.indices.any { index ->
                val box = prices[index].box
                assigned[index] == null && captions.none { t ->
                    val gap = if (assigned === above) box.top - t.bottom else t.top - box.bottom
                    abs(t.cx - box.cx) < pitch * 0.46 && gap >= -height * 0.24 && gap <= height * 3.0 &&
                        t.text.any(Char::isLetter)
                }
            }) return null
        val manual = prices.filterIndexed { index, _ -> assigned[index] == null }.map { it.amount }
        return Strip(rows, manual)
    }
}
