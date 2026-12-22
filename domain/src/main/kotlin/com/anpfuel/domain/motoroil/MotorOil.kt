package com.anpfuel.domain.motoroil

import com.anpfuel.domain.rule.MunicipalitySearchTextNormalizer

data class MotorOilYear(val year: Int, val samples: Int, val nonconforming: Int)

data class MotorOilBrand(
    val brand: String,
    val holder: String?,
    val samples: Int,
    val nonconforming: Int,
    val lastYear: Int?,
)

/** One sample ANP found out of specification, as in its bulletin. */
data class NonconformingOil(
    val brand: String,
    val holder: String?,
    val grade: String?,
    val level: String?,
    val batch: String?,
    val bulletin: String?,
    val year: Int?,
    val summary: String?,
)

/** ANP's lubricant monitoring (PML): what was sampled, never what to buy. */
data class MotorOilReport(
    val years: List<MotorOilYear>,
    val brands: List<MotorOilBrand>,
    val recentNonconforming: List<NonconformingOil>,
) {
    val period: IntRange?
        get() = if (years.isEmpty()) null else years.minOf { it.year }..years.maxOf { it.year }
}

/** B-BR-ROAD-11: counts next to every rate, no rate below five samples and no ranking. */
object MotorOilRule {
    const val MIN_SAMPLES_FOR_RATE = 5

    /** Share of samples out of specification in tenths of a percent, or null when the sample is too small. */
    fun nonconformingTenths(samples: Int, nonconforming: Int): Int? =
        if (samples < MIN_SAMPLES_FOR_RATE) null else ((nonconforming * 1000L + samples / 2) / samples).toInt()

    /** Always alphabetical: the order says nothing about quality. */
    fun find(report: MotorOilReport, query: String): List<MotorOilBrand> {
        val typed = MunicipalitySearchTextNormalizer.normalize(query)
        return report.brands
            .map { MunicipalitySearchTextNormalizer.normalize(it.brand) to it }
            .filter { (name, _) -> typed.isEmpty() || typed in name }
            .sortedWith(compareBy({ it.first }, { it.second.holder.orEmpty() }))
            .map { it.second }
    }

    fun failuresOf(report: MotorOilReport, brand: MotorOilBrand): List<NonconformingOil> =
        report.recentNonconforming.filter { it.brand == brand.brand && (brand.holder == null || it.holder == null || it.holder == brand.holder) }
}
