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
import androidx.compose.ui.test.performClick
import androidx.compose.ui.test.performScrollTo
import androidx.compose.ui.test.performTouchInput
import androidx.compose.ui.test.swipeLeft
import androidx.compose.ui.test.swipeRight
import androidx.test.ext.junit.runners.AndroidJUnit4
import androidx.test.platform.app.InstrumentationRegistry
import com.anpfuel.app.R
import com.anpfuel.app.ui.theme.AnpFuelTheme
import com.anpfuel.domain.games.GameId
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith

/** The page of the games and each of them, with preferences of its own: the games of the person stay as they are. */
@RunWith(AndroidJUnit4::class)
class GamesScreenDeviceTest {
    @get:Rule val compose = createComposeRule()
    private val context get() = InstrumentationRegistry.getInstrumentation().targetContext

    @Before
    fun showThePageWithoutAnyGame() {
        val preferences = context.getSharedPreferences("games_device_test", Context.MODE_PRIVATE)
        preferences.edit().clear().commit()
        val store = GamesStore(preferences)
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

    private fun open(game: GameId) = compose.onNodeWithTag("games_open_${game.name}").performScrollTo().performClick()

    private fun goBack() = compose.onNodeWithContentDescription(context.getString(R.string.action_back)).performClick()
}
