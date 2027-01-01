package com.anpfuel.domain.contract

import java.io.File
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue

/**
 * Replays the cases of a Lean model (contracts/lean) against the real function.
 * Rule: docs/architecture/rule-contracts.md. A number is a Long, an object a Map.
 */
object LeanContract {
    fun replay(model: String, answer: (Map<String, Any?>) -> Any?) {
        @Suppress("UNCHECKED_CAST")
        replayAny(model) { answer(it as Map<String, Any?>) }
    }

    /** The same for a model whose input is one text. */
    fun replayText(model: String, answer: (String) -> Any?) = replayAny(model) { answer(it as String) }

    private fun replayAny(model: String, answer: (Any?) -> Any?) {
        val name = "contracts/testdata/lean/$model.json"
        val file = listOf(File("../$name"), File(name)).firstOrNull(File::isFile) ?: error("Missing $name")
        val root = Reader(file.readText()).value() as Map<*, *>
        assertEquals(model, root["model"])
        val cases = root["cases"] as List<*>
        assertTrue(cases.isNotEmpty(), "$model has no cases")
        for (case in cases) {
            val input = (case as Map<*, *>)["in"]
            assertEquals(case["out"], answer(input), "$model $input")
        }
    }

    /** The subset of JSON that the Lean tool writes: no exponents. */
    private class Reader(private val text: String) {
        private var at = 0

        fun value(): Any? {
            space()
            return when (val c = text[at]) {
                '{' -> buildMap { sequence('}') { val key = string(); space(); take(':'); put(key, value()) } }
                '[' -> buildList { sequence(']') { add(value()) } }
                '"' -> string()
                't' -> word("true", true)
                'f' -> word("false", false)
                'n' -> word("null", null)
                else -> number(c)
            }
        }

        private fun sequence(end: Char, item: () -> Unit) {
            at++
            space()
            if (text[at] == end) { at++; return }
            while (true) {
                space()
                item()
                space()
                if (text[at] == end) { at++; return }
                take(',')
            }
        }

        private fun string(): String = buildString {
            take('"')
            while (text[at] != '"') {
                if (text[at] != '\\') { append(text[at++]); continue }
                at++
                when (val c = text[at++]) {
                    'n' -> append('\n')
                    't' -> append('\t')
                    'r' -> append('\r')
                    'u' -> { append(text.substring(at, at + 4).toInt(16).toChar()); at += 4 }
                    else -> append(c)
                }
            }
            at++
        }

        private fun number(first: Char): Any {
            require(first == '-' || first.isDigit()) { "unexpected $first at $at" }
            val start = at
            while (at < text.length && (text[at].isDigit() || text[at] in "-.")) at++
            val raw = text.substring(start, at)
            return raw.toLongOrNull() ?: raw.toBigDecimal()
        }

        private fun <T> word(expected: String, value: T): T {
            require(text.startsWith(expected, at)) { "unexpected text at $at" }
            at += expected.length
            return value
        }

        private fun take(expected: Char) {
            require(text[at] == expected) { "expected $expected at $at" }
            at++
        }

        private fun space() { while (at < text.length && text[at].isWhitespace()) at++ }
    }
}
