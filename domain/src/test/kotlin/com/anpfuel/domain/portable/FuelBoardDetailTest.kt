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

    @Test fun repeatedMalformedDisplayRequestsPixelsOnlyInAnAgreedFuelColumn() {
        fun item(text: String, y: Int, left: Int = 160) = FuelBoardOcr.Token(text, left, y, left + 105, y + 48)
        val column = listOf(item("4,13", 5), item("562", 84), item("5 98", 250))
        val label = item("DIESEL", 164, 5)
        val seen = Result(listOf(Row(FuelProduct.ETHANOL, 4130), Row(FuelProduct.GASOLINE_REGULAR, 5620),
            Row(FuelProduct.GASOLINE_PREMIUM, 5980)), false, false)
        for (text in listOf("7162", "B,35")) {
            val stroke = item(text, 164)
            val frame = column + label + stroke
            fun retry(other: List<FuelBoardOcr.Token>, second: Result = seen) =
                FuelBoardDetail.retryUnclear(listOf(seen, second), listOf(frame, other))
            assertTrue(retry(frame.reversed()))
            assertTrue(FuelBoardOcr.associate(frame).rows.isEmpty())
            assertFalse(retry(frame.dropLast(1)))
            assertFalse(retry(column + stroke))
            assertFalse(retry(column + label + stroke.copy(text = "2019")))
            assertFalse(retry(column + label.copy(text = "TELEFONE") + stroke))
            assertFalse(retry(column + label + stroke.copy(left = 360, right = 480)))
            assertFalse(retry(column + label + stroke.copy(bottom = 177)))
            assertFalse(retry(frame, seen.copy(conditional = true)))
            assertFalse(retry(frame, seen.copy(rows = seen.rows.drop(1))))
            assertFalse(retry(frame, seen.copy(conflictingProducts = setOf(FuelProduct.DIESEL_S10))))
        }
    }

    @Test fun aSingleContestedDisplayGetsTwoDifferentChannelsWithoutSettlingTheVote() {
        val common = Row(FuelProduct.ETHANOL, 4370)
        val gas = Row(FuelProduct.GASOLINE_REGULAR, 6980)
        val first = Result(listOf(common, gas), false, false)
        val other = first.copy(rows = listOf(gas.copy(amountMilli = 6989), common))
        val views = listOf(first, other)
        val channels = listOf(FuelBoardDetail.Retry.BLUE, FuelBoardDetail.Retry.NEGATIVE_MIN)
        assertEquals(channels, FuelBoardDetail.channelRetries(views, emptyList()))
        assertEquals(channels, FuelBoardDetail.channelRetries(views.reversed(), emptyList()))
        val merged = first.copy(rows = listOf(common, gas.copy(amountMilli = 66980)))
        assertTrue(FuelBoardDetail.channelRetries(listOf(merged, first), emptyList()).isEmpty())
        assertEquals(channels, FuelBoardDetail.channelRetries(listOf(first, merged), emptyList()))
        val differentCents = first.copy(rows = listOf(common, gas.copy(amountMilli = 6680)))
        assertTrue(FuelBoardDetail.channelRetries(listOf(first, differentCents), emptyList()).isEmpty())
        val differentThousandth = first.copy(rows = listOf(common, gas.copy(amountMilli = 6987)))
        assertTrue(FuelBoardDetail.channelRetries(listOf(other, differentThousandth), emptyList()).isEmpty())
        assertEquals(listOf(common), FuelBoardOcr.reconcile(views + views).rows)
        for (pair in listOf(views.take(1), views + first, listOf(first, first),
            listOf(first, other.copy(conditional = true)),
            listOf(first, other.copy(conflictingProducts = setOf(FuelProduct.DIESEL_S10))),
            listOf(first, other.copy(rows = other.rows.take(1))),
            listOf(first, other.copy(rows = other.rows.take(1) + common.copy(amountMilli = 4790))))) {
            assertTrue(FuelBoardDetail.channelRetries(pair, emptyList()).isEmpty())
        }
    }

    @Test fun aDetachedIconCanOnlyRequestContrastWhenTheReadingsAlsoDisagree() {
        val common = Row(FuelProduct.DIESEL_S10, 6810)
        val first = Result(listOf(common, Row(FuelProduct.GASOLINE_REGULAR, 6270)), false, false)
        val other = Result(listOf(common, Row(FuelProduct.DIESEL_S500, 6490)), false, true, listOf(4720))
        val icon = FuelBoardOcr.Token("E -472", 10, 12, 180, 80)
        fun retry(text: String, second: Result = other) =
            FuelBoardDetail.channelRetries(listOf(first, second), listOf(listOf(icon.copy(text = text)), emptyList()))
        assertEquals(listOf(FuelBoardDetail.Retry.LUMA, FuelBoardDetail.Retry.NEGATIVE_MIN), retry(icon.text))
        assertTrue(FuelBoardOcr.associate(listOf(icon)).rows.isEmpty())
        assertTrue(retry(icon.text, first).isEmpty())
        assertTrue(retry(icon.text, other.copy(orphans = emptyList())).isEmpty())
        for (word in listOf("E", "-472", "E -4721", "TEL -472", "E -17")) assertTrue(retry(word).isEmpty())
    }

    @Test fun channelsPreserveDimensionsAndClampToOpaqueGray() {
        val pixels = intArrayOf(0x2030d0, 0xf04080, 0x303030, 0xc0c0c0)
        val expected = listOf(
            FuelBoardDetail.Retry.RED to listOf(32, 240, 48, 192),
            FuelBoardDetail.Retry.BLUE to listOf(208, 128, 48, 192),
            FuelBoardDetail.Retry.LUMA to listOf(0, 126, 0, 255),
            FuelBoardDetail.Retry.NEGATIVE_MIN to listOf(223, 191, 207, 63),
        )
        for ((mode, gray) in expected) {
            val row = pixels.copyOf()
            FuelBoardDetail.channel(row, mode)
            assertEquals(gray.map { -0x1000000 or (it * 0x10101) }, row.toList())
        }
    }

    @Test fun aLetterInTheUnitsColumnCanTriggerChannelsWithoutClearingWarnings() {
        val rows = listOf(Row(FuelProduct.GASOLINE_REGULAR, 6850), Row(FuelProduct.DIESEL_S10, 7260),
            Row(FuelProduct.GASOLINE_PREMIUM, 6990))
        val read = Result(rows, false, false)
        val views = listOf(read.copy(conditional = true), read)
        val names = listOf(FuelBoardOcr.Token("ETANOL", 10, 20, 110, 55))
        val column = listOf("B,84", "6,85", "7,26", "6,99").mapIndexed { index, text ->
            FuelBoardOcr.Token(text, 160, index * 80 + 10, 260, index * 80 + 60)
        }
        val words = names + column
        assertEquals(2, FuelBoardDetail.channelRetries(views, listOf(words, words.reversed())).size)
        assertTrue(FuelBoardDetail.channelRetries(views, listOf(words, words.drop(1))).isEmpty())
        assertTrue(FuelBoardOcr.reconcile(views + read).conditional)
    }

    @Test fun emptyOverviewRequiresRepeatedBrokenDisplayAndMultipleCaptions() {
        val empty = Result(emptyList(), false, true)
        val words = listOf("GASOLINA", "DIESEL", "ETANOL").mapIndexed { index, text ->
            FuelBoardOcr.Token(text, 10, index * 90 + 10, 100, index * 90 + 50)
        } + FuelBoardOcr.Token("4l29", 160, 182, 285, 242)
        fun retry(second: List<FuelBoardOcr.Token>, last: Result = empty) =
            FuelBoardDetail.retryOverview(listOf(empty, last), listOf(words, second))
        assertTrue(retry(words.reversed()))
        assertFalse(retry(words.drop(1)))
        assertFalse(retry(words.dropLast(1)))
        assertFalse(retry(words, empty.copy(orphans = listOf(4290))))
        assertFalse(retry(words, empty.copy(rows = listOf(Row(FuelProduct.ETHANOL, 4290)))))
    }
}
