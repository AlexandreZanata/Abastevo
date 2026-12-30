package com.anpfuel.domain.portable

import com.anpfuel.domain.portable.FuelBoardOcr.Token
import kotlin.math.abs
import kotlin.math.tan

/** Restore broken lettering before approximate spelling correction or price association. */
internal object FuelBoardLabels {
    val paymentWords = setOf(
        "VISTA", "AVISTA", "DINHEIRO", "CARTAO", "CARTOES", "CREDITO", "DEBITO", "PIX", "APP", "CLUBE",
        "APLICATIVO", "ASSOCIADO", "ASSOCIADOS", "MEMBRO", "MEMBROS", "SOCIO", "SOCIOS",
        "FIDELIDADE", "PROMOCAO", "DESCONTO", "DESCONTOS", "CASHBACK",
    )
    /** Printed on receipts, and also on stickers beside the prices. */
    val noticeWords = setOf("ICMS", "IMPOSTO", "IMPOSTOS", "TRIBUTO", "TRIBUTOS", "PONTOS")
    val nonPriceWords = setOf(
        "TOTAL", "VOLUME", "LITROS", "TEL", "TELEFONE", "FONE", "WHATSAPP", "CONTATO", "DATA", "VALIDADE",
        "DESCONTO", "DESCONTOS", "ECONOMIZE", "ECONOMIA", "CASHBACK",
    )
    private val words = setOf(
        "ETANOL", "ALCOOL", "GASOLINA", "DIESEL", "ADITIVADA", "ADITIVADO", "COMUM", "PREMIUM", "PODIUM",
        "GNV", "GASNATURAL", "GRID", "VPOWER", "OCTAPRO", "RACING",
    ) + paymentWords + nonPriceWords + noticeWords
    private val longest = words.maxOf { it.length }
    private val pieces = Regex("""[\p{L}\p{M}\d|!]+""")

    // Match complete names only. A price, grade or isolated icon never goes through digit substitution.
    private fun fits(s: String, word: String) = s.length <= word.length && s.indices.all { i ->
        val c = s[i]
        c == word[i] || when (word[i]) {
            'O' -> c == '0'
            'A' -> c == '4'
            'E' -> c == '3'
            'S' -> c == '5'
            'I', 'L' -> c == '1' || c == '|' || c == '!'
            else -> false
        }
    }

    private fun complete(s: String): String? {
        if (s.length !in 3..longest) return null
        val matched = if (s in words) s else {
            if (s.count(Char::isLetter) < 4) return null
            words.firstOrNull { it.length == s.length && fits(s, it) } ?: return null
        }
        return when (matched) {
            "VPOWER" -> "V-POWER"
            "GASNATURAL" -> "GAS NATURAL"
            else -> matched
        }
    }

    /** Preserve punctuation outside the matched span, including price separators and payment terms. */
    fun restore(text: String): String {
        if (text.length !in 3..256 || text.none { it.isWhitespace() || it in "·•\u200b|!01345" }) return text
        val spans = pieces.findAll(text).toList()
        val out = StringBuilder()
        var from = 0
        var i = 0
        while (i < spans.size) {
            val start = spans[i].range.first
            var fragment = ""
            for (j in i until spans.size) {
                if (j > i && (spans[j - 1].range.last + 1 until spans[j].range.first).any {
                        !text[it].isWhitespace() && text[it] !in "·•\u200b"
                    }) break
                fragment += FuelBoardOcr.normalize(spans[j].value)
                if (fragment.length > longest || words.none { fits(fragment, it) }) break
                val match = complete(fragment) ?: continue
                if (j > i && spans[j].value.all(Char::isDigit)) break
                if (j > i || fragment != match) {
                    out.append(text, from, start).append(match)
                    from = spans[j].range.last + 1
                    i = j
                }
                break
            }
            i++
        }
        return if (from == 0) text else out.append(text, from, text.length).toString()
    }

    /** Some recognizers give us only word boxes. Consume a unique adjacent chain on one baseline. */
    fun join(tokens: List<Token>): List<Token> {
        if (tokens.size < 2) return tokens
        val ordered = tokens.sortedBy { it.left }
        val fragments = ordered.map { FuelBoardOcr.normalize(it.text.trim()) }
        val consumed = mutableSetOf<Token>()
        val joined = mutableListOf<Token>()
        for ((index, first) in ordered.withIndex()) {
            var letters = fragments[index]
            if (first in consumed || letters.isEmpty()) continue
            val grade = partialGrade.matches(letters)
            if (!grade && words.none { letters.length < it.length && fits(letters, it) }) continue
            val chain = mutableListOf(first)
            for (next in index + 1 until ordered.size) {
                val part = ordered[next]
                val last = chain.last()
                if (part.left - last.right > first.height * 0.8) break
                if (part.left < last.right - 2 || !aligned(first, part, followTilt = true)) continue
                if (part in consumed || fragments[next].isEmpty()) break
                // A second box at this position makes the proposed continuation ambiguous.
                if (hasAlternative(ordered, next)) break
                val candidate = letters + fragments[next]
                if (grade) {
                    if (!gradePrefix.matches(candidate)) break
                } else if (words.none { fits(candidate, it) }) break
                letters = candidate
                chain += part
                if (!grade && complete(letters) != null) break
            }
            if (chain.size < 2) continue
            val name = if (grade) {
                // Retain the whole digit run, including malformed grades such as S100.
                // A single numeric box is already handled by the S + digits rule.
                if (chain.size == 2 && fragments[index].removeSuffix("-") == "S" &&
                    chain.last().text.trim().all(Char::isDigit)
                ) continue
                letters
            } else {
                if (chain.last().text.trim().all(Char::isDigit)) continue
                complete(letters) ?: continue
            }
            consumed.addAll(chain)
            joined += Token(name, first.left, chain.minOf { it.top }, chain.last().right, chain.maxOf { it.bottom }, first.angle)
        }
        if (joined.isEmpty()) return tokens
        return (tokens.filterNot { it in consumed } + joined).distinct()
    }

    private val partialGrade = Regex("""S-?(?:[1IL]|5[0O]?)?""")
    private val gradePrefix = Regex("""S-?[15IL][0O]{0,4}""")

    private fun hasAlternative(ordered: List<Token>, index: Int): Boolean {
        val part = ordered[index]
        for (i in index + 1 until ordered.size) {
            if (ordered[i].left > part.left + 2) break
            if (aligned(part, ordered[i])) return true
        }
        return false
    }

    /** Only a complete E/G/D price column disambiguates E. The other two symbols lack a grade. */
    fun ethanolPrice(tokens: List<Token>, values: List<Pair<Token, Long>>): Long? {
        val symbols = tokens.filter { icon(it) in icons }
        if (symbols.size !in 3..8) return null
        val names = symbols.map(::icon)
        if (!names.containsAll(icons) || names.count { it == "E" } != 1) return null
        val ethanol = symbols[names.indexOf("E")]
        if (symbols.sortedBy { it.top }.zipWithNext().any { (a, b) -> a.bottom > b.top }) return null
        val column = symbols.map { symbol ->
            if (abs(symbol.cx - ethanol.cx) > ethanol.height * 0.65) return null
            values.singleOrNull { (value, _) ->
                value.text.firstOrNull()?.isDigit() == true && aligned(symbol, value) &&
                    value.left - symbol.right in -(symbol.height / 6)..(symbol.height * 3)
            } ?: return null
        }
        val reference = column[names.indexOf("E")].first
        if (column.any { abs(it.first.left - reference.left) > reference.height * 0.7 }) return null
        if (column.distinctBy { it.second }.size != symbols.size) return null
        if (values.any { (other, amount) ->
                symbols.any { aligned(it, other) } && column.none { (box, price) ->
                    price == amount && abs(box.right - other.right) <= 2 && aligned(box, other)
                }
            }) return null
        if (reference.text.none { it == ',' || it == '.' }) return null
        return column[names.indexOf("E")].second.takeIf { it > 0 }
    }

    private val icons = setOf("E", "G", "D")
    private fun icon(token: Token) = token.text.trim().removeSuffix("=").uppercase()

    private fun aligned(a: Token, b: Token, followTilt: Boolean = false): Boolean {
        val h = maxOf(a.height, b.height)
        if (minOf(a.height, b.height) < h * 0.55) return false
        val slope = if (followTilt && abs(a.angle) >= FuelBoardFraming.MIN_SKEW_DEGREES) {
            if (abs(a.angle) > FuelBoardFraming.MAX_SKEW_DEGREES ||
                abs(a.angle - b.angle) > FuelBoardFraming.MIN_SKEW_DEGREES
            ) return false
            tan(Math.toRadians(a.angle.toDouble()))
        } else 0.0
        return abs(b.cy - a.cy - slope * (b.cx - a.cx)) <= h * 0.36
    }
}
