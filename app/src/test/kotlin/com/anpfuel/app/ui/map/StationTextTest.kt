package com.anpfuel.app.ui.map

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Test

// B-BR-MAP-PANEL-01: registry capitals become readable title case.
class StationTextTest {
    @Test fun `registry names become title case with lower-case connectors`() {
        assertEquals("Auto Posto Alto da Aclimacao Ltda", stationDisplayText("AUTO POSTO ALTO DA ACLIMACAO LTDA"))
        assertEquals("Rede Petrogas Comercio de Combustiveis Ltda", stationDisplayText("REDE PETROGAS COMERCIO DE COMBUSTIVEIS LTDA"))
        assertEquals("Posto e Conveniência São João", stationDisplayText("POSTO E CONVENIÊNCIA SÃO JOÃO"))
        assertEquals("A Pérola do Sul", stationDisplayText("A PÉROLA DO SUL"))
    }

    @Test fun `acronyms, states, numerals and unit letters stay as given`() {
        assertEquals("Avenida Aclimacao, 11 – Aclimacao, Sao Paulo/SP", stationDisplayText("AVENIDA ACLIMACAO, 11 – ACLIMACAO, SAO PAULO/SP"))
        assertEquals("Posto BR Km 10A S/A", stationDisplayText("POSTO BR KM 10A S/A"))
        assertEquals("Auto Posto Pedro II ME", stationDisplayText("AUTO POSTO PEDRO II ME"))
        assertEquals("Rodovia BR-163, Km 742", stationDisplayText("RODOVIA BR-163, KM 742"))
        assertEquals("Auto-Posto Quadra B", stationDisplayText("AUTO-POSTO QUADRA B"))
    }

    @Test fun `text that already has lower case is left alone`() {
        assertEquals("Posto da Vila — ipiranga", stationDisplayText("Posto da Vila — ipiranga"))
        assertEquals("", stationDisplayText("   "))
        assertEquals("123", stationDisplayText("123"))
    }

    @Test fun `addresses split into street and locality at the dash`() {
        assertEquals(
            StationAddress("Avenida Aclimacao, 11", "Aclimacao, Sao Paulo/SP"),
            stationAddress("AVENIDA ACLIMACAO, 11 – ACLIMACAO, SAO PAULO/SP"),
        )
        assertEquals(StationAddress("Rua Treze de Maio, 260", "Centro, Curitiba/PR"), stationAddress("RUA TREZE DE MAIO, 260 - CENTRO, CURITIBA/PR"))
        assertEquals(StationAddress("Rodovia BR-163, Km 742", null), stationAddress("RODOVIA BR-163, KM 742"))
        assertEquals(null, stationAddress(" "))
    }
}
