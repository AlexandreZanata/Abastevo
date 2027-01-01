package com.anpfuel.domain.portable

import com.anpfuel.domain.portable.FuelBoardOcr.Token
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class FuelBoardSegmentsTest {
    private val names = listOf("DIESEL", "GASOLINA", "ETANOL", "DIESEL").mapIndexed { i, name ->
        Token(name, 130, 74 + 120 * i, 220, 94 + 120 * i)
    }
    private val values = listOf("6,42", "5,70", "4,93", "8,16")
    private val glyphs = listOf("abcdef", "bc", "abged", "abgcd", "fgbc", "afgcd", "afgecd", "abc", "abcdefg", "abcfg")

    private enum class Scene { NORMAL, NO_DOT, COLON, LEADING_ONE, THIRD_DECIMAL, NOISE, PARTIAL, DARK_ROW, STRAY, VERTICAL_PAIR, TWO_STRAYS }

    /** Draw individual horizontal and vertical lamps, independent of the decoder's fitting grid. */
    private fun read(scene: Scene): FuelBoardSegments.Detection {
        val width = 600
        val height = 590
        val pixels = IntArray(width * height) { 0xff360b22.toInt() }
        fun bar(x: Int, y: Int, w: Int, h: Int) {
            for (row in y - h / 2 until y - h / 2 + h) {
                pixels.fill(0xffd2d7dd.toInt(), row * width + x - w / 2, row * width + x - w / 2 + w)
            }
        }
        fun digit(x: Int, y: Int, d: Char) {
            for (segment in glyphs[d.digitToInt()]) {
                when (segment) {
                    'a' -> bar(x, y - 60, 24, 6)
                    'b' -> bar(x + 15, y - 45, 6, 24)
                    'c' -> bar(x + 15, y - 15, 6, 24)
                    'd' -> bar(x, y, 24, 6)
                    'e' -> bar(x - 15, y - 15, 6, 24)
                    'f' -> bar(x - 15, y - 45, 6, 24)
                    'g' -> bar(x, y - 30, 24, 6)
                }
            }
        }
        for ((i, price) in values.withIndex()) {
            if (scene == Scene.DARK_ROW && i == 1) continue
            val base = 162 + i * 120
            bar(220, base - 78, 230, 4)
            digit(185, base, price[0])
            digit(255, base, price[2])
            if (scene != Scene.PARTIAL || i != values.lastIndex) digit(301, base, price[3])
            if (scene != Scene.NO_DOT) bar(220, base - 3, 10, 10)
            when (scene) {
                Scene.STRAY -> if (i == values.lastIndex) bar(235, base - 17, 10, 10)
                Scene.TWO_STRAYS -> if (i >= 2) bar(235, base - 17, 10, 10)
                Scene.VERTICAL_PAIR -> if (i == values.lastIndex) bar(220, base - 19, 10, 10)
                Scene.LEADING_ONE -> digit(139, base, '1')
                Scene.THIRD_DECIMAL -> digit(347, base, '7')
                Scene.COLON -> bar(220, base - 40, 10, 10)
                else -> Unit
            }
        }
        if (scene == Scene.NOISE) {
            val random = kotlin.random.Random(42)
            for (i in pixels.indices) pixels[i] = random.nextInt()
        }
        var reads = 0
        return FuelBoardSegments.analyze(width, height, names.reversed()) { x, y, w, h ->
            assertTrue(++reads <= 2 * names.size)
            assertTrue(x >= 0 && y >= 0 && w > 0 && h > 0 && x + w <= width && y + h <= height)
            assertTrue(w * h < width * height)
            IntArray(w * h) { pixels[(y + it / w) * width + x + it % w] }
        }
    }

    @Test fun allTenDigitsReadBackFromPixelsWithoutNumericOcr() {
        val result = read(Scene.NORMAL)
        assertEquals(values, result.prices.map { it.text })
        assertTrue(result.uncertain.isEmpty())
        result.prices.forEachIndexed { i, box ->
            assertTrue(box.left < 185 && box.right > 301 && box.top >= names[i].bottom && box.bottom > box.top)
        }
    }

    @Test fun threeCompleteDisplaysCanLocateTheDecimalBesideAStrayReflection() {
        assertEquals(values, read(Scene.STRAY).prices.map { it.text })
        assertEquals(values.dropLast(1), read(Scene.VERTICAL_PAIR).prices.map { it.text })
        assertEquals(values.take(2), read(Scene.TWO_STRAYS).prices.map { it.text })
    }

    @Test fun checkingDarkSegmentsRequiresIndependentSupportAndTheSameWinner() {
        fun supports(otherPrices: Int = 3, lit: Double = 62.0, complete: Double = 78.0, exact: Boolean = true) =
            FuelBoardSegments.Pattern(exact, lit, 100.0, complete, 100.0).accepts(otherPrices)
        assertTrue(supports())
        assertTrue(!supports(otherPrices = 2))
        assertTrue(!supports(exact = false))
        assertTrue(!supports(lit = 50.0))
        assertTrue(!supports(complete = 73.9))
        assertTrue(!supports(lit = 31.0, complete = 99.0))
        assertTrue(!supports(complete = 22.0))
        assertTrue(!FuelBoardSegments.Pattern(true, 0.0, 0.0, 0.0, 0.0).accepts(3))
    }

    @Test fun aCompletelyUnlitRowPreventsEarlyCompletion() {
        assertTrue(read(Scene.DARK_ROW).prices.isEmpty())
    }

    @Test fun refuseClocksMissingSeparatorsAdditionalDigitsAndNoise() {
        for (scene in listOf(Scene.NO_DOT, Scene.COLON, Scene.LEADING_ONE, Scene.THIRD_DECIMAL, Scene.NOISE)) {
            assertTrue(read(scene).prices.isEmpty(), scene.name)
        }
    }

    @Test fun missingFinalDigitWithholdsThatRowWithoutDiscardingCompleteRows() {
        val result = read(Scene.PARTIAL)
        assertEquals(values.dropLast(1), result.prices.map { it.text })
        val blocked = result.uncertain.single()
        assertTrue(blocked.text.isEmpty() && blocked.top >= names.last().bottom)
    }

    @Test fun invalidInputsAndUnalignedOrMissingLabelsNeverReadPixels() {
        fun reject(width: Int, height: Int, tokens: List<Token>) {
            val result = FuelBoardSegments.analyze(width, height, tokens) { _, _, _, _ -> error("unexpected read") }
            assertTrue(result.prices.isEmpty() && result.uncertain.isEmpty())
        }
        reject(0, 590, names)
        reject(600, -1, names)
        reject(Int.MAX_VALUE, Int.MAX_VALUE, names)
        reject(600, 2049, names)
        reject(600, 590, names.take(2))
        reject(600, 590, names.map { it.copy(text = "TOTAL") })
        reject(600, 590, names.map { it.copy(top = Int.MAX_VALUE, bottom = Int.MIN_VALUE) })
        reject(600, 590, names.mapIndexed { i, label -> if (i == 2) label.copy(left = 380, right = 480) else label })
        assertTrue(FuelBoardSegments.analyze(600, 590, names) { _, _, _, _ -> IntArray(0) }.prices.isEmpty())
    }
}
