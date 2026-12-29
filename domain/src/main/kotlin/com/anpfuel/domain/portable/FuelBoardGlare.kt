package com.anpfuel.domain.portable

import kotlin.math.abs

/** Local contrast for faded mechanical cards. No price, grade or glyph is supplied by this filter. */
object FuelBoardGlare {
    // Only for small photos. Bound the scratch image and the connected-component search separately.
    const val MAX_PIXELS = 1_000_000
    private const val MAX_CARD = 192
    private class Card(val left: Int, val top: Int, val width: Int, val height: Int)
    private fun gray(c: Int) = minOf(c shr 16 and 255, c shr 8 and 255, c and 255)

    /** Mutates a private copy only after finding one aligned stack of similarly sized white cards. */
    fun restore(width: Int, height: Int, pixels: IntArray): Boolean {
        if (width !in 1..2048 || height !in 1..2048 || width * height > MAX_PIXELS || pixels.size != width * height) {
            return false
        }
        val cards = mutableListOf<Card>()
        val bright = BooleanArray(pixels.size) { gray(pixels[it]) > 180 }
        val pending = IntArray(minOf(pixels.size, 65536))
        val side = maxOf(width, height)
        for (start in pixels.indices) {
            if (!bright[start]) continue
            bright[start] = false
            pending[0] = start
            var size = 1
            var count = 0
            var left = width
            var right = 0
            var top = height
            var bottom = 0
            while (size > 0) {
                val i = pending[--size]
                val x = i % width
                val y = i / width
                count++
                left = minOf(left, x)
                right = maxOf(right, x + 1)
                top = minOf(top, y)
                bottom = maxOf(bottom, y + 1)
                for (v in maxOf(0, y - 1)..minOf(height - 1, y + 1)) {
                    for (u in maxOf(0, x - 1)..minOf(width - 1, x + 1)) {
                        val neighbor = v * width + u
                        if (!bright[neighbor]) continue
                        if (size == pending.size) return false
                        pending[size++] = neighbor
                        bright[neighbor] = false
                    }
                }
            }
            val w = right - left
            val h = bottom - top
            if (h !in maxOf(18, side / 50)..minOf(MAX_CARD, side / 5) ||
                w.toDouble() / h !in 1.45..3.2 || count.toDouble() / (w * h) !in 0.30..0.95
            ) continue
            if (cards.size == 7) return false
            // Trim reflections extending into the border before dividing the mechanical cells.
            val middle = top + h / 6 until bottom - h / 6
            val cols = (left until right).filter { x ->
                middle.count { gray(pixels[it * width + x]) > 165 } > middle.count() * 0.19
            }
            if (cols.size < w * 0.4) continue
            val span = cols.first()..cols.last()
            val rows = (top until bottom).filter { y ->
                span.count { gray(pixels[y * width + it]) > 165 } > span.count() * 0.34
            }
            if (rows.size < h * 0.4) continue
            cards += Card(cols.first(), rows.first(), span.count(), rows.last() - rows.first() + 1)
        }
        if (cards.size < 3) return false
        val first = cards.first()
        if (cards.any { abs(it.left - first.left) > first.height / 2 ||
                abs(it.width - first.width) > first.width / 3 || abs(it.height - first.height) > first.height / 3
            } || cards.zipWithNext().any { (a, b) -> b.top < a.top + a.height }
        ) return false
        var changed = false
        for (card in cards) {
            val pad = card.height / 10
            val h = card.height - 2 * pad
            val start = (card.top + pad) * width + card.left
            val patch = IntArray(h * card.width)
            var x = 0
            for (digit in 0..2) {
                val w = card.width / 3 + if (digit < card.width % 3) 1 else 0
                if (w < 8 || !stretchCell(pixels, start + x, width, w, h, patch, x, card.width)) break
                x += w
            }
            // If one digit lacks contrast, keep the entire original card.
            if (x != card.width) continue
            for (y in 0 until h) patch.copyInto(pixels, start + width * y, card.width * y, card.width * (y + 1))
            changed = true
        }
        return changed
    }

    private fun stretchCell(
        pixels: IntArray, start: Int, stride: Int, w: Int, h: Int, patch: IntArray, x: Int, patchWidth: Int,
    ): Boolean {
        var cell = IntArray(w * h) { gray(pixels[start + (it / w) * stride + it % w]) }
        // Smooth sensor noise without borrowing contrast from adjacent digits.
        repeat(2) {
            cell = IntArray(cell.size) { i ->
                val above = cell[if (i >= w) i - w else i]
                val below = cell[if (i + w < cell.size) i + w else i]
                val left = cell[if (i % w > 0) i - 1 else i]
                val right = cell[if (i % w + 1 < w) i + 1 else i]
                (4 * cell[i] + above + below + left + right + 4) / 8
            }
        }
        val levels = IntArray((w - 3) * h) { cell[(it / (w - 3)) * w + it % (w - 3) + 2] }
        levels.sort()
        val low = levels[levels.size * 32 / 100]
        val range = levels[levels.size * 91 / 100] - low
        if (range < 20) return false
        for (i in cell.indices) {
            val v = if (i % w in 2 until w - 1) ((cell[i] - low) * 255 / range).coerceIn(0, 255) else 255
            patch[(i / w) * patchWidth + x + i % w] = -0x1000000 or (v * 0x10101)
        }
        return true
    }
}
