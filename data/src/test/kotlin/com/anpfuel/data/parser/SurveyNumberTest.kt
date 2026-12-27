package com.anpfuel.data.parser

import java.math.BigDecimal
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

class SurveyNumberTest {

    @Test
    fun `a number is read in every form that a workbook gives it`() {
        val forms = mapOf(
            "6.19" to "6.19",
            " 6,19 " to "6.19",
            "R$ 6,19" to "6.19",
            "R$ 1.234,56" to "1234.56",
            "8.9999999999999993E-2" to "0.089999999999999993",
            "12" to "12",
            // Only a comma proves that a dot is between thousands.
            "1.234" to "1.234",
        )
        for ((text, value) in forms) assertEquals(0, BigDecimal(value).compareTo(SurveyNumber.parse(text)), text)
    }

    @Test
    fun `anything else is no number`() {
        for (text in listOf(null, "", "-", "#N/A", "6,19 a 6,29", "1.234.567", "-6.19", "NaN", "1E999")) {
            assertNull(SurveyNumber.parse(text), text)
        }
    }
}
