package com.anpfuel.app.ui.map

import java.util.Locale

/** Display-only formatting of registry station text (B-BR-MAP-PANEL-01). */

private val PT_BR: Locale = Locale.forLanguageTag("pt-BR")
private val LETTERS = Regex("\\p{L}+")
private val ROMAN = Regex("^[IVXL]{2,}$")
private val CONNECTORS = setOf(
    "A", "AS", "O", "OS", "E", "DA", "DAS", "DE", "DO", "DOS", "DI", "DU",
    "EM", "NA", "NAS", "NO", "NOS", "AO", "AOS", "À", "ÀS",
)
private val ACRONYMS = setOf("BR", "ME", "EPP", "EIRELI", "GNV", "GLP", "CNPJ", "DF")
private val ADDRESS_DASH = Regex("\\s+[–—-]\\s+")

/**
 * Registry names and addresses arrive in capitals. Show them in title case,
 * keeping connectors lower case and acronyms, state codes, Roman numerals and
 * letters next to digits as given. Text with any lower-case letter was typed
 * by a person and stays unchanged.
 */
internal fun stationDisplayText(raw: String): String {
    val text = raw.trim()
    if (text.any { it.isLowerCase() }) return text
    return LETTERS.replace(text) { match ->
        val word = match.value
        val before = text.getOrNull(match.range.first - 1)
        val after = text.getOrNull(match.range.last + 1)
        when {
            match.range.first == 0 -> capitalized(word)
            before?.isDigit() == true || after?.isDigit() == true -> word
            word in ACRONYMS || ROMAN.matches(word) -> word
            word.length <= 2 && (before == '/' || after == '/') -> word
            word in CONNECTORS -> word.lowercase(PT_BR)
            word.length == 1 -> word
            else -> capitalized(word)
        }
    }
}

private fun capitalized(word: String): String =
    word.lowercase(PT_BR).replaceFirstChar { it.titlecase(PT_BR) }

internal data class StationAddress(val street: String, val locality: String?)

/** Splits "street, number – district, city/UF" into its two display lines. */
internal fun stationAddress(raw: String): StationAddress? {
    if (raw.isBlank()) return null
    val parts = raw.trim().split(ADDRESS_DASH, limit = 2)
    val locality = parts.getOrNull(1)?.takeIf { it.isNotBlank() }?.let(::stationDisplayText)
    return StationAddress(stationDisplayText(parts[0]), locality)
}
