package com.anpfuel.domain.enterprise.expense

import com.anpfuel.domain.enterprise.EnterprisePartition
import com.anpfuel.domain.enterprise.review.ReviewState
import java.time.Instant

typealias ExpenseReviewState = ReviewState

/** The editable fields of a direct expense. The original asset and reporting day never change. */
data class ExpenseReviewValues(val category: String, val payer: String, val paid: Long, val company: Long) {
    init {
        require(category in ExpenseOperations.DIRECT_CATEGORIES && payer in setOf("COMPANY", "EMPLOYEE"))
        ExpenseAmounts.parse(paid.toString(), company.toString())
    }
    override fun toString(): String = "ExpenseReviewValues(redacted)"
}

/** The author's current server decision, distinct from the receipt of the immutable first submission. */
data class ExpenseAuthorReview(val expenseId: String, val assetId: String, val sequence: Long, val revision: Long,
    val state: ExpenseReviewState, val amounts: ExpenseReviewValues, val reason: String,
    // A locally projected resubmission has no server instant until the next author read.
    val recordedAt: Instant? = null,
) {
    init {
        EnterprisePartition.requireId(expenseId)
        EnterprisePartition.requireId(assetId)
        require(revision > 0 && sequence >= revision && state != ReviewState.DRAFT && state != ReviewState.CANCELLED)
        require(reason.codePointCount(0, reason.length) <= 280 && reason.none { it.isISOControl() })
        if (state == ExpenseReviewState.RETURNED || state == ExpenseReviewState.REJECTED) require(reason.isNotBlank())
        else if (state == ExpenseReviewState.APPROVED) require(reason.isEmpty() || reason.isNotBlank())
        else require(reason.isEmpty())
    }

    fun afterCorrection(corrected: ExpenseReviewValues): ExpenseAuthorReview {
        require(state == ExpenseReviewState.RETURNED)
        return copy(sequence = Math.addExact(sequence, 1L), revision = Math.addExact(revision, 1L),
            state = ExpenseReviewState.SUBMITTED, amounts = corrected, reason = "", recordedAt = null)
    }

    /** The server's record of the correction this phone just sent: the same decision, now with its instant. */
    fun confirms(projected: ExpenseAuthorReview): Boolean =
        projected.recordedAt == null && recordedAt != null && copy(recordedAt = null) == projected

    override fun toString(): String = "ExpenseAuthorReview(redacted)"
}

data class ExpenseCorrection(val operationId: String, val returned: ExpenseAuthorReview, val amounts: ExpenseReviewValues) {
    init {
        EnterprisePartition.requireId(operationId)
        require(returned.state == ExpenseReviewState.RETURNED)
    }
    override fun toString(): String = "ExpenseCorrection(redacted)"
}
