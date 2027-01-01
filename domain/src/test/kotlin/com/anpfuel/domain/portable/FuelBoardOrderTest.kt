package com.anpfuel.domain.portable

import com.anpfuel.domain.portable.FuelBoardOcr.Row
import com.anpfuel.domain.portable.FuelBoardOcr.Token
import com.anpfuel.domain.valueobject.FuelProduct
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class FuelBoardOrderTest {
    private fun box(text: String, left: Int, top: Int, width: Int, height: Int = 45) =
        Token(text, left, top, left + width, top + height)

    private val normal = listOf(box("ETANOL", 30, 30, 140), box("4,369", 380, 21, 143, 62))
    private val price = box("5,74", 64, 156, 130, 65)
    private val gas = box("GASOLINA", 348, 166, 174)
    private val first = Row(FuelProduct.ETHANOL, 4369)
    private val second = Row(FuelProduct.GASOLINE_REGULAR, 5740)

    @Test fun aPriceCanComeFirstWithoutBeingBorrowedByTheNameAboveIt() {
        val captions = normal + price + gas + box("COMUM", 413, 211, 109, 32) +
            box("DIESEL S10", 35, 320, 213) + box("6.187", 378, 305, 146, 72) + box("NO PIX", 200, 450, 170)
        val parent = box("5,74 GASOLINA", 62, 154, 465, 73)
        for (tokens in listOf(captions, captions.reversed(), captions + parent + gas)) {
            val result = FuelBoardOcr.associate(tokens)
            assertEquals(setOf(first, second, Row(FuelProduct.DIESEL_S10, 6187)), result.rows.toSet())
            assertTrue(result.conditional)
            assertTrue(result.orphans.isEmpty())
            assertTrue(result.conflictingProducts.isEmpty())
        }
    }

    @Test fun slopingRowsCanAllStartWithPrices() {
        val words = listOf(
            box("R$ 3,99", 71, 122, 171, 55), box("ETANOL", 406, 67, 140),
            box("6,218", 71, 281, 171, 55), box("GASOLINA", 370, 215, 174), box("ADITIVADA", 370, 260, 171, 35),
            box("6,52", 71, 440, 171, 55), box("DIESEL", 410, 373, 140), box("S500", 432, 420, 105, 33),
        ).map { it.copy(angle = -10f) }
        assertEquals(
            setOf(Row(FuelProduct.ETHANOL, 3990), Row(FuelProduct.GASOLINE_PREMIUM, 6218),
                Row(FuelProduct.DIESEL_S500, 6520)),
            FuelBoardOcr.associate(words.reversed()).rows.toSet(),
        )
    }

    @Test fun anAmountAloneOrOnAnotherLineCannotSupplyThePair() {
        for (words in listOf(
            listOf(price, gas), normal + price + gas.copy(top = 256, bottom = 300),
            normal + price.copy(text = "574") + gas, normal + price + gas.copy(text = "S10"),
            normal + price + gas + box("GNV", 242, 160, 91), normal + price.copy(text = "5,74%") + gas,
            normal + price.copy(text = "5,74 L") + gas, normal + price + gas.copy(text = "DIESEL S50"),
            normal + price + gas.copy(text = "DIESEL"), normal + price + gas.copy(text = "COMUM"),
        )) assertTrue(FuelBoardOcr.associate(words).rows.none { it.amountMilli == 5740L }, words.toString())
    }

    @Test fun totalsTaxAndTwoPaymentAmountsDoNotWinByReversingTheMatch() {
        for (text in listOf("TOTAL", "ICMS", "VOLUME")) {
            val notice = box(text, 225, 166, 114)
            val view = FuelBoardOcr.associate(normal + price + notice + gas)
            assertTrue(second !in view.rows, text)
        }
        val rows = normal + price + gas + box("6.09", 61, 290, 124, 62) +
            box("GASOLINA", 345, 293, 175) + box("CARTÃO", 180, 411, 118)
        val view = FuelBoardOcr.associate(rows)
        assertEquals(listOf(first), view.rows)
        assertTrue(view.conditional)
        assertTrue(view.orphans.containsAll(listOf(5740L, 6090L)))
        assertTrue(FuelProduct.GASOLINE_REGULAR in view.conflictingProducts)
    }

    @Test fun competingAmountsAndHeadingsCannotEstablishARightHandPrice() {
        val peer = box("5,95", 197, 154, 111, 63)
        val rival = box("ETANOL", 2, 164, 60)
        for (extra in listOf(peer, rival, gas.copy(text = "DIESEL S10"))) {
            assertTrue(second !in FuelBoardOcr.associate(normal + price + gas + extra).rows, extra.toString())
        }
    }

    @Test fun failedElevatedDigitReadsNeverInventATrailingZero() {
        val view = FuelBoardOcr.Result(listOf(first, second), conditional = true, unresolved = false)
        val cropped = FuelBoardOcr.completeFractions(listOf(view, view), view, setOf(5740))
        assertTrue(cropped.all { it.rows == listOf(first) && it.conditional && it.unresolved })
        val fullZero = view.copy(explicitThousandths = setOf(5740L))
        for (resolved in listOf(
            FuelBoardOcr.completeFractions(listOf(view, fullZero), view, setOf(5740)),
            FuelBoardOcr.completeFractions(listOf(view), fullZero, setOf(5740)),
        )) assertTrue(second in FuelBoardOcr.reconcile(resolved).rows)
    }

    @Test fun aConfirmedRereadMayAgreeWithALaterCaptionButNeverReplaceIt() {
        val firstView = FuelBoardOcr.Result(listOf(first), false, true, orphans = listOf(5740L))
        val later = firstView.copy(rows = listOf(first, second), orphans = emptyList())
        val exact = second.copy(amountMilli = 5746)
        val detail = later.copy(rows = listOf(first, exact))
        val views = listOf(firstView, later)
        val verified = FuelBoardOcr.completeFractions(views, detail, setOf(5740))
        assertTrue(exact in FuelBoardOcr.reconcile(verified).rows)
        val other = detail.copy(rows = listOf(first, exact.copy(product = FuelProduct.DIESEL_S10)))
        val rejected = FuelBoardOcr.completeFractions(views, other, setOf(5740))
        assertEquals(listOf(first), FuelBoardOcr.reconcile(rejected).rows)
    }

    @Test fun aCropThatDropsSeveralThousandthsCannotOutvoteTheCompleteBoard() {
        val third = Row(FuelProduct.DIESEL_S10, 6125)
        val full = FuelBoardOcr.Result(listOf(first, second.copy(amountMilli = 5748), third), false, false)
        val clipped = full.copy(rows = listOf(first, second, third.copy(amountMilli = 6120)))
        val partial = full.copy(rows = listOf(first, full.rows[1], clipped.rows[2]))
        val views = listOf(full, clipped, partial, clipped)
        assertTrue(FuelBoardOcr.needsAnotherView(views.take(2)))
        assertFalse(FuelBoardOcr.needsAnotherView(views.take(3)))
        assertTrue(FuelBoardOcr.needsAnotherView(listOf(full, clipped, clipped)))
        assertTrue(FuelBoardOcr.needsAnotherView(listOf(full, partial, partial)))
        assertEquals(full.rows, FuelBoardOcr.reconcile(views).rows)
        assertEquals(clipped.rows, FuelBoardOcr.reconcile(listOf(full, clipped, clipped)).rows)
        assertEquals(partial.rows, FuelBoardOcr.reconcile(listOf(full, partial, partial)).rows)
        assertEquals(clipped.rows, FuelBoardOcr.reconcile(listOf(clipped, full, clipped)).rows)
        for (other in listOf(
            partial.copy(explicitThousandths = setOf(6120)),
            partial.copy(conditional = true),
            partial.copy(unresolved = true),
            partial.copy(orphans = listOf(4440L)),
            partial.copy(rows = partial.rows.drop(1)),
            partial.copy(rows = listOf(first, full.rows[1], third.copy(amountMilli = 6127))),
            partial.copy(rows = listOf(first, full.rows[1], third.copy(product = FuelProduct.DIESEL_S500))),
        )) {
            assertTrue(FuelBoardOcr.needsAnotherView(listOf(full, clipped, other)))
            val output = FuelBoardOcr.reconcile(listOf(full, clipped, other, clipped))
            assertTrue(third !in output.rows, other.toString())
            assertEquals(other.conditional, output.conditional)
        }
    }

    @Test fun bothShapeAndStripMustVerifyARepeatedSixBeforeAContraryFiveCanBeRetired() {
        val six = first.copy(amountMilli = 3666)
        val five = first.copy(amountMilli = 3665)
        val short = first.copy(amountMilli = 3660)
        fun view(row: Row) = FuelBoardOcr.Result(listOf(row, second), true, false)
        val exact = view(six)
        val wrong = view(five)
        val partial = view(short)
        val views = listOf(wrong, wrong, partial)
        val resolved = FuelBoardOcr.completeFractions(views, exact, setOf(3660), setOf(3666))
        assertEquals(listOf(six), resolved.flatMap { it.rows }.filter { it.product == six.product })
        assertTrue(FuelBoardOcr.reconcile(resolved).conditional)
        assertEquals(listOf(six, second).toSet(), FuelBoardOcr.reconcile(resolved).rows.toSet())
        assertEquals(five, FuelBoardOcr.reconcile(FuelBoardOcr.completeFractions(views, exact, setOf(3660))).rows.first())
        val shortFirst = listOf(partial, wrong, wrong)
        assertTrue(six in FuelBoardOcr.reconcile(
            FuelBoardOcr.completeFractions(shortFirst, exact, setOf(3660), setOf(3666))).rows)
        for (detail in listOf(wrong, view(six.copy(amountMilli = 3766)), view(six.copy(product = FuelProduct.DIESEL_S10)),
            exact.copy(conflictingProducts = setOf(six.product)))) {
            val result = FuelBoardOcr.completeFractions(views, detail, setOf(3660), setOf(3666))
            assertTrue(six !in FuelBoardOcr.reconcile(result).rows)
        }
        for (rival in listOf(partial.copy(explicitThousandths = setOf(3660)), view(six.copy(amountMilli = 3667)),
            partial.copy(conflictingProducts = setOf(six.product)), partial.copy(orphans = listOf(3665L)),
            view(six.copy(product = FuelProduct.DIESEL_S10)))) {
            val result = FuelBoardOcr.completeFractions(listOf(wrong, rival, wrong), exact, setOf(3660), setOf(3666))
            assertTrue(six !in FuelBoardOcr.reconcile(result).rows)
        }
    }

    @Test fun onlyACompletelyRereadStackCanRetireTheRemainingGenericRetries() {
        val diesel = Row(FuelProduct.DIESEL_S10, 6365)
        val exact = FuelBoardOcr.Result(listOf(first, second.copy(amountMilli = 5748), diesel), false, false)
        val overview = exact.copy(rows = listOf(first, second, diesel))
        val crop = exact.copy(rows = listOf(first.copy(amountMilli = 4360), second, diesel.copy(amountMilli = 6360)))
        val read = exact.rows.map { it.amountMilli }.toSet()
        fun canStop(other: FuelBoardOcr.Result, strip: FuelBoardOcr.Result = exact, seen: Set<Long> = read) =
            FuelBoardOcr.confirmedFractions(listOf(overview, other), strip, seen)
        assertTrue(canStop(crop))
        assertTrue(canStop(exact))
        assertFalse(canStop(exact.copy(explicitThousandths = setOf(6360L))))
        assertFalse(canStop(crop, seen = read - 6365L))
        assertFalse(canStop(crop, strip = exact.copy(unresolved = true)))
        assertFalse(canStop(crop, strip = exact.copy(rows = exact.rows.reversed().drop(1))))
        for (other in listOf(
            crop.copy(explicitThousandths = setOf(4360L)),
            crop.copy(conditional = true),
            crop.copy(withdrawnOffers = true),
            crop.copy(bareDieselOnly = true),
            crop.copy(orphans = listOf(5741L)),
            crop.copy(unreadBrands = setOf(5740L)),
            crop.copy(conflictingProducts = setOf(first.product)),
            crop.copy(rows = listOf(first, second, diesel.copy(amountMilli = 6366))),
            crop.copy(rows = listOf(first, second, diesel.copy(product = FuelProduct.DIESEL_S500))),
            crop.copy(rows = listOf(first, second, diesel.copy(amountMilli = 4360))),
        )) assertFalse(canStop(other), other.toString())
    }

    @Test fun aTwoLinePurchaseTotalDoesNotCompeteWithTheFuelAboveIt() {
        for (left in listOf(true, false)) {
            val captionX = if (left) 350 else 30
            val amountX = if (left) 30 else 350
            val fuel = box("DIESEL S10", amountX, 170, 152)
            val amount = box("6,324", captionX, 160, 158, 62)
            val header = box("TOTAL DA", captionX, 282, 145, 38)
            val end = box("COMPRA", captionX, 325, 139, 36)
            val total = box("7,483", amountX, 290, 154, 64)
            val board = normal + fuel + amount + header + end + total
            val result = FuelBoardOcr.associate(board)
            assertTrue(Row(FuelProduct.DIESEL_S10, 6324) in result.rows, result.toString())
            assertTrue(7483L !in result.orphans && result.rows.none { it.amountMilli == 7483L })
            assertTrue(amount in FuelBoardOcr.priceBoardTokens(board))
            val echo = if (left) "7,483 COMPRA|" else "COMPRA| 7,483"
            val repeated = board - end + end.copy(text = "COMPRA|") + box(echo, 28, 285, 490, 82)
            val filtered = FuelBoardOcr.priceBoardTokens(repeated)
            assertTrue(filtered.none { "7,483" in it.text })
            assertTrue(amount in filtered)
            val unrelated = repeated - header + header.copy(text = "ANOTE SUA")
            assertTrue(total in FuelBoardOcr.priceBoardTokens(unrelated))
        }
    }

    @Test fun panelEdgesAndCloseLineBreaksDoNotTurnAdditiveIntoRegular() {
        val premium = Row(FuelProduct.GASOLINE_PREMIUM, 5740)
        for (qualifier in listOf("ADITIVADA", "|ADITIVADA", "ADITIVADA|")) {
            val board = normal + price + gas.copy(top = 137, bottom = 177) + box(qualifier, 343, 204, 184, 41)
            assertTrue(premium in FuelBoardOcr.associate(board).rows, qualifier)
        }
        for (other in listOf(box("ADITIVADA", 348, 263, 174), box("ADITIVADA", 40, 204, 143))) {
            assertTrue(premium !in FuelBoardOcr.associate(normal + price + gas + other).rows)
        }
    }

    @Test fun aWrappedCaptionRequiresBothWordsOnTheSameSideOfThePrice() {
        val head = box("DIESEL S", 310, 133, 188, 41)
        val end = box("10", 447, 189, 48, 36)
        val children = listOf(box("DIESEL", 310, 133, 126, 41), box("S", 476, 133, 22, 41))
        val specific = Row(FuelProduct.DIESEL_S10, 5740)
        for (tokens in listOf(
            listOf(head, end) + children, listOf(head.copy(text = "DIESELS-10")),
            listOf(head, end.copy(left = 310, right = 358)),
        )) assertTrue(specific in FuelBoardOcr.associate(normal + price + tokens).rows)
        val gas = listOf(box("GÁS", 426, 137, 89, 41), box("NATURAL", 303, 188, 212, 40))
        assertTrue(Row(FuelProduct.CNG, 5740) in FuelBoardOcr.associate(normal + price + gas).rows)
        for (extra in listOf(
            listOf(end.copy(text = "50")), listOf(end.copy(top = 310, bottom = 343)),
            listOf(end.copy(left = 115, right = 168)), listOf(end, box("L", 500, 190, 23)),
            listOf(end, box("10 LITROS", 445, 188, 205)), listOf(end, end.copy(text = "500")),
        )) assertTrue(specific !in FuelBoardOcr.associate(normal + price + head + children + extra).rows)
    }

    @Test fun aBareDieselPriceDoesNotCompeteWithAFuelOnThePrecedingLine() {
        val diesel = box("DIESEL", 359, 162, 141)
        val view = FuelBoardOcr.associate(normal + price + diesel)
        assertEquals(listOf(first), view.rows)
        assertTrue(5740L in view.orphans)
        val name = box("COMUM", 504, 163, 126)
        val parent = box("5,74 DIESEL COMUM", 63, 154, 568, 70)
        val common = FuelBoardOcr.associate(normal + price + diesel + name + parent)
        assertTrue(Row(FuelProduct.DIESEL_S500, 5740) in common.rows)
    }

    @Test fun aDamagedCaptionNextToThePriceDoesNotInvalidateThePrecedingRow() {
        for (caption in listOf("DIESEL S-50", "DIESEL S100", "ÁLCOO")) {
            val board = normal + price + gas.copy(text = caption)
            val result = FuelBoardOcr.associate(board)
            assertEquals(listOf(first), result.rows, caption)
            assertTrue(5740L in result.orphans)
        }
    }

    @Test fun aTotalInTheNextColumnCannotEraseALabeledOffer() {
        val total = listOf(box("TOTAL DA", 577, 48, 136, 34), box("COMPRA", 579, 84, 126, 30))
        val own = box("8,123", 765, 36, 164, 66)
        val board = normal + total + own
        val result = FuelBoardOcr.associate(board)
        assertEquals(listOf(first), result.rows)
        assertTrue(8123L !in result.orphans)
    }

    @Test fun aPotentialSecondPriceOnTheSameRowCannotCorroborateALeadingPrice() {
        val other = box("3,75", 209, 25, 117, 56)
        val board = normal + other + price + gas
        assertTrue(second !in FuelBoardOcr.associate(board).rows)
    }

    @Test fun reviewMustReferToTheBoardAndNotToAServiceOrAFooter() {
        val top = box("PREÇOS EM REVISÃO", 36, 2, 300, 40)
        val shifted = normal.map { it.copy(top = it.top + 75, bottom = it.bottom + 75) }
        val blocked = FuelBoardOcr.associate(shifted + top)
        assertTrue(blocked.nonOfferDocument && blocked.rows.isEmpty() && blocked.orphans.isEmpty())
        for (notice in listOf(top.copy(text = "REVISÃO DO VEÍCULO"), top.copy(top = 300, bottom = 340))) {
            assertEquals(listOf(first), FuelBoardOcr.associate(shifted + notice).rows)
        }
    }

    @Test fun aBrokenDisplayCannotBorrowThePriceFromTheNextColumn() {
        val displays = listOf(box("5,2 19 5.879.", 270, 298, 556, 160),
            box("5,2", 275, 302, 179, 138), box("19", 450, 312, 78, 131), box("5.879.", 619, 320, 202, 139))
        val headings = listOf(box("DIESEL S10", 243, 458, 266, 46), box("DIESEL", 243, 459, 180, 45),
            box("S10", 438, 458, 71, 43), box("DIESEL S500", 597, 457, 180, 36),
            box("DIESEL", 597, 458, 110, 35), box("S500", 717, 457, 60, 34))
        val result = FuelBoardOcr.associate(displays + headings)
        assertTrue(Row(FuelProduct.DIESEL_S10, 5879) !in result.rows)
        assertTrue(5879L in result.orphans || Row(FuelProduct.DIESEL_S500, 5879) in result.rows)
    }
}
