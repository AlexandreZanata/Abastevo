package com.anpfuel.domain.energy

import com.anpfuel.domain.exception.DomainException
import java.math.BigDecimal
import java.math.RoundingMode
import java.time.LocalDate
import java.time.YearMonth

/**
 * ANEEL residential tariff of one distributor before taxes. [kwhE4] is TUSD
 * plus TE in ten-thousandths of a real per kWh; dates are ISO days.
 */
data class EnergyDistributor(
    val id: String,
    val name: String,
    val cnpj: String?,
    val kwhE4: Int,
    val validFrom: String?,
    val validTo: String?,
    val act: String?,
)

/** Tariff flag of [month] (`YYYY-MM`) and what it adds per kWh, in ten-thousandths of a real. */
data class EnergyFlag(val name: String, val month: String, val surchargeE4: Int)

data class HomeEnergyReference(val flag: EnergyFlag, val distributors: List<EnergyDistributor>)

/** What the person picked or typed on this device. */
data class HomeEnergyChoice(val distributorId: String?, val billE4: Int?)

interface HomeEnergyChoiceStore {
    fun load(): HomeEnergyChoice
    fun save(choice: HomeEnergyChoice)
}

/** A price per kWh and where it came from. */
sealed interface HomeEnergyPrice {
    val e4: Int

    /** Typed from the electricity bill, taxes included. */
    data class Bill(override val e4: Int) : HomeEnergyPrice

    /** ANEEL tariff plus flag, before taxes. */
    data class Reference(override val e4: Int, val distributor: EnergyDistributor, val flag: EnergyFlag) : HomeEnergyPrice
}

/** B-BR-ROAD-10: the cost of charging at home, from the bill or from the distributor the person picked. */
object HomeChargingRule {
    private const val MAX_BILL_E4 = 100_000
    private const val FLAG_GRACE_DAYS = 4L
    private val BILL = Regex("[0-9]{1,2}(?:[.,][0-9]{1,4})?")

    /** The typed value wins. Null when the person chose nothing or the distributor is not in the table. */
    fun price(choice: HomeEnergyChoice, reference: HomeEnergyReference?): HomeEnergyPrice? {
        choice.billE4?.let { return HomeEnergyPrice.Bill(it) }
        val distributor = reference?.distributors?.firstOrNull { it.id == choice.distributorId } ?: return null
        return HomeEnergyPrice.Reference(distributor.kwhE4 + reference.flag.surchargeE4, distributor, reference.flag)
    }

    /** ANEEL names the flag of a month before it starts; from the fifth day on, the one of an earlier month is late. */
    fun isLate(flag: EnergyFlag, today: LocalDate): Boolean =
        YearMonth.parse(flag.month).isBefore(YearMonth.from(today.minusDays(FLAG_GRACE_DAYS)))

    fun costCentavos(energyWh: Long, priceE4: Int): Long {
        if (energyWh < 0 || priceE4 <= 0) throw DomainException("Charging cost needs an energy and a price")
        // Wh x e4 / 1,000 (kWh) / 100 (centavos).
        return BigDecimal(energyWh).multiply(BigDecimal(priceE4)).movePointLeft(5).setScale(0, RoundingMode.HALF_UP).toLong()
    }

    fun costPer100KmCentavos(kwhPer100KmTenths: Int, priceE4: Int): Long = costCentavos(kwhPer100KmTenths * 100L, priceE4)

    /** R$ per kWh as printed on the bill, up to R$ 10; null when it cannot be read exactly. */
    fun parseBill(input: String): Int? = input.trim().takeIf(BILL::matches)
        ?.replace(',', '.')?.toBigDecimal()?.movePointRight(4)?.intValueExact()
        ?.takeIf { it in 1..MAX_BILL_E4 }
}
