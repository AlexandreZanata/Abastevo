package com.anpfuel.domain.rule

import java.text.Normalizer

/**
 * Accent-insensitive normalization for municipality FTS ranking (BR-017).
 */
object MunicipalitySearchTextNormalizer {

    private val DIACRITIC_MARKS_REGEX = Regex("\\p{Mn}+")
    private val WHITESPACE_REGEX = Regex("\\s+")

    fun normalize(text: String): String =
        foldAccents(text.replace("'", "").replace("-", " "))

    /**
     * Spellings an imported ANP row can carry for the catalog name [text] (BR-016).
     * ANP sheets keep the punctuation ("JI-PARANA") that the search key drops
     * ("JI PARANA"), and rows of past weeks are stored exactly as published.
     */
    fun storedSpellings(text: String): List<String> =
        listOf(normalize(text), foldAccents(text)).distinct()

    /** Whether [name] contains what was typed, whatever the case and the accents of either. */
    fun matches(name: String, query: String): Boolean = normalize(name).contains(normalize(query))

    private fun foldAccents(text: String): String =
        Normalizer.normalize(text.trim(), Normalizer.Form.NFD)
            .replace(DIACRITIC_MARKS_REGEX, "")
            .replace(WHITESPACE_REGEX, " ")
            .uppercase()
}
