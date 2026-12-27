package com.anpfuel.domain.rule

import com.anpfuel.domain.valueobject.FuelProduct
import java.time.LocalDate

enum class DiscountPayment { CASH, PIX, CREDIT, DEBIT, APP, FUEL_CARD, AGREEMENT }

data class PumpPrice(val id: String, val brand: String?, val cents: Long, val date: LocalDate?) {
    /** These ANP categories cover unrelated independent sellers. */
    val discountBrand = brand?.trim()?.takeUnless { it.isEmpty() || independent.matches(it) }

    private companion object {
        val independent = Regex("""(?:BANDEIRA[\s\p{Zs}]+)?BRANCA""", RegexOption.IGNORE_CASE)
    }
}

data class PersonalDiscount(
    val target: String,
    val byBrand: Boolean,
    val fuel: FuelProduct,
    val payment: DiscountPayment,
    val expiry: LocalDate,
    /** Centavos per litre for fixed amounts, basis points for percentages. */
    val amount: Long,
    val percent: Boolean,
) {
    fun matches(quote: PumpPrice): Boolean = target.isNotBlank() && if (byBrand) {
        target.trim().equals(quote.discountBrand, ignoreCase = true)
    } else {
        target == quote.id
    }

    fun applyTo(quote: PumpPrice): Long? {
        if (!matches(quote) || amount <= 0 || quote.cents !in 1..99_999_999L) return null
        val final = when {
            !percent -> quote.cents - amount
            amount >= 10_000 -> return null
            else -> (quote.cents * (10_000 - amount) + 5_000) / 10_000
        }
        return final.takeIf { it in 1 until quote.cents }
    }

    companion object {
        private val cents = Regex("[0-9]{1,8}")
        private val percentage = Regex("[0-9]{1,2}([.,][0-9]{1,2})?")

        fun parseAmount(text: String, percent: Boolean): Long? {
            val value = when {
                percent && percentage.matches(text) -> text.replace(',', '.').toBigDecimal().movePointRight(2).longValueExact()
                !percent && cents.matches(text) -> text.toLong()
                else -> return null
            }
            return value.takeIf { it > 0 }
        }
    }
}

data class PersonalQuote(val quote: PumpPrice, val personal: Long?, val net: Long?)

object DiscountComparison {
    fun eligible(fuel: FuelProduct) = fuel != FuelProduct.CNG && fuel != FuelProduct.LPG_P13

    fun rank(
        rows: List<PumpPrice>,
        offers: Collection<PersonalDiscount>,
        fuel: FuelProduct,
        payment: DiscountPayment,
        today: LocalDate,
        near: String,
        litres: String,
        kmPerLitre: String,
        extraKm: Map<String, String>,
    ): List<PersonalQuote> {
        if (!eligible(fuel)) return emptyList()
        val valid = offers.filter { it.fuel == fuel && it.payment == payment && it.expiry >= today }
        return rows.map { row ->
            val personal = valid.mapNotNull { it.applyTo(row) }.minOrNull()
            val extra = extraKm[row.id]
            val net = if (extra != null && row.date != null && row.date <= today) {
                val price = (personal ?: row.cents).toBigDecimal().movePointLeft(2).toPlainString()
                DetourSavings.compare(near, price, litres, kmPerLitre, extra)?.net
            } else null
            PersonalQuote(row, personal, net)
        }.sortedWith(
            compareByDescending<PersonalQuote> { it.net }
                .thenBy { it.net == null && (it.quote.date == null || it.quote.date > today) }
                .thenBy { if (it.net == null) it.personal ?: it.quote.cents else 0 }
                .thenByDescending { it.quote.date }
                .thenBy { it.quote.id },
        )
    }
}
