package com.anpfuel.data.local.importing

import com.anpfuel.data.local.entity.AveragePriceEntity
import com.anpfuel.data.local.entity.StationPriceEntity
import com.anpfuel.data.mapper.AnpCnpjMapper
import com.anpfuel.data.mapper.AnpStateMapper
import com.anpfuel.data.mapper.EntityDomainMapper
import com.anpfuel.data.parser.FuelLabel
import com.anpfuel.data.parser.StationDetailSheetParser
import com.anpfuel.data.parser.SurveyFileKind
import com.anpfuel.data.parser.SurveyFileRefusedException
import com.anpfuel.data.parser.SurveyNames
import com.anpfuel.data.parser.WeeklySummarySheetParser
import com.anpfuel.data.parser.dto.AveragePriceRow
import com.anpfuel.data.parser.dto.StationPriceRow
import com.anpfuel.domain.rule.SurveyFileReviewRule
import com.anpfuel.domain.valueobject.DomainId
import com.anpfuel.domain.valueobject.FuelProduct
import com.anpfuel.domain.valueobject.SurveyWeek
import java.io.File
import java.math.BigDecimal
import java.time.LocalDate

/**
 * Reads a whole survey file for one week, and gives its rows only when the file can be trusted (B-BR-APP-SURVEY-02 and
 * 03). Otherwise it throws [SurveyFileRefusedException] and nothing of the file is used. The [SurveyFileReviewRule]
 * needs the rows by fuel of the last stored week. `onRow` runs before every row, so that a caller can stop a long file.
 */
class SurveyFileReader(
    private val summaryParser: WeeklySummarySheetParser = WeeklySummarySheetParser(),
    private val stationParser: StationDetailSheetParser = StationDetailSheetParser(),
) {

    fun averages(
        file: File,
        week: SurveyWeek,
        stored: Map<FuelProduct, Int>,
        onRow: () -> Unit = {},
    ): List<AveragePriceEntity> {
        val weekId = DomainId.forSurveyWeek(week).value
        val rows = JudgedRows<AveragePriceEntity>()
        summaryParser.parse(file) { row ->
            onRow()
            val label = SurveyNames.fuelOf(SurveyFileKind.SUMMARY, row.productLabel)
            rows.add(label, doubt(row, label, week)) { EntityDomainMapper.toAveragePriceEntity(row, weekId, it) }
        }
        return rows.trusted(stored)
    }

    fun stations(
        file: File,
        week: SurveyWeek,
        stored: Map<FuelProduct, Int>,
        onRow: () -> Unit = {},
    ): List<StationPriceEntity> {
        val weekId = DomainId.forSurveyWeek(week).value
        val rows = JudgedRows<StationPriceEntity>()
        stationParser.parse(file) { row ->
            onRow()
            val label = SurveyNames.fuelOf(SurveyFileKind.STATION, row.productLabel)
            rows.add(label, doubt(row, label, week)) { EntityDomainMapper.toStationPriceEntity(row, weekId, it) }
        }
        return rows.trusted(stored)
    }

    /** Why a row of the summary cannot be used, or null when it can. */
    private fun doubt(row: AveragePriceRow, label: FuelLabel, week: SurveyWeek): String? {
        priceDoubt(label, row.productLabel, row.unit, listOf(row.averagePrice), listOf(row.minimumPrice, row.maximumPrice))
            ?.let { return it }
        val average = checkNotNull(row.averagePrice)
        return when {
            row.minimumPrice?.let { it > average } == true || row.maximumPrice?.let { it < average } == true ->
                SurveyFileReviewRule.PRICE_ORDER
            row.startDate == null || row.endDate == null -> MISSING_DATE
            row.startDate != week.startDate || row.endDate != week.endDate -> SurveyFileReviewRule.OUTSIDE_WEEK
            else -> placeDoubt(row.state, row.municipality)
        }
    }

    /** Why a row of a station cannot be used, or null when it can. */
    private fun doubt(row: StationPriceRow, label: FuelLabel, week: SurveyWeek): String? =
        priceDoubt(label, row.productLabel, row.unit, listOf(row.price), emptyList()) ?: when {
            AnpCnpjMapper.provenOrNull(row.cnpj) == null -> UNPROVEN_CNPJ
            row.collectedAt in week -> placeDoubt(row.stateName, row.municipality)
            row.collectedMonthFirst in week -> SurveyFileReviewRule.DATE_ORDER
            row.collectedAt == null -> MISSING_DATE
            else -> SurveyFileReviewRule.OUTSIDE_WEEK
        }

    private fun priceDoubt(
        label: FuelLabel,
        written: String,
        unit: String?,
        needed: List<BigDecimal?>,
        others: List<BigDecimal?>,
    ): String? {
        val fuel = when (label) {
            FuelLabel.Ambiguous -> return SurveyFileReviewRule.AMBIGUOUS_FUEL
            FuelLabel.New -> return if (written.isBlank()) MISSING_FUEL else SurveyFileReviewRule.NEW_FUEL
            is FuelLabel.Known -> label.fuel
        }
        val limits = SurveyNames.priceLimits(fuel)
        return when {
            SurveyNames.unitOf(unit.orEmpty()) != limits.unit -> SurveyFileReviewRule.UNIT_MISMATCH
            needed.any { it == null } -> MISSING_PRICE
            (needed + others).any { it != null && it !in limits.lowest..limits.highest } -> SurveyFileReviewRule.IMPLAUSIBLE_PRICE
            else -> null
        }
    }

    private fun placeDoubt(state: String, city: String): String? = when {
        AnpStateMapper.toBrazilianState(state) == null -> UNKNOWN_STATE
        city.isBlank() -> MISSING_CITY
        else -> null
    }

    private operator fun SurveyWeek.contains(day: LocalDate?): Boolean = day != null && day in startDate..endDate

    private class JudgedRows<T> {
        private val rows = mutableListOf<T>()
        private val byFuel = mutableMapOf<FuelProduct, Int>()
        private val leftOut = mutableMapOf<String, Int>()

        fun add(label: FuelLabel, doubt: String?, row: (FuelProduct) -> T) {
            if (doubt == null && label is FuelLabel.Known) {
                rows += row(label.fuel)
                byFuel.merge(label.fuel, 1, Int::plus)
            } else {
                leftOut.merge(doubt ?: MISSING_FUEL, 1, Int::plus)
            }
        }

        fun trusted(stored: Map<FuelProduct, Int>): List<T> {
            val fuelsKeepTheirSize = SurveyFileReviewRule.fuelsKeepTheirSize(SurveyNames.fuels, stored, byFuel)
            SurveyFileReviewRule.refusal(rows.size, leftOut, fuelsKeepTheirSize)?.let {
                throw SurveyFileRefusedException(it, "${rows.size} rows could be used, left out $leftOut")
            }
            return rows
        }
    }

    private companion object {
        const val MISSING_FUEL = "unknown-fuel-label"
        const val MISSING_PRICE = "missing-price"
        const val MISSING_DATE = "missing-date"
        const val MISSING_CITY = "unknown-city"
        const val UNKNOWN_STATE = "unknown-state"
        const val UNPROVEN_CNPJ = "cnpj-checksum-invalid"
    }
}
