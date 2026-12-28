package com.anpfuel.domain.portable

import com.anpfuel.domain.portable.FuelBoardOcr.Row
import com.anpfuel.domain.portable.FuelBoardOcr.Token
import com.anpfuel.domain.valueobject.FuelProduct
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class FuelBoardGradeContextTest {
    private fun t(text: String, x: Int, y: Int, width: Int, height: Int) =
        Token(text, x, y, x + width, y + height)

    @Test fun verticalGradeBeforeAdditiveCanContainLookAlikeLetters() {
        for ((grade, fuel) in listOf(
            "SIO" to FuelProduct.DIESEL_S10,
            "S1O" to FuelProduct.DIESEL_S10,
            "S5OO" to FuelProduct.DIESEL_S500,
        )) {
            val board = listOf(t("DIESEL", 15, 10, 95, 26), t(grade, 15, 43, 48, 18),
                t("ADITIVADO", 15, 70, 110, 23), t("6,37", 175, 25, 187, 78))
            val expected = listOf(Row(fuel, 6370))
            assertEquals(expected, FuelBoardOcr.associate(board).rows, grade)
            assertEquals(expected, FuelBoardOcr.associate(board.reversed()).rows, grade)
        }
    }

    @Test fun completedGradeMarkerIsNotASpellingErrorInDiesel() {
        for ((digits, fuel) in listOf("10" to FuelProduct.DIESEL_S10, "500" to FuelProduct.DIESEL_S500)) {
            val board = listOf(t("DIESELS", 20, 20, 100, 45), t(digits, 126, 20, 34, 36),
                t("7,62", 170, 15, 108, 52))
            assertEquals(listOf(Row(fuel, 7620)), FuelBoardOcr.associate(board).rows)
            assertTrue(FuelBoardOcr.associate(listOf(board.first(), board.last())).rows.isEmpty())
        }
    }

    @Test fun trailingGradeMarkerDoesNotConsumeDistantOrUnsupportedDigits() {
        val name = t("DIESELS", 20, 20, 100, 45)
        val price = t("7,62", 180, 15, 108, 52)
        for (other in listOf(t("10", 126, 155, 34, 36), t("50", 126, 20, 34, 36),
            t("S1", 126, 20, 34, 36), t("10", 384, 20, 34, 36))) {
            assertTrue(FuelBoardOcr.associate(listOf(name, other, price)).rows.isEmpty(), other.text)
        }
    }

    @Test fun repeatedCommonRequiresAnExplicitS10OrFourMatchingReadings() {
        val first = listOf(t("DIESEL", 10, 10, 98, 26), t("6,83", 176, 6, 154, 69))
        val common = listOf(t("DIESEL", 10, 145, 98, 26), t("COMUM", 10, 177, 98, 25),
            t("6,49", 176, 142, 154, 69))
        val confirmed = FuelBoardOcr.associate(first + t("S10", 10, 41, 40, 25))
        val mixed = FuelBoardOcr.associate(first + common)
        val duplicate = FuelBoardOcr.associate((first + common).reversed())
        val allBare = FuelBoardOcr.associate(first + common.filterNot { it.text == "COMUM" })
        val another = FuelBoardOcr.associate(first + common.map {
            if (it.text == "6,49") it.copy(text = "6,57") else it
        })
        val competing = FuelBoardOcr.associate(first + common + t("COMUM", 10, 42, 98, 25))
        val expected = setOf(Row(FuelProduct.DIESEL_S10, 6830), Row(FuelProduct.DIESEL_S500, 6490))
        val unanimous = listOf(mixed, duplicate, mixed, duplicate)
        assertTrue(FuelBoardDetail.retryColoredText(listOf(mixed, duplicate)))
        assertTrue(!FuelBoardDetail.retryColoredText(listOf(mixed, another)))
        assertTrue(!FuelBoardDetail.retryColoredText(listOf(mixed, allBare)))
        assertTrue(!FuelBoardDetail.retryColoredText(listOf(mixed, duplicate.copy(conditional = true))))
        assertTrue(!FuelBoardDetail.retryColoredText(unanimous))
        val both = FuelBoardOcr.associate(first + t("S10", 10, 41, 40, 25) + common)
        assertEquals(expected, both.rows.toSet())
        assertEquals(expected, FuelBoardOcr.reconcile(listOf(mixed, duplicate, mixed, both)).rows.toSet())
        assertEquals(expected, FuelBoardOcr.reconcile(listOf(both, mixed, duplicate, mixed)).rows.toSet())
        for (rival in listOf(both.copy(bareDieselOnly = true), both.copy(conditional = true),
            both.copy(rows = both.rows.map { it.copy(amountMilli = if (it.amountMilli == 6490L) 6830L else 6490L) }))) {
            val rejected = FuelBoardOcr.reconcile(listOf(mixed, duplicate, mixed, rival))
            assertTrue(rejected.rows.none { it.product == FuelProduct.DIESEL_S500 })
        }
        val decision = FuelBoardOcr.reconcile(unanimous)
        assertEquals(listOf(Row(FuelProduct.DIESEL_S500, 6490)), decision.rows)
        assertTrue(decision.unresolved)
        assertTrue(6830L in decision.orphans)
        for (replacement in listOf(allBare, another, competing, mixed.copy(conditional = true),
            mixed.copy(explicitCommonPrice = null), mixed.copy(rows = listOf(Row(FuelProduct.ETHANOL, 6830))))) {
            val rejected = FuelBoardOcr.reconcile(unanimous.drop(1) + replacement)
            assertTrue(rejected.rows.none { it.product == FuelProduct.DIESEL_S500 })
        }
        assertTrue(FuelBoardOcr.reconcile(unanimous.drop(1)).rows.isEmpty())
        val agree = listOf(mixed, confirmed, duplicate)
        assertTrue(FuelBoardDetail.retryGrades(listOf(confirmed, mixed)))
        assertTrue(!FuelBoardDetail.retryGrades(listOf(confirmed, allBare)))
        assertTrue(!FuelBoardDetail.retryGrades(listOf(mixed, confirmed)))
        assertEquals(expected, FuelBoardOcr.reconcile(agree).rows.toSet())
        assertEquals(expected, FuelBoardOcr.reconcile(agree.reversed()).rows.toSet())
        val sameAmount = Row(FuelProduct.ETHANOL, 6490)
        val separate = FuelBoardOcr.associate(listOf(t("ETANOL", 10, 265, 98, 34), t("6,49", 176, 262, 154, 69)))
        assertEquals(setOf(Row(FuelProduct.DIESEL_S10, 6830), sameAmount),
            FuelBoardOcr.reconcile(agree + separate).rows.toSet())
        for (views in listOf(
            agree + FuelBoardOcr.associate(common.map { if (it.text == "6,49") it.copy(text = "6,57") else it }),
            agree + FuelBoardOcr.Result(emptyList(), false, true, listOf(6490, 6110),
                setOf(FuelProduct.ETHANOL), mapOf(FuelProduct.ETHANOL to setOf(6490, 6110))),
            listOf(mixed, duplicate),
            listOf(mixed, confirmed),
            listOf(mixed, confirmed, allBare),
            listOf(mixed, confirmed, another),
            listOf(mixed, confirmed, competing),
            listOf(mixed, confirmed.copy(conditional = true), duplicate),
            listOf(mixed, confirmed.copy(rows = listOf(Row(FuelProduct.DIESEL_S10, 6290))), duplicate),
        )) assertTrue(FuelBoardOcr.reconcile(views).rows.none { it.product == FuelProduct.DIESEL_S500 })
    }

    @Test fun requireBothCompleteWordsWhenRepairingFinePrint() {
        val fuel = FuelProduct.GASOLINE_PREMIUM
        val value = t("6,72", 245, 25, 214, 100)
        val caption = t("6ASOLINA ADVITVAGA", 25, 45, 132, 15)
        fun note(word: String) = listOf(t("OFERTA $word", 30, 78, 100, 11), t(word, 87, 78, 43, 11))
        val expected = listOf(Row(fuel, 6720))
        assertEquals(expected, FuelBoardOcr.associate(listOf(caption, value) + note("SIBEREL")).rows)
        // A closer match is itself a candidate. It must still withhold the disputed value.
        assertTrue(FuelBoardOcr.associate(listOf(caption, value) + note("DIBEREL")).rows.isEmpty())
        assertEquals(expected, FuelBoardOcr.associate(listOf(value, caption)).rows)
        for (text in listOf("6ASOLINA", "6ASOLINA ADUBADORA", "6ASOLINA ADVITVAGO",
            "ETANOL ADVITVAGA", "DIESEL ADVITVAGA", "ADVITVAGA", "DT CLEAN", "6A5O1INA ADVITVAGA")) {
            assertTrue(FuelBoardOcr.associate(listOf(caption.copy(text = text), value)).rows.none {
                it.product == fuel
            }, text)
        }
        val rival = t("DIESEL", 85, 83, 90, 17)
        assertTrue(FuelBoardOcr.associate(listOf(caption, value, rival)).rows.isEmpty())
    }

    @Test fun miniatureDigitsUnderDieselAreNeitherASpecificationNorASecondPrice() {
        val diesel = t("DIESEL", 20, 10, 98, 24)
        val tiny = t("510", 47, 41, 43, 24)
        val amount = t("7,26", 158, 2, 215, 90)
        val common = listOf(t("DIESEL COMUM", 10, 170, 110, 25), t("6,98", 158, 143, 205, 87))
        val s10 = Row(FuelProduct.DIESEL_S10, 7260)
        val s500 = Row(FuelProduct.DIESEL_S500, 6980)
        val damaged = listOf(diesel, tiny, amount)
        val first = FuelBoardOcr.associate(damaged)
        assertTrue(first.rows.isEmpty())
        assertEquals(listOf(7260L), first.orphans)
        assertTrue(first.unresolved)
        val repeated = FuelBoardOcr.associate(damaged.map { if (it == tiny) it.copy(text = "S10") else it } + common)
        for (sample in listOf(damaged + common, (damaged + common).reversed())) {
            val reading = FuelBoardOcr.associate(sample)
            assertTrue(5100L !in reading.orphans)
            assertTrue(reading.rows.isEmpty())
            assertEquals(setOf(s10, s500), FuelBoardOcr.reconcile(listOf(reading, repeated, repeated)).rows.toSet())
        }
        for ((text, expected) in listOf("7,269" to 7269L, "5,100" to 5100L)) {
            val precise = FuelBoardOcr.associate(listOf(diesel, tiny, amount.copy(text = text)))
            assertTrue(precise.rows.isEmpty())
            assertEquals(listOf(expected), precise.orphans)
        }
        val realPrice = t("510", 158, 2, 215, 90)
        assertEquals(listOf(Row(FuelProduct.DIESEL_S500, 5100)), FuelBoardOcr.associate(listOf(diesel, realPrice)).rows)
        for (small in listOf(tiny.copy(text = "572"), tiny.copy(text = "5,10"))) {
            assertTrue(FuelBoardOcr.associate(listOf(diesel, small, amount)).rows.isEmpty())
        }
    }

    @Test fun smallGasolineCaptionCanQualifyAnOverlappingLogoButNeverAnAdjacentRow() {
        val name = t("GASOLINA", 14, 36, 39, 10)
        val logo = t("DT Clean", 10, 39, 155, 38)
        val value = t("7,16", 202, 18, 225, 93)
        val expected = Row(FuelProduct.GASOLINE_PREMIUM, 7160)
        fun read(vararg boxes: Token) = FuelBoardOcr.associate(boxes.toList() + value).rows
        assertEquals(listOf(expected), read(name, logo))
        assertEquals(listOf(expected), read(logo.copy(text = "DTCiean"), name))
        assertTrue(read(logo).isEmpty())
        assertTrue(read(logo.copy(text = "ORIGINAL")).isEmpty())
        for (word in listOf("ETANOL", "G", "GAS", "DIESEL", "GNV", "COMUM")) {
            val other = name.copy(text = word)
            assertTrue(expected !in read(other, logo))
            assertTrue(expected !in read(other.copy(left = 62, right = 112), name, logo))
        }
        val right = t("GASOLINA", 122, 36, 39, 10)
        for (word in listOf("COMUM", "PREMIUM", "PODIUM", "DIESEL")) {
            assertTrue(expected !in read(right, logo, t(word, 166, 36, 33, 10)), word)
            assertTrue(expected !in read(name, logo, t(word, 14, 79, 40, 10)), word)
        }
        for (other in listOf(logo.copy(text = "DT Clear"), logo.copy(text = "DT"),
            logo.copy(top = 132, bottom = 170), logo.copy(left = 77, right = 200))) {
            assertTrue(expected !in read(name, other))
        }
    }
}
