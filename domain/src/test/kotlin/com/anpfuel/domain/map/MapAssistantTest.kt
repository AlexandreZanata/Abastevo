package com.anpfuel.domain.map

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

class MapAssistantTest {
    private val source = listOf(
        AssistantPin("other", "Novo Posto Sol", null, fuel = true, charging = false),
        AssistantPin("ev", "Posto Sol", null, fuel = false, charging = true),
        AssistantPin("dual", "POSTO SÓL", "Aurora & Filhos", fuel = true, charging = true),
        AssistantPin("near", "Posto Solar", null, fuel = true, charging = false),
    )

    private fun lookup(raw: String, service: MapService = MapService.FUEL) =
        MapAssistant.lookup(raw, service, source.asSequence())

    @Test
    fun cityRequiresExplicitConsentAndOnlyAcceptsCityLabels() {
        assertNull(MapAssistant.city("Curitiba", consent = false))
        assertEquals("São Paulo / SP", MapAssistant.city("São Paulo / SP", consent = true))
        assertEquals("Pingo-d’Água", MapAssistant.city("Pingo-d’Água", consent = true))
        for (bad in listOf("", "4106902", "0.123, 0.456", "City\nGPS", "City/xx.io", "A".repeat(99))) {
            assertNull(MapAssistant.city(bad, consent = true))
        }
    }

    @Test
    fun structuredReplyOnlyMatchesTheChosenServiceByWholeWordsAndPrioritizesExactNames() {
        assertEquals(listOf("dual", "other"), lookup("ABAST: Posto Sol"))
        assertEquals(listOf("ev", "dual"), lookup("Posto Sol", MapService.CHARGING))
        assertEquals(listOf("dual"), lookup("aurora & FILHOS"))
    }

    @Test
    fun validButUnknownRepliesAndEmptyMapsNeverCreateMatches() {
        assertEquals(emptyList<String>(), lookup("ABAST: Inventado"))
        assertEquals(emptyList<String>(), MapAssistant.lookup("Posto", MapService.FUEL, emptySequence()))
    }

    @Test
    fun invalidRepliesCannotBecomeCommandsRoutesOrQueries() {
        for (bad in listOf(
            "", "ABAST:", "ABAST: A", "a".repeat(81), "geo:0,0", "https://example.invalid",
            "ABAST: Posto Sol\nGO", "Posto Sol\r", "ABAST: ABAST: Sol", "00.123, -00.456", "123456",
            "ABAST: Sol\u202E", "Sol\u200B", "go://route", "<script>", "a@example.invalid",
        )) {
            assertNull(lookup(bad))
        }
    }

    @Test
    fun punctuationOfRealStationNamesIsAccepted() {
        val names = listOf(
            "J. S. PETRÓLEO", "POSTO MODELO LTDA.", "POSTO A/B, CENTRO", "POSTO SOL (MATRIZ)", "POSTO Z+Z 10",
            "POSTO SANTA BARBARA D`OESTE", "POSTO D´OESTE", "1º DE MAIO", "3ª AVENIDA",
            "POSTO SA\u0303O JOA\u0303O",
        )
        for (name in names) {
            val pins = sequenceOf(source.last(), AssistantPin("target", name, null, fuel = true, charging = false))
            assertEquals(listOf("target"), MapAssistant.lookup("ABAST: $name", MapService.FUEL, pins), name)
        }
        assertEquals(listOf("dual", "other"), lookup("Posto So\u0301l."))
    }

    @Test
    fun theCitySearchReceivesOnlyTheCheckedName() {
        for (reply in listOf(" ABAST: Posto Distante ", "Posto Distante.", "ABAST: Posto Distante, ")) {
            assertEquals("Posto Distante", MapAssistant.placeName(reply))
        }
        for (bad in listOf("geo:0,0", "https://example.invalid", "00.123, -00.456", "Posto\nSol", "")) {
            assertNull(MapAssistant.placeName(bad))
        }
        assertEquals("Posto S\u00E3o Jos\u00E9", MapAssistant.placeName("Posto Sa\u0303o Jose\u0301"))
        assertEquals("Posto Sao Jose", MapAssistant.withoutAccents("Posto S\u00E3o Jos\u00E9"))
    }

    @Test
    fun aWebAddressWithoutItsSchemeIsStillNotAName() {
        for (bad in listOf("www.example.invalid", "ABAST: WWW.exemplo.com", "posto.com.br", "example.invalid/posto")) {
            assertNull(MapAssistant.placeName(bad), bad)
            assertNull(lookup(bad), bad)
        }
        for (name in listOf("AUTO POSTO WWW.8 LTDA", "VITTA.COM COMBUSTIVEIS", "S.A/FILIAL", "J.COM. DE PETROLEO")) {
            assertEquals(name, MapAssistant.placeName(name))
        }
    }

    @Test
    fun boundedCandidatesKeepDistinctPinsEvenWhenTheirNamesMatch() {
        val pins = (1..20).asSequence().map { source.first().copy(uuid = it.toString()) }
        assertEquals(listOf("1", "2", "3", "4", "5"), MapAssistant.lookup("Posto", MapService.FUEL, pins))
    }
}
