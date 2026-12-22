package com.anpfuel.app.capture

import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.FuelProduct.CNG
import com.anpfuel.domain.valueobject.FuelProduct.DIESEL_S10
import com.anpfuel.domain.valueobject.FuelProduct.DIESEL_S500
import com.anpfuel.domain.valueobject.FuelProduct.ETHANOL
import com.anpfuel.domain.valueobject.FuelProduct.GASOLINE_PREMIUM
import com.anpfuel.domain.valueobject.FuelProduct.GASOLINE_PREMIUM_GRADE
import com.anpfuel.domain.valueobject.FuelProduct.GASOLINE_REGULAR
import com.anpfuel.domain.valueobject.FuelProduct.LPG_P13
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Test

class ReviewPricesTest {
    private val board = mapOf(GASOLINE_REGULAR to "6,650", GASOLINE_PREMIUM to "6,890", ETHANOL to "4,350", DIESEL_S10 to "6,590")
    private fun missing(known: Map<FuelProduct, String>) = FuelProduct.entries.filter { it !in known }

    @Test
    fun `a zero third decimal is hidden and nothing else changes`() {
        assertEquals("6,65", shownPrice("6,650"))
        assertEquals("6,659", shownPrice("6,659"))
        assertEquals("6,60", shownPrice("6,60"))
        assertEquals("6,6000", shownPrice("6,6000"))
        assertEquals("", shownPrice(""))
        assertEquals("abc0", shownPrice("abc0"))
    }

    @Test
    fun `rows follow the board and every fuel has a place`() {
        assertEquals(FuelProduct.entries.toSet(), REVIEW_ORDER.toSet())
        assertEquals(FuelProduct.entries.size, REVIEW_ORDER.size)
        assertEquals(listOf(GASOLINE_REGULAR, GASOLINE_PREMIUM, ETHANOL), reviewFuels(board, setOf(DIESEL_S10)))
    }

    @Test
    fun `the dearest unnamed price suggests Podium first`() {
        assertEquals(listOf(GASOLINE_PREMIUM_GRADE, DIESEL_S500), likelyFuels("8,390", board, missing(board)))
    }

    @Test
    fun `a price well below gasoline suggests ethanol first`() {
        val known = mapOf(GASOLINE_REGULAR to "6,290")
        assertEquals(ETHANOL, likelyFuels("4,390", known, missing(known)).first())
    }

    @Test
    fun `fuels already on the list are never suggested again`() {
        assertFalse(likelyFuels("6,650", board, missing(board)).any { it in board })
        assertEquals(emptyList<FuelProduct>(), likelyFuels("6,650", board, emptyList()))
    }

    @Test
    fun `without a named price the common fuels come in board order`() {
        assertEquals(listOf(GASOLINE_REGULAR, ETHANOL, GASOLINE_PREMIUM), likelyFuels("6,650", emptyMap(), FuelProduct.entries))
        assertEquals(listOf(GASOLINE_REGULAR, ETHANOL, GASOLINE_PREMIUM), likelyFuels("?", mapOf(CNG to "4,500"), FuelProduct.entries))
    }

    @Test
    fun `a blank typed price and bottled gas never set the scale`() {
        val known = mapOf(GASOLINE_REGULAR to "", LPG_P13 to "110,000", DIESEL_S500 to "6,100")
        assertEquals(GASOLINE_PREMIUM_GRADE, likelyFuels("8,390", known, missing(known)).first())
    }
}
