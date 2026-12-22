package com.anpfuel.domain.enterprise.expense

import com.anpfuel.domain.enterprise.EnterprisePartition
import com.anpfuel.domain.premium.PremiumBounds
import java.math.BigInteger
import java.time.LocalDate

/*
 * B-BR-EMP-780: what the company owes the member for approved costs paid out of pocket. Exact centavos only. The
 * server holds the balance; these types refuse an answer that contradicts itself and are never stored on the device.
 */

/** Derived from the amount owed and the amount paid. [OVERPAID] waits for the member to return the excess. */
enum class ReimbursementState { OPEN, PARTIALLY_SETTLED, SETTLED, OVERPAID }

/** One approved cost that the member paid: a direct expense, or a fueling with the category `FUEL`. */
data class OwnReimbursement(val expenseId: String, val category: String, val reportingDay: LocalDate, val revision: Long,
    val due: Long, val paid: Long) {
    init {
        EnterprisePartition.requireId(expenseId)
        require(category == FUEL || category in ExpenseOperations.DIRECT_CATEGORIES)
        require(revision > 0 && due in 0..PremiumBounds.MAX_TOTAL_CENTAVOS && paid in 0..PremiumBounds.MAX_TOTAL_CENTAVOS)
    }
    val state: ReimbursementState get() = when {
        paid > due -> ReimbursementState.OVERPAID
        paid == due -> ReimbursementState.SETTLED
        paid == 0L -> ReimbursementState.OPEN
        else -> ReimbursementState.PARTIALLY_SETTLED
    }
    val remaining: Long get() = maxOf(0L, due - paid)
    /** What the member has to give back after a paid cost was cancelled. */
    val toReturn: Long get() = maxOf(0L, paid - due)
    override fun toString(): String = "OwnReimbursement(redacted)"

    companion object { const val FUEL = "FUEL" }
}

/** [openTotal] is what the company still owes over the whole list, not over these items only. */
class OwnReimbursementPage(items: List<OwnReimbursement>, val openRecords: Long, val openTotal: BigInteger, val next: String?) {
    private val values = items.toList()
    val items: List<OwnReimbursement> get() = values.toList()
    init {
        require(openRecords >= 0 && openTotal.signum() >= 0)
        require(values.map { it.expenseId }.distinct().size == values.size)
        require(next == null || next.isNotEmpty() && values.isNotEmpty())
    }

    /** The newer totals replace the earlier ones; a repeated cost refuses the page. */
    fun followedBy(page: OwnReimbursementPage): OwnReimbursementPage {
        require(next != null && page.next != next)
        return OwnReimbursementPage(values + page.values, page.openRecords, page.openTotal, page.next)
    }
    override fun toString(): String = "OwnReimbursementPage(redacted)"
}
