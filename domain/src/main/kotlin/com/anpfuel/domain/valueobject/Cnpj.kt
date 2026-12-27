package com.anpfuel.domain.valueobject

import com.anpfuel.domain.exception.DomainException

/**
 * Brazilian company tax identifier (CNPJ): 14 characters after normalization. The last two are digits; a company
 * registered since July 2026 may have letters among the first twelve, and they are never turned into digits.
 */
class Cnpj private constructor(
    val digits: String,
) {
    init {
        if (!SHAPE.matches(digits)) {
            throw DomainException("CNPJ must have twelve digits or letters and two digits")
        }
    }

    fun formatted(): String =
        "${digits.substring(0, 2)}.${digits.substring(2, 5)}.${digits.substring(5, 8)}/" +
            "${digits.substring(8, 12)}-${digits.substring(12, 14)}"

    override fun equals(other: Any?): Boolean =
        other is Cnpj && digits == other.digits

    override fun hashCode(): Int = digits.hashCode()

    override fun toString(): String = "Cnpj(digits=$digits)"

    companion object {
        private val SHAPE = Regex("[A-Z0-9]{12}[0-9]{2}")

        fun parse(raw: String): Cnpj = Cnpj(raw.uppercase().filter { it in '0'..'9' || it in 'A'..'Z' })
    }
}
