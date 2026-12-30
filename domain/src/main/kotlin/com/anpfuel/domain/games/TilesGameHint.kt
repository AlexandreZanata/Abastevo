package com.anpfuel.domain.games

/** The hint of 2048: tries the moves and the plates that can enter after them, and keeps the best average. */
internal object TilesHint {
    /** Shared out between the branches, so few empty places are searched deeper. At most four times this many boards are judged. */
    private const val WORK = 1_000

    /** Below any judged board, and small enough for the sums in 32 bits. */
    private const val LOST = -2_000_000

    fun best(board: IntArray): TilesMove? = TilesMove.entries.filter { TilesRules.canMove(board, it) }
        .maxByOrNull { worthOf(board, it, WORK / 4) }

    /** The average over every plate that can enter after [move]. */
    private fun worthOf(board: IntArray, move: TilesMove, work: Int): Int {
        val next = board.copyOf()
        if (TilesRules.slide(next, move) < 0) return LOST
        val empty = next.count { it == 0 }
        val share = work / (2 * empty)
        if (share == 0) return judge(next)
        var sum = 0
        for (cell in next.indices) {
            if (next[cell] != 0) continue
            next[cell] = 2
            val two = bestWorth(next, share)
            next[cell] = 4
            val four = bestWorth(next, share)
            next[cell] = 0
            sum += (9 * two + four) / 10
        }
        return sum / empty
    }

    private fun bestWorth(board: IntArray, work: Int): Int = TilesMove.entries.maxOf { worthOf(board, it, work / 4) }

    private fun judge(board: IntArray): Int {
        var worth = 0
        for (i in 0 until TilesRules.SIDE) worth += judgeLine(board, i * TilesRules.SIDE, 1) + judgeLine(board, i, TilesRules.SIDE)
        return worth
    }

    /** Good lines have room, equal neighbours, few large plates and values that only rise or only fall. */
    private fun judgeLine(board: IntArray, start: Int, step: Int): Int {
        var worth = 0
        var rises = 0
        var falls = 0
        var before = 0
        for (i in 0 until TilesRules.SIDE) {
            val value = board[start + i * step]
            val rank = if (value == 0) 0 else value.countTrailingZeroBits()
            if (rank == 0) worth += 6
            worth -= rank * rank * rank
            if (i > 0) {
                if (rank != 0 && rank == before) worth += 15
                val change = rank * rank * rank * rank - before * before * before * before
                if (change > 0) rises += change else falls -= change
            }
            before = rank
        }
        return worth - minOf(rises, falls)
    }
}
