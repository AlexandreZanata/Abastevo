package com.anpfuel.app.ui.stations

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Test

/** B-BR-SHARE-02. */
class StationShareTextTest {

    private val link = "See this station’s prices on Abastevo: https://abastevo.com.br/postos/0014bc61-32eb-4425-b3ba-ca5d3e1f1097/"

    @Test
    fun `name then city then the link line`() {
        assertEquals("PETROBEL\nJoão Pessoa, PB\n\n$link", stationShareText("PETROBEL", "João Pessoa, PB", link))
    }

    @Test
    fun `missing city leaves no empty line`() {
        assertEquals("PETROBEL\n\n$link", stationShareText(" PETROBEL ", "  ", link))
    }
}
