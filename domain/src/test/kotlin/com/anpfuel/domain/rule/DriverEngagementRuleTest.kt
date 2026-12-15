package com.anpfuel.domain.rule

import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test
import java.time.LocalDate

/** B-BR-NOTIF-06 and B-BR-REVIEW-01. */
class DriverEngagementRuleTest {

    private val monday = LocalDate.of(2026, 12, 14)

    @Test
    fun `several visits on one day count as one day`() {
        val once = DriverEngagementRule.recordStationVisit(DriverEngagement(), monday)
        val twice = DriverEngagementRule.recordStationVisit(once, monday)

        assertEquals(1, twice.visitDays)
        assertEquals(2, DriverEngagementRule.recordStationVisit(twice, monday.plusDays(1)).visitDays)
    }

    @Test
    fun `a clock moved back does not add a day`() {
        val visited = DriverEngagementRule.recordStationVisit(DriverEngagement(), monday)

        assertEquals(visited, DriverEngagementRule.recordStationVisit(visited, monday.minusDays(3)))
    }

    @Test
    fun `the alert is offered after the first visit and until it is closed`() {
        val visited = DriverEngagementRule.recordStationVisit(DriverEngagement(), monday)

        assertFalse(DriverEngagementRule.offersAlert(DriverEngagement()))
        assertTrue(DriverEngagementRule.offersAlert(visited))
        assertFalse(DriverEngagementRule.offersAlert(visited.copy(alertOfferClosed = true)))
    }

    @Test
    fun `an alert offer left unanswered ends after three days of visits`() {
        val thirdDay = DriverEngagement(visitDays = 3, lastVisit = monday)
        val fourthDay = DriverEngagementRule.recordStationVisit(thirdDay, monday.plusDays(1))

        assertTrue(DriverEngagementRule.offersAlert(thirdDay))
        assertFalse(DriverEngagementRule.offersAlert(fourthDay))
        assertTrue(DriverEngagementRule.mayRequestReview(fourthDay, monday.plusDays(1)))
    }

    @Test
    fun `a rating request needs a second day of visits`() {
        val firstDay = DriverEngagementRule.recordStationVisit(DriverEngagement(), monday)
        val secondDay = DriverEngagementRule.recordStationVisit(firstDay, monday.plusDays(7))

        assertFalse(DriverEngagementRule.mayRequestReview(DriverEngagement(), monday))
        assertFalse(DriverEngagementRule.mayRequestReview(firstDay, monday))
        assertTrue(DriverEngagementRule.mayRequestReview(secondDay, monday.plusDays(7)))
    }

    @Test
    fun `a rating request is not repeated within 120 days`() {
        val asked = DriverEngagement(visitDays = 5, lastVisit = monday, reviewRequestedOn = monday)

        assertFalse(DriverEngagementRule.mayRequestReview(asked, monday))
        assertFalse(DriverEngagementRule.mayRequestReview(asked, monday.plusDays(119)))
        assertTrue(DriverEngagementRule.mayRequestReview(asked, monday.plusDays(120)))
        assertFalse(DriverEngagementRule.mayRequestReview(asked, monday.minusDays(200)))
    }
}
