package com.anpfuel.app.games

import android.content.SharedPreferences
import com.anpfuel.domain.games.CargoPace
import com.anpfuel.domain.games.CheckersLevel
import com.anpfuel.domain.games.GameId
import com.anpfuel.domain.games.SavedGame
import com.anpfuel.domain.games.TilesGame
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class GamesStoreTest {
    private class Game(private val text: String, override val isStarted: Boolean = true, override val isOver: Boolean = false) : SavedGame {
        override fun encode() = text
    }

    private val disk = Memory()
    private val store = GamesStore(disk)

    @Test fun `a started game waits, in its own place`() {
        store.save(GameId.TILES, Game("1;tiles"))
        store.save(GameId.DOMINOES, Game("1;dominoes"))
        val later = GamesStore(disk)
        assertEquals("1;tiles", later.saved(GameId.TILES))
        assertEquals("1;dominoes", later.saved(GameId.DOMINOES))
        assertNull(later.saved(GameId.CARGO))
        assertEquals(GameId.DOMINOES, later.last())
    }

    @Test fun `restoring drops rejected text and keeps the other unfinished game`() {
        store.save(GameId.CHECKERS, Game("valid"))
        for (bad in listOf("damaged", "unplayed", "over")) {
            store.save(GameId.TILES, Game(bad))
            val restored = store.restore(GameId.TILES) {
                if (it == "damaged") null else Game(it, isStarted = it != "unplayed", isOver = it == "over")
            }
            assertNull(restored)
            assertNull(store.saved(GameId.TILES))
            assertEquals(GameId.CHECKERS, store.last())
        }
        assertEquals("valid", store.restore(GameId.CHECKERS) { Game(it) }?.encode())
    }

    @Test fun `a game without a move and a finished one are not kept`() {
        store.save(GameId.CARGO, Game("1;new", isStarted = false))
        assertNull(store.saved(GameId.CARGO))
        store.save(GameId.CARGO, Game("1;on"))
        store.save(GameId.CARGO, Game("1;end", isOver = true))
        assertNull(store.saved(GameId.CARGO))
        assertNull(store.last())
    }

    @Test fun `when the last game ends, another unfinished one is offered`() {
        store.save(GameId.CHECKERS, Game("1;a"))
        store.save(GameId.TILES, Game("1;b"))
        store.save(GameId.TILES, Game("1;b", isOver = true))
        assertEquals(GameId.CHECKERS, store.last())
    }

    @Test fun `the page of the games offers only a game that still opens`() {
        val waits = TilesGame.start(3).run { play(hint()!!)!! }
        store.save(GameId.TILES, waits)
        val damaged = mapOf(GameId.CARGO to "1;3;2", GameId.SOLITAIRE to "1;3;0;zz", GameId.CHECKERS to "1;0;3;a1b2", GameId.DOMINOES to "2;3;66R")
        damaged.forEach { (game, text) -> store.save(game, Game(text)) }
        assertEquals(GameId.DOMINOES, store.last())
        assertEquals(GameId.TILES, store.resumable())
        damaged.keys.forEach { assertNull(store.saved(it)) }
        assertEquals(waits.encode(), store.saved(GameId.TILES))
    }

    @Test fun `the best score stays, the shortest time stays, wins are counted`() {
        assertTrue(store.finish(GameId.TILES, 900))
        assertFalse(store.finish(GameId.TILES, 400))
        assertEquals(900, store.record(GameId.TILES))
        assertTrue(store.finish(GameId.SOLITAIRE, 300))
        assertFalse(store.finish(GameId.SOLITAIRE, 301))
        assertTrue(store.finish(GameId.SOLITAIRE, 252))
        assertEquals(252, store.record(GameId.SOLITAIRE))
        repeat(3) { store.finish(GameId.DOMINOES, 1) }
        assertEquals(3, store.record(GameId.DOMINOES))
        assertEquals(0, store.record(GameId.CHECKERS))
    }

    @Test fun `options come back and a value of another version is the usual one`() {
        val chosen = GameOptions(vibration = false, lessMotion = true, level = CheckersLevel.HARD, pace = CargoPace.FAST)
        assertEquals(GameOptions(), store.options)
        store.options = chosen
        store.lastOpener = "PHONE"
        assertEquals(chosen, GamesStore(disk).options)
        assertEquals("PHONE", GamesStore(disk).lastOpener)
        disk.values["checkers_level"] = "UNKNOWN"
        disk.values["cargo_pace"] = 7
        disk.values["vibration"] = "yes"
        disk.values["TILES_best"] = -5
        disk.values["CARGO_best"] = "many"
        disk.values["CARGO_saved"] = 12
        assertEquals(GameOptions(lessMotion = true), store.options)
        assertEquals(0, store.record(GameId.TILES))
        assertEquals(0, store.record(GameId.CARGO))
        assertNull(store.saved(GameId.CARGO))
    }

    @Test fun `what the two retired games left behind is removed`() {
        disk.values["FLIGHT_mobile-v1_best"] = 17
        disk.values["RUN_mobile-v1_best"] = 255
        disk.values["muted"] = true
        disk.values["TILES_best"] = 64
        GamesStore(disk)
        assertEquals(setOf("TILES_best"), disk.values.keys)
    }

    /** Preferences in memory, with the ClassCastException of the real ones. */
    private class Memory : SharedPreferences {
        val values = mutableMapOf<String, Any?>()
        override fun getAll() = values
        override fun getString(key: String, default: String?) = values[key]?.let { it as String } ?: default
        override fun getInt(key: String, default: Int) = values[key]?.let { it as Int } ?: default
        override fun getBoolean(key: String, default: Boolean) = values[key]?.let { it as Boolean } ?: default
        override fun getLong(key: String, default: Long) = values[key]?.let { it as Long } ?: default
        override fun getFloat(key: String, default: Float) = values[key]?.let { it as Float } ?: default
        override fun getStringSet(key: String, default: Set<String>?) = default
        override fun contains(key: String) = key in values
        override fun registerOnSharedPreferenceChangeListener(listener: SharedPreferences.OnSharedPreferenceChangeListener?) = Unit
        override fun unregisterOnSharedPreferenceChangeListener(listener: SharedPreferences.OnSharedPreferenceChangeListener?) = Unit
        override fun edit(): SharedPreferences.Editor = object : SharedPreferences.Editor {
            private val changes = mutableListOf<() -> Unit>()
            private fun change(change: () -> Unit) = apply { changes += change }
            override fun putString(key: String, value: String?) = change { values[key] = value }
            override fun putInt(key: String, value: Int) = change { values[key] = value }
            override fun putBoolean(key: String, value: Boolean) = change { values[key] = value }
            override fun putLong(key: String, value: Long) = change { values[key] = value }
            override fun putFloat(key: String, value: Float) = change { values[key] = value }
            override fun putStringSet(key: String, value: Set<String>?) = change { values[key] = value }
            override fun remove(key: String) = change { values.remove(key) }
            override fun clear() = change { values.clear() }
            override fun commit(): Boolean { changes.forEach { it() }; return true }
            override fun apply() { commit() }
        }
    }
}
