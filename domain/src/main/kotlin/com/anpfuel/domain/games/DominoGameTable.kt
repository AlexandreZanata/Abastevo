package com.anpfuel.domain.games

import kotlin.math.abs

data class DominoBox(val x: Float, val y: Float, val width: Float, val height: Float) {
    val right: Float get() = x + width
    val bottom: Float get() = y + height
    val centerX: Float get() = x + width / 2
    val centerY: Float get() = y + height / 2
}

/** A tile as it lies on the table: [first] is the number of its left or upper half. */
data class DominoPiece(val box: DominoBox, val first: Int, val second: Int)

/** [half] is the side of half a tile. [pieces] has the order of the chain; [places] are the free places of the open ends. */
data class DominoLayout(val half: Float, val pieces: List<DominoPiece>, val places: Map<DominoEnd, DominoBox>)

/** Where things are on the table of 412 units (B-BR-GAME-07), as on the approved page. y counts from the top of the table. */
object DominoTable {
    /** The lettering stands between the chain and the line; without it all that is below [TITLE_TOP] stands [TITLE] higher. */
    const val TITLE = 44f
    const val BOARD = 582f
    const val TITLE_TOP = 356f
    const val LINE_TOP = 400f
    const val LINE_HEIGHT = 22f
    const val PHONE_TEXT_TOP = 78f

    /** The room of the chain, between the words about the phone and the lettering. */
    const val TOP = 104f
    const val BOTTOM = 353f
    const val PLACE = 48f

    /** The pictures of the tray and of its front board, with their shadows, and the bed with the gold line. */
    val TRAY = DominoBox(-3.52f, 431.5f, 419.04f, 201.96f)
    val LIP = DominoBox(-3.52f, 576.22f, 419.04f, 57.24f)
    val BED = DominoBox(18.08f, 454.18f, 375.84f, 140.4f)

    private const val CENTER = 206f
    private const val REACH = 196f
    private const val GAP = 4f
    private const val HAND_WIDTH = 366f
    private const val HAND_BOTTOM = 592.72f
    private const val HAND_TOP = 445f
    private const val PHONE_WIDTH = 384f
    private const val ONE_ROW = 10
    private const val ROW_GAP = 8f
    private const val LEAST_PITCH = 36f

    /**
     * One size of the chain. [y] is the middle of the row of the first tile. [corner] is where a tile that turns beside a
     * double starts, in half units of a tile from the middle of the row: level with the row, as on the approved page, or
     * with the lower half of the double, which leaves more air for the doubles of the next row.
     */
    private class Plan(val half: Float, val y: Float, val corner: Int) {
        val limit = (2 * REACH / half).toInt()

        fun box(x: Int, y: Int, width: Int, height: Int) =
            DominoBox(CENTER + x * half / 2, this.y + y * half / 2, width * half / 2, height * half / 2)
    }

    /**
     * From large to small. The last one takes every chain of 28 tiles. Two sizes give the upper arm and then the lower arm a
     * row more than the other.
     */
    private val plans = listOf(
        Plan(36f, 257f, -1), Plan(31f, 228f, 0), Plan(26f, 228f, 0), Plan(22f, 260f, 0), Plan(21f, 197f, 0), Plan(17f, 228.5f, 0),
    )

    /**
     * The first size with room for the chain and both free places. A tile keeps its place while the size stays the same,
     * because its place depends only on the tiles between it and the start.
     */
    fun layout(chain: List<DominoLink>, start: Int): DominoLayout {
        val first = chain.getOrNull(start)
            ?: return DominoLayout(plans[0].half, emptyList(), mapOf(DominoEnd.RIGHT to plans[0].box(-2, -2, 4, 4).inset()))
        var (layout, fits) = layout(plans[0], chain, start, first)
        for (plan in plans.drop(1)) if (!fits) layout(plan, chain, start, first).let { layout = it.first; fits = it.second }
        return layout
    }

    private fun layout(plan: Plan, chain: List<DominoLink>, start: Int, first: DominoLink): Pair<DominoLayout, Boolean> {
        val edge = if (first.isDouble) 1 else 2
        val left = Arm(plan, -1, edge)
        for (i in start - 1 downTo 0) left.add(chain[i].right, chain[i].left)
        val right = Arm(plan, 1, edge)
        for (i in start + 1..chain.lastIndex) right.add(chain[i].left, chain[i].right)
        val places = mapOf(DominoEnd.LEFT to left.place(), DominoEnd.RIGHT to right.place())
        val opening = if (first.isDouble) plan.box(-1, -2, 2, 4) else plan.box(-2, -1, 4, 2)
        val pieces = left.pieces.reversed() + DominoPiece(opening, first.left, first.right) + right.pieces
        return DominoLayout(plan.half, pieces, places) to (left.fits && right.fits && isAiry(pieces, plan.half / 2))
    }

    /** Tiles that are not neighbours keep [air] between them, so the line of play is clear. */
    private fun isAiry(pieces: List<DominoPiece>, air: Float): Boolean {
        for (i in pieces.indices) for (j in i + 2..pieces.lastIndex) {
            val a = pieces[i].box
            val b = pieces[j].box
            if (a.x - b.right < air && b.x - a.right < air && a.y - b.bottom < air && b.y - a.bottom < air) return false
        }
        return true
    }

    /**
     * The tiles on one side of the start, counted in half units of a tile from its middle. A row goes on while two halves
     * are free. A double lies across and takes one of them, so the next tile can still turn beside it. The tile that does
     * not fit turns: the right arm goes up, the left arm goes down, and the next row runs back. A tile in a corner lies like
     * any other, also a double.
     */
    private class Arm(private val plan: Plan, private val side: Int, edge: Int) {
        val pieces = ArrayList<DominoPiece>()
        var fits = true
            private set
        private var x = edge * side
        private var y = 0
        private var way = side
        private var isAfterDouble = false
        private var isAfterTurn = false
        private val isUp = side > 0

        private val hasRoom get() = way * x + 4 <= plan.limit

        fun add(near: Int, far: Int) {
            if (hasRoom) {
                val isAcross = near == far && !isAfterTurn
                val length = if (isAcross) 2 else 4
                val box = row(length, if (isAcross) 4 else 2)
                put(box, box, near, far, way > 0)
                x += way * length
                isAfterDouble = isAcross
                isAfterTurn = false
            } else {
                put(turn(), turnRoom(), near, far, !isUp)
                y += -side * (turnStart + 5)
                x = column + way
                way = -way
                isAfterDouble = false
                isAfterTurn = true
            }
        }

        private fun put(box: DominoBox, room: DominoBox, near: Int, far: Int, isNearFirst: Boolean) {
            need(room)
            pieces += if (isNearFirst) DominoPiece(box, near, far) else DominoPiece(box, far, near)
        }

        /** The free place where the next tile goes, a little inside that room and never less than [PLACE] long. */
        fun place(): DominoBox {
            if (!hasRoom) return turnRoom().also(::need).inset()
            val box = row(4, 2).also(::need)
            val width = maxOf(box.width - 2 * GAP, PLACE)
            if (isAfterTurn) {
                // The tile that turned touches this place from the side where the row came from.
                val height = minOf(PLACE, (if (isUp) box.bottom - TOP else BOTTOM - box.y) - GAP)
                return DominoBox(if (way > 0) box.x + GAP else box.right - GAP - width, if (isUp) box.bottom - GAP - height else box.y + GAP, width, height)
            }
            val top = (box.centerY - PLACE / 2).coerceIn(TOP, BOTTOM - PLACE)
            return DominoBox(box.x + GAP, top, box.width - 2 * GAP, PLACE)
        }

        private fun need(room: DominoBox) {
            if (room.y < TOP || room.bottom > BOTTOM) fits = false
        }

        private fun row(length: Int, thickness: Int) = plan.box(minOf(x, x + way * length), y - thickness / 2, length, thickness)

        private val turnStart get() = if (isAfterDouble) plan.corner else 1
        private val column get() = if (isAfterDouble) x + way else x - way
        private fun turn() = plan.box(column - 1, if (isUp) y - turnStart - 4 else y + turnStart, 2, 4)

        /** Long enough for a free place, so a small size does not leave and come back. */
        private fun turnRoom(): DominoBox {
            val box = turn()
            val length = maxOf(box.height, PLACE)
            return DominoBox(box.x, if (isUp) box.bottom - length else box.y, box.width, length)
        }
    }

    private fun DominoBox.inset(): DominoBox {
        val long = maxOf(height - 2 * GAP, PLACE)
        return DominoBox(x, centerY - long / 2, width, long)
    }

    /** The end whose free place was touched. Up to 32 units from its middle count too; the nearer one wins. */
    fun placeAt(layout: DominoLayout, x: Float, y: Float): DominoEnd? = layout.places.entries
        .filter { (_, box) -> abs(x - box.centerX) <= maxOf(box.width / 2, 32f) && abs(y - box.centerY) <= maxOf(box.height / 2, 32f) }
        .minByOrNull { (_, box) -> (x - box.centerX) * (x - box.centerX) + (y - box.centerY) * (y - box.centerY) }?.key

    /**
     * The tiles of the player in the tray, before those that fit rise by [handRise]. Up to ten stand in one row, because
     * they are still larger than in two; from eleven to 21 the upper row comes first.
     */
    fun hand(count: Int): List<DominoBox> {
        val half = when {
            count <= 6 -> 54f
            count == 7 -> 49f
            count == 8 -> 43f
            count == 9 -> 38f
            count <= ONE_ROW -> 34f
            else -> 30f
        }
        val lower = if (count > ONE_ROW) count / 2 else count
        val pitch = minOf((HAND_WIDTH - half) / (count - lower - 1).coerceAtLeast(lower - 1), half + 12).coerceAtLeast(LEAST_PITCH)
        return handRow(count - lower, half, pitch, HAND_BOTTOM - 2 * half - ROW_GAP) + handRow(lower, half, pitch, HAND_BOTTOM)
    }

    private fun handRow(count: Int, half: Float, pitch: Float, bottom: Float): List<DominoBox> {
        val left = CENTER - (pitch * (count - 1) + half) / 2
        return List(count) { DominoBox(left + pitch * it, bottom - 2 * half, half, 2 * half) }
    }

    fun handRise(count: Int): Float = if (count > ONE_ROW) ROW_GAP else 22f

    /** The nearest tile of the hand. Every one takes at least 36 units across, and the row has the whole height of the tray. */
    fun handAt(count: Int, x: Float, y: Float): Int? {
        val boxes = hand(count)
        if (boxes.isEmpty() || y < HAND_TOP || y > LIP.bottom) return null
        val isUpper = y < boxes.last().y - ROW_GAP / 2
        return boxes.indices.filter { count <= ONE_ROW || (boxes[it].y < boxes.last().y) == isUpper }
            .minByOrNull { abs(x - boxes[it].centerX) }?.takeIf { abs(x - boxes[it].centerX) <= LEAST_PITCH }
    }

    /** The closed tiles of the phone, 1 to 21 in one row; they get smaller from the eleventh on. */
    fun phoneHand(count: Int): List<DominoBox> {
        val pitch = minOf(38f, PHONE_WIDTH / count)
        val half = minOf(28f, pitch - 2)
        val left = CENTER - (pitch * (count - 1) + half) / 2
        return List(count) { DominoBox(left + pitch * it, 48 - half, half, 2 * half) }
    }
}
