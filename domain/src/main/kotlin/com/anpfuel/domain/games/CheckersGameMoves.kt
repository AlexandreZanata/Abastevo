package com.anpfuel.domain.games

/**
 * The legal moves of one position (B-BR-GAME-40), in buffers that the search fills again and again. Bit 8 * row + column
 * of a board is one square. Moves come by starting square, then far left, far right, near left, near right.
 *
 * With [ways] it also writes every way with its squares; without it, ways that start, end and take the same are one move.
 */
internal class CheckersMoves(private val ways: MutableList<CheckersMove>? = null) {
    var size = 0
        private set
    var from = IntArray(48)
        private set
    var to = IntArray(48)
        private set
    var taken = LongArray(48)
        private set

    private var foe = 0L
    private var empty = 0L
    private var most = 0
    private val landings = IntArray(32)
    private val passed = IntArray(32)

    fun fill(own: Long, foe: Long, kings: Long, up: Boolean) {
        if (!captures(own, foe, kings)) steps(own, foe, kings, up)
    }

    /** The captures that take the most pieces; false when there is none. */
    fun captures(own: Long, foe: Long, kings: Long): Boolean {
        size = 0
        most = 1
        this.foe = foe
        val free = DARK and (own or foe).inv()
        var able = own and kings
        for (way in 0..3) able = able or (own and step(step(free, way) and foe, way))
        while (able != 0L) {
            val piece = able and -able
            able = able xor piece
            empty = free or piece
            pass(piece.countTrailingZeroBits(), piece, kings and piece != 0L, 0L, 0)
        }
        return size > 0
    }

    /** The passed pieces stay on the board until the end, so they stop a second passage. */
    private fun pass(from: Int, at: Long, king: Boolean, taken: Long, count: Int) {
        for (way in 0..3) {
            var piece = step(at, way)
            if (king) while (piece and empty != 0L) piece = step(piece, way)
            if (piece and foe and taken.inv() == 0L) continue
            var land = step(piece, way)
            while (land and empty != 0L) {
                landings[count] = land.countTrailingZeroBits()
                passed[count] = piece.countTrailingZeroBits()
                addCapture(from, taken or piece, count + 1)
                pass(from, land, king, taken or piece, count + 1)
                if (!king) break
                land = step(land, way)
            }
        }
    }

    private fun addCapture(from: Int, taken: Long, count: Int) {
        if (count < most) return
        if (count > most) {
            most = count
            size = 0
            ways?.clear()
        }
        ways?.add(CheckersMove(from, landings.take(count), passed.take(count)))
        val to = landings[count - 1]
        for (i in 0 until size) if (this.from[i] == from && this.to[i] == to && this.taken[i] == taken) return
        add(from, to, taken)
    }

    /** The moves without a capture; only for a position that has none. */
    fun steps(own: Long, foe: Long, kings: Long, up: Boolean) {
        size = 0
        val free = DARK and (own or foe).inv()
        var rest = own
        while (rest != 0L) {
            val piece = rest and -rest
            rest = rest xor piece
            val king = kings and piece != 0L
            val from = piece.countTrailingZeroBits()
            for (way in (if (king || up) 0 else 2)..(if (king || !up) 3 else 1)) {
                var land = step(piece, way)
                while (land and free != 0L) {
                    val to = land.countTrailingZeroBits()
                    ways?.add(CheckersMove(from, listOf(to), emptyList()))
                    add(from, to, 0L)
                    if (!king) break
                    land = step(land, way)
                }
            }
        }
    }

    private fun add(from: Int, to: Int, taken: Long) {
        if (size == this.from.size) {
            this.from = this.from.copyOf(size * 2)
            this.to = this.to.copyOf(size * 2)
            this.taken = this.taken.copyOf(size * 2)
        }
        this.from[size] = from
        this.to[size] = to
        this.taken[size] = taken
        size++
    }

    fun swap(i: Int, j: Int) {
        if (i == j) return
        from[i] = from[j].also { from[j] = from[i] }
        to[i] = to[j].also { to[j] = to[i] }
        taken[i] = taken[j].also { taken[j] = taken[i] }
    }

    companion object {
        /** Pieces stand only here. A step over the left or right border falls on a light square, so this also removes it. */
        const val DARK = 0x55AA55AA55AA55AAL
        const val FAR_ROW = 0xFFL
        const val NEAR_ROW = 0xFFL shl 56

        /** One square on: 0 far left, 1 far right, 2 near left, 3 near right. */
        fun step(bits: Long, way: Int): Long = DARK and when (way) {
            0 -> bits ushr 9
            1 -> bits ushr 7
            2 -> bits shl 7
            else -> bits shl 9
        }

        fun moved(own: Long, from: Long, to: Long): Long = (own and from.inv()) or to

        /** The kings after a move of the side that walks [up]: a man is crowned only where its move ends. */
        fun crowned(kings: Long, from: Long, to: Long, taken: Long, up: Boolean): Long {
            val crown = if (kings and from != 0L) to else to and (if (up) FAR_ROW else NEAR_ROW)
            return (kings and (from or taken).inv()) or crown
        }
    }
}
