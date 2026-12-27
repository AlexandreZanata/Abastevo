package com.anpfuel.application.enterprise.notice

import com.anpfuel.application.enterprise.EnterpriseAccessError
import com.anpfuel.application.enterprise.EnterpriseAccessResult
import com.anpfuel.application.enterprise.EnterpriseContextSummary
import com.anpfuel.application.enterprise.expense.ExpenseAuthorReviewGateway
import com.anpfuel.application.enterprise.fueling.FuelingAuthorReviewGateway
import com.anpfuel.application.enterprise.trip.TripAuthorReviewGateway
import com.anpfuel.domain.enterprise.expense.ExpenseReviewValues
import com.anpfuel.domain.enterprise.fueling.FuelingRevisionValues
import com.anpfuel.domain.enterprise.notice.CompanyNoticeSubject.Decision.Record
import com.anpfuel.domain.enterprise.notice.ReturnedRecord
import com.anpfuel.domain.enterprise.notice.ReturnedReview
import com.anpfuel.domain.enterprise.review.ReviewState
import com.anpfuel.domain.enterprise.trip.TripReviewState

fun interface ReturnedReviewReader {
    suspend fun read(context: EnterpriseContextSummary, kind: Record, row: ReturnedRecord): EnterpriseAccessResult<ReturnedReview>
}

class ReturnedReviews(
    private val fuelings: FuelingAuthorReviewGateway,
    private val expenses: ExpenseAuthorReviewGateway,
    private val trips: TripAuthorReviewGateway,
) : ReturnedReviewReader {
    override suspend fun read(context: EnterpriseContextSummary, kind: Record, row: ReturnedRecord): EnterpriseAccessResult<ReturnedReview> {
        fun confirm(id: String, returned: Boolean, reason: String, revision: Long,
            fueling: FuelingRevisionValues? = null, expense: ExpenseReviewValues? = null): EnterpriseAccessResult<ReturnedReview> =
            if (id == row.id && returned && reason == row.reason) EnterpriseAccessResult.Ok(ReturnedReview(row, revision, fueling, expense))
            else EnterpriseAccessResult.Err(EnterpriseAccessError.STALE)
        return when (kind) {
            Record.FUELING -> when (val result = fuelings.read(context, row.id)) {
                is EnterpriseAccessResult.Err -> result
                is EnterpriseAccessResult.Ok -> with(result.value) {
                    confirm(fuelingId, state == ReviewState.RETURNED && recordedAt == row.returnedAt, reason, revision, fueling = values)
                }
            }
            Record.EXPENSE -> when (val result = expenses.read(context, row.id)) {
                is EnterpriseAccessResult.Err -> result
                is EnterpriseAccessResult.Ok -> with(result.value) {
                    confirm(expenseId, state == ReviewState.RETURNED && recordedAt == row.returnedAt, reason, revision, expense = amounts)
                }
            }
            Record.TRIP -> when (val result = trips.read(context, row.id)) {
                is EnterpriseAccessResult.Err -> result
                is EnterpriseAccessResult.Ok -> with(result.value) {
                    confirm(tripId, state == TripReviewState.RETURNED && recordedAt == row.returnedAt, reason, revision)
                }
            }
        }
    }
}
