package com.anpfuel.domain.portable

import com.anpfuel.domain.portable.FuelBoardOcr.Row
import com.anpfuel.domain.portable.FuelBoardOcr.Token
import com.anpfuel.domain.valueobject.FuelProduct
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class FuelBoardContextTest {
    private fun heading(text: String) = Token(text, 10, 0, 390, 30)
    private val offer = listOf(Token("ETANOL", 10, 80, 160, 120), Token("3,78", 220, 80, 380, 120))

    @Test fun previousQuotesAndTaxReportsDoNotBecomeOffersInACrop() {
        val cropped = FuelBoardOcr.associate(offer)
        assertEquals(listOf(Row(FuelProduct.ETHANOL, 3780)), cropped.rows)
        for (text in listOf(
            "COTAÇÃO ENCERRADA", "Preços anteriores", "HISTÓRICO DE PREÇOS", "Oferta encerrada",
            "COMPOSIÇÃO TRIBUTÁRIA", "CARGA DE IMPOSTOS", "COMPOSIÇÃO DE TRIBUTOS",
            "MEDIÇÃO DE VOLUME", "VOLUME MEDIDO", "PRODUTOS INDISPONÍVEIS", "LAUDO DE QUALIDADE",
        )) {
            val full = FuelBoardOcr.associate(offer + heading(text))
            for (read in listOf(full, FuelBoardOcr.reconcile(listOf(cropped, full)), FuelBoardOcr.reconcile(listOf(full, cropped)))) {
                assertTrue(read.rows.isEmpty(), text)
                assertTrue(read.orphans.isEmpty(), text)
            }
        }
    }

    @Test fun aTwoLineTitleInTheMarginCanIdentifyAnEntireClosedQuotationOrTaxTable() {
        val captions = listOf("ETANOL", "GASOLINA", "DIESEL S10").mapIndexed { i, text ->
            Token(text, 300, 110 + 160 * i, 523, 160 + 160 * i)
        }
        val amounts = listOf("4,32", "6,31", "6,89").mapIndexed { i, text ->
            Token(text, 570, 100 + 160 * i, 695, 165 + 160 * i)
        }
        val tax = captions.map { Token("ICMS", it.left, it.top - 48, it.left + 94, it.top - 7) }
        val rates = amounts.mapIndexed { i, value -> if (i == 0) value else value.copy(text = value.text + "%") }
        val quote = listOf(Token("COTAÇÃ0", 39, 106, 220, 147), Token("ENCERRADA", 40, 150, 265, 190))
        val report = listOf(Token("COMPOSIÇÃO", 30, 93, 260, 145), Token("TRIBUTÁRIA", 31, 144, 247, 185))
        val current = captions + amounts
        val active = FuelBoardOcr.associate(current)
        assertEquals(3, active.rows.size)
        for (doc in listOf(current + quote, current + quote.first().copy(text = "COTAÇÃO") + quote.last(),
            captions + tax + rates + report)) {
            val full = FuelBoardOcr.associate(doc.reversed())
            assertTrue(full.nonOfferDocument)
            assertTrue(full.rows.isEmpty())
            assertTrue(FuelBoardOcr.reconcile(listOf(active, full)).rows.isEmpty())
        }
        val competing = Token("PREÇOS DE HOJE", 250, 10, 510, 52)
        for (notice in listOf(report, quote.take(1), quote.drop(1), quote + competing,
            quote + Token("2,99", 55, 217, 162, 259),
            quote.map { it.copy(top = it.top + 330, bottom = it.bottom + 330) },
            quote.map { it.copy(bottom = it.top + 10) },
            listOf(quote.first(), quote.last().copy(top = 281, bottom = 321)))) {
            val view = FuelBoardOcr.associate(current + notice)
            assertFalse(view.nonOfferDocument, notice.toString())
        }
        assertFalse(FuelBoardOcr.associate(current + tax + report).nonOfferDocument)
        assertFalse(FuelBoardOcr.associate(captions + rates + report).nonOfferDocument)
        assertFalse(FuelBoardOcr.associate(offer + quote).nonOfferDocument)
    }

    @Test fun aNonOfferDocumentVetoIsInvariantAcrossRedundantOfferReads() {
        val report = FuelBoardOcr.associate(offer + heading("HISTÓRICO DE PREÇOS") + heading("PIX"))
        val conditionalOffer = FuelBoardOcr.associate(offer + heading("PIX"))
        assertTrue(report.nonOfferDocument)
        assertFalse(report.withdrawnOffers)
        assertTrue(report.conditional)
        assertTrue(conditionalOffer.conditional)

        val expected = FuelBoardOcr.reconcile(listOf(report))
        for (views in listOf(
            listOf(report, report),
            listOf(report, conditionalOffer),
            listOf(conditionalOffer, report, conditionalOffer),
        )) {
            val actual = FuelBoardOcr.reconcile(views)
            assertEquals(expected, actual)
            assertTrue(actual.nonOfferDocument)
            assertTrue(actual.conditional)
            assertTrue(actual.rows.isEmpty())
            assertTrue(actual.orphans.isEmpty())
        }
    }

    @Test fun aTaxLineOrQuantityOnAReceiptDoesNotVetoItsOtherPrices() {
        for (text in listOf("Volume 12,70 L", "Total 55,90", "ICMS 2,90", "Preços de hoje", "Qualidade garantida")) {
            val result = FuelBoardOcr.associate(offer + heading(text))
            assertEquals(listOf(Row(FuelProduct.ETHANOL, 3780)), result.rows, text)
            assertTrue(result.orphans.isEmpty(), text)
            assertFalse(result.conditional, text)
        }
    }

    @Test fun membershipAndAppOnlyPricesNeedConfirmation() {
        for (text in listOf("PREÇO PARA ASSOCIADOS", "Exclusivo no aplicativo", "Somente para membros", "Preço de sócio")) {
            val result = FuelBoardOcr.associate(offer + heading(text))
            assertEquals(listOf(Row(FuelProduct.ETHANOL, 3780)), result.rows, text)
            assertTrue(result.conditional, text)
            assertTrue(FuelBoardOcr.associate(listOf(heading(text))).rows.isEmpty(), text)
        }
        val split = listOf(Token("APLICA", 5, 0, 125, 30), Token("TIVO", 128, 0, 220, 30))
        assertTrue(FuelBoardOcr.associate(offer + split).conditional)
    }

    @Test fun verifiedThirdDecimalKeepsTheFuelAndDoesNotMultiplyEvidence() {
        val short = Row(FuelProduct.ETHANOL, 3780)
        val exact = short.copy(amountMilli = 3786)
        val original = FuelBoardOcr.Result(listOf(short), conditional = true, unresolved = false)
        val detailed = original.copy(rows = listOf(exact))
        val views = FuelBoardOcr.completeFractions(listOf(original, original, original), detailed)
        assertEquals(listOf(exact), views.flatMap { it.rows })
        val confirmed = FuelBoardOcr.reconcile(views)
        assertEquals(listOf(exact), confirmed.rows)
        assertTrue(confirmed.conditional)
        val alternative = detailed.copy(rows = listOf(exact.copy(amountMilli = 3782)))
        val conflicted = FuelBoardOcr.completeFractions(listOf(original, alternative), detailed)
        assertTrue(FuelBoardOcr.reconcile(conflicted).rows.isEmpty())
        for (changed in listOf(exact.copy(amountMilli = 3886), exact.copy(product = FuelProduct.GASOLINE_REGULAR))) {
            assertEquals(listOf(original), FuelBoardOcr.completeFractions(listOf(original), detailed.copy(rows = listOf(changed))))
        }
        val duplicate = original.copy(rows = listOf(short, short.copy(product = FuelProduct.GASOLINE_REGULAR)))
        assertEquals(listOf(duplicate), FuelBoardOcr.completeFractions(listOf(duplicate), detailed))
    }

    @Test fun aVisibleThirdZeroIsNotATruncatedPrice() {
        val exact = offer.dropLast(1) + offer.last().copy(text = "3,780")
        val reread = FuelBoardOcr.associate(offer.dropLast(1) + offer.last().copy(text = "3,786"))
        val original = FuelBoardOcr.associate(offer)
        val full = FuelBoardOcr.associate(exact)
        val views = FuelBoardOcr.completeFractions(listOf(original, full, full), reread)
        assertEquals(listOf(Row(FuelProduct.ETHANOL, 3780)), FuelBoardOcr.reconcile(views).rows)
        assertEquals(listOf(full), FuelBoardOcr.completeFractions(listOf(full), reread))
    }

    @Test fun stackedDotReadingsNeverTurnTotalsOrUnqualifiedDieselIntoOffers() {
        val labels = listOf(heading("PREÇOS"), Token("ETANOL", 20, 80, 160, 122), Token("GASOLINA", 20, 176, 187, 220))
        val amounts = listOf(Token("4,19", 220, 80, 380, 122), Token("6,83", 220, 176, 380, 220))
        assertEquals(listOf(4190L, 6830L), FuelBoardPanel.readDots(labels, amounts)?.result?.rows?.map { it.amountMilli }?.sorted())
        assertEquals(null, FuelBoardPanel.readDots(labels, amounts.take(1)))
        assertEquals(null, FuelBoardPanel.readDots(labels + heading("VOLUME MEDIDO"), amounts))
        assertEquals(null, FuelBoardPanel.readDots(labels.dropLast(1) + labels.last().copy(text = "DIESEL"), amounts))
        assertEquals(null, FuelBoardPanel.readDots(labels, amounts.dropLast(1) + amounts.last().copy(text = "TOTAL")))
    }

    @Test fun aLaterCaptionMustNotTurnAnUnconfirmedElevatedDigitIntoZero() {
        val original = FuelBoardOcr.Result(emptyList(), false, unresolved = true, orphans = listOf(4520L))
        val later = original.copy(rows = listOf(Row(FuelProduct.ETHANOL, 4520)), orphans = emptyList())
        val views = listOf(original, later, later)
        val exact = original.copy(orphans = listOf(4527L))
        val resolved = FuelBoardOcr.completeFractions(views, exact, setOf(4520))
        assertEquals(listOf(Row(FuelProduct.ETHANOL, 4527)), resolved.flatMap { it.rows })
        assertTrue(resolved.none { 4520L in it.orphans })
        val pending = FuelBoardOcr.completeFractions(views, original, setOf(4520))
        assertTrue(pending.all { it.rows.isEmpty() && it.unresolved })
        val fullZero = later.copy(explicitThousandths = setOf(4520L))
        val protected = FuelBoardOcr.completeFractions(listOf(original, fullZero), exact, setOf(4520))
        assertEquals(listOf(fullZero.rows.single()), protected.flatMap { it.rows })
    }

    @Test fun aPriceInTwoCompetingColumnsIsNeverReassignedByTheDetailStrip() {
        val original = FuelBoardOcr.Result(emptyList(), false, unresolved = true, orphans = listOf(5830L))
        val later = original.copy(rows = listOf(Row(FuelProduct.ETHANOL, 5830)), orphans = emptyList())
        val rival = later.copy(rows = listOf(Row(FuelProduct.DIESEL_S500, 5830)))
        val partial = FuelBoardOcr.completeFractions(listOf(original, later, rival),
            original.copy(orphans = listOf(5833L)), setOf(5830))
        assertTrue(partial.none { it.rows.isNotEmpty() })
    }

    @Test fun approximateOrTruncatedBrandAloneNeverConfersAHighOctaneGrade() {
        val price = Token("7,85", 220, 80, 380, 120)
        fun board(caption: String) = FuelBoardOcr.associate(listOf(Token(caption, 10, 80, 186, 120), price))
        for (word in listOf("PODI", "pódio", "podia", "podiam", "podiuri", "podiutiñ", "podiamos", "G PODI", "GASOLINA PODI", "GASOLINA PÓDIO")) {
            val offer = board(word)
            assertTrue(offer.rows.isEmpty(), word)
            assertEquals(listOf(7850L), offer.orphans, word)
        }
        val wrongRow = listOf(Token("G", 0, 0, 26, 32), Token("PODIURI", 36, 80, 180, 120), price)
        assertTrue(FuelBoardOcr.associate(wrongRow).rows.isEmpty())
        for (label in listOf("PODIUM", "G PODIUM", "PÓDIUM", "GASOLINA PREMIUM")) {
            assertEquals(listOf(Row(FuelProduct.GASOLINE_PREMIUM_GRADE, 7850)), board(label).rows, label)
        }
    }

    private val board = listOf(
        Token("GASOLINA COMUM", 40, 100, 440, 160), Token("5,89", 520, 90, 760, 180),
        Token("ETANOL", 40, 240, 240, 300), Token("3,99", 520, 230, 760, 320),
        Token("DIESEL S10", 40, 380, 320, 440), Token("6,09", 520, 370, 760, 460),
    )
    private val boardRows = setOf(
        Row(FuelProduct.GASOLINE_REGULAR, 5890), Row(FuelProduct.ETHANOL, 3990), Row(FuelProduct.DIESEL_S10, 6090),
    )

    @Test fun aStickerOrFooterNeverErasesTheBoardItStandsOn() {
        val plain = FuelBoardOcr.associate(board)
        assertEquals(boardRows, plain.rows.toSet())
        for (text in listOf(
            "POSTO COM CONTROLE DE QUALIDADE", "PROGRAMA CONTROLE DE QUALIDADE BR", "Carga tributária aproximada 32%",
            "Consulte a composição tributária", "PREÇO ANTERIOR 6,19", "PROMOÇÃO ENCERRADA",
        )) {
            val view = FuelBoardOcr.associate(board + Token(text, 40, 700, 700, 730))
            for (read in listOf(view, FuelBoardOcr.reconcile(listOf(plain, view, plain)))) {
                assertEquals(boardRows, read.rows.toSet(), text)
            }
        }
    }

    @Test fun aSloganOrSmallNoticeAboveThePricesIsNotATitle() {
        for (text in listOf("POSTO COM CONTROLE DE QUALIDADE", "Carga tributária aproximada 32%", "Consulte a composição tributária")) {
            assertEquals(boardRows, FuelBoardOcr.associate(board + Token(text, 40, 10, 700, 60)).rows.toSet(), text)
        }
        val small = Token("CONTROLE DE QUALIDADE", 40, 40, 260, 62)
        assertEquals(boardRows, FuelBoardOcr.associate(board + small).rows.toSet())
        for (text in listOf("CONTROLE DE QUALIDADE", "TABELA DE PREÇOS ANTERIORES", "PREÇOS SEM VIGÊNCIA")) {
            val titled = FuelBoardOcr.associate(board + Token(text, 40, 10, 700, 60))
            assertTrue(titled.rows.isEmpty() && titled.orphans.isEmpty(), text)
        }
    }

    @Test fun aCropWithAStickerAndNoPriceDoesNotEraseTheOtherReadings() {
        val sticker = FuelBoardOcr.associate(listOf(Token("CONTROLE DE QUALIDADE", 40, 10, 700, 60), Token("ACEITAMOS PIX", 40, 90, 400, 130)))
        val plain = FuelBoardOcr.associate(board)
        assertEquals(boardRows, FuelBoardOcr.reconcile(listOf(plain, sticker, plain)).rows.toSet())
    }

    @Test fun amountsThatTheBoardWithdrawsStayManualInEveryReading() {
        val plain = FuelBoardOcr.associate(board)
        for (text in listOf("PREÇOS ANTERIORES SEM VIGÊNCIA", "VALORES SEM VIGÊNCIA", "COTAÇÃO ENCERRADA")) {
            val view = FuelBoardOcr.associate(board + Token(text, 40, 700, 700, 730))
            for (read in listOf(view, FuelBoardOcr.reconcile(listOf(plain, view, plain)))) {
                assertTrue(read.rows.isEmpty(), text)
                assertTrue(read.unresolved, text)
                assertEquals(setOf(5890L, 3990L, 6090L), read.orphans.toSet(), text)
            }
        }
        // The amount of this line is a box of its own. The line still speaks only of that amount.
        val previous = listOf(Token("PREÇO ANTERIOR", 40, 700, 440, 730), Token("6,19", 520, 695, 600, 735))
        assertEquals(boardRows, FuelBoardOcr.associate(board + previous).rows.toSet())
    }

    @Test fun aSmallTaxOrPointsStickerBesideAPriceDoesNotRemoveIt() {
        val columns = listOf(
            Token("GASOLINA", 300, 60, 460, 90), Token("DIESEL", 600, 40, 710, 68), Token("S10", 625, 74, 685, 100),
            Token("5,89", 310, 110, 450, 180), Token("6,09", 590, 110, 730, 180),
        )
        val expected = setOf(Row(FuelProduct.GASOLINE_REGULAR, 5890), Row(FuelProduct.DIESEL_S10, 6090))
        for (text in listOf("JUNTE PONTOS", "PONTOS", "IMPOSTOS", "ICMS")) {
            for (height in listOf(24, 50)) {
                val sticker = Token(text, 20, 145 - height / 2, 240, 145 + height / 2)
                assertEquals(expected, FuelBoardOcr.associate(columns + sticker).rows.toSet(), "$text $height")
            }
        }
        val receipt = listOf(Token("ICMS", 40, 700, 140, 760), Token("2,90", 520, 690, 760, 780))
        val result = FuelBoardOcr.associate(board + receipt)
        assertEquals(boardRows, result.rows.toSet())
        assertTrue(result.orphans.isEmpty())
    }

    @Test fun aStickerReadOnTheSameLineDoesNotRemoveThePriceOrTheGrade() {
        val row = Token("PONTOS GASOLINA COMUM 5,89", -200, 90, 760, 180)
        assertEquals(boardRows, FuelBoardOcr.associate(board + row + Token("PONTOS", -200, 105, 20, 155)).rows.toSet())
        assertEquals(boardRows, FuelBoardOcr.associate(board.drop(2) + row).rows.toSet())
        val diesel = listOf(
            Token("PONTOS DIESEL S10", -200, 380, 320, 440), Token("PONTOS", -200, 385, 20, 435),
            Token("DIESEL", 40, 380, 200, 440), Token("S10", 220, 380, 320, 440), Token("6,09", 520, 370, 760, 460),
        )
        assertEquals(boardRows, FuelBoardOcr.associate(board.take(4) + diesel).rows.toSet())
        val stacked = listOf(
            Token("GASOLINA", 500, 30, 780, 80), Token("PONTOS 5,89", 220, 90, 760, 180),
            Token("PONTOS", 220, 110, 480, 160), Token("5,89", 520, 90, 760, 180),
        )
        assertEquals(boardRows, FuelBoardOcr.associate(board.drop(2) + stacked).rows.toSet())
        val receipt = listOf(Token("ICMS 2,90", 40, 690, 760, 780), Token("ICMS", 40, 700, 140, 760), Token("2,90", 520, 690, 760, 780))
        val tilted = listOf(Token("PONTOS EXTRAS: 7,45", 102, 711, 274, 752), Token("PONTOS", 102, 711, 160, 738),
            Token("EXTRAS:", 166, 719, 233, 747), Token("7,45", 238, 728, 274, 752))
        for (note in listOf(receipt, tilted)) {
            val read = FuelBoardOcr.associate(board + note)
            assertEquals(boardRows, read.rows.toSet())
            assertTrue(read.orphans.isEmpty())
        }
    }

    @Test fun aStickerOwnsOnlyTheNextAmountAndNeverHalfOfAPrice() {
        val columns = listOf(
            Token("DIESEL S500", 200, 246, 420, 299), Token("5,26", 220, 381, 399, 472),
            Token("GASOLINA", 754, 310, 1018, 363), Token("ADITIVADA", 1053, 311, 1348, 363), Token("6,31", 961, 379, 1142, 472),
        )
        val expected = setOf(Row(FuelProduct.DIESEL_S500, 5260), Row(FuelProduct.GASOLINE_PREMIUM, 6310))
        assertEquals(expected, FuelBoardOcr.associate(columns + Token("PONTOS", -70, 369, 118, 420)).rows.toSet())
        val raised = listOf(
            Token("DIESEL COMUM", 100, 211, 285, 234), Token("7,00", 393, 200, 485, 245), Token("7", 490, 200, 501, 222),
            Token("ÁLCOOL", 99, 271, 192, 295), Token("4,35", 392, 258, 486, 305), Token("6", 490, 260, 502, 284),
        )
        val prices = setOf(Row(FuelProduct.DIESEL_S500, 7007), Row(FuelProduct.ETHANOL, 4356))
        for (sticker in listOf("ICMS", "PONTOS")) {
            assertEquals(prices, FuelBoardOcr.associate(raised + Token(sticker, 224, 265, 276, 287)).rows.toSet(), sticker)
        }
    }

    @Test fun aStickerBetweenANameAndItsPriceKeepsTheRow() {
        val sticker = listOf(Token("JUNTE PONTOS 6,09", 340, 370, 760, 460), Token("JUNTE PONTOS", 340, 385, 510, 445),
            Token("PONTOS", 430, 385, 510, 445))
        assertEquals(boardRows, FuelBoardOcr.associate(board + sticker).rows.toSet())
        assertEquals(boardRows, FuelBoardOcr.associate(board + sticker.last()).rows.toSet())
        // The small amount of a points offer never replaces the price that was not read.
        val note = listOf(Token("PONTOS", 340, 395, 410, 425), Token("6,37", 420, 395, 470, 425))
        val read = FuelBoardOcr.associate(board.dropLast(1) + note)
        assertEquals(boardRows - Row(FuelProduct.DIESEL_S10, 6090), read.rows.toSet())
    }

    @Test fun aPreviousPriceIsNeverSuggestedAsTheCurrentOne() {
        val name = Token("GASOLINA", 100, 40, 380, 90)
        val ethanol = listOf(Token("ETANOL", 100, 400, 300, 450), Token("3,99", 90, 470, 330, 560))
        val current = Token("5,89", 100, 200, 340, 290)
        val line = Token("PREÇO ANTERIOR 6,19", 80, 110, 480, 160)
        val element = Token("6,19", 380, 110, 480, 160)
        val boxes = listOf(Token("PREÇO ANTERIOR", 80, 110, 360, 160), element)
        val twice = boxes + element.copy(left = 378, top = 111)
        val merged = Token("GASOLINA PREÇO ANTERIOR 6,19", 80, 40, 700, 90)
        val plain = FuelBoardOcr.associate(ethanol + name + element)
        assertTrue(Row(FuelProduct.GASOLINE_REGULAR, 6190) in plain.rows)
        for (previous in listOf(listOf(name, line), listOf(name, line, element), boxes + name, twice + name, listOf(merged))) {
            val view = FuelBoardOcr.associate(ethanol + previous)
            for (read in listOf(view, FuelBoardOcr.reconcile(listOf(view, plain)), FuelBoardOcr.reconcile(listOf(plain, view, plain)))) {
                assertEquals(listOf(Row(FuelProduct.ETHANOL, 3990)), read.rows, previous.toString())
                assertTrue(6190L in read.orphans && read.unresolved, previous.toString())
            }
        }
        // Another reading can also show the last digit.
        val longer = FuelBoardOcr.Result(listOf(Row(FuelProduct.GASOLINE_REGULAR, 6199)), false, unresolved = false)
        val joined = FuelBoardOcr.reconcile(listOf(FuelBoardOcr.associate(ethanol + name + line), longer))
        assertTrue(joined.rows.none { it.amountMilli == 6199L })
        val both = FuelBoardOcr.associate(ethanol + name + line + element + current)
        assertEquals(setOf(Row(FuelProduct.GASOLINE_REGULAR, 5890), Row(FuelProduct.ETHANOL, 3990)), both.rows.toSet())
    }

    @Test fun aStickerBesideADieselGradeNeverChangesTheGrade() {
        val rows = listOf(
            Token("DIESEL", 280, 243, 460, 296), Token("S10", 280, 306, 371, 354), Token("3,35", 651, 252, 865, 362),
            Token("ETANOL", 280, 587, 460, 637), Token("4,68", 651, 562, 865, 673),
        )
        val expected = setOf(Row(FuelProduct.DIESEL_S10, 3350), Row(FuelProduct.ETHANOL, 4680))
        assertEquals(expected, FuelBoardOcr.associate(rows).rows.toSet())
        for (text in listOf("PONTOS", "ICMS")) {
            assertEquals(expected, FuelBoardOcr.associate(rows + Token(text, 5, 287, 221, 344)).rows.toSet(), text)
        }
    }

    @Test fun aDamagedPodiumLogoNeverGivesItsPriceToTheNeighbour() {
        fun stack(brand: String, firstPrice: Boolean) = listOfNotNull(
            Token("GASOLINA ADITIVADA", 60, 100, 460, 140), Token("6,19", 100, 150, 400, 250).takeIf { firstPrice },
            Token(brand, 60, 265, 460, 300), Token("7,49", 100, 310, 400, 410),
            Token("ETANOL", 60, 430, 460, 470), Token("3,99", 100, 480, 400, 580),
        )
        fun side(brand: String) = listOf(
            Token("GASOLINA", 40, 100, 340, 170), Token("5,89", 400, 90, 640, 180),
            Token(brand, 40, 200, 340, 270), Token("7,49", 400, 190, 640, 280),
            Token("ETANOL", 40, 300, 340, 370), Token("3,99", 400, 290, 640, 380),
        )
        val additive = Row(FuelProduct.GASOLINE_PREMIUM, 6190)
        val regular = Row(FuelProduct.GASOLINE_REGULAR, 5890)
        val ethanol = Row(FuelProduct.ETHANOL, 3990)
        for (brand in listOf("PODIURI", "podiuri", "Podiuni", "Podiùři", "PODIU", "PODI")) {
            for ((tokens, rows) in listOf(
                stack(brand, true) to setOf(additive, ethanol), stack(brand, false) to setOf(ethanol),
                side(brand) to setOf(regular, ethanol),
            )) {
                val view = FuelBoardOcr.associate(tokens)
                for (read in listOf(view, FuelBoardOcr.reconcile(listOf(view, view)))) {
                    assertEquals(rows, read.rows.toSet(), brand)
                    assertEquals(listOf(7490L), read.orphans, brand)
                    assertTrue(read.unresolved, brand)
                }
                assertTrue(FuelBoardOcr.needsAnotherView(listOf(view, view)), brand)
            }
        }
        val podium = Row(FuelProduct.GASOLINE_PREMIUM_GRADE, 7490)
        assertEquals(setOf(additive, podium, ethanol), FuelBoardOcr.associate(stack("PODIUM", true)).rows.toSet())
        val read = FuelBoardOcr.reconcile(listOf(stack("podiuri", true), stack("PODIUM", true)).map(FuelBoardOcr::associate))
        assertEquals(setOf(additive, podium, ethanol), read.rows.toSet())
    }

    @Test fun aReadingThatMissesThePodiumLogoDoesNotSettleItsFuel() {
        fun view(brand: String?) = FuelBoardOcr.associate(listOfNotNull(
            Token("GASOLINA", 100, 40, 300, 80), brand?.let { Token(it, 110, 90, 290, 130) }, Token("7,49", 80, 150, 320, 250),
            Token("ETANOL", 120, 330, 280, 370), Token("3,99", 80, 390, 320, 490),
        ))
        assertEquals(setOf(Row(FuelProduct.ETHANOL, 3990)), view("PODIURI").rows.toSet())
        val read = FuelBoardOcr.reconcile(listOf(view("PODIURI"), view(null)))
        assertEquals(setOf(Row(FuelProduct.ETHANOL, 3990)), read.rows.toSet())
        assertTrue(7490L in read.orphans)
        assertTrue(Row(FuelProduct.GASOLINE_PREMIUM_GRADE, 7490) in FuelBoardOcr.reconcile(listOf(view("PODIURI"), view("PODIUM"))).rows)
    }

    @Test fun aDoubtBesideTheLogoDoesNotWithholdAPriceThatOtherReadingsName() {
        val logo = listOf(Token("Podiuni", 293, 336, 448, 372), Token("6,42", 244, 382, 492, 507))
        val near = logo + listOf(Token("GASOLINA", 681, 338, 857, 373), Token("3,44", 645, 383, 889, 505))
        val clear = logo + listOf(Token("GASOLINA", 681, 500, 857, 535), Token("3,44", 645, 545, 889, 667))
        val regular = Row(FuelProduct.GASOLINE_REGULAR, 3440)
        assertEquals(listOf(3440L, 6420L), FuelBoardOcr.associate(near).orphans.sorted())
        assertEquals(listOf(regular), FuelBoardOcr.associate(clear).rows)
        val read = FuelBoardOcr.reconcile(listOf(near, clear, clear).map(FuelBoardOcr::associate))
        assertEquals(listOf(regular), read.rows)
        assertEquals(listOf(6420L), read.orphans.filter { it != 3440L })
        // Without the logo nobody knows whether that name or the logo owns the price.
        assertTrue(FuelBoardOcr.reconcile(listOf(near, clear.drop(2)).map(FuelBoardOcr::associate)).rows.isEmpty())
    }

    @Test fun oneLogoReadAsALineAndAsAnElementKeepsItsGrade() {
        val price = Token("7,49", 400, 90, 640, 180)
        val expected = listOf(Row(FuelProduct.GASOLINE_PREMIUM_GRADE, 7490))
        val icon = listOf(Token("G podiuri", 40, 100, 300, 170), Token("G", 40, 104, 90, 170), Token("podiuri", 120, 100, 300, 166), price)
        assertEquals(expected, FuelBoardOcr.associate(icon).rows)
        // The element can stand a few pixels outside its line.
        val line = listOf(Token("GASOLINA podiuri", 40, 100, 380, 150), Token("podiuri", 220, 104, 385, 156), price)
        assertEquals(expected, FuelBoardOcr.associate(line).rows)
    }

    @Test fun shortenedReadingsDoNotPushAnotherPriceOutOfTheManualList() {
        val view = FuelBoardOcr.Result(emptyList(), false, unresolved = true, orphans = listOf(4600L, 5170L, 5173L, 4607L, 7932L))
        val other = view.copy(orphans = listOf(4600L, 5170L, 5731L))
        val read = FuelBoardOcr.reconcile(listOf(view, other))
        assertEquals(5, read.orphans.size)
        assertTrue(read.orphans.containsAll(listOf(4607L, 5173L, 5731L, 7932L)))
    }
}
