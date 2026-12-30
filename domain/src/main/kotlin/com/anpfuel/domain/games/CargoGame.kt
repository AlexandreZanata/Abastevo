package com.anpfuel.domain.games

/** A place of the field, or of a crate inside its piece. */
data class CargoCell(val row: Int, val column: Int)

/** B-BR-GAME-20: the nine pieces. [letter] stands for the piece in a saved game. */
enum class CargoPiece(val letter: Char, vararg drawing: String) {
    I3('i', "###"),
    L3('l', "#.", "##"),
    I4('I', "####"),
    O4('O', "##", "##"),
    L4('L', "..#", "###"),
    J4('J', "#..", "###"),
    T4('T', ".#.", "###"),
    S4('S', ".##", "##."),
    Z4('Z', "##.", ".##");

    private val turns: List<List<CargoCell>> = generateSequence(
        drawing.flatMapIndexed { row, line -> line.indices.filter { line[it] == '#' }.map { CargoCell(row, it) } },
    ) { cells ->
        val last = cells.maxOf { it.row }
        cells.map { CargoCell(it.column, last - it.row) }.sortedWith(compareBy({ it.row }, { it.column }))
    }.take(4).toList()

    /** The crates after 0 to 3 quarter turns clockwise, always from row 0 and column 0, in reading order. */
    fun cells(turn: Int = 0): List<CargoCell> = turns[turn]
    fun width(turn: Int = 0): Int = turns[turn].maxOf { it.column } + 1
    fun height(turn: Int = 0): Int = turns[turn].maxOf { it.row } + 1
}

/** B-BR-GAME-21: ticks for one row at the start of a game, and the least that closed rows bring it to. */
enum class CargoPace(private val first: Int, private val least: Int) {
    CALM(60, 60),
    NORMAL(42, 24),
    FAST(27, 12);

    fun interval(rows: Int): Int = maxOf(first - rows / 5, least)
}

enum class CargoAction { LEFT, RIGHT, TURN, DROP }

/**
 * Carga Certa, B-BR-GAME-20 to 22.
 *
 * A piece always locks in bounded time. No action lifts [row], and only a fall or a drop that goes down starts
 * [ticksToFall] again. Both add at least one row, so a piece gets at most one interval for each row of the field.
 */
@ConsistentCopyVisibility
data class CargoGame internal constructor(
    val seed: Int,
    /** The field in reading order; null is an empty place. */
    val grid: List<CargoPiece?>,
    val piece: CargoPiece,
    /** Quarter turns clockwise, 0 to 3. */
    val turn: Int,
    /** Top row and left column of the piece. */
    val row: Int,
    val column: Int,
    val next: CargoPiece,
    /** What is left of the round after [next]. */
    internal val queue: List<CargoPiece>,
    internal val random: Int,
    val score: Int,
    val rows: Int,
    /** Pieces that already stay in the truck. */
    val placed: Int,
    val pace: CargoPace,
    /** From 1 to the interval of the pace. */
    val ticksToFall: Int,
    override val isStarted: Boolean,
    /**
     * The rows that left the last time that rows left, from the top, for the effect on the screen. [rows] changes
     * each time that this happens. It is not saved: a game that comes back has no effect to show.
     */
    val lastClosed: List<Int>,
) : SavedGame {
    /** B-BR-GAME-22: the new piece does not fit. */
    override val isOver: Boolean get() = !fits(turn, row, column)

    /** The row where the piece stops when it goes straight down. */
    val landingRow: Int get() = if (isOver) row else (row until ROWS).first { !fits(turn, it + 1, column) }
    val cells: List<CargoCell> get() = cellsAt(turn, row, column)
    val landingCells: List<CargoCell> get() = cellsAt(turn, landingRow, column)

    fun crate(row: Int, column: Int): CargoPiece? = grid[row * COLUMNS + column]

    /** Rows from the floor to the highest crate of each column, for a player who hears the truck. */
    val heights: List<Int> get() = (0 until COLUMNS).map { column -> ROWS - (0 until ROWS).takeWhile { crate(it, column) == null }.size }

    /** Null when the rules forbid the action. */
    fun act(action: CargoAction): CargoGame? {
        if (isOver) return null
        return when (action) {
            CargoAction.LEFT -> moved(turn, column - 1)
            CargoAction.RIGHT -> moved(turn, column + 1)
            CargoAction.TURN -> ((turn + 1) % 4).let { moved(it, column) ?: moved(it, column - 1) ?: moved(it, column + 1) }
            CargoAction.DROP -> lowered(landingRow)
        }?.copy(isStarted = true)
    }

    /** One of the 60 ticks of a second. */
    fun tick(): CargoGame = ticks(1)

    fun ticks(n: Int): CargoGame {
        var game = this
        var left = n
        while (left > 0 && !game.isOver) {
            val step = minOf(left, game.ticksToFall)
            game = if (step < game.ticksToFall) game.copy(ticksToFall = game.ticksToFall - step) else game.lowered(game.row + 1)
            left -= step
        }
        return game
    }

    /** The same game at another pace. A slower pace starts with the next row, a faster one at once. */
    fun withPace(pace: CargoPace): CargoGame = copy(pace = pace, ticksToFall = minOf(ticksToFall, pace.interval(rows)))

    private fun cellsAt(turn: Int, row: Int, column: Int) = piece.cells(turn).map { CargoCell(row + it.row, column + it.column) }

    private fun fits(turn: Int, row: Int, column: Int) = cellsAt(turn, row, column)
        .all { it.row in 0 until ROWS && it.column in 0 until COLUMNS && crate(it.row, it.column) == null }

    private fun moved(turn: Int, column: Int) = if (fits(turn, row, column)) copy(turn = turn, column = column) else null

    private fun lowered(to: Int) = if (landingRow > row) copy(row = to, ticksToFall = pace.interval(rows)) else locked()

    /** The piece stays, full rows leave together, what is above comes down as whole rows, and the next piece enters. */
    private fun locked(): CargoGame {
        val field = grid.toMutableList()
        for (cell in cells) field[cell.row * COLUMNS + cell.column] = piece
        val lines = field.chunked(COLUMNS)
        val full = lines.indices.filter { null !in lines[it] }
        val dealer = GameRandom(random)
        val round = queue.ifEmpty { dealer.shuffled(CargoPiece.entries) }
        val closed = rows + full.size
        return copy(
            grid = List(full.size * COLUMNS) { null } + lines.filter { null in it }.flatten(),
            piece = next, turn = 0, row = 0, column = entryColumn(next),
            next = round.first(), queue = round.drop(1), random = dealer.state,
            score = score + POINTS[full.size], rows = closed, placed = placed + 1,
            ticksToFall = pace.interval(closed), lastClosed = full.ifEmpty { lastClosed },
        )
    }

    override fun encode(): String {
        val order = (listOf(piece, next) + queue).joinToString("") { "${it.letter}" }
        val load = loadedRows(grid).flatten().joinToString("") { "${it?.letter ?: EMPTY}" }
        return listOf(
            VERSION, seed.toUInt(), random.toUInt(), pace, if (isStarted) 1 else 0,
            score, rows, placed, ticksToFall, turn, row, column, order, load,
        ).joinToString(";")
    }

    companion object {
        const val COLUMNS = 9
        const val ROWS = 14
        private val POINTS = listOf(0, 100, 250, 450, 700)
        private const val VERSION = "1"
        private const val EMPTY = '.'
        private const val MAX_TEXT = 200_000

        /** Months of play without a pause; keeps every number far from the limit of an Int. */
        private const val MAX_PLACED = 9_999_999

        fun start(seed: Int, pace: CargoPace): CargoGame {
            val random = GameRandom(seed)
            val round = random.shuffled(CargoPiece.entries)
            return CargoGame(
                seed = seed, grid = List(ROWS * COLUMNS) { null },
                piece = round[0], turn = 0, row = 0, column = entryColumn(round[0]),
                next = round[1], queue = round.drop(2), random = random.state,
                score = 0, rows = 0, placed = 0, pace = pace, ticksToFall = pace.interval(0),
                isStarted = false, lastClosed = emptyList(),
            )
        }

        /** In the middle; with an odd number of free columns, the smaller half is on the left. */
        private fun entryColumn(piece: CargoPiece) = (COLUMNS - piece.width()) / 2

        fun decode(text: String): CargoGame? {
            if (text.length > MAX_TEXT) return null
            val parts = text.split(";", limit = 15)
            if (parts.size != 14 || parts[0] != VERSION) return null
            val seed = parts[1].toUIntOrNull() ?: return null
            val random = parts[2].toUIntOrNull()?.takeIf { it != 0u } ?: return null
            val pace = CargoPace.entries.find { it.name == parts[3] } ?: return null
            val numbers = parts.subList(4, 12).map { part -> part.toIntOrNull()?.takeIf { it >= 0 } ?: return null }
            val (started, score, rows, placed, ticks) = numbers
            val (turn, row, column) = numbers.drop(5)
            val order = pieces(parts[12], 10) ?: return null
            val load = pieces(parts[13], ROWS * COLUMNS) ?: return null
            if (order.size < 2 || null in order || placed > MAX_PLACED || rows > placed || turn > 3) return null
            val grid = List(ROWS * COLUMNS - load.size) { null } + load
            if (!isPossible(order.filterNotNull(), grid, score, rows, placed)) return null
            val game = CargoGame(
                seed = seed.toInt(), grid = grid, piece = order[0]!!, turn = turn, row = row, column = column,
                next = order[1]!!, queue = order.drop(2).filterNotNull(), random = random.toInt(),
                score = score, rows = rows, placed = placed, pace = pace, ticksToFall = ticks,
                isStarted = started == 1, lastClosed = emptyList(),
            )
            // Only a piece that has just entered may have no room: the game is over.
            val entering = turn == 0 && row == 0 && column == entryColumn(game.piece)
            if (ticks !in 1..pace.interval(rows) || game.isOver && !entering) return null
            return game.takeIf { it.encode() == text }
        }

        private fun pieces(text: String, most: Int): List<CargoPiece?>? {
            if (text.length > most) return null
            return text.map { letter ->
                if (letter == EMPTY) null else CargoPiece.entries.find { it.letter == letter } ?: return null
            }
        }

        private fun loadedRows(grid: List<CargoPiece?>) = grid.chunked(COLUMNS).dropWhile { row -> row.all { it == null } }

        /** What every real game keeps: whole rounds, every crate, no full row, no empty row under a crate, exact points. */
        private fun isPossible(order: List<CargoPiece>, grid: List<CargoPiece?>, score: Int, rows: Int, placed: Int): Boolean {
            val left = 9 - placed % 9
            val round = order.take(left)
            val following = order.drop(left)
            if (order.size != (if (left == 1) 10 else left) || round.toSet().size != left || following.toSet().size != following.size) return false
            val loaded = CargoPiece.entries.map { (placed / 9 + if (it in round) 0 else 1) * it.cells().size }
            if (loaded.sum() != grid.count { it != null } + rows * COLUMNS) return false
            if (CargoPiece.entries.any { piece -> grid.count { it == piece } > loaded[piece.ordinal] }) return false
            if (loadedRows(grid).any { row -> null !in row || row.all { it == null } }) return false
            // Two, three and four rows give 50, 150 and 300 points more than the same rows one by one.
            val extra = score - 100 * rows
            val fifties = extra / 50
            return extra >= 0 && extra % 50 == 0 && fifties / 6 * 4 + fifties % 6 / 3 * 3 + fifties % 3 * 2 <= rows
        }
    }
}
