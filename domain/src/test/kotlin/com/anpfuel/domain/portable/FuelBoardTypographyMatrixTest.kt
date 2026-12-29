package com.anpfuel.domain.portable

import com.anpfuel.domain.portable.FuelBoardOcr.Row
import com.anpfuel.domain.portable.FuelBoardOcr.Token
import com.anpfuel.domain.valueobject.FuelProduct
import kotlin.math.roundToInt
import kotlin.math.tan
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/** Vary one physical row without tying the expected fuel to position, scale, price or row order. */
class FuelBoardTypographyMatrixTest {
    private val names = mapOf(
        "ETANOL" to FuelProduct.ETHANOL,
        "GASOLINA" to FuelProduct.GASOLINE_REGULAR,
        "GASOLINA ADITIVADA" to FuelProduct.GASOLINE_PREMIUM,
        "GASOLINA PREMIUM" to FuelProduct.GASOLINE_PREMIUM_GRADE,
        "DIESEL S10" to FuelProduct.DIESEL_S10,
        "DIESEL S500" to FuelProduct.DIESEL_S500,
        "GNV" to FuelProduct.CNG,
    )
    private val amounts = mapOf("4,09" to 4090L, "5.99" to 5990L, "6,019" to 6019L, "7.985" to 7985L)

    private fun simulate(label: String, verify: (FuelBoardOcr.Result, Long, String) -> Unit) {
        for (degrees in listOf(-22, -8, 0, 8, 22)) {
            val slope = tan(Math.toRadians(degrees.toDouble()))
            for (height in listOf(12, 32, 96)) {
                fun token(text: String, start: Int, length: Int): Token {
                    val y = (height * (10 + slope * (start + length / 2.0))).roundToInt()
                    return Token(text, start * height, y, (start + length) * height, y + height, degrees.toFloat())
                }
                for ((price, amount) in amounts) {
                    val row = listOf(token(price, 12, 4), token(label, 1, 10))
                    val result = FuelBoardOcr.associate(row)
                    verify(result, amount, "$label / $price / ${height}px / ${degrees}deg")
                }
            }
        }
    }

    @Test fun exactNamesAndPricesAcrossScaleSpacingAndTilt() {
        for ((name, fuel) in names) {
            for (gap in listOf("", " ", "\u2009", "\u00a0", "\u200b")) {
                val label = name.split(' ').joinToString(" ") { it.toList().joinToString(gap) }
                simulate(label) { result, amount, scene ->
                    assertEquals(listOf(Row(fuel, amount)), result.rows, scene)
                    assertTrue(result.orphans.isEmpty(), scene)
                }
            }
        }
    }

    @Test fun unsupportedAndConflictingNamesNeverSupplyAProduct() {
        for (name in listOf("D I E S E L S 5 0", "DIE SEL S100", "E T A N O L GASOLINA",
            "A D I T I V A D O", "G", "C L U B E", "DIESEL S\u20095\u20090", "DIESEL S\u200b1\u200b0\u200b0")) {
            simulate(name) { result, _, scene -> assertTrue(result.rows.isEmpty(), scene) }
        }
    }
}
