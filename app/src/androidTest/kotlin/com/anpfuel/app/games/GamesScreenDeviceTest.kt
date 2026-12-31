package com.anpfuel.app.games

import android.content.Context
import androidx.compose.ui.test.assert
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onNodeWithContentDescription
import androidx.compose.ui.test.onNodeWithTag
import androidx.compose.ui.test.onRoot
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipeDown
import androidx.compose.ui.test.swipeLeft
import androidx.compose.ui.test.swipeRight
import androidx.compose.ui.test.swipeUp
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.anpfuel.app.R
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.domain.games.DominoGame
import com.anpfuel.domain.games.DominoSide
import com.anpfuel.domain.games.GameId
import com.anpfuel.domain.games.TilesGame
import com.anpfuel.domain.games.TilesMove
import org.junit.Assert.assertEquals
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** The page of the games and each of them, with preferences of its own: the games of the person stay as they are. */
@RunWith(AndroidJUnit4::class)
class GamesScreenDeviceTest {
    @get:Rule val compose = createComposeRule()
    private val context get() = InstrumentationRegistry.getInstrumentation().targetContext
    private lateinit var store: GamesStore

    @Before
    fun showThePageWithoutAnyGame() {
        val preferences = context.getSharedPreferences("games_device_test", Context.MODE_PRIVATE)
        preferences.edit().clear().commit()
        store = GamesStore(preferences)
        compose.setContent {
            AnpFuelTheme(darkTheme = false, dynamicColor = false) { GamesScreen(onNavigateBack = {}, store = store) }
        }
    }

    @Test
    fun everyGameOpensAndReturnsToThePage() {
        for (game in GameId.entries) {
            open(game)
            compose.onNodeWithTag("game_help").assertIsDisplayed()
            goBack()
            compose.onNodeWithTag("games_hero").assertExists()
        }
    }

    @Test
    fun anUnfinishedGameWaitsAtTheTopOfThePage() {
        compose.onNodeWithTag("games_hero").assert(hasText(context.getString(R.string.games_begin_with)))
        open(GameId.TILES)
        compose.onNodeWithTag("game_undo").assertIsNotEnabled()
        // The first plates may already stand at one side, so only one of the two swipes is sure to move them.
        compose.onNodeWithTag("game_table").performTouchInput { swipeLeft() }
        compose.onNodeWithTag("game_table").performTouchInput { swipeRight() }
        compose.onNodeWithTag("game_undo").assertIsEnabled()
        goBack()
        compose.onNodeWithTag("games_hero")
            .assert(hasText(context.getString(R.string.games_resume_from)))
            .assert(hasText(context.getString(R.string.game_tiles_title)))
            .performClick()
        compose.onNodeWithTag("game_undo").assertIsEnabled()
    }

    @Test
    fun secondTapCannotDiscardAnUnfinishedGame() {
        open(GameId.TILES)
        compose.onNodeWithTag("game_table").performTouchInput { swipeLeft() }
        compose.onNodeWithTag("game_table").performTouchInput { swipeRight() }
        compose.onNodeWithTag("game_undo").assertIsEnabled()
        compose.mainClock.autoAdvance = false
        compose.onNodeWithTag("game_new").performClick()
        compose.mainClock.advanceTimeBy(160)
        compose.onNodeWithTag("game_new_confirm").performClick().assertExists()
        compose.mainClock.advanceTimeBy(800)
        compose.mainClock.autoAdvance = true
        compose.onNodeWithTag("game_new_confirm").performClick().assertDoesNotExist()
        compose.onNodeWithTag("game_undo").assertIsNotEnabled()
    }

    @Test
    fun theResultIgnoresASecondTap() {
        var game = TilesGame.start(11)
        fun next() = TilesMove.entries.first(game::canMove)
        while (!game.play(next())!!.isOver) game = game.play(next())!!
        store.save(GameId.TILES, game)
        open(GameId.TILES)
        val move = next()
        compose.onNodeWithTag("game_table").performTouchInput {
            when (move) {
                TilesMove.LEFT -> swipeLeft()
                TilesMove.RIGHT -> swipeRight()
                TilesMove.UP -> swipeUp()
                TilesMove.DOWN -> swipeDown()
            }
        }
        compose.onNodeWithTag("game_result_main").performClick().assertExists()
        compose.mainClock.advanceTimeBy(800)
        compose.onNodeWithTag("game_result_main").performClick().assertDoesNotExist()
        compose.onNodeWithTag("game_undo").assertIsNotEnabled()
    }

    /** B-BR-GAME-06. */
    @Test
    fun aThumbOnATileLeavesTheOtherFingerFree() {
        fun single(game: DominoGame) = game.player.hand.filter { game.playableEnds(it).size == 1 }
        val game = generateSequence(1) { it + 1 }.firstNotNullOf { seed ->
            generateSequence(DominoGame.start(seed)) { game -> (game.phoneAction() ?: game.hint())?.let(game::act) }
                .firstOrNull { it.turn == DominoSide.PLAYER && it.roundResult == null && single(it).size > 1 }
        }
        store.save(GameId.DOMINOES, game)
        open(GameId.DOMINOES)
        val (rest, tap) = single(game).map { tile ->
            val name = context.getString(R.string.game_dominoes_tile, tile.a, tile.b)
            compose.onNodeWithContentDescription(context.getString(R.string.game_dominoes_tile_fits, name)).fetchSemanticsNode().boundsInRoot.center
        }
        compose.mainClock.autoAdvance = false
        compose.onRoot().performTouchInput {
            down(0, rest)
            down(1, tap)
            up(1)
            up(0)
        }
        assertEquals(game.play(single(game)[1], game.playableEnds(single(game)[1])[0])!!.encode(), store.saved(GameId.DOMINOES))
    }

    private fun open(game: GameId) = compose.onNodeWithTag("games_open_${game.name}").performScrollTo().performClick()

    private fun goBack() = compose.onNodeWithContentDescription(context.getString(R.string.action_back)).performClick()
}
