package com.anpfuel.domain.games

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import java.io.File

class GameCoreTest {
    @Test fun `random sequence and shuffle are the shared ones`() {
        for ((rule, input, expected) in gameCases("core-v1")) {
            val parts = input.split(";")
            val actual = when (rule) {
                "random" -> GameRandom(parts[0].toLong().toInt()).let { r -> parts[1].split(" ").joinToString(" ") { "${r.next(it.toInt())}" } }
                "shuffle" -> GameRandom(parts[0].toLong().toInt()).shuffled((0 until parts[1].toInt()).toList()).joinToString(" ")
                "record" -> "${GameRecords.next(GameId.valueOf(parts[0]), parts[1].toInt(), parts[2].toInt())}"
                "fit" -> GameTableFit.of(parts[0].toFloat(), parts[1].toFloat(), parts[2].toFloat(), parts[3].toFloat())
                    .let { "${(it.scale * 1000).toInt()};${it.showsTitle}" }
                else -> error(rule)
            }
            assertEquals(expected, actual, "$rule | $input")
        }
    }

    @Test fun `a shuffle keeps every item once`() {
        val cards = (0 until 52).toList()
        for (seed in 0..200) assertEquals(cards, GameRandom(seed).shuffled(cards).sorted())
    }

    @Test fun `the first card is spread evenly`() {
        val counts = IntArray(8)
        val random = GameRandom(20_261_229)
        repeat(8_000) { counts[random.shuffled((0 until 8).toList()).first()]++ }
        assertTrue(counts.all { it in 850..1150 }, counts.toList().toString())
    }

    @Test fun `a damaged record is no record`() {
        assertEquals(0, GameRecords.sanitize(-1))
        assertEquals(0, GameRecords.sanitize(Int.MAX_VALUE))
    }

    @Test fun `a screen without room gives an empty table`() {
        assertEquals(0f, GameTableFit.of(0f, 0f, 100f, 400f).scale)
        assertFalse(GameTableFit.of(412f, 0f, 100f, 400f).showsTitle)
        assertEquals(0f, GameTableFit.of(412f, 0f, 100f, 400f).scale)
    }
}

/** The cases of `contracts/testdata/games` that `Game*Tests.swift` reads too: rule, input, expected. */
internal fun gameCases(name: String): List<Triple<String, String, String>> =
    listOf(File("../contracts/testdata/games/$name.psv"), File("contracts/testdata/games/$name.psv")).first { it.exists() }
        .readLines().filter { it.isNotBlank() && !it.startsWith("#") }
        .map { row -> row.split("|", limit = 3).map(String::trim).let { Triple(it[0], it[1], it[2]) } }
        .also { check(it.isNotEmpty()) }
