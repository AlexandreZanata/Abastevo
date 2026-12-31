package com.anpfuel.app.games

import android.content.Context
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.WindowInsets
import androidx.compose.foundation.layout.consumeWindowInsets
import androidx.compose.foundation.layout.safeDrawing
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.geometry.Offset
import androidx.compose.ui.semantics.SemanticsActions
import androidx.compose.ui.test.DeviceConfigurationOverride
import androidx.compose.ui.test.FontScale
import androidx.compose.ui.test.ForcedSize
import androidx.compose.ui.test.assert
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsEnabled
import androidx.compose.ui.test.assertIsNotEnabled
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.junit4.createComposeRule
import androidx.compose.ui.test.onAllNodesWithTag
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
import androidx.compose.ui.test.then
import androidx.compose.ui.text.TextLayoutResult
import androidx.compose.ui.unit.DpSize
import androidx.compose.ui.unit.dp
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.anpfuel.app.R
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.domain.games.CargoAction
import com.anpfuel.domain.games.CargoGame
import com.anpfuel.domain.games.CargoPace
import com.anpfuel.domain.games.DominoGame
import com.anpfuel.domain.games.DominoMove
import com.anpfuel.domain.games.DominoSide
import com.anpfuel.domain.games.DominoTile
import com.anpfuel.domain.games.GameId
import com.anpfuel.domain.games.TilesGame
import com.anpfuel.domain.games.TilesMove
import org.junit.Assert.assertEquals
import org.junit.Assert.assertTrue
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

    /** The smallest phone of B-BR-GAME-07 lying down, with the largest letters that the page takes. */
    private var isSmallAndLying by mutableStateOf(false)

    @Before
    fun showThePageWithoutAnyGame() {
        val preferences = context.getSharedPreferences("games_device_test", Context.MODE_PRIVATE)
        preferences.edit().clear().commit()
        store = GamesStore(preferences)
        compose.setContent {
            AnpFuelTheme(darkTheme = false, dynamicColor = false) {
                if (isSmallAndLying) DeviceConfigurationOverride(
                    DeviceConfigurationOverride.ForcedSize(DpSize(568.dp, 296.dp)) then DeviceConfigurationOverride.FontScale(1.3f),
                ) {
                    Box(Modifier.consumeWindowInsets(WindowInsets.safeDrawing)) { GamesScreen(onNavigateBack = {}, store = store) }
                } else GamesScreen(onNavigateBack = {}, store = store)
            }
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

    /** The panel of a round comes under the finger that played the last tile, like the one of a match. */
    @Test
    fun theResultOfARoundIgnoresASecondTap() {
        val game = playerGame { it.lastTile() != null }
        val end = game.play(game.lastTile()!!, game.playableEnds(game.lastTile()!!)[0])!!
        store.save(GameId.DOMINOES, game)
        open(GameId.DOMINOES)
        tileNode(game.lastTile()!!).performClick()
        // The last tile and the two open hands come first.
        compose.waitUntil(30_000) { compose.onAllNodesWithTag("game_result_main").fetchSemanticsNodes().isNotEmpty() }
        compose.onNodeWithTag("game_result_main").performClick().assertExists()
        assertEquals(end.encode(), store.saved(GameId.DOMINOES))
        compose.mainClock.advanceTimeBy(800)
        compose.onNodeWithTag("game_result_main").performClick().assertDoesNotExist()
        assertEquals(end.nextRound()!!.encode(), store.saved(GameId.DOMINOES))
    }

    /** B-BR-GAME-06. */
    @Test
    fun aThumbOnATileLeavesTheOtherFingerFree() {
        val game = playerGame { it.sureTiles().size > 1 }
        val (rest, tap) = game.sureTiles()
        store.save(GameId.DOMINOES, game)
        open(GameId.DOMINOES)
        val places = listOf(rest, tap).map { tileNode(it).fetchSemanticsNode().boundsInRoot.center }
        compose.mainClock.autoAdvance = false
        compose.onRoot().performTouchInput {
            down(0, places[0])
            down(1, places[1])
            up(1)
            up(0)
        }
        assertEquals(game.play(tap, game.playableEnds(tap)[0])!!.encode(), store.saved(GameId.DOMINOES))
    }

    /** B-BR-GAME-06: Dominó has no undo. */
    @Test
    fun aThumbOnATileDoesNothingAfterAButton() {
        val game = playerGame { it.sureTiles().size > 1 }
        val rest = game.sureTiles().first { it != (game.hint() as DominoMove.Play).tile }
        store.save(GameId.DOMINOES, game)
        open(GameId.DOMINOES)
        restWhileTheButtonActs(tileNode(rest).fetchSemanticsNode().boundsInRoot.center, "game_hint")
        compose.waitForIdle()
        assertEquals(game.encode(), store.saved(GameId.DOMINOES))
    }

    /** B-BR-GAME-06: only the button moves the piece. */
    @Test
    fun aThumbOnTheTruckDoesNotTurnThePieceAfterAButton() {
        val game = CargoGame.start(1, CargoPace.CALM).act(CargoAction.LEFT)!!
        store.save(GameId.CARGO, game)
        open(GameId.CARGO)
        compose.waitForIdle()
        // The page never comes to rest while a piece falls.
        compose.mainClock.autoAdvance = false
        compose.onNodeWithTag("cargo_play").performClick()
        repeat(4) { compose.mainClock.advanceTimeByFrame() }
        restWhileTheButtonActs(compose.onNodeWithTag("cargo_field").fetchSemanticsNode().boundsInRoot.center, "cargo_left")
        repeat(2) { compose.mainClock.advanceTimeByFrame() }
        compose.onNodeWithTag("game_pause").performClick()
        repeat(2) { compose.mainClock.advanceTimeByFrame() }
        val paused = CargoGame.decode(store.saved(GameId.CARGO)!!)!!
        assertEquals(game.column - 1 to game.turn, paused.column to paused.turn)
    }

    /** B-BR-GAME-07. */
    @Test
    fun largeLettersLeaveTheControlsOfASmallLyingPhoneInView() {
        isSmallAndLying = true
        store.save(GameId.CARGO, CargoGame.start(1, CargoPace.CALM).act(CargoAction.LEFT)!!)
        open(GameId.CARGO)
        for (tag in listOf("cargo_play", "cargo_left", "cargo_turn", "cargo_right", "cargo_drop")) {
            val node = compose.onNodeWithTag(tag, useUnmergedTree = true).fetchSemanticsNode()
            assertTrue("$tag shows ${node.boundsInRoot} of ${node.size}", node.boundsInRoot.height >= node.size.height - 1)
        }
    }

    @Test
    fun noWordBreaksInThePauseOfASmallLyingPhone() {
        isSmallAndLying = true
        store.save(GameId.CARGO, CargoGame.start(1, CargoPace.CALM).act(CargoAction.LEFT)!!)
        open(GameId.CARGO)
        for (tag in listOf("game_new", "game_options")) {
            val layouts = mutableListOf<TextLayoutResult>()
            compose.onNodeWithTag(tag).fetchSemanticsNode().config[SemanticsActions.GetTextLayoutResult].action!!(layouts)
            val layout = layouts.single()
            val text = layout.layoutInput.text.text
            val ends = (0 until layout.lineCount - 1).map { layout.getLineEnd(it) }
            assertTrue("$text breaks at $ends", ends.none { text[it - 1].isLetter() && text[it].isLetter() })
        }
    }

    /** A thumb rests at [place]; the other hand uses the button [tag]; then the thumb leaves. */
    private fun restWhileTheButtonActs(place: Offset, tag: String) {
        val button = compose.onNodeWithTag(tag).fetchSemanticsNode().boundsInRoot.center
        compose.onRoot().performTouchInput {
            down(0, place)
            advanceEventTime(500)
            down(1, button)
            advanceEventTime(60)
            up(1)
        }
        repeat(2) { compose.mainClock.advanceTimeByFrame() }
        compose.onRoot().performTouchInput { up(0) }
    }

    /** The first position of the player that is [wanted]. */
    private fun playerGame(wanted: (DominoGame) -> Boolean): DominoGame = generateSequence(1) { it + 1 }.firstNotNullOf { seed ->
        generateSequence(DominoGame.start(seed)) { game -> (game.phoneAction() ?: game.hint())?.let(game::act) }
            .firstOrNull { it.turn == DominoSide.PLAYER && it.roundResult == null && wanted(it) }
    }

    /** The tiles that a tap plays at once. */
    private fun DominoGame.sureTiles(): List<DominoTile> = player.hand.filter { playableEnds(it).size == 1 }

    /** The tile that ends the round, but not the match, with one tap. */
    private fun DominoGame.lastTile(): DominoTile? = sureTiles().singleOrNull()?.takeIf { tile ->
        player.hand.size == 1 && play(tile, playableEnds(tile)[0])!!.matchWinner == null
    }

    private fun tileNode(tile: DominoTile) = compose.onNodeWithContentDescription(
        context.getString(R.string.game_dominoes_tile_fits, context.getString(R.string.game_dominoes_tile, tile.a, tile.b)),
    )

    private fun open(game: GameId) = compose.onNodeWithTag("games_open_${game.name}").performScrollTo().performClick()

    private fun goBack() = compose.onNodeWithContentDescription(context.getString(R.string.action_back)).performClick()
}
