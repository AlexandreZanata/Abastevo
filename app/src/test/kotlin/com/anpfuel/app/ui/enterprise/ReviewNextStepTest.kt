package com.anpfuel.app.ui.enterprise

import com.anpfuel.app.R
import com.anpfuel.domain.enterprise.review.ReviewState
import com.anpfuel.domain.enterprise.trip.TripReviewState
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Test

/** B-BR-EMP-781: each company decision names exactly one next actor, and a return names the author only when they can act. */
class ReviewNextStepTest {
    @Test fun `each decision says who acts next`() {
        val shared = mapOf("SUBMITTED" to R.string.enterprise_review_next_company, "IN_REVIEW" to R.string.enterprise_review_next_company,
            "APPROVED" to R.string.enterprise_review_next_approved, "REJECTED" to R.string.enterprise_review_next_closed,
            "RETURNED" to R.string.enterprise_review_next_blocked)
        for ((name, text) in shared) {
            assertEquals(text, nextStep(ReviewState.valueOf(name), canCorrect = false), name)
            assertEquals(text, nextStep(TripReviewState.valueOf(name), canCorrect = false), name)
        }
        assertEquals(R.string.enterprise_review_next_author, nextStep(ReviewState.RETURNED, canCorrect = true))
        assertEquals(R.string.enterprise_review_next_author_trip, nextStep(TripReviewState.RETURNED, canCorrect = true))
        // A correction right changes nothing after an approval or a refusal.
        assertEquals(R.string.enterprise_review_next_approved, nextStep(ReviewState.APPROVED, canCorrect = true))
        assertEquals(R.string.enterprise_review_next_closed, nextStep(TripReviewState.REJECTED, canCorrect = true))
        assertNull(nextStep(ReviewState.CANCELLED, canCorrect = false))
    }
}
