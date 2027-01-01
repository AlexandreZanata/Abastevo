package com.anpfuel.domain.portable

import com.anpfuel.domain.portable.FuelBoardOcr.Token
import kotlin.math.abs
import kotlin.math.exp
import kotlin.math.roundToInt

/**
 * Read bright seven-segment prices below a column of fuel names. The decimal point
 * locates the display; no digit or product comes from a price table or row order.
 * Any missing segment, extra stroke or alternative reading can withhold a price.
 */
object FuelBoardSegments {
    private val headings = setOf("GASOLINA", "ETANOL", "ALCOOL", "ÁLCOOL", "DIESEL", "GNV")

    private data class Layout(val names: List<Token>, val pitch: Int)

    private fun layout(tokens: List<Token>): Layout? {
        val names = tokens.take(512).filter {
            it.left in 0..2047 && it.top in 0..2047 && it.right in (it.left + 1)..2048 && it.bottom in (it.top + 1)..2048 &&
                it.text.length <= 12 && it.text.trim().uppercase() in headings
        }.distinct().sortedBy { it.top }
        if (names.size !in 3..7) return null
        val gaps = names.zipWithNext { a, b -> b.top - a.top }.sorted()
        val pitch = gaps[gaps.size / 2]
        if (pitch !in 40..320 || gaps.any { it !in pitch * 3 / 4..pitch * 5 / 4 }) return null
        if (names.any { it.height > pitch * 0.45 } ||
            names.maxOf { it.left } - names.minOf { it.left } > pitch * 0.6
        ) return null
        return Layout(names, pitch)
    }

    data class Detection(val prices: List<Token>, val uncertain: List<Token>)

    /**
     * All rectangles use upright image coordinates. A caller supplies only the requested
     * ARGB regions. No bitmap read occurs without an aligned stack of named rows.
     */
    fun analyze(
        width: Int,
        height: Int,
        tokens: List<Token>,
        pixels: (x: Int, y: Int, w: Int, h: Int) -> IntArray,
    ): Detection {
        val empty = Detection(emptyList(), emptyList())
        if (width !in 1..2048 || height !in 1..2048) return empty
        val (names, pitch) = layout(tokens) ?: return empty
        if (names.any { it.right > width || it.bottom > height }) return empty
        val board = Board(width, height, pitch, pixels)
        val points = names.flatMap { board.points(it) }
        val aligned = points.filter { a ->
            points.any { b -> a.label != b.label && abs(a.x - b.x) <= pitch * 0.2 &&
                abs(a.size - b.size) <= maxOf(a.size, b.size) * 0.4 &&
                abs((a.y - a.label.cy) - (b.y - b.label.cy)) <= pitch * 0.25 }
        }.groupBy { it.label }
        // A missing decimal mark may be a dark display. Keep the normal crop retries in that case.
        if (aligned.size != names.size) return empty
        val readings = aligned.mapNotNull { (label, candidates) ->
            candidates.singleOrNull()?.takeUnless { it.clipped }?.let { point -> board.price(point)?.let { label to it } }
        }.toMap()
        val prices = readings.filterValues { it.pattern == null }.mapValues { it.value.token }.toMutableMap()
        // A reflection inside one digit can look like a second decimal point. Only the
        // position of three or more complete displays may disambiguate it, never their prices.
        if (prices.size >= 3 && prices.size == names.size - 1) {
            val other = names.single { it !in prices }
            val marks = aligned.getValue(other)
            val reading = readings[other]
            if (reading?.pattern?.accepts(prices.size) == true) {
                prices[other] = reading.token
            } else if (marks.size == 2 && marks.none { it.clipped }) {
                val column = prices.keys.map { aligned.getValue(it).single().x }
                val reference = column.average()
                if (column.all { abs(it - reference) <= pitch * .04 } &&
                    marks.any { abs(it.x - reference) > pitch * .08 }
                ) {
                    val mark = marks.singleOrNull { abs(it.x - reference) <= pitch * .04 }
                    if (mark != null) board.price(mark)?.takeIf { it.pattern == null }?.let { prices[other] = it.token }
                }
            }
        }
        if (prices.size < 2 || prices.values.maxOf { it.cx } - prices.values.minOf { it.cx } >= pitch * 0.65) {
            return empty
        }
        // Ambiguous or partly obscured rows keep their position but never acquire a value.
        val uncertain = (aligned.keys - prices.keys).map { label ->
            val marks = aligned.getValue(label)
            Token("", (marks.minOf { it.x } - pitch * 0.65).toInt().coerceAtLeast(0), label.bottom,
                (marks.maxOf { it.x } + pitch * 1.3).toInt().coerceAtMost(width),
                (marks.maxOf { it.y } + pitch * 0.16).toInt().coerceAtMost(height))
        }
        return Detection(names.mapNotNull(prices::get), uncertain)
    }

    private class Candidate(val token: Token, val pattern: Pattern?)

    internal class Pattern(
        private val exact: Boolean,
        private val lit: Double,
        private val litTotal: Double,
        private val all: Double,
        private val allTotal: Double,
    ) {
        fun accepts(otherPrices: Int) = otherPrices >= 3 && exact && lit > litTotal * .5 &&
            allTotal > 0.0 && all >= allTotal * .74
    }

    private class Point(val label: Token, val x: Double, val y: Double, val size: Int, val level: Int, val clipped: Boolean)

    private class Board(
        val width: Int,
        val height: Int,
        val pitch: Int,
        val pixels: (Int, Int, Int, Int) -> IntArray,
    ) {
        private val visited = BooleanArray(2 * pitch * pitch)
        private val queue = IntArray(visited.size)
        private val histogram = IntArray(256)

        // White strokes remain distinct from coloured panels in the weakest RGB channel.
        private fun gray(c: Int) = minOf(c shr 16 and 255, c shr 8 and 255, c and 255)

        private fun percentile(count: Int): Int {
            var left = count
            for (i in histogram.indices) {
                left -= histogram[i]
                if (left < 0) return i
            }
            return 255
        }

        /** Find an isolated bright decimal mark near the foot of the display. */
        fun points(label: Token): List<Point> {
            val l = (label.left - 0.1 * pitch).roundToInt().coerceAtLeast(0)
            val t = (label.cy - 0.1 * pitch).roundToInt().coerceAtLeast(0)
            val w = (label.left + 1.65 * pitch).roundToInt().coerceAtMost(width) - l
            val h = (label.cy + 0.87 * pitch).roundToInt().coerceAtMost(height) - t
            if (w < pitch || h < pitch * 0.75) return emptyList()
            val patch = pixels(l, t, w, h)
            if (patch.size != w * h) return emptyList()
            histogram.fill(0)
            for (color in patch) histogram[gray(color)]++
            val low = percentile(w * h * 12 / 100)
            val high = percentile(w * h * 89 / 100).takeIf { it - low >= 40 }
                ?: percentile(w * h * 95 / 100)
            if (high - low < 40) return emptyList()
            val level = (low + high) / 2
            for (i in 0 until w * h) visited[i] = gray(patch[i]) <= level
            val marks = mutableListOf<Point>()
            for (start in 0 until w * h) {
                if (visited[start]) continue
                queue[0] = start
                visited[start] = true
                var a = w
                var b = h
                var r = 0
                var d = 0
                var first = 0
                var last = 1
                while (first < last) {
                    val at = queue[first++]
                    val x = at % w
                    val y = at / w
                    a = minOf(a, x)
                    r = maxOf(r, x + 1)
                    b = minOf(b, y)
                    d = maxOf(d, y + 1)
                    for (v in maxOf(0, y - 1)..minOf(h - 1, y + 1)) {
                        for (u in maxOf(0, x - 1)..minOf(w - 1, x + 1)) {
                            val next = v * w + u
                            if (!visited[next]) {
                                visited[next] = true
                                queue[last++] = next
                            }
                        }
                    }
                }
                val dx = r - a
                val dy = d - b
                if (dx / pitch.toDouble() !in 0.055..0.20 || dy / pitch.toDouble() !in 0.043..0.25 ||
                    dx.toDouble() / dy !in 0.48..1.5 || last.toDouble() / (dx * dy) !in 0.32..1.0 ||
                    a.toDouble() / pitch !in 0.3..1.6 || (b + d) / (2.0 * pitch) !in 0.42..0.95
                ) continue
                marks += Point(label, l + (a + r) * 0.5, t + (b + d) * 0.5, dx, level, d >= h - 1)
                if (marks.size > 6) return emptyList()
            }
            return marks
        }

        private var cx = 0.0
        private var cy = 0.0
        private var stepX = 0.0
        private var stepY = 0.0
        private var skew = 0.0
        private var tilt = 0.0
        private lateinit var active: BooleanArray
        private var origin = 0
        private var stride = 0
        private var score = 0
        private var dark = 0

        private class Fit(val x: Double, val y: Double, val shear: Double, val slope: Double, val base: Double)

        private fun lit(x: Double, y: Double): Int {
            val u = (cx + x * stepX + y * skew).toInt()
            val v = (cy + y * stepY + x * tilt).toInt()
            return if (active[v * stride + u - origin]) 1 else 0
        }

        private fun stroke(x: Double, y: Double, dx: Double, dy: Double, bit: Int): Int {
            val n = lit(x, y) + lit(x - dx, y - dy) + lit(x + dx, y + dy)
            if (n < 2) dark += 3
            score += if (n >= 2) n else -n
            return if (n >= 2) bit else 0
        }

        // Clockwise from the top, followed by the centre. Reject invalid patterns outright.
        private fun digit(x: Double): Int {
            val mask = stroke(x + 0.5, -1.0, 0.16, 0.0, 1) or
                stroke(x + 1.0, -0.75, 0.0, 0.08, 2) or stroke(x + 1.0, -0.25, 0.0, 0.08, 4) or
                stroke(x + 0.5, 0.0, 0.16, 0.0, 8) or stroke(x, -0.25, 0.0, 0.08, 16) or
                stroke(x, -0.75, 0.0, 0.08, 32) or stroke(x + 0.5, -0.5, 0.16, 0.0, 64)
            score -= 3 * (lit(x + 0.34, -0.75) + lit(x + 0.66, -0.75) +
                lit(x + 0.34, -0.25) + lit(x + 0.66, -0.25))
            return digits[mask]
        }

        private fun gap(x: Double) = lit(x, -1.0) + lit(x, -0.75) + lit(x, -0.5) + lit(x, -0.25)

        // A fourth digit, even one narrow vertical stroke, means this is not the full
        // price. A second mark above the decimal may be a colon on a clock.
        private fun complete(fit: Fit): Boolean {
            stepX = fit.x
            stepY = fit.y
            skew = fit.shear
            tilt = fit.slope
            cy = fit.base
            if (cx - 3 * stepX - abs(skew) < 0 || cx + 4.9 * stepX + abs(skew) >= width ||
                cy - stepY - 4.9 * abs(tilt) < 0 || cy + 4.9 * abs(tilt) >= height
            ) return false
            for (i in -16..-6) if (lit(0.0, i / 20.0) == 1) return false
            for (i in -60..98) {
                if (i in -39..72) continue
                val x = i / 20.0
                if (lit(x, -0.75) + lit(x, -0.25) + lit(x, -0.85) + lit(x, -0.15) >= 2) return false
            }
            return true
        }

        /** Fit a common geometry to three complete digits, retaining competing fits. */
        fun price(point: Point): Candidate? {
            cx = point.x
            val left = (cx - 1.15 * pitch).toInt().coerceAtLeast(0)
            val top = (point.y - 1.10 * pitch).toInt().coerceAtLeast(0)
            stride = (cx + 1.80 * pitch + 1).toInt().coerceAtMost(width) - left
            val rows = (point.y + 0.42 * pitch + 1).toInt().coerceAtMost(height) - top
            origin = top * stride + left
            val patch = pixels(left, top, stride, rows)
            if (patch.size != stride * rows) return null
            active = BooleanArray(patch.size) { gray(patch[it]) > point.level }
            val votes = DoubleArray(1000)
            val scores = IntArray(1000)
            val allVotes = DoubleArray(1000)
            val perfect = BooleanArray(1000)
            val fits = arrayOfNulls<Fit>(1000)
            var sum = 0.0
            var best = 0
            for (i in 32..69) {
                stepX = i * pitch / 200.0
                if (stepX !in point.size * 1.2..point.size * 3.7 ||
                    cx - 2.0 * stepX < 0 || cx + 3.58 * stepX >= width
                ) continue
                for (j in 18..35) {
                    stepY = j * pitch / 50.0
                    if (stepY !in stepX * 1.32..stepX * 3.25 || cx - 2.0 * stepX - stepY * 0.12 < 0 ||
                        cx + 3.58 * stepX + stepY * 0.12 >= width
                    ) continue
                    for (s in -4..3) for (r in -3..3) for (base in 0..1) {
                        tilt = s * stepX / 20.0
                        skew = r * stepY / 25.0
                        cy = point.y + stepY * (0.025 + base * 0.045)
                        if (cy - stepY - 3.58 * abs(tilt) < 0 || cy + 3.58 * abs(tilt) >= height) continue
                        // A filled centre cannot be a seven-segment figure.
                        if (lit(-1.15, -0.75) != 0 || lit(-1.15, -0.25) != 0 ||
                            lit(1.15, -0.75) != 0 || lit(1.15, -0.25) != 0
                        ) continue
                        score = 0
                        dark = 0
                        val units = digit(-1.65)
                        if (units < 2) continue
                        val tenths = digit(0.65)
                        if (tenths < 0) continue
                        val cents = digit(2.2)
                        if (cents < 0) continue
                        score -= 5 * (gap(-2.0) + gap(0.0) + gap(1.92) + gap(3.58) + lit(1.92, 0.0))
                        if (score < 12) continue
                        val n = units * 100 + tenths * 10 + cents
                        // A dark segment earns one point for each dark sample. The lit score
                        // already subtracts its stray bright samples. A perfect fit scores 63.
                        allVotes[n] += weight[score + dark]
                        if (score + dark == 63) perfect[n] = true
                        votes[n] += weight[score]
                        sum += weight[score]
                        if (votes[n] > votes[best]) best = n
                        if (scores[n] < score) {
                            scores[n] = score
                            fits[n] = Fit(stepX, stepY, skew, tilt, cy)
                        }
                    }
                }
            }
            if (scores[best] < 28 || votes[best] < 2 * weight[scores[best]]) return null
            val pattern = if (votes[best] >= sum * .74) null else {
                Pattern(perfect[best], votes[best], sum, allVotes[best], allVotes.sum())
            }
            if (!complete(fits[best] ?: return null)) return null
            return Token("${best / 100},${best / 10 % 10}${best % 10}",
                (cx - 1.9 * stepX).roundToInt(), maxOf(point.label.bottom, (cy - stepY).roundToInt()),
                (cx + 3.45 * stepX).roundToInt(), (cy + 0.09 * stepY).roundToInt().coerceAtMost(height),
            ).takeIf { it.bottom > it.top }?.let { Candidate(it, pattern) }
        }
    }

    private val weight = DoubleArray(64) { exp(it * 0.5) }
    private val digits = IntArray(128) { -1 }.apply {
        intArrayOf(63, 6, 91, 79, 102, 109, 125, 7, 127, 111).forEachIndexed { d, mask -> this[mask] = d }
        this[103] = 9 // Some displays omit the bottom bar of the nine.
    }
}
