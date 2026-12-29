package com.anpfuel.domain.portable

import com.anpfuel.domain.portable.FuelBoardOcr.Row
import com.anpfuel.domain.portable.FuelBoardOcr.Token
import com.anpfuel.domain.valueobject.FuelProduct
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class FuelBoardEthanolConflictTest {
    private val regular = listOf(
        Token("ETANOL", 35, 15, 135, 55),
        Token("COMUM", 45, 70, 145, 110),
        Token("4,19", 205, 15, 405, 115),
    )
    private val lower = Token("ADITIVADO", 16, 165, 170, 205)
    private val price = Token("4,49", 210, 140, 410, 240)
    private val ethanol = FuelProduct.ETHANOL

    @Test fun adjacentUnassignedAdditiveOfferKeepsBothAmountsManual() {
        val tokens = regular + lower + price
        val first = FuelBoardOcr.associate(regular)
        assertEquals(listOf(Row(ethanol, 4190L)), first.rows)
        for (frame in listOf(tokens, tokens.reversed(), tokens + lower)) {
            val reading = FuelBoardOcr.associate(frame)
            assertTrue(reading.rows.isEmpty())
            assertEquals(setOf(4190L, 4490L), reading.competingAmounts[ethanol])
            val result = FuelBoardOcr.reconcile(listOf(first, first, first, reading))
            assertTrue(result.rows.isEmpty())
            assertEquals(setOf(4190L, 4490L), result.orphans.toSet())
            assertTrue(result.unresolved)
        }
    }

    @Test fun noVetoWithoutAnUnexplainedCompetingPriceAndMatchingCaptions() {
        for (tokens in listOf(
            regular + price,
            regular + lower,
            regular + lower + price.copy(text = "4,19"),
            regular + lower.copy(text = "ADITIVADA") + price,
            regular + lower + price + Token("DIESEL", 25, 120, 145, 160),
            regular + lower.copy(top = 350, bottom = 390) + price.copy(top = 325, bottom = 425),
        )) {
            val result = FuelBoardOcr.associate(tokens)
            assertTrue(Row(ethanol, 4190L) in result.rows)
            assertTrue(ethanol !in result.competingAmounts)
        }
    }

    @Test fun unrelatedNumbersCannotCrowdOutAnEthanolConflict() {
        val noise = (1..6).map { Token("8,0$it", 800, 1000 + it * 100, 1000, 1080 + it * 100) }
        val first = FuelBoardOcr.associate(regular)
        val board = regular + lower + price
        for (frame in listOf(noise + board, board + noise.reversed(), (board + noise).reversed())) {
            val reading = FuelBoardOcr.associate(frame)
            assertTrue(reading.rows.isEmpty())
            assertEquals(setOf(4190L, 4490L, 8010L, 8020L, 8030L), reading.orphans.toSet())
            val result = FuelBoardOcr.reconcile(listOf(first, first, first, reading))
            assertTrue(result.rows.isEmpty())
            assertEquals(reading.orphans.toSet(), result.orphans.toSet())
        }
    }

    @Test fun anOverflowingManualListKeepsTheSameEvidenceWhenViewsAreReordered() {
        val uncertain = listOf(4120L, 4380L, 4750L, 4990L).mapIndexed { index, amount ->
            FuelBoardOcr.Result(listOf(Row(ethanol, amount)), false, true,
                orphans = if (index < 2) listOf(6710L) else listOf(6190L + index))
        }
        val expected = setOf(4120L, 4380L, 4750L, 4990L, 6710L)
        for (views in listOf(uncertain, uncertain.reversed(), uncertain.drop(1) + uncertain.first())) {
            val reading = FuelBoardOcr.reconcile(views)
            assertTrue(reading.rows.isEmpty())
            assertEquals(expected, reading.orphans.toSet())
            assertTrue(reading.unresolved)
        }
    }

    @Test fun aStackedConflictTakesPriorityWhenOtherViewsAlreadyFillTheList() {
        val competing = FuelBoardOcr.associate(regular + lower + price)
        val noise = FuelBoardOcr.Result(emptyList(), false, true, listOf(8230L, 8510L, 9170L, 9860L, 9480L))
        val views = listOf(noise, noise, noise, competing)
        val reading = FuelBoardOcr.reconcile(views)
        assertTrue(reading.orphans.containsAll(listOf(4190L, 4490L)))
        assertEquals(5, reading.orphans.size)
        assertEquals(reading.orphans, FuelBoardOcr.reconcile(views.reversed()).orphans)
        assertTrue(reading.rows.isEmpty())
    }
}
