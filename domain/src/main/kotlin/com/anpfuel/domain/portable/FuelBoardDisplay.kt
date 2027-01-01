package com.anpfuel.domain.portable

import com.anpfuel.domain.portable.FuelBoardOcr.Token
import kotlin.math.abs
import kotlin.math.roundToInt
import kotlin.math.tan

/** Read a row or column of illuminated seven-segment prices without a second text pass. */
internal object FuelBoardDisplay {
    private val offer = Regex("""\b(?:PRECOS?|ABASTECIMENTO|COMBUSTIVEIS)\b|R\$\s*(?:/|POR)\s*L\b""")
    private val name = Regex("""^(?:GASOLINA|ETANOL|ALCOOL|DIESEL|GNV|GAS NATURAL)(?=\b|S[ -]?\d)""")
    private val exclusion = Regex("""\b(?:TOTAL|VOLUME|LITROS|IMPOSTOS?|TRIBUTOS?|ICMS|PONTOS|ANTERIORES?|ANTERIOR|MEDICAO|VIGENCIA)\b|%""")
    private val number = Regex("""[\d., ]+""")
    private val confused = Regex("""[0-9BSIH][.,] *[0-9BSIH]{2,3}""")
    private val shears = doubleArrayOf(0.0, -.06, .06)
    private val pitches = doubleArrayOf(.79, .76, .82)
    private val scanLines = doubleArrayOf(-.85, -.65, -.35, -.15)
    private val masks = intArrayOf(63, 6, 91, 79, 102, 109, 125, 7, 127, 111)

    fun read(
        width: Int,
        height: Int,
        tokens: List<Token>,
        pixels: (Int, Int, Int, Int) -> IntArray,
    ): FuelBoardPanel.Reading? {
        if (width !in 1..2048 || height !in 1..2048 || tokens.size !in 4..160) return null
        if (tokens.any { it.text.length > 256 || it.left !in 0 until it.right || it.top !in 0 until it.bottom ||
                it.right > width || it.bottom > height || !it.angle.isFinite() }) return null
        val words = tokens.map { FuelBoardOcr.normalize(it.text.trim()) }
        if (words.none(offer::containsMatchIn) || words.any(exclusion::containsMatchIn)) return null
        val captions = tokens.filterIndexed { i, t ->
            t.height >= 14 && name.containsMatchIn(words[i]) && abs(t.angle) <= 12f
        }.sortedBy { it.top }.fold(mutableListOf<Token>()) { list, t ->
            if (list.none { abs(it.cy - t.cy) < t.height * .6 && abs(it.left - t.left) < t.height }) list += t
            list
        }
        if (captions.size !in 3..6 || tokens.indices.none {
                tokens[it].bottom < captions.first().top && offer.containsMatchIn(words[it])
            }) return null
        val slope = tan(Math.toRadians(captions.map { it.angle.toDouble() }.sorted()[captions.size / 2]))
        val across = captions.maxOf { it.cx } - captions.minOf { it.cx } >
            captions.maxOf { it.cy } - captions.minOf { it.cy }
        val labels = if (across) captions.sortedBy { it.cx } else captions
        val steps = labels.zipWithNext { a, b -> if (across) b.cx - a.cx else b.cy - a.cy }
        val pitch = steps.sorted()[steps.size / 2]
        if (pitch !in 51.0..650.0 || steps.any { it !in pitch * .65..pitch * 1.35 }) return null
        val first = labels.first()
        if (labels.any {
                if (across) abs(it.cy - first.cy - (it.cx - first.cx) * slope) > pitch * .27
                else abs(it.left - first.left) > pitch * .62
            }) return null
        val displays = labels.map { label ->
            val left = if (across) (label.cx - .71 * pitch).roundToInt().coerceAtLeast(0) else maxOf(label.right, width / 3)
            val right = if (across) (label.cx + .71 * pitch).roundToInt().coerceAtMost(width) else width
            val center = label.cy + (right - label.cx) * slope
            val top = (if (across) label.cy - 1.35 * pitch else minOf(center, label.cy) - .62 * pitch)
                .toInt().coerceAtLeast(0)
            val bottom = if (across) label.top else (maxOf(center, label.cy) + .87 * pitch).toInt().coerceAtMost(height)
            val w = right - left
            val h = bottom - top
            if (w < 72 || h <= 0 || w * h > 540_000) return null
            val data = pixels(left, top, w, h)
            if (data.size != w * h) return null
            val patch = Patch(data, w, h, slope, if (across) pitch else null)
            val price = patch.find(label.cy - top, left - label.cx, pitch, across) ?: return null
            price.copy(left = price.left + left, right = price.right + left, top = price.top + top, bottom = price.bottom + top)
        }
        if (displays.any {
                val ref = displays.first()
                val deviation = if (across) abs(it.cy - ref.cy - (it.cx - ref.cx) * slope) else abs(it.cx - ref.cx)
                deviation > pitch * (if (across) .14 else .42) ||
                    it.height.toDouble() !in ref.height * .72..ref.height * 1.35 || it.text.length != ref.text.length
            } || displays.zipWithNext().any { (a, b) -> if (across) a.right >= b.left else a.bottom >= b.top }
        ) return null
        // Allow small OCR box inaccuracies inside a lamp bank. Keep other offers and notices.
        if (tokens.any { t ->
                t.text.trim().singleOrNull()?.isDigit() == true && displays.any { price ->
                    t.left - price.right in -2..price.height / 2 && t.bottom >= price.top &&
                        t.cy <= price.cy && t.height < price.height
                }
            }) return null
        // Some devices return both a full price line and its individual words. Remove a line
        // only when its bounded elements reproduce every character in the same order.
        val unique = if (across) tokens.filterNot { line ->
            if (line.right - line.left < pitch * 1.12 || line.text.none(Char::isDigit)) return@filterNot false
            val parts = tokens.filter {
                it.right - it.left < pitch * 1.1 && it.left >= line.left - 2 && it.right <= line.right + 2 &&
                    it.top >= line.top - 2 && it.bottom <= line.bottom + 2
            }.sortedBy { it.left }
            parts.size > 1 && parts.joinToString(" ") { it.text } == line.text
        } else tokens
        val kept = unique.filterNot { t ->
            val display = displays.firstOrNull {
                t.cx in it.left.toDouble()..it.right.toDouble() && t.cy in it.top.toDouble()..it.bottom.toDouble()
            } ?: return@filterNot false
            if ((!number.matches(t.text) && !confused.matches(t.text)) || t.text.none { it in '1'..'9' } ||
                t.text.count(Char::isLetterOrDigit) > display.text.length - 1 ||
                t.text.count { it == ',' || it == '.' } > 1 || t.height < display.height * .4 ||
                t.left < display.left - display.height / 6 || t.right > display.right + display.height / 6 ||
                t.top < display.top - display.height / 6 || t.bottom > display.bottom + display.height / 6
            ) return null
            true
        }
        val combined = kept + displays
        val result = FuelBoardOcr.associate(combined)
        if (result.bareDieselOnly || result.conflictingProducts.isNotEmpty() || result.orphans.isNotEmpty() ||
            result.nonOfferDocument || result.withdrawnOffers || result.previousAmounts.isNotEmpty()
        ) return null
        val prices = displays.map { PortablePriceOcr.parseCandidates(it.text).singleOrNull()?.priceMilli ?: return null }
        if (result.rows.map { it.amountMilli }.sorted() != prices.sorted()) return null
        return FuelBoardPanel.Reading(combined, result)
    }

    private class Patch(val pixels: IntArray, val w: Int, val h: Int, val slope: Double, val cellWidth: Double?) {
        private fun bright(x: Int, y: Int): Boolean {
            if (x !in 0 until w || y !in 0 until h) return false
            val color = pixels[y * w + x]
            return (color shr 16 and 255) + (color shr 8 and 255) + (color and 255) >= 420
        }

        /** A decimal dot (or the head of a comma) anchors the baseline and digit size. */
        fun find(labelY: Double, offset: Double, pitch: Double, across: Boolean): Token? {
            val range = if (across) -pitch * .92..-pitch * .07 else pitch * .03..pitch * .76
            var found: Token? = null
            var attempts = 0
            for (y in 3 until h - 2 step 2) {
                var x = 1
                while (x < w - 1) {
                    if (!bright(x, y)) { x++; continue }
                    val start = x
                    while (x < w && bright(x, y)) x++
                    val size = x - start
                    if (size !in 4..40 || x < size * 5 || w - x < size * 8) continue
                    val middle = (start + x) / 2
                    if (y - labelY - (middle + offset) * slope !in range) continue
                    var t = y
                    var b = y + 1
                    while (t > 0 && y - t < 2 * size && bright(middle, t - 1)) t--
                    if (y - t !in (size - 1) / 2..size / 2 + 1) continue
                    while (b < h && b - t <= size * 2 && bright(middle, b)) b++
                    if ((b - t).toDouble() !in size * .72..size * 1.85 || bright(middle, t - size / 2)) continue
                    if (++attempts > 24) return null
                    val mark = fit((start + x) * .5, t + size * .5, size) ?: continue
                    if (found != null && (found.text != mark.text || abs(found.cx - mark.cx) > size)) return null
                    found = mark
                }
            }
            return found
        }

        private var cx = 0.0
        private var cy = 0.0
        private var scale = 0.0
        private var slant = 0.0
        private var quality = 0

        private fun lamp(x: Double, y: Double): Boolean =
            bright((cx + x * scale - y * slant).toInt(), (cy + y * scale + x * scale * slope).toInt())

        private fun segment(x: Double, y: Double, dx: Double, dy: Double, flag: Int): Int {
            val a = lamp(x - dx, y - dy)
            val b = lamp(x, y)
            val c = lamp(x + dx, y + dy)
            if (a == b && b == c) quality++
            return if (a && b || b && c || a && c) flag else 0
        }

        private fun digit(x: Double): Int {
            if (lamp(x, -.75) || lamp(x, -.25)) return -1
            val code = segment(x, -1.0, .15, 0.0, 1) or
                segment(x + .28, -.75, 0.0, .115, 2) or segment(x + .28, -.25, 0.0, .115, 4) or
                segment(x, 0.0, .15, 0.0, 8) or
                segment(x - .28, -.25, 0.0, .115, 16) or segment(x - .28, -.75, 0.0, .115, 32) or
                segment(x, -.5, .15, 0.0, 64)
            // A continuous bezel can intersect both probes for "1". Verify the ends of the lamps.
            if (code == masks[1] && (lamp(x + .28, -1.1) || lamp(x + .28, .1))) return -1
            return masks.indexOf(code)
        }

        private fun clearEnd(digit: Double, direction: Int, center: Double): Boolean {
            // A bright bezel outside a dark display can cover the whole next cell.
            // A narrow bright line with a dark field on both sides is an extra digit.
            for (y in scanLines) {
                var edge = 0
                for (i in 8..27) {
                    val side = digit + direction * i * .05
                    if (cellWidth != null && abs(side - center) * scale > cellWidth * .5) break
                    if (lamp(side, y)) {
                        if (i == 8) return false
                        if (++edge == 5) break
                    } else if (edge > 0) return false
                }
            }
            return true
        }

        private fun fit(x: Double, y: Double, diameter: Int): Token? {
            cx = x
            cy = y
            var best = 0
            var winner: Token? = null
            var disputed = false
            for (step in 23..36) {
                scale = diameter * step / 4.0
                if (scale !in 29.0..275.0 || cx < scale || cy < scale) continue
                for (shear in shears) {
                    slant = (slope + shear) * scale
                    if ((2..10).any { lamp(0.0, -it * .1) }) continue
                    quality = 0
                    val first = digit(-.56)
                    if (first !in 1..9) continue
                    val units = quality
                    for (pitch in pitches) {
                        quality = units
                        val second = digit(.54)
                        if (second < 0) continue
                        val third = digit(.54 + pitch)
                        if (third < 0) continue
                        val beforeLast = quality
                        val fourth = digit(.54 + 2 * pitch)
                        val n = if (fourth < 0) 3 else 4
                        if (n == 3) quality = beforeLast
                        if (quality < 7 * n - 2) continue
                        val right = .54 + (n - 2) * pitch
                        if (x + scale * (right + .35) >= w) continue
                        // Guard neighbouring digits, decimal separators and partial strokes.
                        if (listOf(.54 + pitch * .5, right + pitch * .5).any { u ->
                                (0..10).any { lamp(u, -it * .1) }
                            }) continue
                        val center = (right - .56) * .5
                        if (cellWidth != null && (right + 1.27) * scale > cellWidth) continue
                        if (!clearEnd(-.56, -1, center) || !clearEnd(right, 1, center)) continue
                        val text = "$first,$second$third" + if (n == 4) fourth else ""
                        if (quality > best) {
                            best = quality
                            disputed = false
                            val y2 = y + right * slope * scale
                            winner = Token(text, (x - scale * .92).toInt(), (minOf(y, y2) - scale * 1.07).toInt(),
                                (x + (right + .35) * scale).roundToInt(), (maxOf(y, y2) + .12 * scale).roundToInt())
                        } else if (quality == best && winner?.text != text) disputed = true
                    }
                }
            }
            return winner?.takeUnless { disputed }
        }
    }
}
