package com.anpfuel.app.ui.monthly

import androidx.annotation.StringRes
import com.anpfuel.app.R
import com.anpfuel.app.mapper.LedgerValueFormatter
import com.anpfuel.app.mapper.PriceFormatter
import com.anpfuel.application.usecase.ledger.MonthlyVehicleIndicators
import com.anpfuel.domain.premium.ExpenseCategory
import com.anpfuel.domain.valueobject.PriceAmount
import java.math.BigDecimal
import java.text.NumberFormat
import java.time.Month
import java.time.format.TextStyle
import java.util.Locale

internal enum class MonthlyTone { BODY, SMALL, MUTED }

internal data class MonthlySentence(val text: String, val tone: MonthlyTone = MonthlyTone.BODY)

/**
 * B-BR-PR26: a vehicle's month in words. The card on the screen and the shared
 * report take the same sentences from here, so they never say different things.
 */
internal class MonthlySentences(
    private val locale: Locale,
    private val text: (Int, Array<out Any>) -> String,
) {
    fun of(row: MonthlyVehicleIndicators): List<MonthlySentence> = buildList {
        body(R.string.monthly_purchase, money(row.purchaseCentavos))
        body(R.string.monthly_expense, money(row.expenseCentavos))
        if (row.chargeCostCentavos > 0 || row.chargeEnergyWh > 0) charges(row)
        // Nothing to calculate or compare yet: one sentence instead of a list of unavailable numbers.
        if (row.recordCount == 0) {
            body(R.string.monthly_empty)
            return@buildList
        }
        val verified = !row.windowNote.hasUnverifiedOdometer
        val estimated = row.estimatedKmPerL?.let { LedgerValueFormatter.estimate(it, locale) }
        when {
            !verified -> body(R.string.monthly_review_required)
            row.measured.unknown.isEmpty() -> body(
                R.string.monthly_measured,
                LedgerValueFormatter.efficiency(row.measured.kmPerUnit, locale).orEmpty(),
                money(row.measured.eligibleCostCentavos),
            )
            estimated != null -> body(R.string.monthly_estimated, estimated)
            else -> body(R.string.monthly_window_unknown, missing(row.measured.unknown))
        }
        LedgerValueFormatter.costPerKilometre(row.costPerKm, locale)?.let { body(R.string.monthly_cost_per_km, it) }
        if (row.combinedUnknown.isEmpty()) {
            LedgerValueFormatter.costPerKilometre(row.combinedCentavosPerKm, locale)
                ?.let { body(R.string.monthly_combined, it) }
        }
        if (row.comparisonUnknown.isEmpty()) {
            add(MonthlyTone.SMALL, R.string.monthly_comparison, number(row.comparisonChangePercent))
        } else {
            add(MonthlyTone.SMALL, R.string.monthly_comparison_unknown, missing(row.comparisonUnknown))
        }
        if (verified) {
            add(
                MonthlyTone.MUTED, R.string.monthly_window, row.windowNote.recordCount, row.windowNote.anchorFills,
                LedgerValueFormatter.kilometres(row.windowNote.distanceMetres, locale),
            )
        }
        row.byCategory.entries.sortedBy { it.key.name }.forEach { (category, total) ->
            add(MonthlySentence("${text(label(category), emptyArray())}: ${money(total)}", MonthlyTone.MUTED))
        }
    }

    fun month(year: Int, month: Int): String =
        if (month in 1..12) Month.of(month).getDisplayName(TextStyle.FULL, locale) + " " + year else "$month/$year"

    /** Every vehicle of one month as text for a message. A vehicle without entries says so. */
    fun report(year: Int, month: Int, rows: List<MonthlyVehicleIndicators>): String = buildString {
        appendLine(text(R.string.garage_name, emptyArray()))
        append(month(year, month))
        rows.forEach { row ->
            append("\n\n").append(vehicleLabel(row.vehicleName))
            of(row).forEach { append('\n').append(it.text) }
        }
    }

    private fun MutableList<MonthlySentence>.charges(row: MonthlyVehicleIndicators) {
        body(R.string.monthly_charge, money(row.chargeCostCentavos))
        body(R.string.monthly_energy_purchased, NumberFormat.getIntegerInstance(locale).format(row.chargeEnergyWh))
        if (row.energyMeasured.unknown.isEmpty()) {
            body(R.string.monthly_energy_measured, number(row.energyMeasured.whPerKm))
        } else {
            body(R.string.monthly_energy_unavailable, missing(row.energyMeasured.unknown))
        }
        if (row.energyReference.unknown.isEmpty()) {
            body(R.string.monthly_energy_reference, number(row.energyReference.whPerKm))
        } else {
            add(MonthlyTone.MUTED, R.string.monthly_energy_reference_unavailable, missing(row.energyReference.unknown))
        }
        if (row.energyComparison.unknown.isEmpty()) {
            body(R.string.monthly_energy_comparison, number(row.energyComparison.changePercent))
        } else {
            add(MonthlyTone.MUTED, R.string.monthly_energy_comparison_unknown, missing(row.energyComparison.unknown))
        }
    }

    private fun MutableList<MonthlySentence>.body(@StringRes id: Int, vararg values: Any) =
        add(MonthlyTone.BODY, id, *values)

    private fun MutableList<MonthlySentence>.add(tone: MonthlyTone, @StringRes id: Int, vararg values: Any) {
        add(MonthlySentence(text(id, values), tone))
    }

    private fun money(centavos: Long): String =
        PriceFormatter.formatAmount(PriceAmount.of(BigDecimal.valueOf(centavos, 2)), locale).orEmpty()

    private fun number(exact: String): String = LedgerValueFormatter.rounded(exact, locale) ?: exact

    private fun missing(reason: String): String = text(MonthlyMissingBasis.of(reason).text, emptyArray())

    @StringRes
    private fun label(category: ExpenseCategory): Int = when (category) {
        ExpenseCategory.MAINTENANCE -> R.string.ledger_entry_category_maintenance
        ExpenseCategory.INSURANCE -> R.string.ledger_entry_category_insurance
        ExpenseCategory.TAXES -> R.string.ledger_entry_category_taxes
        ExpenseCategory.PARKING -> R.string.ledger_entry_category_parking
        ExpenseCategory.TOLLS -> R.string.ledger_entry_category_tolls
        ExpenseCategory.CLEANING -> R.string.ledger_entry_category_cleaning
        ExpenseCategory.OTHER -> R.string.ledger_entry_category_other
    }
}

/** A name typed by the driver, on one line. */
internal fun vehicleLabel(name: String): String = name.replace(Regex("[\\p{Cntrl}]"), " ").trim().ifBlank { "—" }
