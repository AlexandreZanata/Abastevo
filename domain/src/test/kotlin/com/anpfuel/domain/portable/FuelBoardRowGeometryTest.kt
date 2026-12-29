package com.anpfuel.domain.portable

import com.anpfuel.domain.portable.FuelBoardOcr.Row
import com.anpfuel.domain.portable.FuelBoardOcr.Token
import com.anpfuel.domain.valueobject.FuelProduct
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class FuelBoardRowGeometryTest {
    private fun box(text: String, x: Int, y: Int, w: Int, h: Int) = Token(text, x, y, x + w, y + h)

    @Test fun aWideLedLineDoesNotCaptureThePriceBelowItsTwoReadingElements() {
        val first = listOf(box("ETANOL 432", 10, 10, 200, 40), box("ETANOL", 10, 10, 65, 40),
            box("432", 80, 10, 130, 40))
        val second = box("5,98", 105, 95, 100, 40)
        for (tokens in listOf(first + second, (first + second).reversed())) {
            val found = FuelBoardOcr.associate(tokens)
            assertEquals(listOf(Row(FuelProduct.ETHANOL, 4320)), found.rows)
            assertEquals(listOf(5980L), found.orphans)
        }
        val offers = FuelBoardOcr.associate(first + second + box("ETANOL", 10, 95, 65, 40))
        assertTrue(offers.rows.isEmpty())
        assertEquals(setOf(4320L, 5980L), offers.competingAmounts[FuelProduct.ETHANOL])
        // Neither an absent child nor a disagreeing digit box can prove a duplicated line.
        assertTrue(FuelBoardOcr.associate(first.dropLast(1) + second).rows.none { it.amountMilli == 4320L })
        assertTrue(FuelBoardOcr.associate(first.dropLast(1) + box("439", 80, 10, 130, 40) + second).rows.isEmpty())
    }

    @Test fun slightlyOverlappingWordsCanStillSpellAnExplicitDieselGrade() {
        fun panel(overlap: Int) = listOf(
            box("DIESEL", 10, 10, 80, 40), box("S-10", 90 - overlap, 10, 80, 40),
            box("ADITIVADO", 10, 55, 115, 40), box("6,86", 210, 10, 155, 86))
        for (tokens in listOf(panel(20), panel(14).reversed())) {
            assertEquals(listOf(Row(FuelProduct.DIESEL_S10, 6860)), FuelBoardOcr.associate(tokens).rows)
        }
        assertTrue(FuelBoardOcr.associate(panel(30)).rows.isEmpty())
        assertTrue(FuelBoardOcr.associate(panel(20).filterNot { it.text == "S-10" }).rows.none {
            it.product == FuelProduct.DIESEL_S10
        })
    }

    @Test fun aFusedDieselIconAndLedPriceRequireTheirOwnExplicitCommonCaption() {
        val icon = box("D672", 40, 10, 235, 52)
        val caption = box("DIESEL COMUM", 20, 52, 96, 16)
        val elements = listOf(box("DIESEL", 20, 52, 47, 16), box("COMUM", 72, 52, 44, 16))
        for (tokens in listOf(listOf(icon, caption), (elements + icon + caption).reversed())) {
            assertEquals(listOf(Row(FuelProduct.DIESEL_S500, 6720)), FuelBoardOcr.associate(tokens).rows)
        }
        for (tokens in listOf(
            listOf(icon), listOf(icon, caption.copy(text = "DIESEL")),
            listOf(icon, caption.copy(text = "DIESEL S10")),
            listOf(icon, caption.copy(text = "GASOLINA COMUM")),
            listOf(icon.copy(text = "D500"), caption), listOf(icon.copy(text = "S500"), caption),
            listOf(icon.copy(right = 133), caption), listOf(icon, box("DIESEL COMUM", 20, 136, 96, 16)),
            listOf(icon, caption, box("S10", 120, 43, 32, 18)),
            listOf(icon, caption, box("DIESEL 0,00", 12, 6, 215, 54)),
            listOf(icon, caption, box("CARTAO", 5, 100, 75, 20)),
        )) assertTrue(FuelBoardOcr.associate(tokens).rows.none { it.amountMilli == 6720L })
    }

    @Test fun dieselGradeOnTheNextLineDoesNotInvalidateAPricedGasolineCaption() {
        val gasoline = box("GASOLINA PREMIUM 7,23", 25, 40, 440, 54)
        val premium = Row(FuelProduct.GASOLINE_PREMIUM_GRADE, 7230L)
        for ((grade, product) in listOf("S10" to FuelProduct.DIESEL_S10, "S-10" to FuelProduct.DIESEL_S10,
            "S500" to FuelProduct.DIESEL_S500)) {
            val name = box("DIESEL $grade", 24, 111, 198, 32)
            val child = box(grade, 153, 115, 60, 28)
            val next = listOf(name, box("DIESEL", 24, 111, 113, 30), child, box("5,98", 376, 120, 92, 48))
            val rows = listOf(gasoline) + next
            for (tokens in listOf(rows, rows.reversed(), rows + child)) {
                assertEquals(setOf(premium, Row(product, 5980L)), FuelBoardOcr.associate(tokens).rows.toSet(), grade)
            }
            // Unowned or conflicting specifications must still prevent a guess.
            val otherGrade = if (grade == "S500") "S10" else "S500"
            for (tokens in listOf(listOf(child), listOf(child, name.copy(text = "DIESEL")),
                listOf(child, name.copy(text = "DIESEL $otherGrade")),
                listOf(child, name.copy(top = 82)), listOf(child, name.copy(right = 169)))) {
                assertTrue(premium !in FuelBoardOcr.associate(listOf(gasoline) + tokens).rows)
            }
        }
    }

    @Test fun aFullGradedGasolineLineOwnsItsPriceWhenItsChildrenMatch() {
        val name = box("GASOLINA", 12, 10, 168, 42)
        val attached = listOf(box("GASOLINA ADITIVADA6.83", 12, 10, 520, 42),
            name, box("ADITIVADA6.83", 195, 10, 337, 42))
        val separate = listOf(box("GASOLINA PREMIUM 5,137", 12, 7, 520, 48),
            name, box("PREMIUM", 195, 9, 167, 44), box("5,137", 390, 7, 142, 47))
        for ((tokens, expected) in listOf(
            attached to Row(FuelProduct.GASOLINE_PREMIUM, 6830),
            separate to Row(FuelProduct.GASOLINE_PREMIUM_GRADE, 5137),
        )) {
            assertEquals(listOf(expected), FuelBoardOcr.associate(tokens).rows)
            assertEquals(listOf(expected), FuelBoardOcr.associate(tokens.reversed()).rows)
        }
        val cents = separate.map { it.copy(text = it.text.replace("5,137", "5,13")) }
        val raised = box("7", 534, 7, 15, 20)
        fun price(line: List<Token>) = FuelBoardOcr.associate(line).rows.single().amountMilli
        assertEquals(5137L, price(cents + raised))
        assertEquals(5137L, price((cents + raised).reversed()))
        assertEquals(5130L, price(cents + raised.copy(left = 580, right = 595)))
        assertEquals(6837L, price(attached + raised))
        val rival = listOf(box("GASOLINA ADITIVADA", 12, 113, 280, 48), box("6,58", 390, 110, 142, 47))
        val conflict = FuelBoardOcr.associate(attached + rival)
        assertTrue(conflict.rows.none { it.product == FuelProduct.GASOLINE_PREMIUM })
        assertEquals(setOf(6830L, 6580L), conflict.competingAmounts[FuelProduct.GASOLINE_PREMIUM])
        val wrongName = listOf(attached.first(), name, attached.last().copy(text = "PREMIUM6.83"))
        assertTrue(FuelBoardOcr.associate(wrongName).rows.none { it.product == FuelProduct.GASOLINE_PREMIUM })
    }
}
