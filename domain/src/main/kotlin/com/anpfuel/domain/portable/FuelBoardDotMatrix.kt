package com.anpfuel.domain.portable

import com.anpfuel.domain.portable.FuelBoardOcr.Token
import kotlin.math.abs
import kotlin.math.cos
import kotlin.math.roundToInt
import kotlin.math.sin

/** Locate repeated dot-matrix displays and join adjacent lit dots for an independent OCR pass. */
object FuelBoardDotMatrix {
    private const val MAX_RECT = 250_000
    private const val MAX_SIDE = 2048
    private const val MAX_ROWS = 6
    private const val TILE_WIDTH = 240
    private const val TILE_HEIGHT = 96
    private const val WHITE = -1
    private const val BLACK = -0x1000000

    private val caption = Regex("""(?:GASOLINA|ETANOL|ALCOOL|DIESEL|GNV|GAS NATURAL)(?=\b|S[ -]?[0-9])""")
    private val qualifier = Regex("""(?:ADITIVAD[AO]|COMUM|REGULAR|PREMIUM|S[ -]?[0-9]{2,3}|10|500)""")
    private val priceMark = Regex("""[0-9][.,]\s*[0-9]""")
    private val exactPrice = Regex("""(?:R\$\s*)?[1-9][.,][0-9]{2,3}""")
    private val offerTitle = Regex("""\b(?:PRECOS?|FUEL PRICES)\b|R\$\s*(?:/|POR)\s*L(?:ITRO)?\b""")
    private val adjacentNonPrice = Regex("""\b(?:TOTAL|VOLUME|LITROS|IMPOSTOS?|TRIBUTOS?|ICMS|PONTOS)\b|%""")

    class Tile internal constructor(
        val anchor: Token,
        val region: Token,
        val width: Int,
        val height: Int,
        val pixels: IntArray,
        private val separator: Char,
        private val enclosedHoles: List<Int>,
    ) {
        /** Preserve the detected decimal mark and veto readings that contradict the lit glyphs. */
        fun read(recognized: String): Token? {
            val text = recognized.trim()
            if (text.length != enclosedHoles.size + 1 || !exactPrice.matches(text)) return null
            val numeric = text.filter(Char::isDigit)
            if (numeric.length != enclosedHoles.size) return null
            for ((index, count) in enclosedHoles.withIndex()) {
                val digit = numeric[index]
                val compatible = when (count) {
                    // Some fonts leave a loop open. Only an observed enclosure constrains OCR.
                    0 -> true
                    1 -> digit in "04689"
                    2 -> digit == '8'
                    else -> false
                }
                if (!compatible) return null
            }
            return region.copy(text = numeric[0] + separator.toString() + numeric.drop(1))
        }
    }

    private data class Box(val l: Int, val t: Int, val r: Int, val b: Int) {
        val width get() = r - l
        val height get() = b - t
        val cx get() = (l + r) * 0.5
        val cy get() = (t + b) * 0.5
        fun union(other: Box) = Box(minOf(l, other.l), minOf(t, other.t), maxOf(r, other.r), maxOf(b, other.b))
    }

    private fun Token.box() = Box(left, top, right, bottom)
    private data class Caption(val source: Token, val area: Box)
    private data class Point(val x: Double, val y: Double)

    private class Axes(angle: Float) {
        private val sin = sin(Math.toRadians(angle.toDouble()))
        private val cos = cos(Math.toRadians(angle.toDouble()))
        fun of(x: Double, y: Double) = Point(x * cos + y * sin, y * cos - x * sin)
        fun imageY(x: Double, y: Double) = (y + x * sin) / cos
    }

    /**
     * Only readable, vertically separated fuel captions can trigger pixel reads.
     * Existing exact text is left to the normal association path.
     */
    fun find(
        width: Int,
        height: Int,
        tokens: List<Token>,
        pixels: (x: Int, y: Int, w: Int, h: Int) -> IntArray,
    ): List<Tile> {
        if (width !in 1..MAX_SIDE || height !in 1..MAX_SIDE || tokens.size !in 2..512) return emptyList()
        val valid = tokens.filter {
            it.left in 0 until width && it.right in it.left + 1..width &&
                it.top in 0 until height && it.bottom in it.top + 1..height &&
                it.text.length in 1..256
        }.distinct()
        val named = valid.filter {
            it.height in 14..124 && abs(it.angle) <= 9f && !priceMark.containsMatchIn(it.text) &&
                caption.find(FuelBoardOcr.normalize(it.text))?.range?.first == 0 &&
                FuelBoardOcr.isFuelLabel(it.text)
        }
        val anchors = named.filterNot { part ->
            named.any { parent -> parent != part && parent.text.length > part.text.length &&
                parent.left <= part.left + 3 && parent.right >= part.right - 3 &&
                parent.top <= part.top + 3 && parent.bottom >= part.bottom - 3 }
        }.sortedBy { it.cy }
        if (anchors.size !in 2..MAX_ROWS) return emptyList()
        val size = median(anchors.map { it.height.toDouble() })
        val angle = median(anchors.map { it.angle.toDouble() }).toFloat()
        val axis = Axes(angle)
        // A row of amounts beside fuel words can also be a meter reading in litres.
        if (valid.none { it.bottom <= anchors.first().top + size * 0.12 &&
                offerTitle.containsMatchIn(FuelBoardOcr.normalize(it.text))
            }) return emptyList()
        if (anchors.any { abs(it.angle - angle) > 3.5f } ||
            anchors.maxOf { axis.of(it.left.toDouble(), it.cy).x } -
            anchors.minOf { axis.of(it.left.toDouble(), it.cy).x } > size * 1.2 ||
            anchors.zipWithNext().any { (a, b) -> b.cy - a.cy < size * 1.07 } ||
            FuelBoardOcr.associate(valid).nonOfferDocument
        ) return emptyList()

        val captions = anchors.map { anchor ->
            val tail = valid.filter { token ->
                token.top >= anchor.bottom - size * 0.04 && (token.top - anchor.bottom).toDouble() in -2.0..size * 0.92 &&
                    abs(token.left - anchor.left) <= size &&
                    qualifier.matches(FuelBoardOcr.normalize(token.text))
            }.minByOrNull { it.top }
            Caption(anchor, if (tail == null) anchor.box() else anchor.box().union(tail.box()))
        }
        val ys = captions.map { axis.of(it.area.cx, it.area.cy).y }
        val matches = captions.mapIndexedNotNull { index, c ->
            val bandTop = maxOf(ys[index] - size * 2.30, ys.getOrNull(index - 1)?.let { (it + ys[index]) * 0.5 }
                ?: Double.NEGATIVE_INFINITY)
            val bandBottom = minOf(ys[index] + size * 2.30, ys.getOrNull(index + 1)?.let { (it + ys[index]) * 0.5 }
                ?: Double.POSITIVE_INFINITY)
            val l = (c.area.r + size * 0.12).roundToInt()
            if (width - l < size * 2) return@mapIndexedNotNull null
            val t = minOf(axis.imageY(l.toDouble(), bandTop), axis.imageY(width.toDouble(), bandTop)).toInt()
            val b = maxOf(axis.imageY(l.toDouble(), bandBottom), axis.imageY(width.toDouble(), bandBottom)).roundToInt()
            val box = Box(l, t.coerceAtLeast(0), width, b.coerceAtMost(height))
            if (box.height <= 0 || box.width * box.height > MAX_RECT) return@mapIndexedNotNull null
            val patch = Patch.create(box, pixels(l, box.t, box.width, box.height)) ?: return@mapIndexedNotNull null
            patch.detect(c.source, axis, bandTop, bandBottom, size)
        }
        val families = matches.map { a -> matches.filter { a == it || a.matches(it) } }.distinct().filter { family ->
            family.size >= 2 && family.indices.all { i -> (i + 1 until family.size).all { j ->
                family[i].matches(family[j])
            } }
        }
        val support = families.maxOfOrNull(List<Display>::size) ?: return emptyList()
        val family = families.singleOrNull { it.size == support } ?: return emptyList()
        val admitted = family.filterNot { display ->
            val b = display.tile.region.box()
            valid.any { t -> t != display.tile.anchor && t.right >= b.l &&
                t.left <= b.r + b.height * 0.95 && t.cy in b.t.toDouble()..b.b.toDouble() &&
                adjacentNonPrice.containsMatchIn(FuelBoardOcr.normalize(t.text))
            }
        }
        if (admitted.size < 2) return emptyList()
        return admitted.mapNotNull { display ->
            val tile = display.tile
            val box = tile.region.box()
            tile.takeUnless { valid.any { existing ->
                existing.cx in box.l.toDouble()..box.r.toDouble() &&
                    existing.cy in box.t.toDouble()..box.b.toDouble() && exactPrice.matches(existing.text.trim())
            } }
        }
    }

    private data class Display(
        val tile: Tile,
        val left: Double,
        val top: Double,
        val footprint: Double,
        val step: Double,
        val dot: Double,
    ) {
        fun matches(other: Display) =
            abs(top - other.top) > footprint * 0.72 &&
                abs(left - other.left) <= maxOf(footprint, other.footprint) * 0.37 &&
                abs(footprint - other.footprint) <= footprint * 0.17 &&
                abs(step - other.step) <= step * 0.15 && abs(dot - other.dot) <= dot * 0.22
    }

    private data class Particle(val box: Box, val area: Int, val id: Int)
    private data class Spot(val particle: Particle, val x: Double, val y: Double)
    private data class Grid(val columns: List<Double>, val rows: List<Double>, val lit: Set<Pair<Int, Int>>)

    private fun median(numbers: List<Double>): Double = numbers.sorted()[numbers.size / 2]

    private fun levels(values: List<Double>, tolerance: Double): List<Double> {
        val found = mutableListOf<Double>()
        var sum = 0.0
        var n = 0
        for (value in values.sorted()) {
            if (n > 0 && value - sum / n > tolerance) {
                found += sum / n
                sum = 0.0
                n = 0
            }
            sum += value
            n++
        }
        if (n > 0) found += sum / n
        return found
    }

    private class Patch(val box: Box, val ink: IntArray) {
        fun detect(anchor: Token, axis: Axes, top: Double, bottom: Double, labelHeight: Double): Display? {
            val particles = particles() ?: return null
            val spots = particles.mapNotNull {
                val p = axis.of(it.box.cx, it.box.cy)
                if (p.y !in top..bottom) null else Spot(it, p.x, p.y)
            }
            val round = spots.filter {
                val b = it.particle.box
                b.width in 4..34 && b.height in 4..34 && b.width.toDouble() / b.height in 0.78..1.28 &&
                    it.particle.area.toDouble() / (b.width * b.height) in 0.50..0.92
            }
            if (round.size !in 15..164) return null
            val dot = median(round.map { (it.particle.box.width + it.particle.box.height) * 0.5 })
            val dots = round.filter {
                val b = it.particle.box
                b.width.toDouble() in dot * 0.76..dot * 1.22 && b.height.toDouble() in dot * 0.76..dot * 1.22
            }
            if (dots.size < 15 || dots.size < round.size * 0.7) return null
            val vertical = levels(dots.map(Spot::y), dot * 0.56)
            if (vertical.size !in 5..9) return null
            val yGaps = vertical.zipWithNext { a, b -> b - a }
            val pitchY = median(yGaps)
            val footprint = vertical.last() - vertical.first() + dot
            if (pitchY / dot !in 1.2..2.8 || yGaps.any { abs(it - pitchY) > pitchY * 0.21 } ||
                footprint !in labelHeight * 0.60..labelHeight * 4.2
            ) return null
            val horizontal = levels(dots.map(Spot::x), dot * 0.54)
            val xGaps = horizontal.zipWithNext { a, b -> b - a }
            val close = xGaps.filter { it in dot * 0.97..dot * 1.96 }
            if (close.size < 4) return null
            val pitchX = median(close)
            if (pitchX / pitchY !in 0.52..1.24) return null
            val groups = mutableListOf<MutableList<Double>>()
            for (x in horizontal) {
                val last = groups.lastOrNull()
                if (last == null || x - last.last() > pitchX * 1.48) groups.add(mutableListOf(x))
                else last += x
            }
            if (groups.size !in 3..4 || groups.any { it.size !in 2..7 }) return null
            val grids = groups.map { xs ->
                val points = dots.filter { spot -> spot.x in xs.first() - dot * 0.38..xs.last() + dot * 0.38 }
                val occupied = points.map { spot ->
                    val x = xs.indices.minBy { abs(xs[it] - spot.x) }
                    val y = vertical.indices.minBy { abs(vertical[it] - spot.y) }
                    x to y
                }.toSet()
                if (occupied.size != points.size || occupied.size < vertical.size + 2 ||
                    occupied.map { it.second }.toSet().size != vertical.size ||
                    occupied.none { it.first > 0 && it.second < vertical.lastIndex - 1 } ||
                    xs.zipWithNext().any { (a, b) -> abs(b - a - pitchX) > pitchX * 0.25 }
                ) return null
                Grid(xs, vertical, occupied)
            }
            val decimal = spots.singleOrNull { s ->
                val p = s.particle
                val a = p.box
                s !in dots && s.x in groups[0].last() + dot..groups[1].first() - dot &&
                    s.y in vertical.last() - pitchY * 0.36..vertical.last() + pitchY * 0.57 &&
                    a.width.toDouble() in dot * 1.18..dot * 2.5 && a.height.toDouble() in dot * 1.14..dot * 2.8 &&
                    a.height.toDouble() / a.width in 0.74..1.9 &&
                    p.area / (a.width * a.height).toDouble() >= 0.53
            } ?: return null
            val left = horizontal.first()
            val right = horizontal.last()
            if (spots.any { s -> s !in dots && s != decimal && s.x in left - dot..right + dot &&
                    s.y in vertical.first() - dot..vertical.last() + dot && s.particle.area > dot * dot * 0.51 &&
                    s.particle.box.width <= dot * 4
                }) return null
            val extent = (dots + decimal).map { it.particle.box }.reduce(Box::union)
            if (extent.l <= box.l || extent.r >= box.r || extent.t <= box.t || extent.b >= box.b) return null
            val tile = render(anchor, extent, grids, decimal.particle)
            return Display(tile, left, vertical.first(), footprint, pitchY, dot)
        }

        private fun particles(): List<Particle>? {
            val queue = IntArray(ink.size)
            val found = mutableListOf<Particle>()
            var id = 1
            for (start in ink.indices) {
                if (ink[start] != 1) continue
                id++
                queue[0] = start
                ink[start] = id
                var head = 0
                var tail = 1
                var l = box.width
                var t = box.height
                var r = 0
                var b = 0
                while (head < tail) {
                    val at = queue[head++]
                    val x = at % box.width
                    val y = at / box.width
                    l = minOf(l, x)
                    t = minOf(t, y)
                    r = maxOf(r, x + 1)
                    b = maxOf(b, y + 1)
                    for (v in maxOf(0, y - 1)..minOf(box.height - 1, y + 1)) {
                        for (u in maxOf(0, x - 1)..minOf(box.width - 1, x + 1)) {
                            val next = v * box.width + u
                            if (ink[next] != 1) continue
                            ink[next] = id
                            queue[tail++] = next
                        }
                    }
                }
                if (tail >= 8) found += Particle(Box(box.l + l, box.t + t, box.l + r, box.t + b), tail, id)
                if (found.size > 260) return null
            }
            return found
        }

        private fun render(anchor: Token, extent: Box, grids: List<Grid>, mark: Particle): Tile {
            val rowCount = grids.first().rows.size
            val step = minOf(10, 63 / rowCount, 180 / grids.sumOf { it.columns.size })
            val glyphWidths = grids.map { it.columns.size * step }
            val span = glyphWidths.sum() + 12 * grids.size + step
            val yStart = 65 - step * (rowCount - 1)
            val radius = (step + 1) / 2
            // Four wide digits leave less than a dot at each side. Never draw a dot across the left edge.
            var xStart = maxOf(radius, (TILE_WIDTH - span) / 2)
            val target = IntArray(TILE_WIDTH * TILE_HEIGHT) { WHITE }
            fun paint(x: Int, y: Int) {
                target[y * TILE_WIDTH + x] = BLACK
            }
            for ((i, grid) in grids.withIndex()) {
                if (i == 1) {
                    val b = mark.box
                    val markWidth = step + 1
                    val markHeight = (markWidth * b.height.toDouble() / b.width).roundToInt()
                    for (v in 0 until markHeight) for (u in 0 until markWidth) {
                        val y = b.t + v * b.height / markHeight - box.t
                        val x = b.l + u * b.width / markWidth - box.l
                        if (ink[y * box.width + x] == mark.id) paint(xStart + u, 70 - markWidth + v)
                    }
                    xStart += 16
                }
                for ((x, y) in grid.lit) {
                    val px = xStart + x * step
                    val py = yStart + y * step
                    for (v in -radius..radius) for (u in -radius..radius) {
                        if (abs(u) + abs(v) < 2 * radius) paint(px + u, py + v)
                    }
                }
                xStart += glyphWidths[i] + 10
            }
            val region = Token("", extent.l, extent.t, extent.r, extent.b, anchor.angle)
            val separator = if (mark.box.height > mark.box.width * 1.12) ',' else '.'
            return Tile(anchor, region, TILE_WIDTH, TILE_HEIGHT, target, separator, grids.map(::holes))
        }

        companion object {
            fun create(box: Box, argb: IntArray): Patch? {
                if (argb.size != box.width * box.height) return null
                val ink = IntArray(argb.size)
                val histogram = IntArray(256)
                var sum = 0
                for (i in argb.indices) {
                    val color = argb[i]
                    val y = ((color ushr 16 and 255) * 77 + (color ushr 8 and 255) * 150 + (color and 255) * 29) ushr 8
                    ink[i] = y
                    histogram[y]++
                    sum += y
                }
                fun percentile(rank: Int): Int {
                    var seen = 0
                    for (k in histogram.indices) {
                        seen += histogram[k]
                        if (seen > rank) return k
                    }
                    return 255
                }
                if (percentile(argb.size * 99 / 100) - percentile(argb.size / 5) < 40) return null
                var left = 0
                var total = 0
                var best = 0.0
                var threshold = 0
                for (level in histogram.indices) {
                    left += histogram[level]
                    total += level * histogram[level]
                    val rest = ink.size - left
                    if (left == 0 || rest == 0) continue
                    val difference = total.toDouble() / left - (sum - total).toDouble() / rest
                    val score = difference * difference * left * rest
                    if (score > best) {
                        best = score
                        threshold = level
                    }
                }
                val lit = ink.count { it > threshold }
                if (lit < 50 || lit > ink.size * 0.30) return null
                for (i in ink.indices) ink[i] = if (ink[i] > threshold) 1 else 0
                return Patch(box, ink)
            }
        }
    }

    /** Count enclosed spaces between the lit cells before rendering or recognizing the glyph. */
    private fun holes(grid: Grid): Int {
        val width = grid.columns.size + 2
        val height = grid.rows.size + 2
        val board = BooleanArray(width * height)
        for ((x, y) in grid.lit) board[(y + 1) * width + x + 1] = true
        val unseen = board.indices.filterNot { board[it] }.toMutableSet()
        val queue = ArrayDeque<Int>()
        var cavities = -1
        while (unseen.isNotEmpty()) {
            queue.add(unseen.first())
            unseen.remove(queue.last())
            cavities++
            while (queue.isNotEmpty()) {
                val cell = queue.removeFirst()
                val x = cell % width
                val y = cell / width
                if (x > 0 && unseen.remove(cell - 1)) queue.add(cell - 1)
                if (x + 1 < width && unseen.remove(cell + 1)) queue.add(cell + 1)
                if (y > 0 && unseen.remove(cell - width)) queue.add(cell - width)
                if (y + 1 < height && unseen.remove(cell + width)) queue.add(cell + width)
            }
        }
        return cavities
    }
}
