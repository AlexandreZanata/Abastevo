package com.anpfuel.domain.community

import com.anpfuel.domain.valueobject.BrazilianState
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class DriverRankingTest {
    private val city = FeedCity("5103403", BrazilianState.MATO_GROSSO, "Cuiabá")

    @Test
    fun regionalResultsRequireAnExplicitLocalityAndNationalRequestsSendNone() {
        assertThrows(IllegalArgumentException::class.java) { DriverRanking(DriverArea.CITY, null) }
        assertThrows(IllegalArgumentException::class.java) { DriverRanking(DriverArea.STATE, null) }
        val local = DriverRanking(DriverArea.CITY, city)
        assertEquals("5103403", local.cityCode)
        assertEquals("MT", local.stateCode)
        val state = DriverRanking(DriverArea.STATE, city)
        assertEquals("MT", state.stateCode)
        assertNull(state.cityCode)
        val brazil = DriverRanking(DriverArea.BRAZIL, city)
        assertNull(brazil.cityCode)
        assertNull(brazil.stateCode)
    }

    @Test
    fun rejectPrivateIdentifiersOrInvalidTotalsEvenFromTheServer() {
        DriverProfile("abcd-efgh-jkmn", 0, false)
        for (key in listOf("", "me", "../private", "ABCD-EFGH-JKMN", "12345", "name@example.invalid")) {
            assertThrows(IllegalArgumentException::class.java) { DriverProfile(key, 1, true) }
        }
        assertThrows(IllegalArgumentException::class.java) { DriverProfile("abcd-efgh-jkmn", -1, false) }
    }

    @Test
    fun theChosenPublicNameReplacesTheAliasOnlyWhenTheOwnerConfirmedOne() {
        // B-BR-DRIVER-PROFILE-01: the alias stays the key, the name is what people read.
        assertEquals("Marina Souza", DriverProfile("abcd-efgh-jkmn", 3, false, "Marina Souza").shownName)
        assertEquals("abcd-efgh-jkmn", DriverProfile("abcd-efgh-jkmn", 3, false).shownName)
        assertEquals("Zoë 🚚", DriverProfile("abcd-efgh-jkmn", 3, false, "Zoë 🚚").shownName)
        for (name in listOf("", " ", "a", "  ", "x".repeat(41))) {
            assertThrows(IllegalArgumentException::class.java) { DriverProfile("abcd-efgh-jkmn", 1, true, name) }
        }
        DriverProfile("abcd-efgh-jkmn", 1, true, "🚚".repeat(40))
    }

    @Test
    fun similarityMeasuresStructureAcrossTheWholeImageIncludingPartialEdgeBlocks() {
        val image = IntArray(13 * 17) { if (it % 2 == 0) 0 else 0xffffff }
        assertEquals(1.0, DriverPhoto.similarity(image, image, 13, 17), 1e-8)
        val similar = IntArray(image.size) { image[it] xor 0x010101 }
        assertTrue(DriverPhoto.similarity(image, similar, 13, 17) >= 0.9)
        val inverted = IntArray(image.size) { image[it] xor 0xffffff }
        assertTrue(DriverPhoto.similarity(image, inverted, 13, 17) < 0.9)
        assertThrows(IllegalArgumentException::class.java) { DriverPhoto.similarity(image, image, 13, 16) }
    }

    @Test
    fun rejectLowQualityOrOversizedOrUnrecognizedPhotoBytes() {
        val jpeg = byteArrayOf(-1, -40, -1, -39)
        assertThrows(IllegalArgumentException::class.java) { DriverPhoto(jpeg, 89, 0.99) }
        assertThrows(IllegalArgumentException::class.java) { DriverPhoto(jpeg, 90, 0.899) }
        assertThrows(IllegalArgumentException::class.java) { DriverPhoto(jpeg, 99, Double.NaN) }
        assertThrows(IllegalArgumentException::class.java) { DriverPhoto(byteArrayOf(1, 2), 95, 0.99) }
        assertThrows(IllegalArgumentException::class.java) { DriverPhoto(jpeg + ByteArray(512 * 1024), 95, 0.99) }
    }
}
