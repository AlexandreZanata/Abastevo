package com.anpfuel.domain.contract

import com.anpfuel.domain.games.CargoAction
import com.anpfuel.domain.games.CargoGame
import com.anpfuel.domain.games.CargoPace
import com.anpfuel.domain.games.CargoPiece
import com.anpfuel.domain.games.CheckersGame
import com.anpfuel.domain.games.CheckersPosition
import com.anpfuel.domain.games.CheckersSide
import com.anpfuel.domain.games.DominoEnd
import com.anpfuel.domain.games.DominoGame
import com.anpfuel.domain.games.DominoMove
import com.anpfuel.domain.games.DominoTile
import com.anpfuel.domain.games.GameId
import com.anpfuel.domain.games.GameRandom
import com.anpfuel.domain.games.GameRecords
import com.anpfuel.domain.games.GameTableFit
import com.anpfuel.domain.games.SolitaireAction
import com.anpfuel.domain.games.SolitaireGame
import com.anpfuel.domain.games.SolitairePlace
import com.anpfuel.domain.games.TilesGame
import com.anpfuel.domain.games.TilesMove
import com.anpfuel.domain.games.TilesRules
import com.anpfuel.domain.games.code
import com.anpfuel.domain.games.solitaireActions
import kotlin.math.floor
import org.junit.jupiter.api.Test

/** Replays contracts/lean Fis4Game*.lean: the offline games, B-BR-GAME-02 to 51. */
class LeanFis4GamesContractTest {
    private fun Map<String, Any?>.int(key: String) = (getValue(key) as Long).toInt()
    private fun Map<String, Any?>.text(key: String) = getValue(key) as String

    @Suppress("UNCHECKED_CAST")
    private fun <T> Map<String, Any?>.list(key: String) = getValue(key) as List<T>
    private fun List<Int>.longs() = map(Int::toLong)

    /** A position as squares, and back. */
    private fun bits(squares: List<Long>) = squares.fold(0L) { all, square -> all or (1L shl square.toInt()) }
    private fun squares(bits: Long) = (0L..63L).filter { bits and (1L shl it.toInt()) != 0L }
    private fun position(from: Map<String, Any?>) = CheckersPosition(
        bits(from.list("player")), bits(from.list("phone")), bits(from.list("kings")),
            CheckersSide.valueOf(from.text("turn")),
    )
    private fun CheckersPosition.answer() = mapOf(
        "player" to squares(player), "phone" to squares(phone), "kings" to squares(kings), "turn" to turn.name,
    )

    @Test fun `the random sequence and the shuffle`() = LeanContract.replay("fis4/game-random") { given ->
        val random = GameRandom(given.int("seed"))
        val drawn = given.list<Long>("bounds").map { random.next(it.toInt()).toLong() }
        val order = random.shuffled((0L until given.int("items")).toList())
        mapOf("drawn" to drawn, "order" to order, "state" to random.state.toUInt().toLong())
    }

    @Test fun `the records`() = LeanContract.replay("fis4/game-record") { given ->
        GameRecords.next(GameId.valueOf(given.text("game")), given.int("previous"), given.int("result")).toLong()
    }

    @Test fun `the place of the table`() = LeanContract.replay("fis4/game-table") { given ->
        val fit = GameTableFit.of(
            given.int("width").toFloat(), given.int("height").toFloat(), given.int("title").toFloat(),
                given.int("board").toFloat(),
        )
        mapOf("scale" to floor(fit.scale * 1000.0 + 0.5).toLong(), "title" to fit.showsTitle)
    }

    @Test fun `one move of 2048`() = LeanContract.replay("fis4/tiles-slide") { given ->
        val board = given.list<Long>("board").map(Long::toInt).toIntArray()
        val move = TilesMove.valueOf(given.text("move"))
        val can = TilesRules.canMove(board, move)
        val points = TilesRules.slide(board, move)
        mapOf("board" to board.toList().longs(), "points" to maxOf(points, 0).toLong(),
            "changes" to (can && points >= 0))
    }

    @Test fun `whole games of 2048`() = LeanContract.replay("fis4/tiles-game") { given ->
        val moves = given.list<String>("moves").map(TilesMove::valueOf)
        var game = TilesGame.start(given.int("seed"))
        var refused = 0L
        repeat(given.int("count")) { i -> game.play(moves[i % moves.size])?.let { game = it } ?: refused++ }
        mapOf(
            "board" to game.board.longs(), "score" to game.score.toLong(), "over" to game.isOver, "refused" to refused,
            "movable" to TilesMove.entries.filter(game::canMove).map { it.name },
        )
    }

    @Test fun `the pieces and the pace of Carga Certa`() {
        LeanContract.replay("fis4/cargo-piece") { given ->
            piece(given.text("piece")).cells(given.int("turn")).map { listOf(it.row.toLong(), it.column.toLong()) }
        }
        LeanContract.replay("fis4/cargo-pace") { given ->
            CargoPace.valueOf(given.text("pace")).interval(given.int("closed")).toLong()
        }
    }

    @Test fun `whole games of Carga Certa`() = LeanContract.replay("fis4/cargo-game") { given ->
        cargo(CargoGame.start(given.int("seed"), CargoPace.valueOf(given.text("pace"))), given.text("script"))
    }

    @Test fun `rows that leave the truck`() = LeanContract.replay("fis4/cargo-lock") { given ->
        val load = given.list<String>("rows").joinToString("")
                .map { sign -> CargoPiece.entries.find { it.letter == sign } }
        val piece = piece(given.text("piece"))
        val pace = CargoPace.valueOf(given.text("pace"))
        val closed = given.int("closed")
        val game = CargoGame.start(7, pace).copy(
            grid = List(CargoGame.ROWS * CargoGame.COLUMNS - load.size) { null } + load,
            piece = piece, column = (CargoGame.COLUMNS - piece.width()) / 2, rows = closed,
                ticksToFall = pace.interval(closed),
        )
        cargo(game, given.text("script"))
    }

    private fun piece(letter: String) = CargoPiece.entries.single { it.letter == letter.single() }

    private fun cargo(start: CargoGame, script: String): Map<String, Any?> {
        var game = start
        var refused = 0L
        for (sign in script) {
            val action = when (sign) {
                'L' -> CargoAction.LEFT
                'R' -> CargoAction.RIGHT
                'T' -> CargoAction.TURN
                'D' -> CargoAction.DROP
                else -> null
            }
            when {
                action != null -> game.act(action)?.let { game = it } ?: refused++
                sign == '.' -> game = game.tick()
                else -> game = game.ticks(25)
            }
        }
        return mapOf(
            "field" to game.grid.chunked(CargoGame.COLUMNS)
                .map { row -> row.joinToString("") { "${it?.letter ?: '.'}" } },
            "piece" to "${game.piece.letter}", "turn" to game.turn.toLong(), "row" to game.row.toLong(),
                "column" to game.column.toLong(),
            "next" to "${game.next.letter}", "queue" to game.queue.joinToString("") { "${it.letter}" },
            "random" to game.random.toUInt().toLong(), "score" to game.score.toLong(), "rows" to game.rows.toLong(),
            "placed" to game.placed.toLong(), "ticks" to game.ticksToFall.toLong(), "over" to game.isOver,
            "landing" to game.landingRow.toLong(), "refused" to refused,
        )
    }

    /** Plays a list of actions; one that the rules forbid is counted and changes nothing. */
    private fun solitaire(given: Map<String, Any?>): Pair<SolitaireGame, Long> {
        var game = SolitaireGame.start(given.int("seed"))
        var refused = 0L
        for (action in actions(given.text("actions"))) game.play(action)?.let { game = it } ?: refused++
        return game to refused
    }

    /** The saved text has no place for the stock as the origin of a move,
        so the forbidden "d1" of the cases is read here. */
    private fun actions(text: String): List<SolitaireAction> = text.split("d11").flatMapIndexed { i, part ->
        (if (i == 0) emptyList() else listOf(SolitaireAction.Move(SolitairePlace.Stock, 1, SolitairePlace.Column(0)))) +
            solitaireActions(part)!!
    }

    @Test fun `whole games of Paciência`() = LeanContract.replay("fis4/solitaire-game") { given ->
        val (game, refused) = solitaire(given)
        mapOf(
            "columns" to game.columns.map { column -> listOf(column.closed.map { it.id }.longs(),
                column.open.map { it.id }.longs()) },
            "stock" to game.stock.map { it.id }.longs(), "waste" to game.waste.map { it.id }.longs(),
                "piles" to game.piles.longs(),
            "points" to game.points.toLong(), "moves" to game.moves.toLong(), "refused" to refused,
            "finish" to game.canFinish, "over" to game.isOver,
        )
    }

    @Test fun `one touch in Paciência`() = LeanContract.replay("fis4/solitaire-touch") { given ->
        val (game, _) = solitaire(given)
        val places = listOf(SolitairePlace.Stock, SolitairePlace.Waste, SolitairePlace.Pile(0),
            SolitairePlace.Pile(3)) +
            (0..6).map { SolitairePlace.Column(it) }
        places.map { place -> (0..game.cardsAt(place).size).map { game.touch(place, it)?.code ?: "-" } }
    }

    @Test fun `Terminar sends every card to its suit pile`() = LeanContract.replay("fis4/solitaire-finish") { given ->
        var (game, _) = solitaire(given)
        val steps = StringBuilder()
        while (true) {
            val step = game.finishStep() ?: break
            steps.append(step.code)
            game = game.play(step)!!
        }
        mapOf("steps" to steps.toString(), "piles" to game.piles.longs(), "points" to game.points.toLong())
    }

    @Test fun `every way of a position of Damas`() = LeanContract.replay("fis4/checkers-ways") { given ->
        val position = position(given)
        val ways = position.ways()
        mapOf(
            "ways" to ways.map { listOf(listOf(it.from.toLong()), it.path.longs(), it.taken.longs()) },
            "after" to ways.take(6).map { position.after(it).answer() },
        )
    }

    @Test fun `the side that opens the next game of Damas`() = LeanContract.replay("fis4/checkers-opener") { given ->
        CheckersGame.nextOpener((given["last"] as String?)?.let(CheckersSide::valueOf)).name
    }

    private fun picked(start: CheckersGame, picks: List<Long>) =
        picks.fold(start) { game,
            pick -> game.moves.takeIf { it.isNotEmpty() }?.let { game.play(it[(pick % it.size).toInt()])!! } ?: game }

    @Test fun `whole games of Damas`() = LeanContract.replay("fis4/checkers-game") { given ->
        val game = picked(CheckersGame.start(CheckersSide.valueOf(given.text("opener")), 1), given.list("picks"))
        mapOf(
            "position" to game.position.answer(), "played" to game.log.size.toLong(),
                "recent" to game.recent.size.toLong(),
            "result" to game.result?.name, "moves" to game.moves.size.toLong(),
                "undo" to game.undo()?.log?.size?.toLong(),
        )
    }

    @Suppress("UNCHECKED_CAST")
    @Test fun `the ends of Damas`() = LeanContract.replay("fis4/checkers-end") { given ->
        val start = position(given.getValue("start") as Map<String, Any?>)
        val game = picked(CheckersGame(start.turn, 1, start), given.list("picks"))
        mapOf(
            "position" to game.position.answer(), "played" to game.log.size.toLong(),
                "recent" to game.recent.size.toLong(),
            "result" to game.result?.name,
        )
    }

    @Test fun `whole matches of Dominó`() = LeanContract.replay("fis4/domino-game") { given ->
        val seed = given.int("seed")
        val dice = GameRandom(seed + 99)
        var game = DominoGame.start(seed)
        var refused = 0L
        // the picks of the ties after the round only ask for the next deal, so any number does
        repeat(given.int("count")) { pick(game, dice.next(100_000))?.let { game = it } ?: refused++ }
        fun text(tiles: List<DominoTile>) = tiles.map { "${it.a}${it.b}" }
        mapOf(
            "player" to text(game.player.hand), "phone" to text(game.phone.hand), "pile" to text(game.pile),
            "chain" to game.chain.map { "${it.left}${it.right}" },
            "points" to listOf(game.player.points, game.phone.points).longs(), "turn" to game.turn.name,
                "opener" to game.opener.name,
            "opening" to game.openingTile?.let { "${it.a}${it.b}" }, "rounds" to game.roundsPlayed.toLong(),
            "result" to game.roundResult?.let { mapOf("winner" to it.winner?.name, "points" to it.points.toLong(),
                "blocked" to it.isBlocked) },
            "match" to game.matchWinner?.name, "refused" to refused,
        )
    }

    /** An allowed action by its number, or any action at all for a multiple of 5. */
    private fun pick(game: DominoGame, k: Int): DominoGame? {
        if (game.roundResult != null) return game.nextRound()
        if (k % 5 == 0) {
            return when (val any = k / 5 % 58) {
                56 -> game.draw()
                57 -> game.pass()
                else -> game.play(DominoTile.ALL[any / 2], if (k / 5 % 2 == 0) DominoEnd.LEFT else DominoEnd.RIGHT)
            }
        }
        val allowed = game.seat(game.turn).hand.flatMap { tile -> game.playableEnds(tile).map { DominoMove.Play(tile,
            it) } } +
            listOfNotNull(DominoMove.Draw.takeIf { game.canDraw }, DominoMove.Pass.takeIf { game.canPass })
        return game.act(allowed[k % allowed.size])
    }
}
