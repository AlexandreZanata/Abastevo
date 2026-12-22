package com.anpfuel.app.ui.enterprise

import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.Text
import androidx.compose.runtime.Composable
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.res.stringResource
import com.anpfuel.app.R
import com.anpfuel.domain.enterprise.review.ReviewState
import com.anpfuel.domain.enterprise.trip.TripReviewState

/*
 * B-BR-EMP-781: who has to act after a decision of the company. Only a decision that the company gave reaches these
 * functions; a delivery receipt never does. [canCorrect] says whether this screen offers the correction now.
 */

internal fun nextStep(state: TripReviewState, canCorrect: Boolean): Int? = when (state) {
    TripReviewState.SUBMITTED, TripReviewState.IN_REVIEW -> R.string.enterprise_review_next_company
    TripReviewState.RETURNED -> if (canCorrect) R.string.enterprise_review_next_author_trip else R.string.enterprise_review_next_blocked
    TripReviewState.REJECTED -> R.string.enterprise_review_next_closed
    TripReviewState.APPROVED -> R.string.enterprise_review_next_approved
    TripReviewState.DRAFT, TripReviewState.CANCELLED, TripReviewState.VOIDED -> null
}

/** Own expenses and fuelings share one review vocabulary. */
internal fun nextStep(state: ReviewState, canCorrect: Boolean): Int? = when (state) {
    ReviewState.SUBMITTED, ReviewState.IN_REVIEW -> R.string.enterprise_review_next_company
    ReviewState.RETURNED -> if (canCorrect) R.string.enterprise_review_next_author else R.string.enterprise_review_next_blocked
    ReviewState.REJECTED -> R.string.enterprise_review_next_closed
    ReviewState.APPROVED -> R.string.enterprise_review_next_approved
    ReviewState.DRAFT, ReviewState.CANCELLED -> null
}

@Composable
internal fun NextStep(text: Int?, tag: String) {
    if (text != null) Text(stringResource(text), style = MaterialTheme.typography.titleSmall, modifier = Modifier.testTag(tag))
}
