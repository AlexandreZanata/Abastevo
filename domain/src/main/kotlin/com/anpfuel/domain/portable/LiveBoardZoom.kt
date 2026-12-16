package com.anpfuel.domain.portable

import kotlin.math.abs
import kotlin.math.max
import kotlin.math.min

/**
 * Camera zoom while the contributor aims at the price board (B-BR-PC02 live
 * framing). It only decides how far the preview zooms; it never takes the
 * photo and never reads a price.
 */
object LiveBoardZoom {
    /** Share of the frame the board's larger side should cover. */
    const val TARGET_FILL = 0.8
    /** Farthest board edge allowed from the centre, as a share of the half frame. */
    const val EDGE_LIMIT = 0.95
    /** Same ceiling as the review screen's zoom; digital zoom beyond it only blurs the evidence. */
    const val MAX_RATIO = 5.0
    const val WIDE_RATIO = 1.0
    /** Relative change below which the zoom stays where it is. */
    const val HYSTERESIS = 0.15
    /** Consecutive analyses that must show the board before the zoom moves. */
    const val CONFIRM_ANALYSES = 2
    /** Consecutive analyses without a board before the zoom returns to wide. */
    const val RELEASE_ANALYSES = 6

    /** Board rectangle as fractions (0..1) of the analysed frame. */
    data class Board(val left: Double, val top: Double, val right: Double, val bottom: Double) {
        init {
            require(left >= 0 && top >= 0 && right <= 1 && bottom <= 1 && left < right && top < bottom) { "zoom.board" }
        }

        /** Map the CameraX sensor crop into the upright coordinates emitted by OCR. */
        fun rotated(degrees: Int): Board = when (degrees) {
            0 -> this
            90 -> Board(1 - bottom, left, 1 - top, right)
            180 -> Board(1 - right, 1 - bottom, 1 - left, 1 - top)
            270 -> Board(top, 1 - right, bottom, 1 - left)
            else -> throw IllegalArgumentException("zoom.rotation")
        }

        fun inViewport(crop: Board): Board? {
            fun x(edge: Double) = ((edge - crop.left) / (crop.right - crop.left)).coerceIn(0.0, 1.0)
            fun y(edge: Double) = ((edge - crop.top) / (crop.bottom - crop.top)).coerceIn(0.0, 1.0)
            return if (overlaps(crop)) Board(x(left), y(top), x(right), y(bottom)) else null
        }

        internal fun overlaps(other: Board): Boolean =
            left < other.right && right > other.left && top < other.bottom && bottom > other.top

        internal fun union(other: Board) =
            Board(min(left, other.left), min(top, other.top), max(right, other.right), max(bottom, other.bottom))
    }

    /** Only compare sightings made at the same lens setting, never across zoom transitions. */
    data class State(val ratio: Double, val seen: Int = 0, val missed: Int = 0, val previous: Board? = null)

    /**
     * Next zoom after one analysis read at [State.ratio]. [minRatio] and [maxRatio] are the
     * device's zoom range.
     */
    fun next(state: State, board: Board?, minRatio: Double, maxRatio: Double): State {
        val wide = max(WIDE_RATIO, minRatio).coerceAtMost(maxRatio)
        val ceiling = min(maxRatio, MAX_RATIO).coerceAtLeast(wide)
        if (board == null) {
            val missed = min(state.missed + 1, RELEASE_ANALYSES)
            return State(if (missed >= RELEASE_ANALYSES) wide else state.ratio, seen = 0, missed = missed)
        }
        val previous = state.previous?.takeIf { it.overlaps(board) }
        val seen = if (previous == null) 1 else min(state.seen + 1, CONFIRM_ANALYSES)
        val held = State(state.ratio, seen = seen, previous = board)
        if (previous == null || seen < CONFIRM_ANALYSES) return held

        // A single missed name or outer price column must not crop it out of the next photo.
        val frame = previous.union(board)
        val fill = max(frame.right - frame.left, frame.bottom - frame.top)
        val extent = 2 * maxOf(abs(frame.left - 0.5), abs(frame.right - 0.5),
            abs(frame.top - 0.5), abs(frame.bottom - 0.5))
        val target = (state.ratio * min(TARGET_FILL / fill, EDGE_LIMIT / extent)).coerceIn(wide, ceiling)
        val atBound = target == wide || target == ceiling
        val restoresMargin = extent > EDGE_LIMIT && target < state.ratio
        val moves = abs(target - state.ratio) / state.ratio > HYSTERESIS || atBound || restoresMargin
        return if (moves && target != state.ratio) State(target) else held
    }
}
