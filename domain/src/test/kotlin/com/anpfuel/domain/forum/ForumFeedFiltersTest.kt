package com.anpfuel.domain.forum

import com.anpfuel.domain.rule.MunicipalitySearchTextNormalizer
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class ForumFeedFiltersTest {
    private val sorriso = ForumFeedFilters(
        uf = "MT", municipalityIbge = 5107925, fuelProduct = "ETHANOL",
        stationId = "11111111-1111-1111-1111-111111111111",
    )

    @Test
    fun `another state drops the city and the station but keeps the fuel`() {
        assertEquals(ForumFeedFilters(uf = "SP", fuelProduct = "ETHANOL"), sorriso.withState("SP"))
        assertEquals(ForumFeedFilters(fuelProduct = "ETHANOL"), sorriso.withState(null))
    }

    @Test
    fun `choosing the same state keeps everything`() {
        assertEquals(sorriso, sorriso.withState("MT"))
    }

    @Test
    fun `a city brings its state and drops the station of the old city`() {
        val moved = sorriso.withMunicipality("SP", 3550308)
        assertEquals(ForumFeedFilters(uf = "SP", municipalityIbge = 3550308, fuelProduct = "ETHANOL"), moved)
    }

    @Test
    fun `all cities keeps the state and drops the station`() {
        val anywhere = sorriso.withMunicipality(null, null)
        assertEquals(ForumFeedFilters(uf = "MT", fuelProduct = "ETHANOL"), anywhere)
    }

    @Test
    fun `choosing the same city keeps the station`() {
        assertEquals(sorriso, sorriso.withMunicipality("MT", 5107925))
    }

    @Test
    fun `a name is found without regard to case or accents`() {
        assertTrue(MunicipalitySearchTextNormalizer.matches("São José dos Campos", "sao jose"))
        assertTrue(MunicipalitySearchTextNormalizer.matches("POSTO PRACA DAS FONTES", "Praça"))
        assertTrue(MunicipalitySearchTextNormalizer.matches("Sorriso", ""))
        assertFalse(MunicipalitySearchTextNormalizer.matches("Sorriso", "Sinop"))
    }
}
