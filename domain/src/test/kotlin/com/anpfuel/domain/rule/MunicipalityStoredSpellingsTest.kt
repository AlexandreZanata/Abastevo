package com.anpfuel.domain.rule

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Test

/** BR-016: ANP rows keep punctuation that the search key drops. */
class MunicipalityStoredSpellingsTest {

    @Test
    fun `punctuated names match both the search key and the published row`() {
        assertEquals(listOf("JI PARANA", "JI-PARANA"), spellings("Ji-Paraná"))
        assertEquals(listOf("SANTA BARBARA DOESTE", "SANTA BARBARA D'OESTE"), spellings(" SANTA BÁRBARA  D'OESTE "))
    }

    @Test
    fun `other names keep a single indexed lookup`() {
        assertEquals(listOf("SAO PAULO"), spellings("São Paulo"))
        assertEquals(listOf("SORRISO"), spellings("SORRISO"))
    }

    @Test
    fun `the search key itself does not change`() {
        assertEquals("JI PARANA", MunicipalitySearchTextNormalizer.normalize(" Ji-Paraná "))
        assertEquals("OLHOS DAGUA", MunicipalitySearchTextNormalizer.normalize("OLHOS-D'ÁGUA"))
    }

    private fun spellings(name: String) = MunicipalitySearchTextNormalizer.storedSpellings(name)
}
