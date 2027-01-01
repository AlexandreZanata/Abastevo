package com.anpfuel.domain.portable

import com.anpfuel.domain.portable.FuelBoardOcr.Token
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class FuelBoardRaisedDigitsTest {
    @Test fun repeatedRaisedInkProducesAnAlignedRereadWithoutChangingTheObservedPrefix() {
        val board = Board()
        val first = board.price("6,38", 36, 52)
        val second = board.price("7.48", 36, 136)
        val tiles = board.tiles().associateBy { it.source }
        assertEquals(setOf(first, second), tiles.keys)
        val tile = tiles.getValue(first)
        assertEquals(tile.width * tile.height, tile.pixels.size)
        val bands = mutableListOf<MutableList<Int>>()
        for (x in 0 until tile.width) {
            if ((0 until tile.height).none { y -> tile.pixels[y * tile.width + x] == BLACK }) continue
            val last = bands.lastOrNull()
            if (last != null && last.last() + 1 == x) last += x
            else bands.add(mutableListOf(x))
        }
        assertEquals(5, bands.size)
        val prefix = Token("6,38", bands.first().first(), 12, bands[3].last() + 1, 70)
        val digit = Token("4", bands[4].first(), 12, bands[4].last() + 1, 70)
        assertEquals("6,384", tile.splitReplacement(listOf(digit, prefix))?.text)
        assertNull(tile.splitReplacement(listOf(prefix, digit.copy(left = prefix.left))))
        assertNull(tile.splitReplacement(listOf(prefix, digit.copy(top = 79))))
        assertNull(tile.splitReplacement(listOf(prefix, digit, digit)))
        assertNull(tile.splitReplacement(listOf(prefix.copy(text = "6,48"), digit)))
        val glyphBaselines = bands.filterIndexed { index, _ -> index != 1 }.map { band ->
            (0 until tile.height).last { y -> band.any { x -> tile.pixels[y * tile.width + x] == BLACK } }
        }
        assertEquals(1, glyphBaselines.distinct().size)
        val replacement = requireNotNull(tile.replacement("6.384"))
        assertEquals("6,384", replacement.text)
        assertTrue(replacement.right > first.right)
        for (reading in listOf("6,38", "6384", "6,394", "6.384*", "6,38 4", "6,384 0", "6,3844")) {
            assertNull(tile.replacement(reading), reading)
        }
    }

    @Test fun updatingAnElementPreservesConflictingLinesAndNonPriceWords() {
        val a = Token("6,49", 10, 40, 70, 82)
        val b = Token("4,50", 100, 40, 165, 82)
        val line = Token("6,49 4,50", 10, 38, 165, 84)
        val fixed = a.copy(text = "6,498")
        val extra = listOf(line.copy(text = "6,49 4,51"), line.copy(text = "PIX 6,49 4,50"))
        assertEquals(listOf(fixed, b) + extra,
            FuelBoardRaisedDigits.corrected(listOf(line, a, b) + extra, mapOf(a to fixed)))
    }

    @Test fun aPixelVerifiedThreeDecimalSiblingCanSupportOneShortReading() {
        val board = Board(invert = true)
        val first = board.price("6,38", 34, 55)
        board.price("7,484", 35, 147)
        assertEquals(listOf(first), board.tiles().map { it.source })
    }

    @Test fun aTextualAsteriskNeedsBothARecognizedMatchingGlyphAndItsOwnReread() {
        val board = Board()
        val marked = board.price("6,38*", 36, 52)
        board.price("7,484", 36, 136)
        board.price("5,38", 36, 222)
        val tile = requireNotNull(board.tiles().firstOrNull { it.source == marked })
        assertEquals("6,384", tile.replacement("6,384")?.text)
        assertNull(tile.replacement("6,387"))

        val footnote = Board()
        val star = footnote.price("6,38*", 36, 52, Glyph.ASTERISK)
        footnote.price("7,484", 36, 136)
        footnote.price("5,38", 36, 222)
        assertTrue(footnote.tiles().none { it.source == star })
    }

    @Test fun anOrdinaryPriceOrLoneRaisedMarkCannotEstablishTheFamily() {
        for (glyph in listOf(Glyph.NONE, Glyph.NORMAL, Glyph.ASTERISK, Glyph.SQUARE, Glyph.BLOB)) {
            val board = Board()
            board.price("6,38", 35, 52)
            board.price("7,48", 35, 139, glyph)
            assertTrue(board.tiles().isEmpty(), glyph.name)
        }
    }

    @Test fun aShortReadingWithAnotherPriceFragmentOrUnitStaysOutOfTheRetry() {
        for (fragment in listOf("9", "%", "L", "6,385", "*", "LOGO")) {
            val board = Board()
            val target = board.price("6,38", 36, 52)
            board.price("7,48", 36, 136)
            board.price("5,384", 36, 222)
            board.tokens += Token(fragment, target.right, 47, target.right + 15, 67)
            assertEquals(listOf("7,48"), board.tiles().map { it.source.text }, fragment)
        }
    }

    @Test fun taxesAndVolumeNeverSupplyPixelEvidence() {
        for (heading in listOf("ICMS", "IMPOSTOS", "TRIBUTOS", "LITROS")) {
            val board = Board()
            board.price("6,38", 60, 52, heading = heading)
            board.price("7,48", 60, 136)
            assertTrue(board.tiles().isEmpty(), heading)
        }
    }

    @Test fun scatteredPricesAndInkPastTheRaisedDigitWithholdTheRetry() {
        val board = Board()
        board.price("6,38", 36, 58, Glyph.EXTRA)
        board.price("7,48", 36, 142)
        assertTrue(board.tiles().isEmpty())
        val scattered = Board()
        scattered.price("6,38", 35, 55)
        scattered.price("7,48", 99, 159)
        assertTrue(scattered.tiles().isEmpty())
    }

    @Test fun aCompleteHorizontalPriceLineMayRepeatItsSeparateElementBoxes() {
        val board = Board()
        val first = board.price("6,38", 24, 55, headingAbove = true)
        val second = board.price("7.48", 177, 52, headingAbove = true)
        board.tokens += Token("6,38 7.48", first.left, second.top, second.right, first.bottom, -1f)
        assertEquals(setOf(first, second), board.tiles().map { it.source }.toSet())
    }

    @Test fun equallySupportedSeparateFamiliesDoNotCompeteForTheRetry() {
        val board = Board()
        board.price("6,38", 35, 52)
        board.price("7,48", 35, 136)
        board.price("5,38", 178, 103)
        board.price("7,48", 178, 208)
        assertTrue(board.tiles().isEmpty())
    }

    @Test fun malformedOrExpensiveInputsDoNotRequestImagePixels() {
        val source = Token("6,38", 20, 35, 95, 70)
        val peer = source.copy(text = "7,48", top = 100, bottom = 135)
        fun unexpectedRead(x: Int, y: Int, width: Int, height: Int): IntArray =
            error("Unexpected read at $x,$y ($width × $height)")
        assertTrue(FuelBoardRaisedDigits.find(0, 320, listOf(source, peer), ::unexpectedRead).isEmpty())
        assertTrue(FuelBoardRaisedDigits.find(350, 320, List(513) { source }, ::unexpectedRead).isEmpty())
        assertTrue(FuelBoardRaisedDigits.find(350, 320, listOf(source.copy(left = Int.MIN_VALUE), peer),
            ::unexpectedRead).isEmpty())
        val board = Board()
        board.price("6,38", 34, 55)
        board.price("7,48", 35, 147)
        assertTrue(FuelBoardRaisedDigits.find(360, 320, board.tokens) { _, _, _, _ -> intArrayOf() }.isEmpty())
    }

    @Test fun oppositeCaptionsCanSupportARepeatedElevatedDigitButScatteredHeadingsCannot() {
        val board = Board()
        val left = board.price("6,38°", 24, 55)
        val right = board.price("7,48", 196, 152)
        board.tokens[0] = Token("GASOLINA", 209, 64, 312, 85)
        val tiles = board.tiles()
        assertEquals(setOf(left, right), tiles.map { it.source }.toSet())
        assertEquals("6,382", tiles.first { it.source == left }.replacement("6,382")?.text)
        board.tokens[0] = board.tokens[0].copy(top = 105, bottom = 127)
        assertTrue(board.tiles().isEmpty())
    }

    @Test fun onlyAnExactEnclosingElementEchoCanBeRemovedWithItsPrice() {
        val board = Board()
        val left = board.price("6,38", 36, 52)
        val right = board.price("7,48", 36, 136)
        val caption = Token("ADITIVADA", 204, 59, 314, 89)
        val line = Token("6,38 ADITIVADA", 36, 50, 316, 93)
        board.tokens += listOf(caption, line)
        assertEquals(setOf(left, right), board.tiles().map { it.source }.toSet())
        val fixed = left.copy(text = "6,384")
        val update = FuelBoardRaisedDigits.corrected(board.tokens, mapOf(left to fixed))
        assertTrue(line !in update && caption in update && fixed in update)
        board.tokens += line.copy(text = "6,38 DEBITO")
        assertTrue(board.tiles().isEmpty())
    }

    @Test fun touchingCentsStayTogetherAndRequireBothOriginalDigitsOnTheReread() {
        val board = Board()
        val price = board.price("6,38", 34, 55)
        board.joinCents(34, 55)
        board.price("7,48", 35, 147)
        val tile = board.tiles().single { it.source == price }
        assertEquals("6,384", tile.replacement("6.384")?.text)
        assertNull(tile.replacement("6,344"))
        assertNull(tile.replacement("6,34"))
    }

    @Test fun compactStacksRequireAllSeparatorsAndRaisedMarksInThePixels() {
        fun stacked(last: Glyph = Glyph.RAISED, skip: Boolean = false): Board {
            val board = Board()
            for ((index, y) in listOf(52, 148, 242).withIndex()) {
                val amount = if (index == 1) "7,48" else "6,38"
                val price = board.price(amount, 36, y, if (index == 2) last else Glyph.RAISED)
                val heading = listOf("ETANOL", "GASOLINA", "DIESEL S10")[index]
                board.tokens[board.tokens.lastIndex - 1] = Token(heading, 209, y + 4, 330, y + 34)
                board.tokens[board.tokens.lastIndex] = price.copy(text = amount.replace(",", ""),
                    left = 48, right = 138, top = y - 13, bottom = y + 47)
                if (skip && index == 0) board.eraseSeparator(36, y)
            }
            return board
        }
        val board = stacked()
        val tiles = board.compact()
        assertEquals(3, tiles.size)
        assertEquals("6,384", tiles.first().replacement("6.384")?.text)
        assertNull(tiles.first().replacement("6384"))
        assertNull(tiles.first().replacement("6,394"))
        assertTrue(stacked(Glyph.NONE).compact().isEmpty())
        assertTrue(stacked(skip = true).compact().isEmpty())
        board.tokens.removeAt(0)
        assertTrue(board.compact().isEmpty())
    }

    @Test fun anApparentFiveMustBeRereadWhenItMatchesALargeSixInItsOwnPrice() {
        val board = Board()
        val first = board.price("3,665", 36, 52, Glyph.SIX)
        board.price("7,48", 36, 136)
        val tile = board.tiles().single { it.source == first }
        assertEquals("3,666", tile.replacement("3.666")?.text)
        assertNull(tile.replacement("3,665"))
        assertNull(tile.replacement("3,676"))
        assertNull(tile.replacement("3,667"))
        assertNull(tile.replacement("3,66"))
    }

    @Test fun aLargerSixElsewhereCannotChangeAFullPriceOrItsExplicitZero() {
        for (amount in listOf("3,385", "3,660", "3,668", "3,666")) {
            val board = Board()
            val price = board.price(amount, 36, 52, Glyph.SIX)
            board.price("6,48", 36, 136)
            assertTrue(board.tiles().none { it.source == price })
        }
        val different = Board()
        val price = different.price("6,385", 36, 52)
        different.price("5,48", 36, 136)
        assertTrue(different.tiles().none { it.source == price })
    }

    @Test fun aHighRepeatedSuperscriptCanTouchTheTopOfTheLargeDigits() {
        val board = Board()
        val a = board.price("6,38", 24, 55, Glyph.HIGH, headingAbove = true)
        val b = board.price("7,48", 177, 55, Glyph.HIGH, headingAbove = true)
        assertEquals(setOf(a, b), board.tiles().map { it.source }.toSet())
    }

    @Test fun aWideStripWithOneSkewedBoxUsesTheCommonBaselineForAllFivePrices() {
        val board = Board(width = 780)
        val elements = listOf("6,38", "7,48", "5,33", "3,78", "7,43").mapIndexed { i, price ->
            board.price(price, 18 + 145 * i, 72, headingAbove = true)
        }
        val end = elements.last().copy(angle = 3.6f)
        board.tokens[board.tokens.lastIndex] = end
        assertEquals((elements.dropLast(1) + end).toSet(), board.tiles().map { it.source }.toSet())

        val remote = Board(width = 780)
        remote.price("6,38", 18, 72, headingAbove = true)
        remote.price("7,48", 598, 72, headingAbove = true)
        assertTrue(remote.tiles().isEmpty())
    }

    @Test fun overlappingLineElementsAreVerifiedOnceAndNeverSilenceConflictingText() {
        val board = Board()
        val first = board.price("6,38", 24, 55, headingAbove = true)
        val second = board.price("7,48", 177, 55, headingAbove = true)
        val echo = second.copy(left = 185, right = 274, top = 58, bottom = 95)
        val parent = Token("6,38 7,48", 24, 54, 280, 96)
        board.tokens += listOf(parent, echo)
        val tiles = board.tiles()
        assertEquals(2, tiles.size)
        val fixed = second.copy(text = "7,484")
        val updated = FuelBoardRaisedDigits.corrected(board.tokens, mapOf(second to fixed))
        assertEquals(listOf(first, fixed), updated.filter { ',' in it.text })
        val extra = listOf(echo.copy(text = "7,49"), parent.copy(text = "PIX 6,38 7,48"))
        val opposed = FuelBoardRaisedDigits.corrected(board.tokens + extra, mapOf(second to fixed))
        assertTrue(extra.all { it in opposed })
        board.tokens += extra
        assertTrue(board.tiles().isEmpty())
    }

    @Test fun aQuotationMarkInAnotherColumnCannotMakeAnAmbiguousLineDisappear() {
        for (suffix in listOf("'", "\"")) {
            val board = Board(width = 550)
            val first = board.price("6,38", 35, 72, headingAbove = true)
            board.price("7,48$suffix", 205, 72, headingAbove = true)
            board.price("5,33", 375, 72, headingAbove = true)
            val line = Token("6,38 7,48$suffix 5,33", 35, 71, 495, 112)
            board.tokens += line
            val updated = FuelBoardRaisedDigits.corrected(board.tokens, mapOf(first to first.copy(text = "6,384")))
            assertTrue(line in updated)
            assertTrue(board.tiles().isEmpty())
        }
    }

    @Test fun aCurrencyStackReadsHighGlyphsAcrossOffsetsAndRemovesOnlyExactEchoes() {
        val board = currencyBoard()
        val tiles = board.tiles()
        assertEquals(3, tiles.size)
        val top = tiles.single { it.source.text == "6,38" }
        assertEquals("6,384", top.replacement("6.384")?.text)
        assertNull(top.replacement("6,387"))
        val price = requireNotNull(top.replacement("6,384"))
        val extras = listOf(Token("R$ 6,39", 165, 50, 342, 88), Token("PIX R$ 6,38", 165, 50, 342, 88))
        val corrected = FuelBoardRaisedDigits.corrected(board.tokens + extras, mapOf(top.source to price))
        assertTrue(corrected.none { it.text == "R$ 6,38" })
        assertTrue(top.source !in corrected && price in corrected && extras.all { it in corrected })
        assertTrue(corrected.any { it.text == "R$ 5,38" })
    }

    @Test fun aCurrencyStackCannotUseAReplacedCurrencyLineOrAStrayNumber() {
        for (tail in listOf(Glyph.ASTERISK, Glyph.NONE, Glyph.NORMAL, Glyph.EXTRA)) {
            assertTrue(currencyBoard(tail).tiles().isEmpty(), tail.name)
        }
        val bad = currencyBoard()
        bad.tokens += Token("2", 332, 31, 347, 52)
        assertTrue(bad.tiles().none { it.source.text == "6,38" })
        val competing = currencyBoard()
        competing.tokens += Token("R$ 6,89", 165, 50, 342, 88)
        assertTrue(competing.tiles().none { it.source.text == "6,38" })
    }

    @Test fun aThinDividerAboveThePriceIsNotPartOfTheRaisedDigit() {
        val board = currencyBoard()
        board.divider(120)
        assertEquals(3, board.tiles().size)
    }

    @Test fun aTouchingCurrencyBoxMustBelongToAnExactParentLine() {
        val board = currencyBoard()
        val sign = board.tokens.indexOfFirst { it.text == "R$" }
        val currency = board.tokens[sign].copy(right = 232)
        board.tokens[sign] = currency
        assertEquals(3, board.tiles().size)
        board.tokens.removeIf { it.text == "R$ 6,38" }
        assertTrue(board.tiles().none { it.source.text == "6,38" })
        board.tokens[sign - 1] = currency.copy(text = "9")
        assertTrue(board.tiles().none { it.source.text == "6,38" })
    }

    @Test fun clippedDividerFragmentsAboveRaisedGlyphsAreNotDigits() {
        val board = currencyBoard()
        board.divider(119, fragmented = true)
        assertEquals(3, board.tiles().size)
    }

    @Test fun aColumnCanPrintTheLastDigitEntirelyAboveTheLargeDigits() {
        val board = currencyBoard(Glyph.HIGHER)
        val last = board.tokens.indexOfLast { it.text == "5,38" }
        board.tokens[last] = board.tokens[last].copy(text = "5,38\"")
        board.tokens[last + 1] = board.tokens[last + 1].copy(text = "R$ 5,38\"")
        assertEquals(3, board.tiles().size)
        val tile = board.tiles().last()
        assertEquals("5,384", tile.replacement("5.384")?.text)
        assertNull(tile.replacement("5,38"))
    }

    @Test fun anUnverifiedStarCanNeverSupplyTheThirdDecimal() {
        val board = currencyBoard()
        val i = board.tokens.indexOfLast { it.text == "5,38" }
        board.tokens[i] = board.tokens[i].copy(text = "5,38*")
        board.tokens[i + 1] = board.tokens[i + 1].copy(text = "R$ 5,38*")
        assertEquals(listOf("6,38", "7,48"), board.tiles().map { it.source.text })
    }

    @Test fun anRsEchoNeedsBothEnclosedChildrenAndAnotherLiteralCurrencyLine() {
        val board = currencyBoard()
        val sign = board.tokens.indexOfLast { it.text == "R$" }
        val price = board.tokens[sign - 2]
        board.tokens[sign] = board.tokens[sign].copy(text = "RS")
        board.tokens[sign - 1] = board.tokens[sign - 1].copy(text = "RS 5,38")
        assertEquals(3, board.tiles().size)
        val changes = mapOf(price to price.copy(text = "5,384"))
        assertFalse(FuelBoardRaisedDigits.corrected(board.tokens, changes).any { it.text == "RS 5,38" })
        board.tokens.removeIf { it.text.startsWith("R$") }
        assertTrue(FuelBoardRaisedDigits.corrected(board.tokens, changes).any { it.text == "RS 5,38" })
        assertTrue(board.tiles().none { it.source == price })
    }

    @Test fun thePrintedBaselineCanCorrectASkewedAndClippedTextBoxButNotAnUnrelatedHeading() {
        val board = currencyBoard()
        val middle = board.tokens.indexOfFirst { it.text == "7,48" }
        val line = board.tokens[middle]
        board.tokens[middle] = line.copy(right = line.left + 87, angle = -9f)
        val caption = board.tokens[middle - 1]
        board.tokens[middle - 1] = caption.copy(top = caption.top - 30, bottom = caption.bottom - 30, angle = 7f)
        assertEquals(3, board.tiles().size)
        board.tokens[middle - 1] = board.tokens[middle - 1].copy(angle = -7f)
        assertTrue(board.tiles().none { it.source.text == "7,48" })
    }

    @Test fun aQuotedPriceNeedsTwoRaisedFullSiblingsWhenThereIsNoCurrencySign() {
        fun plain(last: String): Board {
            val board = Board(width = 420)
            for ((i, text) in listOf("6,38'", "7,484", last).withIndex()) {
                val y = 44 + i * 96
                board.price(text, 206, y, heading = listOf("ETANOL", "GASOLINA", "DIESEL S10")[i])
            }
            return board
        }
        val tiles = plain("5,384").tiles()
        assertEquals(listOf("6,38'", "7,484", "5,384"), tiles.map { it.source.text })
        assertNull(tiles[1].replacement("7,489"))
        assertEquals("7,484", tiles[1].replacement("7,484")?.text)
        assertTrue(plain("5,38").tiles().none { it.source.text.endsWith("'") })
    }

    @Test fun anOrdinaryStackWithoutQuotesRetainsItsSinglePriceRetry() {
        val board = Board(width = 420)
        for ((i, text) in listOf("6,38", "7,484", "5,384").withIndex()) {
            board.price(text, 206, 44 + i * 96, heading = listOf("ETANOL", "GASOLINA", "DIESEL S10")[i])
        }
        assertEquals(listOf("6,38"), board.tiles().map { it.source.text })
    }

    @Test fun aClosedFourNeedsItsOwnCrossbarAndRereadWhenTextSaysStar() {
        val board = currencyBoard(Glyph.CLOSED_FOUR)
        val i = board.tokens.indexOfLast { it.text == "5,38" }
        board.tokens[i] = board.tokens[i].copy(text = "5,38*")
        board.tokens[i + 1] = board.tokens[i + 1].copy(text = "R$ 5,38*")
        val tile = board.tiles().single { it.source.text == "5,38*" }
        assertEquals("5,384", tile.replacement("5,384")?.text)
        assertNull(tile.replacement("5,389"))
        assertNull(tile.replacement("5,394"))
    }

    @Test fun neitherASymbolNorAConflictingCurrencyLineCanConfirmAnApparentFour() {
        for (symbol in listOf(Glyph.ASTERISK, Glyph.SQUARE, Glyph.SEVEN, Glyph.NORMAL, Glyph.NONE, Glyph.EXTRA)) {
            val board = currencyBoard(symbol)
            val i = board.tokens.indexOfLast { it.text == "5,38" }
            board.tokens[i] = board.tokens[i].copy(text = "5,38*")
            board.tokens[i + 1] = board.tokens[i + 1].copy(text = "R$ 5,38*")
            assertTrue(board.tiles().none { it.source.text.endsWith('*') }, symbol.name)
        }
        val board = currencyBoard(Glyph.CLOSED_FOUR)
        val i = board.tokens.indexOfLast { it.text == "5,38" }
        board.tokens[i] = board.tokens[i].copy(text = "5,38*")
        board.tokens[i + 1] = board.tokens[i + 1].copy(text = "R$ 5,39*")
        assertTrue(board.tiles().none { it.source.text.endsWith('*') })
    }

    @Test fun aNarrowSevenCanHaveAFullTopBarAndAThinStem() {
        val board = currencyBoard(Glyph.SEVEN)
        assertEquals(3, board.tiles().size)
    }

    @Test fun onlyAClippedHorizontalRuleMayBeIgnoredBelowTheCents() {
        val board = currencyBoard()
        board.rule(248, 360, 182)
        assertEquals(3, board.tiles().size)
        val interior = currencyBoard()
        interior.rule(248, 287, 182)
        assertTrue(interior.tiles().isEmpty())
        val short = currencyBoard()
        short.rule(321, 360, 182)
        assertTrue(short.tiles().isEmpty())
    }

    @Test fun aQuestionLikeGlyphRequiresARealCurrencyStackAndIndependentReading() {
        fun marked(tail: Glyph): Board {
            val board = currencyBoard(tail)
            val i = board.tokens.indexOfLast { it.text == "5,38" }
            board.tokens[i] = board.tokens[i].copy(text = "5,38?", angle = -9.5f)
            board.tokens[i + 1] = board.tokens[i + 1].copy(text = "R$ 5,38?")
            return board
        }
        val board = marked(Glyph.HIGH)
        val tile = board.tiles().single { it.source.text == "5,38?" }
        assertNull(tile.replacement("5,38?"))
        assertNull(tile.replacement("5,394"))
        assertEquals("5,384", tile.replacement("5,384")?.text)
        for (tail in listOf(Glyph.NONE, Glyph.ASTERISK, Glyph.SQUARE, Glyph.EXTRA, Glyph.NORMAL)) {
            assertTrue(marked(tail).tiles().none { it.source.text.endsWith('?') }, tail.name)
        }
        board.tokens.removeIf { it.text.startsWith("R$") }
        assertTrue(board.tiles().none { it.source.text.endsWith('?') })
    }

    private fun currencyBoard(tail: Glyph = Glyph.HIGH): Board {
        val board = Board(width = 420)
        for ((i, text) in listOf("6,38", "7,48", "5,38").withIndex()) {
            val y = 50 + 92 * i
            val x = if (i == 1) 198 else 232
            val source = board.price(text, x, y, if (i == 2) tail else Glyph.HIGH)
            val label = listOf("GASOLINA", "ETANOL", "DIESEL S10")[i]
            board.tokens[board.tokens.lastIndex - 1] = Token(label, 8, y + 4, 142, y + 29)
            board.tokens[board.tokens.lastIndex] = source.copy(top = y, angle = if (i == 2) -6f else 0f)
            if (i != 1) {
                board.tokens += Token("R$ $text", 165, y, source.right, y + 38)
                board.tokens += Token("R$", 165, y, 204, y + 38)
            }
        }
        board.tokens += Token("4", 332, 32, 347, 53)
        return board
    }

    private enum class Glyph { CLOSED_FOUR, SEVEN, SIX, HIGH, HIGHER, RAISED, NORMAL, NONE, ASTERISK, SQUARE, BLOB, EXTRA }

    private class Board(invert: Boolean = false, private val width: Int = 360) {
        private val height = 320
        private val foreground = if (invert) BLACK else WHITE
        private val raster = IntArray(width * height) { if (invert) WHITE else BLACK }
        val tokens = mutableListOf<Token>()

        fun price(text: String, left: Int, top: Int, tail: Glyph = Glyph.RAISED,
            heading: String = if (tokens.isEmpty()) "GASOLINA" else "DIESEL S10", headingAbove: Boolean = false): Token {
            val token = Token(text, left, top - if (tail == Glyph.HIGH) 18 else 0,
                left + if (text.length == 5) 124 else 101, top + 38)
            tokens += if (headingAbove) Token(heading, left, top - 26, left + 110, top - 17)
                else Token(heading, (left - 35).coerceAtLeast(0), top + 7, left - 8, top + 22)
            tokens += token
            draw(DIGITS.getValue(text[0]), left, top, 5)
            draw(if (text[1] == ',') COMMA else listOf("##", "##"), left + 28, top + 27, 4)
            draw(DIGITS.getValue(text[2]), left + 41, top, 5)
            draw(DIGITS.getValue(text[3]), left + 70, top, 5)
            when (tail) {
                Glyph.CLOSED_FOUR -> draw(listOf(".....###.", "....####.", "...##.##.", "..##..##.", ".##...##.",
                    "##....##.", "#########", "#########", "......##.", "......##."), left + 100, top - 18, 2)
                Glyph.SEVEN -> draw(listOf("########", "########", ".....##.", ".....##.", "....##..",
                    "....##..", "...##...", "...##...", "..##....", "..##...."), left + 100, top - 18, 2)
                Glyph.SIX -> draw(DIGITS.getValue('6'), left + 100, top - 3, 3)
                Glyph.HIGHER -> draw(DIGITS.getValue('4'), left + 100, top - 21, 3)
                Glyph.HIGH -> draw(DIGITS.getValue('4'), left + 100, top - 18, 3)
                Glyph.RAISED -> draw(DIGITS.getValue('4'), left + 100, top - 3, 3)
                Glyph.NORMAL -> draw(DIGITS.getValue('4'), left + 100, top, 5)
                Glyph.NONE -> Unit
                Glyph.ASTERISK -> draw(listOf("#...#", ".#.#.", "..#..", "#####", "..#..", ".#.#.", "#...#"),
                    left + 100, top - 3, 3)
                Glyph.SQUARE -> draw(List(7) { "#####" }, left + 100, top - 3, 3)
                Glyph.BLOB -> draw(listOf("#####", "#####", "#####", "#####", ".###.", ".###.", "..#.."),
                    left + 100, top - 3, 3)
                Glyph.EXTRA -> {
                    draw(DIGITS.getValue('4'), left + 100, top - 3, 3)
                    draw(DIGITS.getValue('7'), left + 117, top - 3, 3)
                }
            }
            return token
        }

        fun rule(left: Int, right: Int, y: Int) {
            for (i in y..y + 2) for (x in left until right) raster[i * width + x] = foreground
        }

        fun divider(y: Int, fragmented: Boolean = false) {
            for (i in y..y + 2) for (x in 0 until width) {
                if (!fragmented || x % 20 < 16) raster[i * width + x] = foreground
            }
        }

        fun joinCents(left: Int, top: Int) {
            draw(listOf("#######"), left + 64, top + 8, 1)
        }

        private fun draw(shape: List<String>, left: Int, top: Int, scale: Int) {
            for ((i, row) in shape.withIndex()) {
                for ((j, color) in row.withIndex()) {
                    if (color != '#') continue
                    for (y in top + i * scale until top + (i + 1) * scale) {
                        for (x in left + j * scale until left + (j + 1) * scale) raster[y * width + x] = foreground
                    }
                }
            }
        }

        fun eraseSeparator(left: Int, top: Int) {
            for (y in 27..38) for (x in 28..35) raster[(top + y) * width + left + x] = BLACK
        }

        fun compact() = FuelBoardRaisedDigits.findCompact(width, height, tokens) { x, y, w, h ->
            IntArray(w * h) { raster[(y + it / w) * width + x + it % w] }
        }

        fun tiles() = FuelBoardRaisedDigits.find(width, height, tokens) { x, y, w, h ->
            assertTrue(x >= 0 && y >= 0 && x + w <= width && y + h <= height)
            assertTrue(w * h <= 200_000)
            IntArray(w * h) { raster[(y + it / w) * width + x + it % w] }
        }
    }

    companion object {
        private const val BLACK = -0x1000000
        private const val WHITE = -1
        private val COMMA = listOf("##", "##", "#.")
        private val DIGITS = mapOf(
            '3' to listOf("####.", "...##", "...##", ".###.", "...##", "...##", "####."),
            '4' to listOf("...##", "..###", ".#.##", "#..##", "#####", "...##", "...##"),
            '5' to listOf("#####", "##...", "##...", "####.", "...##", "...##", "####."),
            '6' to listOf(".####", "##...", "##...", "####.", "##.##", "##.##", ".###."),
            '7' to listOf("#####", "...##", "...##", "..##.", "..##.", ".##..", ".##.."),
            '8' to listOf(".###.", "##.##", "##.##", ".###.", "##.##", "##.##", ".###."),
        )
    }
}
