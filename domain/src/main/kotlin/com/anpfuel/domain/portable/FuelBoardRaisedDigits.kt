package com.anpfuel.domain.portable

import com.anpfuel.domain.portable.FuelBoardOcr.Token
import kotlin.math.abs
import kotlin.math.roundToInt
import kotlin.math.tan

/** Prepare a bounded second OCR pass when several price boxes show the same raised-last-digit layout. */
object FuelBoardRaisedDigits {
    private const val MAX_SIDE = 2048
    private const val MAX_TOKENS = 512
    private const val MAX_BOXES = 10
    private const val MAX_TILES = 6
    private const val MAX_RECT_PIXELS = 200_000
    private const val TILE_WIDTH = 240
    private const val TILE_HEIGHT = 96
    private const val BLACK = -0x1000000
    private const val WHITE = -1

    private val sourcePrice = Regex("""[1-9][.,][0-9]{2}[0-9*°]?""")
    private val columnPrice = Regex("""[1-9][.,][0-9]{2}[0-9*°'"?]?""")
    private val fullPrice = Regex("""[1-9][.,][0-9]{3}""")
    private val words = Regex("""\s+""")

    class Tile internal constructor(
        val source: Token,
        val width: Int,
        val height: Int,
        val pixels: IntArray,
        private val extent: Token,
        private val confirmedMark: Char?,
        val repeatsSix: Boolean,
        val inColumn: Boolean,
    ) {
        /** On the isolated strip a line break may split off the last digit. Require its own ink box. */
        fun splitReplacement(parts: List<Token>): Token? {
            if (parts.size != 2) return null
            val (prefix, digit) = parts.sortedBy { it.left }
            if (digit.text.length != 1 || prefix.text.length != 4 || prefix.right > digit.left + 2 ||
                prefix.height !in height / 3..height || digit.height !in height / 3..height ||
                abs(prefix.cy - digit.cy) > height * 0.20
            ) return null
            fun ink(x: Int) = (0 until height).any { pixels[it * width + x] == BLACK }
            val last = (width - 1 downTo 0).firstOrNull(::ink) ?: return null
            val left = ((last downTo 0).firstOrNull { !ink(it) } ?: -1) + 1
            val margin = maxOf(2, (last - left) / 3)
            if (digit.cx !in left.toDouble()..last.toDouble() || digit.left < left - margin ||
                digit.right > last + margin + 1 || digit.right - digit.left < (last - left) * 0.6 ||
                prefix.right !in (left - height / 4)..(left + margin)
            ) return null
            return replacement(prefix.text + digit.text)
        }

        /** The reread must see the separator and repeat every previously observed digit. */
        fun replacement(recognized: String): Token? {
            val read = recognized.trim()
            val raw = source.text.trim()
            val prefix = if (raw.length == 3) raw.take(1) + "," + raw.drop(1) else raw.take(4)
            if (!fullPrice.matches(read) || read[0] != prefix[0] || read.substring(2, 4) != prefix.substring(2)) {
                return null
            }
            if (confirmedMark != null && read.last() != confirmedMark) return null
            if (repeatsSix && read.last() != '6') return null
            return extent.copy(text = prefix + read.last())
        }
    }

    /**
     * Requests upright, axis-aligned ARGB rectangles only after spatial OCR reports a price family.
     * Already complete amounts may corroborate the layout when their pixels also show a raised digit.
     */
    fun find(
        width: Int,
        height: Int,
        tokens: List<Token>,
        pixels: (x: Int, y: Int, w: Int, h: Int) -> IntArray,
    ): List<Tile> {
        if (width !in 1..MAX_SIDE || height !in 1..MAX_SIDE || tokens.size !in 4..MAX_TOKENS) return emptyList()
        val valid = tokens.filter {
            it.left in 0 until width && it.top in 0 until height &&
                it.right in it.left + 1..width && it.bottom in it.top + 1..height &&
                it.text.length in 1..256 && it.angle.isFinite()
        }.distinct()
        val possible = valid.filter {
            it.text.length <= 12 && columnPrice.matches(it.text.trim()) &&
                it.height in 22..240 && it.right - it.left <= it.height * 3.5 && abs(it.angle) <= 10f
        }
        if (possible.size < 2 || possible.none(::fewerDecimals)) return emptyList()
        val captions = valid.filter { '.' !in it.text && ',' !in it.text && FuelBoardOcr.isFuelLabel(it.text) }
        if (captions.size < 2) return emptyList()

        // Reuse the board's tax, quantity and other non-price context checks.
        val admissible = FuelBoardOcr.priceBoardTokens(valid).toSet()
        // A quote may be a raised digit in a labelled price column. Elsewhere it can be a footnote.
        val candidates = if (possible.size in 3..MAX_BOXES) uniqueElements(possible) else emptyList()
        val labelled = labelledColumn(candidates, captions) && candidates.all { it in admissible }
        val currency = if (labelled) currencyLines(valid, candidates) else emptyList()
        val quoted = labelled && candidates.none { it.text.trim().endsWith('?') } &&
            candidates.any { !sourcePrice.matches(it.text.trim()) } &&
            candidates.count { !fewerDecimals(it) } >= 2
        val column = currency.isNotEmpty() || quoted
        val amounts = if (column) possible else possible.filter { abs(it.angle) <= 8f && sourcePrice.matches(it.text.trim()) }
        if (amounts.size !in 2..MAX_BOXES || amounts.none(::fewerDecimals)) return emptyList()
        val distinctAmounts = if (column) candidates else uniqueElements(amounts)
        val repeatedLines = valid.filter { line ->
            if (captionEcho(line, valid) != null) return@filter true
            val parts = line.text.trim().split(words)
            if (parts.size !in 2..MAX_BOXES || parts.any { !sourcePrice.matches(it) }) return@filter false
            val children = uniqueElements(amounts.filter { box ->
                box.left >= line.left - 2 && box.right <= line.right + 2 &&
                    box.top >= line.top - 2 && box.bottom <= line.bottom + 2
            }).sortedBy { it.left }
            children.map { it.text.trim() } == parts
        }.toSet()
        val ignored = repeatedLines + (amounts.toSet() - distinctAmounts.toSet()) + currency
        val observations = distinctAmounts.filter { it in admissible }.mapNotNull { source ->
            val observation = observe(source, width, height, fewerDecimals(source), valid, ignored, pixels, column,
                currency.isNotEmpty()) ?: return@mapNotNull null
            val sides = captions.filter { abs(it.cy - source.cy) <= source.height * 0.6 }.mapNotNull {
                when {
                    it.left - source.right in 0..6 * source.height -> 1
                    source.left - it.right in 0..6 * source.height -> -1
                    else -> null
                }
            }
            observation.copy(captionSide = sides.distinct().singleOrNull() ?: 0)
        }
        val (markers, plain) = observations.partition { it.source.text.trim().endsWith('*') }
        val strip = stripSlope(plain)
        fun fits(marker: Observation, group: List<Observation>) = group.all { shareLayout(marker, it, column = column) }
        val families = plain.map { anchor -> plain.filter { it == anchor || shareLayout(anchor, it, strip, column) } }
            .distinct().filter { group ->
                // With two plain prices, a third matching shape can verify the column but not the marked value.
                group.size >= 2 && (!column || group.size >= 3 || markers.any { fits(it, group) }) && group.indices.all { i ->
                    (i + 1 until group.size).all { j -> shareLayout(group[i], group[j], strip, column) }
                }
            }
        val votes = families.maxOfOrNull { it.size } ?: return emptyList()
        val family = families.singleOrNull { it.size == votes } ?: return emptyList()
        if (column && currency.isEmpty() && family.count { !fewerDecimals(it.source) } < 2) return emptyList()
        val retries = family.mapNotNull { it.tile(null, column) }.toMutableList()
        for (mark in markers) {
            if (!fits(mark, family)) continue
            // A star needs independent shape evidence before the strip may verify a digit.
            val support = family.filter { !fewerDecimals(it.source) && mark.shape.matches(it.shape) }
                .map { it.source.text.trim().last() }.distinct()
            val digit = when {
                support.isNotEmpty() -> support.singleOrNull()
                column && mark.shape.closedFour() -> '4'
                else -> null
            } ?: continue
            mark.tile(digit, column)?.let(retries::add)
        }
        if (retries.none { fewerDecimals(it.source) || it.repeatsSix }) return emptyList()
        // Complete siblings can verify a stack but must never displace an incomplete price.
        return retries.sortedBy { !fewerDecimals(it.source) && !it.repeatsSix }.take(MAX_TILES)
            .sortedWith(compareBy<Tile> { it.source.top }.thenBy { it.source.left })
    }

    private val compactDigits = Regex("""[1-9][0-9]{2}""")

    /** No frame was found. Three bare digits can nominate a crop, never supply the separator. */
    fun findCompact(
        width: Int,
        height: Int,
        tokens: List<Token>,
        pixels: (Int, Int, Int, Int) -> IntArray,
    ): List<Tile> {
        if (width !in 1..MAX_SIDE || height !in 1..MAX_SIDE || tokens.size !in 4..MAX_TOKENS) return emptyList()
        if (tokens.any { it.left !in 0 until width || it.top !in 0 until height ||
                it.right !in it.left + 1..width || it.bottom !in it.top + 1..height ||
                it.text.length !in 1..256 || !it.angle.isFinite() || sourcePrice.matches(it.text.trim())
            }) return emptyList()
        val numbers = tokens.filter { compactDigits.matches(it.text) }.distinct().sortedBy { it.cy }
        if (numbers.size !in 2..MAX_TILES) return emptyList()
        val labels = tokens.filter { FuelBoardOcr.isFuelLabel(it.text) }
        val clean = FuelBoardOcr.priceBoardTokens(tokens).toSet()
        if (numbers.any { n ->
                n !in clean || n.height !in 32..240 || n.right - n.left > n.height * 1.55 || abs(n.angle) > 10f ||
                    labels.none { it.left - n.right in 0..3 * n.height && abs(it.cy - n.cy) < n.height * 0.55 }
            }) return emptyList()
        val observations = numbers.map {
            observe(it, width, height, true, tokens, emptySet(), pixels) ?: return emptyList()
        }
        if (observations.zipWithNext().any { (a, b) ->
                abs(a.left - b.left) > maxOf(a.capHeight, b.capHeight) * 0.32 || !shareLayout(a, b)
            }) return emptyList()
        return observations.mapNotNull { it.tile(null) }
    }

    /** Drop only exact parent echoes, keeping contradictory lines and any extra words for the parser. */
    fun corrected(raw: List<Token>, changes: Map<Token, Token>): List<Token> {
        if (changes.isEmpty() || raw.size > MAX_TOKENS) return raw
        val amounts = raw.filter { columnPrice.matches(it.text.trim()) }.distinct()
        val covered = amounts.filter { amount -> changes.keys.any { sameElement(amount, it) } }.toSet()
        val currency = currencyLines(raw, uniqueElements(amounts)).toSet()
        return raw.mapNotNull { line ->
            changes[line]?.let { return@mapNotNull it }
            if (line in covered || captionEcho(line, raw) in changes || line in currency && currencyEcho(line, raw) in covered) {
                return@mapNotNull null
            }
            val parts = line.text.trim().split(words)
            if (parts.size !in 2..MAX_BOXES || parts.any { !sourcePrice.matches(it) }) return@mapNotNull line
            val children = uniqueElements(amounts.filter { box ->
                box.left >= line.left - 2 && box.right <= line.right + 2 &&
                    box.top >= line.top - 2 && box.bottom <= line.bottom + 2
            }).sortedBy { it.left }
            if (children.any { it in covered } && children.map { it.text.trim() } == parts) null else line
        }
    }

    /** Adjacent OCR lines can each contain the same price element with slightly different edges. */
    private fun uniqueElements(amounts: List<Token>): List<Token> {
        val unique = mutableListOf<Token>()
        for (amount in amounts.sortedByDescending { it.right - it.left }) {
            if (unique.none { sameElement(it, amount) }) unique += amount
        }
        return unique
    }

    private fun sameElement(a: Token, b: Token): Boolean {
        if (a.text != b.text) return false
        fun aligned(x: Int, y: Int, u: Int, v: Int) =
            minOf(y, v) - maxOf(x, u) >= (maxOf(y, v) - minOf(x, u)) * 0.75
        return aligned(a.left, a.right, b.left, b.right) && aligned(a.top, a.bottom, b.top, b.bottom)
    }

    /** An OCR line can echo both the amount and the separately detected caption. */
    private fun captionEcho(line: Token, raw: List<Token>): Token? {
        if (' ' !in line.text || line.text.length > 256) return null
        val (prefix, suffix) = line.text.trim().split(words, limit = 2).takeIf { it.size == 2 } ?: return null
        if (!sourcePrice.matches(prefix) || suffix.any(Char::isDigit) || !FuelBoardOcr.isFuelLabel(suffix)) return null
        fun enclosed(t: Token) = t.left >= line.left - 2 && t.right <= line.right + 2 &&
            t.top >= line.top - 2 && t.bottom <= line.bottom + 2
        val source = raw.singleOrNull { it.text == prefix && enclosed(it) } ?: return null
        return source.takeIf { raw.any { it.text == suffix && enclosed(it) && it.left >= source.right } }
    }

    /** A joined RS can only echo a price alongside a separately verified R$ row. */
    private fun currencyLines(raw: List<Token>, amounts: List<Token>): List<Token> {
        val lines = raw.filter { currencyEcho(it, raw) in amounts }
        val literal = lines.filter { it.text.startsWith("R$ ") }
        if (literal.isEmpty() || literal.size == lines.size || amounts.size !in 3..MAX_BOXES) return literal
        val labels = raw.filter { '.' !in it.text && ',' !in it.text && FuelBoardOcr.isFuelLabel(it.text) }
        if (!labelledColumn(amounts, labels)) return literal
        return lines.filter { line -> line in literal || literal.any { it.bottom < line.top || line.bottom < it.top } }
    }

    /** Require both children within a currency line, preserving other amounts and payment text. */
    private fun currencyEcho(line: Token, raw: List<Token>): Token? {
        if (line.text.length > 16 || !line.text.startsWith("R$ ") && !line.text.startsWith("RS ")) return null
        val sign = line.text.take(2)
        val price = line.text.substring(3).trim()
        if (!columnPrice.matches(price)) return null
        fun enclosed(t: Token) = t.left >= line.left - 2 && t.right <= line.right + 2 &&
            t.top >= line.top - 2 && t.bottom <= line.bottom + 2
        val source = raw.singleOrNull { it.text == price && enclosed(it) } ?: return null
        return source.takeIf { raw.any { it.text == sign && enclosed(it) && it.right <= source.left } }
    }

    private fun labelledColumn(amounts: List<Token>, captions: List<Token>): Boolean {
        if (amounts.size < 3 || amounts.maxOf { it.left } - amounts.minOf { it.left } > amounts.maxOf { it.height } * 1.6) {
            return false
        }
        if (amounts.sortedBy { it.cy }.zipWithNext().any { (a, b) -> a.bottom >= b.top }) return false
        return amounts.all { amount ->
            captions.any { label ->
                if (amount.left - label.right !in 1..amount.height * 10) return@any false
                val slope = tan(Math.toRadians(label.angle.toDouble()))
                abs(label.cy - amount.cy) <= amount.height * 0.65 ||
                    abs(label.angle) <= 10f && abs(label.cy + slope * (amount.cx - label.cx) - amount.cy) <= amount.height * 0.5
            }
        }
    }

    private fun fewerDecimals(token: Token): Boolean {
        val text = token.text.trim()
        return text.length <= 4 || !text.last().isDigit()
    }

    private data class Rect(val left: Int, val top: Int, val right: Int, val bottom: Int) {
        val width get() = right - left
        val height get() = bottom - top
        val cx get() = (left + right) * 0.5
    }

    private data class Glyph(val box: Rect, val area: Int, val label: Int)
    private data class Shape(val rows: IntArray) {
        /** A right stem with an overhanging crossbar and a triangular opening above it. */
        fun closedFour(): Boolean {
            fun ink(x: Int, y: Int) = rows[y] and (1 shl x) != 0
            if ((7..9).none { x -> rows.indices.all { y -> ink(x, y) } }) return false
            if ((13..15).any { y -> ink(11, y) || (0..4).any { x -> ink(x, y) } }) return false
            val overhang = if ((13..15).any { y -> ink(10, y) }) 11 else 10
            if ((9..12).none { y -> (1..overhang).all { x -> ink(x, y) } }) return false
            fun gap(y: Int) = (2..6).firstOrNull { x -> !ink(x, y) && ink(x - 1, y) }
            val top = (3..6).mapNotNull(::gap).maxOrNull() ?: return false
            val bottom = (7..9).mapNotNull(::gap).minOrNull() ?: return false
            return top > bottom && bottom <= 4
        }

        /** Compare sampled ink, allowing small quantization and print differences. */
        fun matches(other: Shape, minimum: Double = 0.82): Boolean {
            val overlap = rows.indices.sumOf { (rows[it] and other.rows[it]).countOneBits() }
            val union = rows.indices.sumOf { (rows[it] or other.rows[it]).countOneBits() }
            return union > 0 && overlap >= union * minimum
        }
    }

    private data class Observation(
        val source: Token,
        val extent: Token,
        val left: Int,
        val base: Double,
        val capHeight: Int,
        val raisedRatio: Double,
        val lift: Double,
        val lightForeground: Boolean,
        val shape: Shape,
        val normalized: IntArray?,
        val repeatsSix: Boolean,
        val detachedDigit: Char?,
        val measuredSlope: Double,
        val captionSide: Int = 0,
    ) {
        fun tile(mark: Char?, column: Boolean = false) = normalized?.let {
            Tile(source, TILE_WIDTH, TILE_HEIGHT, it, extent, mark ?: detachedDigit, repeatsSix, column)
        }
    }

    /** An end box can have a noisy angle. Require the measured baselines of the entire strip to agree. */
    private fun stripSlope(prices: List<Observation>): Double? {
        if (prices.size < 3) return null
        val sorted = prices.sortedBy { it.left }
        val height = prices.maxOf { it.capHeight }
        if (sorted.zipWithNext().any { (a, b) ->
                a.extent.right > b.left || b.left - a.left > height * 12
            }) return null
        val angle = prices.map { it.source.angle }.sorted()[prices.size / 2]
        val slope = tan(Math.toRadians(angle.toDouble()))
        val baselines = prices.map { it.base - slope * it.left }
        return slope.takeIf { baselines.max() - baselines.min() <= height * 0.26 }
    }

    private fun anglesAgree(a: Observation, b: Observation, column: Boolean): Boolean {
        if (a.source.text.length == 3) return true
        val difference = abs(a.source.angle - b.source.angle)
        if (!column) return difference <= 4f
        // The last raised glyph can tilt an OCR box even on a straight row.
        return difference <= 9f || difference <= 12f && abs(a.measuredSlope - b.measuredSlope) <= 0.04
    }

    private fun shareLayout(a: Observation, b: Observation, strip: Double? = null, column: Boolean = false): Boolean {
        val height = maxOf(a.capHeight, b.capHeight)
        if (minOf(a.capHeight, b.capHeight) < height * 0.8 ||
            abs(a.raisedRatio - b.raisedRatio) > 0.11 || abs(a.lift - b.lift) > 0.15 ||
            a.lightForeground != b.lightForeground ||
            !anglesAgree(a, b, column)
        ) return false
        val deltaX = b.left - a.left
        val deltaY = b.base - a.base
        if (column) return abs(deltaX) <= height * 1.65 && abs(deltaY) in height * 1.12..height * 14.0
        val tilt = strip ?: tan(Math.toRadians((a.source.angle + b.source.angle) * 0.5))
        val stacked = abs(deltaX) <= height * 0.32 && abs(deltaY) in height * 1.12..height * 10.0
        val span = if (strip == null) 12.0 else 18.0
        val sideBySide = abs(deltaX).toDouble() in height * 2.5..height * span &&
            abs(deltaY - tilt * deltaX) <= height * 0.26 &&
            (a.extent.right <= b.left || b.extent.right <= a.left)
        val alternating = a.captionSide * b.captionSide == -1 && deltaX * a.captionSide > 0 &&
            abs(deltaX).toDouble() in height * 2.5..height * 10.0 &&
            abs(deltaY) in height * 1.5..height * 10.0
        return stacked || sideBySide || alternating
    }

    private fun observe(
        source: Token,
        width: Int,
        height: Int,
        needsRetry: Boolean,
        tokens: List<Token>,
        repeatedLines: Set<Token>,
        pixels: (Int, Int, Int, Int) -> IntArray,
        column: Boolean = false,
        currency: Boolean = false,
    ): Observation? {
        val h = source.height
        val compact = source.text.length == 3
        // Oversized narrow boxes often include the row separators above and below the digits.
        val tall = compact && h >= source.right - source.left
        // A tall currency element already includes the top margin. Avoid the adjacent row rules.
        val deep = currency && h * 2 >= source.right - source.left
        val above = when {
            deep -> 0.48
            currency -> 0.60
            column -> 0.24
            tall -> 0.04
            compact -> 0.13
            else -> 0.19
        }
        val after = when {
            currency -> 0.96
            column -> 0.45
            compact -> 0.28
            needsRetry -> 0.67
            else -> 0.32
        }
        val below = when {
            tall -> 0.04
            compact -> 0.18
            deep || column && !currency -> 0.08
            else -> 0.14
        }
        val region = Rect(
            (source.left - (h * if (column) 0.68 else if (compact) 0.26 else 0.49).roundToInt()).coerceAtLeast(0),
            (source.top - (h * above).roundToInt()).coerceAtLeast(0),
            (source.right + (h * after).roundToInt()).coerceAtMost(width),
            (source.bottom + (h * below).roundToInt()).coerceAtMost(height),
        )
        if (region.width * region.height > MAX_RECT_PIXELS) return null
        val colors = pixels(region.left, region.top, region.width, region.height)
        val patch = Patch.create(region, colors, column) ?: return null
        val raw = patch.glyphs((h * h * 0.003).roundToInt().coerceAtLeast(4)) ?: return null
        fun bottomRule(box: Rect) = box.bottom >= region.bottom - 2 && box.top > source.bottom - h * 0.16
        fun clippedRule(box: Rect) = box.height <= h * 0.25 &&
            (box.left == region.left || box.right == region.right) &&
            box.width >= h * 0.5 && box.width >= box.height * 5
        if (patch.requiresBottomRule && raw.none { bottomRule(it.box) && clippedRule(it.box) }) return null
        val glyphs = when {
            column -> raw.filterNot {
                // A slanted horizontal divider can enter either margin.
                val box = it.box
                val edge = box.top == region.top && box.bottom < source.top || bottomRule(box)
                edge && clippedRule(box) || box.bottom < source.top && (
                    box.width >= h * 2 && box.height < h * 0.3 && box.left == region.left && box.right == region.right ||
                        box.height <= h * 0.12 && box.top < region.top + h * 0.18
                    )
            }
            compact -> raw.filterNot {
                it.box.width >= h * 0.68 && it.box.top > source.bottom - h * 0.14 && it.box.bottom == region.bottom
            }
            else -> raw
        }
        val angleSlope = tan(Math.toRadians(source.angle.toDouble()))
        val runs = glyphs.windowed(5).mapNotNull { run -> candidate(source, patch, glyphs, run, angleSlope, column) }.ifEmpty {
            // Touching cents can form a single wide component. Keep their ink together for the reread.
            glyphs.windowed(4).mapNotNull { run -> candidate(source, patch, glyphs, run, angleSlope, column) }
        }
        val run = runs.singleOrNull() ?: return null
        val slope = run.slope
        val first = run.glyphs.first().box
        val last = run.glyphs.last().box
        val bounds = Rect(first.left, run.glyphs.minOf { it.box.top }, run.glyphs.maxOf { it.box.right },
            run.glyphs.maxOf { it.box.bottom })
        fun currencySign(token: Token) = currency && (token.text == "R$" || token.text == "RS") &&
            token.right <= bounds.left + run.capHeight * 0.08 && repeatedLines.any { line ->
                token.left >= line.left - 2 && token.top >= line.top - 2 && token.bottom <= line.bottom + 2 &&
                    currencyEcho(line, tokens) == source
            }
        val overlaps = tokens.filter {
            it != source && it !in repeatedLines && interferes(it, bounds, run.capHeight, compact) && !currencySign(it)
        }
        val detached = if (overlaps.isEmpty()) null else {
            if (!column || source.text.trim().endsWith('*')) return null
            val digit = overlaps.singleOrNull() ?: return null
            val margin = run.capHeight * 0.20
            if (abs(digit.left - last.left) > margin || abs(digit.right - last.right) > margin ||
                abs(digit.top - last.top) > margin || abs(digit.bottom - last.bottom) > margin
            ) return null
            digit.text.singleOrNull()?.takeIf { it in '0'..'9' } ?: return null
        }
        val extent = source.copy(
            left = minOf(source.left, bounds.left),
            top = minOf(source.top, bounds.top),
            right = maxOf(source.right, bounds.right),
            bottom = maxOf(source.bottom, bounds.bottom),
        )
        val raised = patch.shape(run.glyphs.last())
        val six = !compact && patch.repeatedSix(run, source.text.trim(), raised)
        val complete = column && !needsRetry && !six
        val lastDigit = if (complete) source.text.trim().last() else detached
        if (detached != null && detached != lastDigit) return null
        return Observation(
            source, extent, first.left, run.base + (first.cx - source.cx) * slope, run.capHeight,
            last.height / run.capHeight.toDouble(), run.lift, patch.lightForeground, raised,
            if (needsRetry || six || complete) patch.render(run, slope, source.cx, compact) else null, six, lastDigit, slope,
        )
    }

    private fun interferes(other: Token, bounds: Rect, capHeight: Int, compact: Boolean): Boolean =
        other.right > bounds.left - capHeight * 0.09 && other.left < bounds.right + capHeight * (if (compact) 0.07 else 0.23) &&
            other.cy in bounds.top - capHeight * 0.08..bounds.bottom + capHeight * 0.03

    private data class Run(val glyphs: List<Glyph>, val capHeight: Int, val base: Double, val lift: Double, val slope: Double)

    private fun candidate(
        source: Token,
        patch: Patch,
        glyphs: List<Glyph>,
        run: List<Glyph>,
        angleSlope: Double,
        column: Boolean,
    ): Run? {
        val compact = source.text.length == 3
        val first = run.first().box
        val separator = run[1].box
        val cents = run.subList(2, run.lastIndex).map { it.box }
        val third = cents.last()
        val raised = run.last().box
        val main = listOf(first) + cents
        val height = main.map { it.height }.sorted()[1]
        // The small digit can pull the OCR angle away from the baseline of the large digits.
        val slope = if (column) (third.bottom - first.bottom) / (third.cx - first.cx) else angleSlope
        if (column && (!slope.isFinite() || abs(slope) > 0.18 || abs(slope - angleSlope) > 0.19)) return null
        fun baseline(box: Rect) = box.bottom - (box.cx - source.cx) * slope
        val baselines = main.map(::baseline).sorted()
        val base = baselines[1]
        if (height.toDouble() !in source.height * (if (column) 0.46 else 0.53)..source.height * 1.08 ||
            main.any { it.height.toDouble() !in height * 0.84..height * 1.16 } ||
            main.any {
                val widths = if (cents.size == 1 && it == third) 1.1..1.8 else if (compact) 0.22..1.05 else 0.25..1.05
                it.width.toDouble() / height !in widths
            } ||
            baselines.last() - baselines.first() > height * 0.18 ||
            (source.left - first.left).toDouble() !in -height * 0.22..source.height * (if (column) 0.62 else 0.45) ||
            source.right - third.right < -height * (if (column) 0.26 else 0.17) || source.right - raised.right > height * 0.28 ||
            (!fewerDecimals(source) && raised.right - source.right > height * 0.12) ||
            first.top < source.top - height * 0.14 || abs(base - source.bottom) > height * (if (column) 0.5 else 0.42)
        ) return null
        val minWidth = if (compact) 0.055 else 0.07
        if (separator.height.toDouble() !in height * 0.10..height * 0.61 || separator.width.toDouble() !in height * minWidth..height * 0.39 ||
            baseline(separator) - base !in -height * 0.15..height * 0.37
        ) return null
        val lift = (base - baseline(raised)) / height
        val minHeight = if (compact) 0.34 else 0.43
        if (raised.height.toDouble() !in height * minHeight..height * 0.76 || lift !in 0.26..(if (column) 1.04 else 0.95) ||
            raised.width.toDouble() !in raised.height * 0.35..raised.height * 0.91 ||
            !patch.digitShape(run.last(), column)
        ) return null
        for ((a, b) in run.zipWithNext()) {
            val spacing = when {
                a.box == separator || b.box == separator -> 0.42
                column && b.box == raised -> 0.36
                else -> 0.24
            }
            if ((b.box.left - a.box.right).toDouble() !in -height * 0.11..height * spacing) return null
        }
        val crop = patch.rect
        if (run.any { it.box.left <= crop.left || it.box.right >= crop.right ||
                it.box.top <= crop.top || it.box.bottom >= crop.bottom } ||
            glyphs.any { it !in run && it.box.right > first.left - height * 0.22 &&
                it.box.left < raised.right + height * (if (compact) 0.07 else 0.28) }
        ) return null
        return Run(run, height, base, lift, slope)
    }

    private class Patch(
        val rect: Rect,
        val lightForeground: Boolean,
        private val labels: IntArray,
        val requiresBottomRule: Boolean,
    ) {
        private val width = rect.width
        private val height = rect.height

        fun glyphs(minArea: Int): List<Glyph>? {
            val components = mutableListOf<Glyph>()
            val queue = IntArray(labels.size)
            var label = 1
            for (start in labels.indices) {
                if (labels[start] != FOREGROUND) continue
                label++
                queue[0] = start
                labels[start] = label
                var head = 0
                var tail = 1
                var left = width
                var top = height
                var right = 0
                var bottom = 0
                while (head < tail) {
                    val at = queue[head++]
                    val x = at % width
                    val y = at / width
                    left = minOf(left, x)
                    top = minOf(top, y)
                    right = maxOf(right, x + 1)
                    bottom = maxOf(bottom, y + 1)
                    for (v in maxOf(0, y - 1)..minOf(height - 1, y + 1)) {
                        for (u in maxOf(0, x - 1)..minOf(width - 1, x + 1)) {
                            val next = v * width + u
                            if (labels[next] == FOREGROUND) {
                                labels[next] = label
                                queue[tail++] = next
                            }
                        }
                    }
                }
                if (tail < minArea) continue
                components += Glyph(Rect(rect.left + left, rect.top + top, rect.left + right, rect.top + bottom),
                    tail, label)
                if (components.size > 18) return null
            }
            return components.sortedBy { it.box.cx }
        }

        private fun hasInk(glyph: Glyph, x: Int, y: Int): Boolean =
            labels[(glyph.box.top + y - rect.top) * width + glyph.box.left + x - rect.left] == glyph.label

        fun digitShape(glyph: Glyph, column: Boolean): Boolean {
            val box = glyph.box
            if (glyph.area / (box.width * box.height).toDouble() !in 0.22..0.76) return false
            fun longestStroke(rows: IntRange): Int {
                var longest = 0
                for (y in rows) {
                    var connected = 0
                    for (x in 0 until box.width) {
                        connected = if (hasInk(glyph, x, y)) connected + 1 else 0
                        longest = maxOf(longest, connected)
                    }
                }
                return longest
            }
            // Asterisks often have long strokes only in the middle of the raised box.
            val upper = longestStroke(0 until box.height / 3)
            val lower = longestStroke(box.height * 2 / 3 until box.height)
            // A seven can have a full top bar and a thin lower diagonal.
            if (column && upper >= box.width * 0.85 && lower >= box.width * 0.24) return true
            // A narrow stem can be less than half a pixel shy of the ideal width.
            if (column && maxOf(upper, lower) >= box.width * 0.5 &&
                minOf(upper, lower) >= (box.width * 0.28).roundToInt()
            ) return true
            return minOf(upper, lower) >= box.width * 0.28 && maxOf(upper, lower) >= box.width * 0.36
        }

        fun shape(glyph: Glyph) = Shape(IntArray(16) { y ->
            var row = 0
            for (x in 0 until 12) {
                if (hasInk(glyph, (2 * x + 1) * glyph.box.width / 24, (2 * y + 1) * glyph.box.height / 32)) {
                    row = row or (1 shl x)
                }
            }
            row
        })

        /** A small 6 can be read as 5. Compare only the three distinct large glyphs of this price. */
        fun repeatedSix(run: Run, text: String, raised: Shape): Boolean {
            if (run.glyphs.size != 5 || text.length !in 4..5 || text.length == 5 && text.last() != '5') return false
            val digits = listOf(0, 2, 3)
            if (digits.none { text[it] == '6' }) return false
            val matches = digits.filter { raised.matches(shape(run.glyphs[it])) }
            return matches.all { text[it] == '6' } && matches.any { raised.matches(shape(run.glyphs[it]), 0.90) }
        }

        fun render(run: Run, slope: Double, origin: Double, compact: Boolean): IntArray {
            val boxes = run.glyphs.map { it.box }
            val ratios = boxes.mapIndexed { i, box -> box.width / (if (i == boxes.lastIndex) box.height else run.capHeight).toDouble() }
            val stretch = if (compact && ratios.first() < 0.5 && ratios.last() < 0.5) 1.55 else 1.0
            val cap = minOf(57, ((TILE_WIDTH - 52) / (ratios.sum() * stretch)).toInt())
            val widths = ratios.map { (it * cap * stretch).roundToInt().coerceAtLeast(1) }
            val gap = 6
            val baseline = 70
            var destinationX = (TILE_WIDTH - widths.sum() - gap * boxes.lastIndex) / 2
            val result = IntArray(TILE_WIDTH * TILE_HEIGHT) { WHITE }
            for ((i, glyph) in run.glyphs.withIndex()) {
                val box = glyph.box
                val drawHeight = if (i == boxes.lastIndex) cap else (cap * box.height.toDouble() / run.capHeight).roundToInt()
                val bottom = if (i == 1) {
                    val relative = box.bottom - (box.cx - origin) * slope - run.base
                    baseline + (relative * cap / run.capHeight).roundToInt()
                } else baseline
                for (y in 0 until drawHeight) {
                    for (x in 0 until widths[i]) {
                        if (hasInk(glyph, x * box.width / widths[i], y * box.height / drawHeight)) {
                            result[(bottom - drawHeight + y) * TILE_WIDTH + destinationX + x] = BLACK
                        }
                    }
                }
                destinationX += widths[i] + gap
            }
            return result
        }

        companion object {
            private const val FOREGROUND = 1

            fun create(rect: Rect, colors: IntArray, column: Boolean): Patch? {
                if (colors.size != rect.width * rect.height) return null
                val levels = IntArray(colors.size)
                val histogram = IntArray(256)
                var sum = 0
                for (i in colors.indices) {
                    val color = colors[i]
                    val luma = ((color ushr 16 and 255) * 77 + (color ushr 8 and 255) * 150 + (color and 255) * 29) ushr 8
                    levels[i] = luma
                    histogram[luma]++
                    sum += luma
                }
                fun percentile(rank: Int): Int {
                    var remaining = rank
                    for (level in histogram.indices) {
                        remaining -= histogram[level]
                        if (remaining < 0) return level
                    }
                    return 255
                }
                if (percentile(colors.size * 95 / 100) - percentile(colors.size * 5 / 100) < 40) return null

                // Otsu separates the two dominant luminance levels. The perimeter identifies the background.
                var count = 0
                var total = 0
                var threshold = 0
                var maximum = 0.0
                for (level in histogram.indices) {
                    count += histogram[level]
                    total += level * histogram[level]
                    val rest = colors.size - count
                    if (count == 0 || rest == 0) continue
                    val difference = total.toDouble() / count - (sum - total).toDouble() / rest
                    val variance = difference * difference * count * rest
                    if (variance > maximum) {
                        maximum = variance
                        threshold = level
                    }
                }
                var outside = 0
                var light = 0
                val w = rect.width
                val h = rect.height
                for (i in levels.indices) {
                    // The expanded column crop may begin on the divider between two prices.
                    if ((!column && i < w) || i >= (h - 1) * w || i % w == 0 || i % w == w - 1) {
                        outside++
                        if (levels[i] > threshold) light++
                    }
                }
                val mixed = light.toDouble() in outside * 0.28..outside * 0.72
                val lightForeground = if (mixed) {
                    // A divider can dominate the bottom perimeter. Both sides must then agree
                    // independently, and segmentation must actually find the clipped divider.
                    if (!column) return null
                    val left = (0 until h).count { levels[it * w] > threshold }
                    val right = (0 until h).count { levels[it * w + w - 1] > threshold }
                    when {
                        maxOf(left, right) <= h * 0.12 -> true
                        minOf(left, right) >= h * 0.88 -> false
                        else -> return null
                    }
                } else light * 2 < outside
                for (i in levels.indices) {
                    levels[i] = if ((levels[i] > threshold) == lightForeground) FOREGROUND else 0
                }
                return Patch(rect, lightForeground, levels, mixed)
            }
        }
    }
}
