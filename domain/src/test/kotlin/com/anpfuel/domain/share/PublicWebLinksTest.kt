package com.anpfuel.domain.share

import java.io.File
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/** B-BR-SHARE-01 and B-BR-SHARE-03. */
class PublicWebLinksTest {

    @Test
    fun `slug follows the vectors shared with the portal generator`() {
        val vectors = File("../contracts/testdata/share-links/slug-v1.psv").readLines()
            .filter { it.isNotEmpty() && !it.startsWith("#") }
            .map { it.replace("\\s", " ").split("|", limit = 2) }
        assertTrue(vectors.size >= 10)
        vectors.forEach { (input, slug) -> assertEquals(slug, PublicWebLinks.slug(input), input) }
    }

    @Test
    fun `station link uses the lowercase canonical id`() {
        assertEquals(
            "https://abastevo.com.br/postos/0014bc61-32eb-4425-b3ba-ca5d3e1f1097/",
            PublicWebLinks.station("0014BC61-32EB-4425-B3BA-CA5D3E1F1097"),
        )
    }

    @Test
    fun `the web history uses a validated id and only portal languages`() {
        val id = "0014bc61-32eb-4425-b3ba-ca5d3e1f1097"
        for ((language, route) in listOf("en" to "en/stations", "es" to "es/estaciones",
            "pt" to "postos", "ja" to "postos", "es/../../" to "postos")) {
            assertEquals(
                "https://abastevo.com.br/$route/$id/#anp-history",
                PublicWebLinks.stationHistory(id.uppercase(), language),
            )
        }
        for (bad in listOf("", "05248833000190", "$id?ref=x", "$id#extra", "../$id")) {
            assertNull(PublicWebLinks.stationHistory(bad, "pt"))
        }
    }

    @Test
    fun `a station without a canonical id has no link`() {
        assertNull(PublicWebLinks.station("05248833000190"))
        assertNull(PublicWebLinks.station(""))
        assertNull(PublicWebLinks.station("../precos/"))
    }

    @Test
    fun `city link uses the state and the city slug`() {
        assertEquals("https://abastevo.com.br/precos/sp/sao-paulo/", PublicWebLinks.city("SP", "SÃO PAULO"))
        assertEquals("https://abastevo.com.br/precos/pb/joao-pessoa/", PublicWebLinks.city("pb", "JOAO PESSOA"))
    }

    @Test
    fun `a city link needs a valid state and a name`() {
        assertNull(PublicWebLinks.city(null, "SÃO PAULO"))
        assertNull(PublicWebLinks.city("SP", null))
        assertNull(PublicWebLinks.city("SP", " '’ "))
        assertNull(PublicWebLinks.city("XX", "Cidade"))
        assertNull(PublicWebLinks.city("S", "Cidade"))
    }
}
