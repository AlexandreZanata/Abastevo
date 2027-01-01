package com.anpfuel.app.games

import androidx.compose.foundation.layout.Box
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import com.anpfuel.app.R
import com.anpfuel.domain.games.CheckersGame
import com.anpfuel.domain.games.CheckersPiece
import com.anpfuel.domain.games.CheckersSide
import com.anpfuel.domain.games.CheckersTable

/** The dark squares for TalkBack, over the drawing that has none. The fingers go to the table itself. */
@Composable
internal fun GameTableScope.CheckersSquares(game: CheckersGame, board: List<CheckersPiece?>, choice: CheckersChoice?, onTouch: (Int) -> Unit) =
    DarkSquares.forEach { square ->
        val text = squareWords(square, board, choice)
        val isTouchable = game.isPlayerTurn && (board[square]?.side == CheckersSide.PLAYER || choice.goesTo(square))
        val corner = center(square) - Offset(CheckersTable.CELL / 2, CheckersTable.CELL / 2)
        Box(
            Modifier.at(corner.x, corner.y, CheckersTable.CELL, CheckersTable.CELL).semantics {
                contentDescription = text
                if (square == choice?.at) selected = true
                if (isTouchable) onClick { onTouch(square); true }
            },
        )
    }

/** Who does not see the board also hears which squares matter now. */
@Composable
internal fun checkersSpoken(game: CheckersGame, choice: CheckersChoice?, board: List<CheckersPiece?>, line: String, news: String?): String {
    val squares = when {
        choice != null -> listOf(choice.at) + choice.ways.map { it.target }
        game.isPlayerTurn && game.mustTake -> game.movable
        else -> emptyList()
    }
    return (listOfNotNull(news, line.removeSuffix(".")) + squares.map { squareWords(it, board, choice) }).joinToString(". ")
}

/** Which piece is [refused], or the answer of the phone with the squares that it emptied, "Celular c5 e3. d4, vazia". */
@Composable
internal fun checkersNews(game: CheckersGame, refused: Int?): String? {
    if (refused != null) return squareWords(refused, game.board, null)
    val move = game.lastMove?.takeIf { game.isPlayerTurn } ?: return null
    val way = stringResource(R.string.games_phone) + " " + (listOf(move.from) + move.path).joinToString(" ", transform = ::squareName)
    return (listOf(way) + move.taken.map { squareWords(it, game.board, null) }).joinToString(". ")
}

@Composable
private fun squareWords(square: Int, board: List<CheckersPiece?>, choice: CheckersChoice?): String {
    val content = when (board[square]) {
        CheckersPiece.PLAYER_MAN -> R.string.game_checkers_your_man
        CheckersPiece.PLAYER_KING -> R.string.game_checkers_your_king
        CheckersPiece.PHONE_MAN -> R.string.game_checkers_phone_man
        CheckersPiece.PHONE_KING -> R.string.game_checkers_phone_king
        null -> if (choice.goesTo(square)) R.string.game_checkers_square_go else R.string.game_checkers_square_empty
    }
    return stringResource(R.string.game_checkers_square, squareName(square), stringResource(content))
}

private fun CheckersChoice?.goesTo(square: Int): Boolean = this != null && ways.any { it.target == square }

/** The usual name of a square, "c3", from the near left corner. */
private fun squareName(square: Int): String = "${'a' + square % 8}${8 - square / 8}"

private val DarkSquares = (0..63).filter { (it / 8 + it % 8) % 2 == 1 }
