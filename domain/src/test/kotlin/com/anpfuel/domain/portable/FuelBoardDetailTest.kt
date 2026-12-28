package com.anpfuel.domain.portable

import com.anpfuel.domain.portable.FuelBoardOcr.Result
import com.anpfuel.domain.portable.FuelBoardOcr.Row
import com.anpfuel.domain.valueobject.FuelProduct
import org.junit.jupiter.api.Assertions.*
import org.junit.jupiter.api.Test

class FuelBoardDetailTest {
    private fun cards(rows: Int, stagger: Boolean = false): IntArray {
        val pixels = IntArray(240 * 320) { 0xff121212.toInt() }
        repeat(rows) { row ->
            val left = if (stagger && row == 1) 5 else 115
            for (y in 0 until 42) for (x in 0 until 90) {
                val ink = x % 30 in 9..21 && y in 4..37
                val gray = if (!ink) 250 else if (row == 2 && x >= 60) 246 else 120
                pixels[(y + 18 + row * 74) * 240 + left + x] = -0x1000000 or (gray * 0x10101)
            }
        }
        return pixels
    }

    @Test fun glareStretchesOnlyCompleteAlignedCardsAndLeavesTextAlone() {
        val photo = cards(4)
        val before = photo.copyOf()
        assertTrue(FuelBoardGlare.restore(240, 320, photo))
        assertNotEquals(before[38 * 240 + 130], photo[38 * 240 + 130])
        for (y in 0 until 320) for (x in 0 until 240) {
            if (x !in 115..204 || y in 166..207) assertEquals(before[y * 240 + x], photo[y * 240 + x])
        }
    }

    @Test fun isolatedMisalignedAndOversizedCardsSkipGlareCorrection() {
        for (pixels in listOf(cards(2), cards(3, stagger = true), IntArray(240 * 320) { -1 })) {
            val before = pixels.copyOf()
            assertFalse(FuelBoardGlare.restore(240, 320, pixels))
            assertArrayEquals(before, pixels)
        }
        assertFalse(FuelBoardGlare.restore(2048, 2048, intArrayOf()))
        assertFalse(FuelBoardGlare.restore(0, 0, intArrayOf()))
    }

    @Test fun midtoneStretchUsesTheInterpolatedPixelsAndClampsEveryChannel() {
        val row = intArrayOf(0, 0x808080, 0xffffff, 0xff0000)
        FuelBoardDetail.stretch(row)
        assertArrayEquals(intArrayOf(-0x1000000, 0xff808080.toInt(), -1, -0x1000000), row)
    }

    @Test fun twoTargetedReadsRequirePersistentMissingTextAndProgressOnAConflict() {
        val frame = FuelBoardFraming.Frame(0, 0, 300, 520, 38, 0.0, true)
        val row = Row(FuelProduct.GASOLINE_REGULAR, 5960)
        val first = Result(listOf(row), false, true, listOf(6230), setOf(FuelProduct.GASOLINE_PREMIUM))
        val second = first.copy(conflictingProducts = emptySet())
        fun use(a: Result, b: Result) = FuelBoardDetail.retryCaptions(frame, listOf(a, b))
        assertTrue(use(first, second))
        assertFalse(use(second, second))
        assertFalse(use(first, first))
        assertFalse(use(first, second.copy(orphans = listOf(6790))))
        assertFalse(use(first, second.copy(rows = listOf(row, Row(FuelProduct.DIESEL_S10, 6230)))))
        assertFalse(use(first.copy(orphans = listOf(150)), second.copy(orphans = listOf(150))))
        assertFalse(FuelBoardDetail.retryCaptions(frame.copy(priceHeight = 96), listOf(first, second)))
        assertFalse(FuelBoardDetail.retryCaptions(frame, listOf(first, second, second)))
        assertFalse(FuelBoardDetail.retryCaptions(null, listOf(first, second)))
    }

    @Test fun lastContrastCropIsStableUnderTinyDifferencesInReportedTilt() {
        for (angle in listOf(-29.3, -7.1, 2.6, 13.4, 35.0)) {
            val frame = FuelBoardFraming.Frame(30, 42, 560, 2040, 64, angle, true)
            for (delta in listOf(-0.04, -0.000001, 0.0, 0.000001, 0.04)) {
                assertEquals(frame, FuelBoardDetail.contrastFrame(frame.copy(angleDegrees = angle + delta)))
            }
        }
    }

    @Test fun widerLetteringKeepsAllFourCornersWithinBounds() {
        for (width in listOf(64, 700, 2048)) for (height in listOf(105, 1024, 2048)) {
            val frame = FuelBoardFraming.Frame(0, 0, width, height, 28, 23.0, true)
            val scale = FuelBoardDetail.wideScale(frame)
            assertTrue(scale > 0)
            assertTrue(frame.uprightWidth * scale * FuelBoardDetail.LETTER_WIDTH <= 1821)
            assertTrue(frame.uprightHeight * scale <= 1821)
        }
    }
}
