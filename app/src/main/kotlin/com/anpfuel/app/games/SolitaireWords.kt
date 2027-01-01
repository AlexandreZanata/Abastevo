package com.anpfuel.app.games

import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.size
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.CustomAccessibilityAction
import androidx.compose.ui.semantics.contentDescription
import androidx.compose.ui.semantics.customActions
import androidx.compose.ui.semantics.isTraversalGroup
import androidx.compose.ui.semantics.onClick
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.dp
import com.anpfuel.app.R
import com.anpfuel.domain.games.SolitaireAction
import com.anpfuel.domain.games.SolitaireCard
import com.anpfuel.domain.games.SolitaireGame
import com.anpfuel.domain.games.SolitairePlace
import com.anpfuel.domain.games.SolitaireSpot
import com.anpfuel.domain.games.SolitaireTable

private val Ranks = listOf(
    R.string.game_solitaire_rank_1, R.string.game_solitaire_rank_2, R.string.game_solitaire_rank_3, R.string.game_solitaire_rank_4,
    R.string.game_solitaire_rank_5, R.string.game_solitaire_rank_6, R.string.game_solitaire_rank_7, R.string.game_solitaire_rank_8,
    R.string.game_solitaire_rank_9, R.string.game_solitaire_rank_10, R.string.game_solitaire_rank_11, R.string.game_solitaire_rank_12,
    R.string.game_solitaire_rank_13,
)
private val Suits = listOf(R.string.game_solitaire_spades, R.string.game_solitaire_hearts, R.string.game_solitaire_diamonds, R.string.game_solitaire_clubs)

@Composable
private fun cardName(card: SolitaireCard): String =
    stringResource(R.string.game_solitaire_card, stringResource(Ranks[card.rank - 1]), stringResource(Suits[card.suit.ordinal]))

/** An action in words, for the hint and for TalkBack. */
@Composable
internal fun solitaireActionText(game: SolitaireGame, action: SolitaireAction): String {
    if (action !is SolitaireAction.Move) return stringResource(if (game.stock.isEmpty()) R.string.game_solitaire_hint_again else R.string.game_solitaire_hint_draw)
    val cards = game.cardsAt(action.from)
    val card = cardName(cards[cards.size - action.count])
    val onto = game.cardsAt(action.to).lastOrNull()
    return when {
        action.to is SolitairePlace.Pile -> stringResource(R.string.game_solitaire_hint_pile, card)
        onto == null -> stringResource(R.string.game_solitaire_hint_empty, card)
        else -> stringResource(R.string.game_solitaire_hint_card, card, cardName(onto))
    }
}

/** A place or a card of it. The first open card of a column also speaks for the closed ones over it. */
@Composable
internal fun solitaireSpotText(game: SolitaireGame, spot: SolitaireSpot): String {
    val place = spot.place
    val card = game.cardsAt(place).getOrNull(spot.index)
    val name = card?.let { cardName(it) } ?: stringResource(R.string.game_solitaire_empty)
    return when (place) {
        SolitairePlace.Stock -> stringResource(R.string.game_solitaire_stock) + ", " + closedCards(game.stock.size)
        SolitairePlace.Waste -> stringResource(R.string.game_solitaire_waste) + ", " + name
        is SolitairePlace.Pile ->
            stringResource(R.string.game_solitaire_pile_of, stringResource(Suits[place.index]), card?.let { stringResource(Ranks[it.rank - 1]) } ?: name)
        is SolitairePlace.Column -> {
            val closed = if (spot.index == 0) game.columns[place.index].closed.size else 0
            stringResource(R.string.game_solitaire_column, place.index + 1, if (closed > 0) closedCards(closed) + ", " + name else name)
        }
    }
}

@Composable
private fun closedCards(count: Int): String = counted(R.plurals.game_solitaire_closed, count)

/** The table for TalkBack: a node for each place and each open card, over the drawing that has none. The fingers go to the table itself. */
@Composable
internal fun GameTableScope.SolitaireNodes(game: SolitaireGame, hint: SolitaireAction?, onTouch: (SolitaireSpot) -> Unit, onMove: (SolitaireAction) -> Unit) {
    @Composable
    fun Node(place: SolitairePlace, index: Int, modifier: Modifier) {
        val text = solitaireSpotText(game, SolitaireSpot(place, index))
        val best = game.touch(place, index, hint)
        val count = game.cardsAt(place).size - index
        val others = game.targets(place, index).map { SolitaireAction.Move(place, count, it) }.filter { it != best }
            .map { move -> CustomAccessibilityAction(solitaireActionText(game, move)) { onMove(move); true } }
        val label = best?.let { solitaireActionText(game, it) }
        // A touch does nothing for a card on its suit pile.
        val touchable = best != null || place !is SolitairePlace.Pile && game.canTake(place, index)
        Box(
            modifier.semantics {
                contentDescription = text
                if (touchable) onClick(label) { onTouch(SolitaireSpot(place, index)); true }
                customActions = others
            },
        )
    }

    val width = SolitaireTable.CARD_WIDTH + 4
    SolitaireHeaps.forEach { place ->
        Node(place, 0, Modifier.at(SolitaireTable.left(place) - 2, SolitaireTable.ROW_TOP, width, SolitaireTable.LABEL_TOP + 18 - SolitaireTable.ROW_TOP))
    }
    game.columns.forEachIndexed { i, column ->
        val place = SolitairePlace.Column(i)
        val tops = SolitaireTable.tops(column).drop(column.closed.size)
        val end = SolitaireTable.TRAY_TOP + SolitaireTable.TRAY_HEIGHT
        // A group, so that TalkBack reads one column after the other.
        Box(Modifier.at(SolitaireTable.left(place) - 2, SolitaireTable.COLUMN_TOP, width, end - SolitaireTable.COLUMN_TOP).semantics { isTraversalGroup = true }) {
            if (column.open.isEmpty()) Node(place, 0, Modifier.size(width.dp, SolitaireTable.CARD_HEIGHT.dp))
            for (k in column.open.indices) {
                val from = if (k == 0) 0f else tops[k] - SolitaireTable.COLUMN_TOP
                val to = (tops.getOrNull(k + 1) ?: (tops[k] + SolitaireTable.CARD_HEIGHT)) - SolitaireTable.COLUMN_TOP
                Node(place, k, Modifier.offset(y = from.dp).size(width.dp, (to - from).dp))
            }
        }
    }
}
