package com.anpfuel.domain.portable

import com.anpfuel.domain.portable.FuelBoardOcr.Row
import com.anpfuel.domain.portable.FuelBoardOcr.Token
import com.anpfuel.domain.valueobject.FuelProduct
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

class FuelBoardLabelTest {
    private fun box(s: String, x: Int, y: Int = 0, width: Int = 100) = Token(s, x, y, x + width, y + 30)

    @Test fun spacedAndStylizedHeadingsRetainTheirOwnAmounts() {
        val rows = listOf(
            "G A S O L I N A" to FuelProduct.GASOLINE_REGULAR,
            "E T A N 0 L" to FuelProduct.ETHANOL,
            "D 1 E 5 E L S10" to FuelProduct.DIESEL_S10,
            "D1E5EL" to FuelProduct.DIESEL_S500,
            "GAS0L1NA ADI TIV ADA" to FuelProduct.GASOLINE_PREMIUM,
            "GASO\u00a0LINA PRE MIUM" to FuelProduct.GASOLINE_PREMIUM_GRADE,
            "ÁL CO OL" to FuelProduct.ETHANOL,
            "GASO|1NA" to FuelProduct.GASOLINE_REGULAR,
            "E·T·A·N·O·L" to FuelProduct.ETHANOL,
        )
        for ((text, fuel) in rows) {
            val result = FuelBoardOcr.associate(listOf(box(text, 0, width = 200), box("6,439", 245)))
            assertEquals(listOf(Row(fuel, 6439)), result.rows, text)
        }
    }

    @Test fun oneDamagedLetterInLongPaymentTermsOnlyRaisesAReviewWarning() {
        val priced = listOf(box("GASOLINA 5,731", 10, 100, 260))
        val original = FuelBoardOcr.associate(priced)
        assertFalse(original.conditional)
        for (term in listOf("PROMOCAO", "DESCONTO", "DESCONTOS", "CASHBACK", "DINHEIRO", "FIDELIDADE")) {
            for (index in term.indices) {
                val damaged = term.replaceRange(index, index + 1, "X")
                val warned = FuelBoardOcr.associate(priced + box("(${damaged})", 50))
                assertEquals(original.copy(conditional = true), warned, damaged)
                assertTrue(FuelBoardOcr.reconcile(listOf(original, warned, original)).conditional)
            }
        }
        assertTrue(FuelBoardOcr.associate(priced + box("Na promuçÃo!", 0)).conditional)
        for (word in listOf("PAX", "VISÃO", "PISTA", "CREDITA", "PROMOC", "PRXMXCAO", "XPRXMOCAO",
            "PR7MOCAO", "PRXMOCAO8", "PROMOCIONAL", "FIDELIDADES", "DINHEIR", "ADITIVADA")) {
            assertEquals(original, FuelBoardOcr.associate(priced + box(word, 0)), word)
        }
    }

    @Test fun splitWordsPreserveDecimalPrecisionAndPaymentWarnings() {
        val result = FuelBoardOcr.associate(listOf(
            box("PIX", 0, 0), box("GASO LINA 6,07", 0, 70, 218),
            box("ETA NOL 4,079", 0, 130, 200), box("DIE SEL S10 6,879", 0, 200, 230),
        ))
        assertTrue(result.conditional)
        assertEquals(setOf(Row(FuelProduct.GASOLINE_REGULAR, 6070), Row(FuelProduct.ETHANOL, 4079),
            Row(FuelProduct.DIESEL_S10, 6879)), result.rows.toSet())
    }

    @Test fun alignedPiecesMayArriveOutOfOrderAndWithTheirEnclosingLine() {
        val fragments = listOf(box("LINA", 75, 22, 70), box("GASO", 0, 20, 66), box("6,39", 200, 20))
        for (input in listOf(fragments, fragments.reversed(), fragments + box("GASO LINA 6,39", 0, 18, 300))) {
            val result = FuelBoardOcr.associate(input)
            assertEquals(listOf(Row(FuelProduct.GASOLINE_REGULAR, 6390)), result.rows)
            assertTrue(result.orphans.isEmpty())
        }
        assertTrue(FuelBoardFraming.locate(fragments, 320, 140)?.labeled == true)
    }

    @Test fun anEntireWordSplitIntoGlyphsKeepsTheDieselGrade() {
        val letters = "DIESEL".mapIndexed { i, c -> box(c.toString(), i * 19, 30, 15) }
        val grade = box("S10", 120, 30, 45)
        assertEquals(listOf(Row(FuelProduct.DIESEL_S10, 6690)),
            FuelBoardOcr.associate(letters + grade + box("6,69", 182, 30)).rows)
    }

    @Test fun fragmentsFromDifferentRowsColumnsOrAcrossAnInterveningWordNeverJoin() {
        val start = box("ETA", 0, 20, 60)
        for (tokens in listOf(
            listOf(start, box("NOL", 72, 50, 65)),
            listOf(start, box("NOL", 143, 20, 65)),
            listOf(start, box("X", 62, 20, 12), box("NOL", 80, 20, 60)),
            listOf(start, box("NOL", 70, 20, 56), box("NTE", 70, 20, 56)),
        )) assertTrue(FuelBoardOcr.associate(tokens + box("4,15", 250, 20)).rows.isEmpty())
    }

    @Test fun specificationsNumbersAndFragmentsCannotInventAFuelOrChangeItsGrade() {
        for (text in listOf("G", "E", "D", "GAS", "ETA", "DIE", "A D I T I V A D O",
            "D I E S E L S50", "D1E5EL S100", "G A S O L I N A D I E S E L",
            "E T A N O L GASOLINA", "GASO LINA S10", "R$ 9,00", "CLUBE", "TOTAL")) {
            assertTrue(FuelBoardOcr.associate(listOf(box(text, 0), box("6,39", 190))).rows.isEmpty(), text)
        }
    }

    @Test fun twoReadingsOfTheSameUnassignedPriceCanRequestAnotherLook() {
        val base = FuelBoardOcr.Result(listOf(Row(FuelProduct.ETHANOL, 4650)), false, false)
        fun withOrphan(n: Long) = base.copy(orphans = listOf(n), unresolved = true)
        assertTrue(FuelBoardOcr.needsAnotherView(listOf(withOrphan(6490), withOrphan(6490))))
        assertFalse(FuelBoardOcr.needsAnotherView(listOf(withOrphan(4650), withOrphan(4650))))
        assertFalse(FuelBoardOcr.needsAnotherView(listOf(withOrphan(6420), withOrphan(6430))))
        assertFalse(FuelBoardOcr.needsAnotherView(listOf(withOrphan(17990), withOrphan(17990))))
        assertFalse(FuelBoardOcr.needsAnotherView(List(FuelBoardOcr.MAX_VIEWS) { withOrphan(6490) }))
    }

    @Test fun lettersMustNeverConsumeTheFirstDigitOfThePrice() {
        for (amount in listOf("4,39", "4.390", "4 39")) {
            assertTrue(FuelBoardOcr.repairLabelWords("GASOLIN $amount").endsWith(amount))
        }
        val boxes = listOf(box("GASOLIN", 0, width = 130), box("4", 136, width = 22), box("39", 163))
        assertEquals(listOf(Row(FuelProduct.GASOLINE_REGULAR, 4390)), FuelBoardOcr.associate(boxes).rows)
    }

    @Test fun aBrokenNameDoesNotOverrideAConflictingOrUnsupportedSpecification() {
        for (label in listOf("D I E S E L S10 S500", "DIE SEL S-500 S10", "D IE SEL S50")) {
            assertTrue(FuelBoardOcr.associate(listOf(box(label, 0), box("6,39", 190))).rows.isEmpty(), label)
        }
        val separated = listOf(box("DIE SEL", 0), box("S50", 112, width = 50), box("6,39", 190))
        assertTrue(FuelBoardOcr.associate(separated).rows.isEmpty())
    }

    private fun iconRows(icons: String) = icons.flatMapIndexed { n, c ->
        val y = n * 61
        listOf(box(c.toString(), 40, y, 24), box("6,3$n", 90, y + 4))
    }

    @Test fun onlyEthanolIsUnambiguousInAColumnOfSeparateFuelSymbolsAndPrices() {
        val board = iconRows("EGGD")
        val r = FuelBoardOcr.associate(board.reversed() + box("E 6,30", 40, 0, 150))
        assertEquals(listOf(Row(FuelProduct.ETHANOL, 6300)), r.rows)
        assertEquals(setOf(6310L, 6320L, 6330L), r.orphans.toSet())
        assertEquals(listOf(Row(FuelProduct.ETHANOL, 6320)), FuelBoardOcr.associate(iconRows("DGE")).rows)
    }

    @Test fun ambiguousOrUnrelatedSymbolsNeverEnableAnIconGuess() {
        val board = iconRows("EGD")
        for (tokens in listOf(
            iconRows("EGG"), iconRows("ED"), iconRows("EEGD"), board.dropLast(1),
            board.dropLast(1) + box("6,32", 330, 126),
            board + box("4,39", 220, 0), board + box("DIESEL", 0, 60),
            board + box("D", 40, 1, 24), board + box("ETANOL", 0, 190),
        )) assertTrue(FuelBoardOcr.associate(tokens).rows.none { it.product == FuelProduct.ETHANOL }, tokens.toString())
    }

    @Test fun aSoldOutNeighborCanIdentifyTheColumnButNeverSupplyAnAmount() {
        val board = iconRows("EGG").toMutableList()
        board += box("D=", 40, 183, 31)
        board += box("0,00", 90, 187)
        val r = FuelBoardOcr.associate(board)
        assertEquals(listOf(Row(FuelProduct.ETHANOL, 6300)), r.rows)
        assertEquals(setOf(6310L, 6320L), r.orphans.toSet())
        val soldOut = iconRows("DGE").dropLast(1) + box("0,00", 90, 126)
        assertTrue(FuelBoardOcr.associate(soldOut).rows.isEmpty())
    }

    @Test fun repeatedUnknownPriceMayUseTheLastCropForSmallLettering() {
        val read = FuelBoardOcr.Result(listOf(Row(FuelProduct.DIESEL_S10, 6120)), false, true, listOf(4390))
        assertTrue(FuelBoardOcr.needsAnotherView(listOf(read, read, read)))
        val clear = read.copy(orphans = emptyList(), unresolved = false)
        assertFalse(FuelBoardOcr.needsAnotherView(listOf(read, read, clear)))
        assertFalse(FuelBoardOcr.needsAnotherView(listOf(clear, clear, read)))
    }

    @Test fun repeatedGradeClarifiesOneReadingThatLostItsDieselSuffix() {
        fun view(name: String) = FuelBoardOcr.associate(listOf(box(name, 0), box("6,89", 180)))
        val specific = view("DIESEL S10")
        val bare = view("DIE SEL")
        val common = view("DIESEL S500")
        val expected = listOf(Row(FuelProduct.DIESEL_S10, 6890))
        assertEquals(expected, FuelBoardOcr.reconcile(listOf(bare, specific, specific)).rows)
        assertEquals(expected, FuelBoardOcr.reconcile(listOf(specific, bare, specific)).rows)
        assertEquals(common.rows, FuelBoardOcr.reconcile(listOf(bare)).rows)
        for (views in listOf(
            listOf(bare, specific), listOf(bare, bare, specific, specific),
            listOf(common, specific, specific), listOf(view("DIESEL COMUM"), specific, specific),
        )) {
            val result = FuelBoardOcr.reconcile(views)
            assertTrue(result.rows.isEmpty())
            assertEquals(listOf(6890L), result.orphans)
        }
        val both = FuelBoardOcr.associate(listOf(
            box("DIESEL", 0), box("6,89", 180), box("DIESEL S10", 0, 80), box("6,89", 180, 80),
        ))
        assertEquals(2, FuelBoardOcr.reconcile(listOf(both, specific, specific)).rows.size)
    }

    @Test fun everyWordBoundaryInFuelNamesPreservesAmountAndGrade() {
        val labels = mapOf(
            "GASOLINA" to FuelProduct.GASOLINE_REGULAR, "ÁLCOOL" to FuelProduct.ETHANOL,
            "ETANOL" to FuelProduct.ETHANOL, "DIESEL" to FuelProduct.DIESEL_S500,
            "ADITIVADA" to FuelProduct.GASOLINE_PREMIUM, "PODIUM" to FuelProduct.GASOLINE_PREMIUM_GRADE,
            "GNV" to FuelProduct.CNG, "GRID" to FuelProduct.GASOLINE_PREMIUM,
        )
        for ((word, product) in labels) {
            val expected = listOf(Row(product, 6439))
            for (i in 1 until word.length) {
                val first = word.take(i).lowercase()
                val last = word.drop(i)
                for (separator in listOf(" ", "\u00a0", "·", "•", "\u2009", "\u200b")) {
                    val label = first + separator + last
                    assertEquals(expected, FuelBoardOcr.associate(listOf(box(label, 0), box("6,439", 180))).rows, label)
                }
                val elements = listOf(box(last, 74, width = 72), box("6,439", 180), box(first, 0, width = 68))
                assertEquals(expected, FuelBoardOcr.associate(elements).rows, word)
            }
        }
    }

    @Test fun spacedBrandAndFuelQualifiersDoNotChangeTheGrade() {
        for ((label, fuel) in mapOf(
            "G A S N A T U R A L" to FuelProduct.CNG,
            "E G R I D" to FuelProduct.ETHANOL, "G G R I D" to FuelProduct.GASOLINE_PREMIUM,
            "GASOLINA V P O W E R" to FuelProduct.GASOLINE_PREMIUM,
            "GASOLINA V-POWER R A C I N G" to FuelProduct.GASOLINE_PREMIUM_GRADE,
            "GASOLINA O C T A P R O" to FuelProduct.GASOLINE_PREMIUM_GRADE,
            "D I E S E L S 1 0" to FuelProduct.DIESEL_S10, "DIE SEL S - 5 0 0" to FuelProduct.DIESEL_S500,
        )) {
            assertEquals(listOf(Row(fuel, 6780)), FuelBoardOcr.associate(listOf(box(label, 0), box("6,78", 190))).rows, label)
        }
        for (label in listOf("G A S", "G A S O", "G N", "NATURAL", "R A C I N G", "O C T A P R O",
            "G N V GASOLINA", "DIESEL S 5 0", "DIESEL S 1 0 0", "ETANOL G N V")) {
            assertTrue(FuelBoardOcr.associate(listOf(box(label, 0), box("6,78", 190))).rows.isEmpty(), label)
        }
    }

    @Test fun spacedPromotionsAndPaymentWordsKeepTheirWarnings() {
        val priced = listOf(box("ETANOL", 0, 120), box("4,29", 165, 120))
        for (word in listOf("PIX", "CARTÃO", "DÉBITO", "CRÉDITO", "À VISTA", "CLUBE", "DESCONTO", "DINHEIRO",
            "CASHBACK", "PROMOÇÃO", "APP", "FIDELIDADE")) {
            val text = word.toList().joinToString(" ")
            assertTrue(FuelBoardOcr.associate(priced + box(text, 0)).conditional, text)
            val boxes = word.replace(" ", "").mapIndexed { i, c -> box(c.toString(), i * 20, 0, 16) }
            assertTrue(FuelBoardOcr.associate(priced + boxes).conditional, text)
        }
        assertFalse(FuelBoardOcr.associate(priced + box("P I S T A", 0)).conditional)
    }

    @Test fun spacedNonPriceTextNeverLeaksItsNumbersIntoFuelRows() {
        for (word in listOf("VOLUME", "DESCONTO", "TOTAL", "TELEFONE", "VALIDADE", "CONTATO", "ECONOMIZE")) {
            val text = word.toList().joinToString(" ")
            val result = FuelBoardOcr.associate(listOf(
                box("GASOLINA", 0), box(text, 110, width = 175), box("6,39", 300),
            ))
            assertTrue(result.rows.isEmpty() && result.orphans.isEmpty(), text)
        }
    }

    @Test fun allFragmentationsOfTheBoardVocabularyAreStable() {
        val names = listOf("ETANOL", "ALCOOL", "GASOLINA", "DIESEL", "ADITIVADA", "ADITIVADO",
            "COMUM", "PREMIUM", "PODIUM", "GNV", "GRID", "OCTAPRO", "RACING")
        for (name in names) {
            for (mask in 0 until (1 shl (name.length - 1))) {
                val text = buildString {
                    name.forEachIndexed { i, c ->
                        if (i > 0 && mask and (1 shl (i - 1)) != 0) append(' ')
                        append(c)
                    }
                }
                val line = "$text 6,759"
                val fixed = FuelBoardOcr.repairLabelWords(line)
                assertEquals("$name 6,759", fixed, line)
                assertEquals(fixed, FuelBoardOcr.repairLabelWords(fixed), "Second pass of $line")
            }
        }
    }

    @Test fun separateDieselGradeGlyphsKeepTheExactSpecificationOnOneRow() {
        for ((suffix, fuel) in mapOf(
            "S10" to FuelProduct.DIESEL_S10, "S1O" to FuelProduct.DIESEL_S10, "SIO" to FuelProduct.DIESEL_S10,
            "S500" to FuelProduct.DIESEL_S500, "S5OO" to FuelProduct.DIESEL_S500,
        )) {
            val parts = suffix.mapIndexed { i, c -> box("$c", 110 + i * 19, width = 17) }
            val tokens = listOf(box("DIE SEL", 0), box("6,89", 235)) + parts
            assertEquals(listOf(Row(fuel, 6890)), FuelBoardOcr.associate(tokens.reversed()).rows, suffix)
        }
        for (suffix in listOf("S50", "S100", "S1", "S5000")) {
            val parts = suffix.mapIndexed { i, c -> box("$c", 110 + i * 19, width = 17) }
            val tokens = listOf(box("DIE SEL", 0), box("6,89", 235)) + parts
            assertTrue(FuelBoardOcr.associate(tokens).rows.isEmpty(), suffix)
        }
    }

    @Test fun brokenNamesInAnAmbiguousParentDoNotEnableItsIndividualChildren() {
        val parent = box("E T A N O L GASOLINA 6,39", 0, width = 390)
        val tokens = listOf(parent, box("ETA NOL", 0), box("GASOLINA", 160), box("6,39", 290))
        val result = FuelBoardOcr.associate(tokens)
        assertTrue(result.rows.isEmpty())
        assertEquals(listOf(6390L), result.orphans)
    }

    @Test fun slantedLetterBoxesNeedAConsistentAngleAndAnAlignedPrice() {
        for (angle in listOf(-22f, -12f, 12f, 22f)) {
            fun tilted(text: String, x: Int, width: Int): Token {
                val y = 125 + ((x + width / 2.0) * kotlin.math.tan(Math.toRadians(angle.toDouble()))).toInt()
                return box(text, x, y, width).copy(angle = angle)
            }
            val glyphs = "GASOLINA".mapIndexed { i, c -> tilted(c.toString(), 18 * i, 16) }
            val price = tilted("6,319", 185, 100)
            assertEquals(listOf(Row(FuelProduct.GASOLINE_REGULAR, 6319)),
                FuelBoardOcr.associate(glyphs.reversed() + price).rows, "angle $angle")
            val offRow = glyphs.mapIndexed { i, t -> if (i == 5) t.copy(top = t.top + 45, bottom = t.bottom + 45) else t }
            assertTrue(FuelBoardOcr.associate(offRow + price).rows.isEmpty(), "row $angle")
        }
    }

    @Test fun partOfTheGradeMayStayGluedToTheLetterWhileTheRestSplitsOff() {
        for ((start, end, product) in listOf(
            Triple("S50", "0", FuelProduct.DIESEL_S500),
            Triple("S5", "00", FuelProduct.DIESEL_S500),
            Triple("S1", "0", FuelProduct.DIESEL_S10),
            Triple("S5O", "O", FuelProduct.DIESEL_S500),
        )) {
            val tokens = listOf(box("DIESEL", 0), box(start, 120, width = 60), box(end, 193, width = 35),
                box("6,49", 254))
            val parent = box("DIESEL $start $end 6,49", 0, width = 354)
            for (view in listOf(tokens, tokens + parent)) {
                assertEquals(listOf(Row(product, 6490)), FuelBoardOcr.associate(view).rows, "$start $end")
            }
        }
        for (other in listOf(box("0", 240), box("0", 193, 51), box("0,00", 193), box("00", 193))) {
            val tokens = listOf(box("DIESEL", 0), box("S50", 120, width = 60), other, box("6,49", 355))
            assertTrue(FuelBoardOcr.associate(tokens).rows.isEmpty())
        }
    }
}
