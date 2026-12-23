package com.anpfuel.domain.rule

import java.time.LocalDate
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/** B-BR-UPDATE-01: when the update notice may show and what it says. */
class UpdateNoticeRuleTest {

    private val today = LocalDate.of(2026, 12, 22)

    private fun highlight(since: Int) =
        UpdateHighlight(since, UpdateHighlightIcon.TOLL, mapOf("en" to "Since $since"))

    @Test
    fun `the first notice is due and the next one waits a week`() {
        assertTrue(UpdateNoticeRule.isDue(null, today))
        assertFalse(UpdateNoticeRule.isDue(today, today))
        assertFalse(UpdateNoticeRule.isDue(today.minusDays(6), today))
        assertTrue(UpdateNoticeRule.isDue(today.minusDays(7), today))
    }

    @Test
    fun `a clock moved back does not silence the notice`() {
        assertTrue(UpdateNoticeRule.isDue(today.plusDays(400), today))
    }

    @Test
    fun `the same or an older version is not an update`() {
        assertNull(UpdateNoticeRule.notice(89, "3.1.85", 89, listOf(highlight(89))))
        assertNull(UpdateNoticeRule.notice(89, "3.1.85", 88, emptyList()))
    }

    @Test
    fun `the version name follows the release numbering`() {
        assertEquals("3.1.92", UpdateNoticeRule.notice(89, "3.1.85", 96, emptyList())?.versionName)
    }

    @Test
    fun `a local build name gives no version name`() {
        val notice = UpdateNoticeRule.notice(4, "3.1.0-debug", 96, emptyList())
        assertEquals(96, notice?.versionCode)
        assertNull(notice?.versionName)
    }

    @Test
    fun `only what the driver does not have yet, and can install, is announced`() {
        val published = listOf(highlight(83), highlight(89), highlight(90), highlight(96), highlight(97))
        val notice = UpdateNoticeRule.notice(89, "3.1.85", 96, published)
        assertEquals(listOf(96, 90), notice?.highlights?.map { it.sinceCode })
    }

    @Test
    fun `the three newest highlights are enough`() {
        val notice = UpdateNoticeRule.notice(89, "3.1.85", 99, (90..99).map(::highlight))
        assertEquals(listOf(99, 98, 97), notice?.highlights?.map { it.sinceCode })
    }
}
