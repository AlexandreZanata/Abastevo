package com.anpfuel.domain.portable

import com.anpfuel.domain.portable.FuelBoardOcr.Result
import com.anpfuel.domain.portable.FuelBoardOcr.Row
import com.anpfuel.domain.portable.FuelBoardOcr.Token
import com.anpfuel.domain.valueobject.FuelProduct
import kotlin.math.abs
import kotlin.math.roundToInt

/** Check a truncated price against the lamps of the same row, without another recognizer call. */
object FuelBoardAmber {
    private val names = mapOf(
        "ETANOL" to FuelProduct.ETHANOL,
        "ALCOOL" to FuelProduct.ETHANOL,
        "GASOLINA COMUM" to FuelProduct.GASOLINE_REGULAR,
        "GASOLINA ADITIVADA" to FuelProduct.GASOLINE_PREMIUM,
        "GASOLINA PODIUM" to FuelProduct.GASOLINE_PREMIUM_GRADE,
        "DIESEL S10" to FuelProduct.DIESEL_S10,
        "DIESEL S500" to FuelProduct.DIESEL_S500,
        "GNV" to FuelProduct.CNG,
    )
    private val exclude = Regex(
        """\b(?:TOTAL|VOLUME|LITROS?|IMPOSTOS?|TRIBUTOS?|ICMS|PONTOS|ANTERIORES?|ANTERIOR|MEDICAO|VIGENCIA|ENCERRAD[AO]S?|DESCONTO|ECONOMIA)\b|%"""
    )
    private val cents = Regex("""[1-9][.,]?[0-9]{2}""")
    private val masks = intArrayOf(63, 6, 91, 79, 102, 109, 125, 7, 127, 111)
    private val ambiguous = masks.map { observed ->
        masks.any { other -> observed and other == observed && (other xor observed).countOneBits() == 1 }
    }
    private data class Heading(val box: Token, val product: FuelProduct)
    private data class Display(val amount: Long, val left: Int, val right: Int, val height: Int)

    private fun Result.disputes(row: Row): Boolean {
        val prefix = row.amountMilli / 10
        fun sameCents(value: Long) = value / 10 == prefix
        return row.product in conflictingProducts || row.product in competingAmounts ||
            explicitThousandths.any(::sameCents) || unreadBrands.any(::sameCents) ||
            orphans.any { it != row.amountMilli && sameCents(it) } ||
            competingAmounts.values.any { amounts -> amounts.any(::sameCents) } ||
            rows.any { it != row && (it.product == row.product || sameCents(it.amountMilli)) }
    }

    fun verify(
        width: Int,
        height: Int,
        tokens: List<Token>,
        views: List<Result>,
        pixels: (x: Int, y: Int, w: Int, h: Int) -> IntArray,
    ): List<Result> {
        if (width !in 160..2048 || height !in 160..2048 || tokens.size !in 4..160 ||
            views.size !in 1..FuelBoardOcr.MAX_VIEWS || views.any {
                it.nonOfferDocument || it.withdrawnOffers || it.previousAmounts.isNotEmpty() || it.namesBelow
            }
        ) return views
        val candidates = views.first().rows.filter { row ->
            val amount = row.amountMilli
            amount % 10L == 0L && amount < 10_000L && FuelBoardOcr.plausible(amount) && views.none { it.disputes(row) }
        }
        if (candidates.isEmpty()) return views
        val headings = mutableListOf<Heading>()
        for (token in tokens) {
            if (token.text.length > 256 || token.left !in 0 until token.right || token.top !in 0 until token.bottom ||
                token.right > width || token.bottom > height || !token.angle.isFinite()
            ) return views
            val word = FuelBoardOcr.normalize(token.text.trim())
            if (exclude.containsMatchIn(word)) return views
            val product = names[word] ?: continue
            if (token.left < width / 3 && token.height >= 12 && abs(token.angle) <= 12f) headings += Heading(token, product)
        }
        if (headings.size !in 3..6 || headings.distinctBy { it.product }.size != headings.size) return views
        headings.sortBy { it.box.cy }
        val pitch = (headings.last().box.cy - headings.first().box.cy) / (headings.size - 1)
        if (pitch !in 80.0..620.0 || headings.zipWithNext().any { (a, b) ->
                b.box.cy - a.box.cy !in pitch * .72..pitch * 1.28 || abs(b.box.left - a.box.left) > pitch * .35
            }
        ) return views
        val start = maxOf(width / 3, headings.maxOf { it.box.right })
        val w = width - start
        if (w < 110 || w * height > 1_500_000) return views
        val matches = candidates.mapNotNull { row ->
            val name = headings.singleOrNull { it.product == row.product } ?: return@mapNotNull null
            val value = tokens.singleOrNull {
                it.left >= start && it.text.any(Char::isDigit) && abs(it.cy - name.box.cy) < pitch * .42
            } ?: return@mapNotNull null
            val text = value.text.trim()
            if (!cents.matches(text) || text.filter(Char::isDigit).toLong() * 10 != row.amountMilli) return@mapNotNull null
            name to (row to value)
        }.toMap()
        if (matches.isEmpty()) return views

        val found = headings.mapNotNull { name ->
            val top = maxOf(0, (name.box.cy - pitch * .45).roundToInt())
            val h = minOf(height, (name.box.cy + pitch * .45).roundToInt()) - top
            if (h < 44) return@mapNotNull null
            val data = pixels(start, top, w, h)
            if (data.size != w * h) return views
            // Most named boards are printed. Reject them before allocating either mask.
            if (!hasAmber(data)) return@mapNotNull null
            val day = Patch(w, h, data, true).read()
            val shade = Patch(w, h, data, false).read()
            if (day != null && shade != null && day.amount != shade.amount) return views
            val lamp = day ?: shade ?: return@mapNotNull null
            name to lamp
        }.toMap()
        if (found.size < 2) return views
        val ref = found.values.first()
        if (found.values.any {
                abs(it.left - ref.left) > pitch * .35 || abs(it.right - ref.right) > pitch * .35 ||
                    it.height.toDouble() !in ref.height * .70..ref.height * 1.30
            }) return views
        val corrected = mutableMapOf<Row, Long>()
        for ((name, match) in matches) {
            val (row, value) = match
            val display = found[name] ?: continue
            val full = display.amount
            if (full !in row.amountMilli + 1..row.amountMilli + 9 || !FuelBoardOcr.plausible(full) ||
                value.cx - start !in display.left.toDouble()..display.right.toDouble() ||
                abs(value.left - start - display.left) > display.height * .42
            ) continue
            corrected[row] = full
        }
        if (corrected.isEmpty()) return views
        // A repeated OCR prefix is still a single pixel observation. A possible failed bar
        // sends the complete visible value to manual review, without supplying a product.
        val manual = corrected.values.filter { ambiguous[(it % 10).toInt()] }
        val shortened = corrected.keys.map { it.amountMilli }.toSet()
        if (manual.isNotEmpty() && (views.flatMap { it.orphans }.toSet() - shortened + manual).size > FuelBoardOcr.MAX_ORPHANS) {
            return views
        }
        return views.mapIndexed { index, view ->
            view.copy(
                rows = view.rows.mapNotNull { row ->
                    val amount = corrected[row] ?: return@mapNotNull row
                    if (index == 0 && amount !in manual) row.copy(amountMilli = amount) else null
                },
                orphans = view.orphans.filterNot { it in shortened } +
                    if (index == 0) manual else emptyList(),
                unresolved = view.unresolved || manual.isNotEmpty(),
                explicitCommonPrice = view.explicitCommonPrice?.takeUnless { it in shortened },
            )
        }
    }

    private fun amber(color: Int, bright: Boolean): Boolean {
        val red = color ushr 16 and 255
        val blue = color and 255
        val green = color ushr 8 and 255
        return if (bright) red > 232 && green >= 122 && blue < 155 && red - blue > 99
        else red > 184 && green >= 101 && blue < 145 && red - blue > 105
    }

    private fun hasAmber(data: IntArray): Boolean {
        var lit = 0
        for (i in data.indices step 17) {
            if ((amber(data[i], false) || amber(data[i], true)) && ++lit >= 12) return true
        }
        return false
    }

    /** Read contiguous bands of amber light. A nearby isolated hot pixel is insufficient. */
    private class Patch(val width: Int, val height: Int, pixels: IntArray, val bright: Boolean) {
        private val lit = BooleanArray(pixels.size)

        init {
            val mask = BooleanArray(pixels.size) { amber(pixels[it], bright) }
            for (i in width + 1 until pixels.size - width - 1) {
                if (!mask[i] || i % width == 0 || i % width == width - 1) continue
                var count = 0
                for (y in -1..1) for (x in -1..1) if (mask[i + y * width + x]) count++
                lit[i] = count >= 3
            }
        }

        fun read(): Display? {
            val counts = IntArray(height)
            for (i in lit.indices) if (lit[i]) counts[i / width]++
            val row = bands(counts, 4, 10)?.singleOrNull { it.last - it.first >= 32 } ?: return null
            if (row.first <= 1 || row.last >= height - 2) return null
            return display(row)
        }

        private fun bands(counts: IntArray, min: Int, space: Int): List<IntRange>? {
            val result = mutableListOf<IntRange>()
            var start = -1
            var last = -1
            for (i in counts.indices) {
                if (counts[i] < min) continue
                if (start < 0 || i - last > space) {
                    if (start >= 0 && last > start) result.add(start..last)
                    if (result.size > 12) return null
                    start = i
                }
                last = i
            }
            if (start >= 0 && last > start) result.add(start..last)
            return result
        }

        private fun display(row: IntRange): Display? {
            val counts = IntArray(width)
            for (y in row) for (x in counts.indices) if (lit[y * width + x]) counts[x]++
            val gap = if (bright) .055 else .036
            val cols = bands(counts, 2, maxOf(3, ((row.last - row.first) * gap).toInt())) ?: return null
            if (cols.size != 5 || cols.first().first <= 1 || cols.last().last >= width - 2) return null
            val glyphs = cols.map { xs ->
                val ys = row.filter { y -> xs.count { x -> lit[y * width + x] } >= 2 }
                if (ys.size < 3) return null
                Token("", xs.first, ys.first(), xs.last + 1, ys.last() + 1)
            }
            val main = listOf(glyphs[0], glyphs[2], glyphs[3])
            val h = main.map { it.height }.sorted()[1]
            val end = glyphs.last()
            val comma = glyphs[1]
            if (main.any { it.height.toDouble() !in h * .74..h * 1.26 || abs(it.cy - main[1].cy) > h * .22 } ||
                comma.height.toDouble() !in h * .05..h * .36 || (comma.right - comma.left).toDouble() !in h * .035..h * .24 ||
                abs(comma.cy - main[0].bottom) > h * .21 || end.height.toDouble() !in h * .45..h * .82 ||
                end.cy > main[2].cy - h * .12 || end.bottom < main[2].top ||
                glyphs.zipWithNext().any { (a, b) -> b.left - a.right > h * .68 }
            ) return null
            val digits = (main + end).map { digit(it, h) ?: return null }
            val amount = digits.fold(0L) { value, digit -> value * 10 + digit }
            return Display(amount, main[0].left, end.right, h)
        }

        private fun digit(box: Token, main: Int): Int? {
            val w = box.right - box.left
            val h = box.height
            if (w in (main * .055).roundToInt()..(main * .24).roundToInt() && h > main * .46 && w < h * .26) {
                val solid = (0 until 6).all { part ->
                    val band = box.top + part * h / 6 until box.top + (part + 1) * h / 6
                    band.sumOf { y -> (box.left until box.right).count { x -> lit[y * width + x] } } > band.count() * w * .15
                }
                return if (solid) 1 else null
            }
            if (w / h.toDouble() !in 0.28..0.87) return null
            fun density(cx: Double, cy: Double, dx: Double, dy: Double): Double {
                val xs = ((cx - dx) * w).roundToInt() until ((cx + dx) * w).roundToInt()
                val ys = ((cy - dy) * h).roundToInt() until ((cy + dy) * h).roundToInt()
                if (xs.isEmpty() || ys.isEmpty()) return .1
                var count = 0
                for (y in ys) for (x in xs) if (lit[(box.top + y) * width + box.left + x]) count++
                return count.toDouble() / (xs.count() * ys.count())
            }
            fun bar(y: Double) = density(.5, y, .22, .08)
            fun side(x: Double, y: Double) = density(x, y, .115, .10)
            val parts = doubleArrayOf(bar(.08), side(.885, .26), side(.885, .74), bar(.92), side(.115, .74),
                side(.115, .26), bar(.50))
            if (density(.5, .28, .1, .05) > .05 || density(.5, .72, .1, .05) > .05) return null
            var code = 0
            for ((bit, value) in parts.withIndex()) {
                if (value >= .18) code = code or (1 shl bit) else if (value > .045) return null
            }
            return masks.indexOf(code).takeIf { it >= 0 }
        }
    }
}
