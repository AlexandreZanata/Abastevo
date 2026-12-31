package com.anpfuel.app.games

import android.content.Context
import android.content.SharedPreferences
import com.anpfuel.domain.games.CargoGame
import com.anpfuel.domain.games.CargoPace
import com.anpfuel.domain.games.CheckersGame
import com.anpfuel.domain.games.CheckersLevel
import com.anpfuel.domain.games.DominoGame
import com.anpfuel.domain.games.GameId
import com.anpfuel.domain.games.GameRecords
import com.anpfuel.domain.games.SavedGame
import com.anpfuel.domain.games.SolitaireGame
import com.anpfuel.domain.games.TilesGame

/** What the player chose for all the games. */
data class GameOptions(
    val vibration: Boolean = true,
    val lessMotion: Boolean = false,
    val level: CheckersLevel = CheckersLevel.MEDIUM,
    val pace: CargoPace = CargoPace.CALM,
)

/** B-BR-GAME-03 and 05: the unfinished games, the records and the options, only on this device. */
class GamesStore(private val preferences: SharedPreferences) {

    constructor(context: Context) :
        this(context.applicationContext.getSharedPreferences("offline_games", Context.MODE_PRIVATE))

    init {
        // Records and switches of the two arcade games that these five replaced.
        val old = RETIRED.filter(preferences::contains)
        if (old.isNotEmpty()) preferences.edit().apply { old.forEach(::remove) }.apply()
    }

    var options: GameOptions
        get() = GameOptions(
            vibration = read(true) { getBoolean(VIBRATION, true) },
            lessMotion = read(false) { getBoolean(LESS_MOTION, false) },
            level = choice(text(LEVEL), CheckersLevel.MEDIUM),
            pace = choice(text(PACE), CargoPace.CALM),
        )
        set(value) = preferences.edit()
            .putBoolean(VIBRATION, value.vibration).putBoolean(LESS_MOTION, value.lessMotion)
            .putString(LEVEL, value.level.name).putString(PACE, value.pace.name).apply()

    /** The text of the unfinished game. Each game reads its own; one that it cannot read is as good as none. */
    fun saved(game: GameId): String? = text(game.name + SAVED)

    /** Retire rejected text so returning to the games page offers only a real continuation. */
    internal fun <T : SavedGame> restore(game: GameId, decode: (String) -> T?): T? {
        val text = saved(game) ?: return null
        val state = decode(text)?.takeIf { it.isStarted && !it.isOver }
        if (state == null && saved(game) == text) preferences.edit().remove(game.name + SAVED).apply()
        return state
    }

    /** Keeps a game that has something to lose, forgets a finished one. */
    fun save(game: GameId, state: SavedGame) {
        val edit = preferences.edit()
        if (state.isStarted && !state.isOver) {
            edit.putString(game.name + SAVED, state.encode()).putString(LAST, game.name)
        } else {
            edit.remove(game.name + SAVED)
        }
        edit.apply()
    }

    /** The unfinished game that the page of the games offers. One that no longer opens is dropped here and not offered. */
    fun resumable(): GameId? {
        restore(GameId.TILES, TilesGame::decode)
        restore(GameId.CARGO, CargoGame::decode)
        restore(GameId.SOLITAIRE, SolitaireGame::decode)
        restore(GameId.CHECKERS, CheckersGame::decode)
        restore(GameId.DOMINOES, DominoGame::decode)
        return last()
    }

    /** The unfinished game played last. */
    fun last(): GameId? {
        val waiting = GameId.entries.filter { saved(it) != null }
        return waiting.firstOrNull { it.name == text(LAST) } ?: waiting.firstOrNull()
    }

    fun record(game: GameId): Int = GameRecords.sanitize(read(0) { getInt(game.name + BEST, 0) })

    /** Returns true when [result] is a new record. */
    fun finish(game: GameId, result: Int): Boolean {
        val old = record(game)
        val next = GameRecords.next(game, old, result)
        if (next != old) preferences.edit().putInt(game.name + BEST, next).apply()
        return next != old
    }

    /** Who opened the last game of Damas, so that the next one starts with the other side. */
    var lastOpener: String?
        get() = text(OPENER)
        set(value) = preferences.edit().putString(OPENER, value).apply()

    private fun text(key: String): String? = read(null) { getString(key, null) }

    private fun <T> read(default: T, get: SharedPreferences.() -> T): T =
        try { preferences.get() } catch (_: ClassCastException) { default }

    private inline fun <reified T : Enum<T>> choice(name: String?, default: T): T =
        enumValues<T>().firstOrNull { it.name == name } ?: default

    private companion object {
        const val SAVED = "_saved"
        const val BEST = "_best"
        const val LAST = "last_game"
        const val OPENER = "checkers_opener"
        const val VIBRATION = "vibration"
        const val LESS_MOTION = "reduced_motion"
        const val LEVEL = "checkers_level"
        const val PACE = "cargo_pace"
        val RETIRED = listOf("FLIGHT_mobile-v1_best", "RUN_mobile-v1_best", "muted", "low_power")
    }
}
