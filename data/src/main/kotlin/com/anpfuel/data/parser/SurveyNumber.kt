package com.anpfuel.data.parser

import java.math.BigDecimal

/** Reads a number of a survey file, also one written as text, such as "R$ 1.234,56". */
internal object SurveyNumber {

    /** The dots are certainly between thousands only when there is a comma too; 1.234 stays a decimal. */
    private val THOUSANDS = Regex("""[0-9]{1,3}(?:\.[0-9]{3})+,[0-9]+""")
    private val NUMBER = Regex("""[0-9]+(?:\.[0-9]+)?(?:[eE][+-]?[0-9]{1,2})?""")

    fun parse(text: String?): BigDecimal? {
        var plain = text?.trim().orEmpty().removePrefix("R$").trim()
        if (THOUSANDS.matches(plain)) plain = plain.replace(".", "")
        plain = plain.replace(',', '.')
        return if (NUMBER.matches(plain)) BigDecimal(plain) else null
    }
}
