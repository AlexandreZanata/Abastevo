package com.anpfuel.data.mapper

import com.anpfuel.domain.valueobject.Cnpj
import java.math.BigDecimal

/**
 * Normalizes ANP CNPJ cell values: numeric Excel cells, zeros lost at the start, and letters, which stay.
 */
object AnpCnpjMapper {

    fun parse(raw: String): Cnpj = Cnpj.parse(normalizeDigits(raw))

    fun normalizeDigits(raw: String): String = plain(raw).padStart(CNPJ_LENGTH, '0').takeLast(CNPJ_LENGTH)

    /** The CNPJ of a cell when its check digits prove it, also after giving back the lost zeros. */
    fun provenOrNull(raw: String): String? = plain(raw).padStart(CNPJ_LENGTH, '0')
        .takeIf { padded -> padded.any { it != '0' } && BackendCnpjMapper.parse(padded).isSuccess }

    private fun plain(raw: String): String {
        val trimmed = raw.trim().uppercase()
        val number = if (SCIENTIFIC.matches(trimmed)) BigDecimal(trimmed).toPlainString() else trimmed
        return number.filter { it in '0'..'9' || it in 'A'..'Z' }
    }

    private const val CNPJ_LENGTH = 14

    /** A number with its power of ten, such as 4.218406000104E12. A CNPJ with an E has neither point nor sign. */
    private val SCIENTIFIC = Regex("""\d\.\d+E\+?\d{1,2}""")
}
