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
        FuelBoardDetail.stretch(row, invert = true)
        assertArrayEquals(intArrayOf(-1, 0xff7f7f7f.toInt(), -0x1000000, -1), row)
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

    @Test fun clarifyOnlyPersistentSeparatorNoiseOrPartiallyRecoveredLabels() {
        val rows = listOf(Row(FuelProduct.ETHANOL, 4230), Row(FuelProduct.DIESEL_S10, 6250))
        val recovered = Row(FuelProduct.GASOLINE_REGULAR, 5920)
        val full = Result(rows, false, false)
        val first = full.copy(orphans = listOf(5920, 6310), unresolved = true)
        val second = full.copy(rows = rows + recovered)
        fun use(a: Result, b: Result, x: String = "", y: String = "") =
            FuelBoardDetail.retryUnclear(listOf(a, b), listOf(x, y).map { listOf(FuelBoardOcr.Token(it, 0, 0, 42, 18)) })
        assertTrue(use(first, second))
        assertFalse(use(first, full))
        assertFalse(use(first.copy(orphans = listOf(5920)), second))
        assertFalse(use(first.copy(orphans = listOf(5920, 310)), second))
        assertFalse(use(first.copy(conflictingProducts = setOf(recovered.product)), second))
        assertFalse(use(first, second.copy(rows = listOf(recovered))))
        assertTrue(use(full, full, "5l92", "5|92"))
        for (other in listOf("5|29", "5|922", "5,92", "5l9", "5|92%")) {
            assertFalse(use(full, full, "5l92", other))
        }
        assertFalse(use(full, full.copy(rows = rows.take(1)), "5l92", "5|92"))
        assertFalse(FuelBoardDetail.retryUnclear(listOf(full), emptyList()))
        assertFalse(FuelBoardDetail.retryUnclear(listOf(full, full, full), emptyList()))
        assertTrue(FuelBoardOcr.associate(listOf(FuelBoardOcr.Token("5l92", 0, 0, 42, 18))).orphans.isEmpty())
    }

    @Test fun extraDetailFitsTheSamePixelBudget() {
        for (width in listOf(110, 2048)) for (height in listOf(250, 2048)) {
            val frame = FuelBoardFraming.Frame(0, 0, width, height, 25, -21.0, true)
            for (mode in FuelBoardDetail.Retry.entries) {
                val scale = mode.scale(frame, 2048)
                assertTrue(scale > 0)
                assertTrue(frame.uprightWidth * scale * mode.stretchX < 2049)
                assertTrue(frame.uprightHeight * scale < 2049)
            }
        }
    }

    @Test fun agreementCannotHideASecondExplicitDieselHeading() {
        val low = Result(listOf(Row(FuelProduct.DIESEL_S10, 6520)), false, false)
        val paired = low.copy(rows = low.rows + Row(FuelProduct.DIESEL_S500, 6410))
        fun words(text: String) = listOf(FuelBoardOcr.Token(text, 0, 0, 150, 36))
        val repeat = listOf(words("Diesel comum"), words("DIESEL S500"))
        assertTrue(FuelBoardDetail.missingCommon(listOf(low, low), repeat))
        assertFalse(FuelBoardDetail.missingCommon(listOf(paired, paired), repeat))
        assertFalse(FuelBoardDetail.missingCommon(listOf(low, low), listOf(words("DIESEL"), repeat[0])))
        assertFalse(FuelBoardDetail.missingCommon(listOf(low, low, low), repeat + listOf(repeat[0])))
        assertFalse(FuelBoardDetail.missingCommon(listOf(low, low), emptyList()))
    }

    @Test fun minimumChannelSeparatesWhiteAndBrightSaturatedInk() {
        val row = intArrayOf(0xffffff, 0xffff00, 0x01ffcd, 0xc0c0c0, 0x123021)
        FuelBoardDetail.minimumChannel(row)
        assertArrayEquals(intArrayOf(-1, -0x1000000, 0xff010101.toInt(), 0xffc0c0c0.toInt(),
            0xff121212.toInt()), row)
    }
}
