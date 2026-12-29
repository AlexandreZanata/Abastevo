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
}
