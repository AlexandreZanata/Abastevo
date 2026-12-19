package com.anpfuel.app.push

import java.time.LocalDate
import kotlin.random.Random
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertNull
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

class WeekNoticeTest {

    private val valid = mapOf("kind" to "anp_week", "v" to "1", "survey_start" to "2026-12-07", "survey_end" to "2026-12-13")

    @Test
    fun `reads the server payload`() {
        assertEquals(WeekNotice(LocalDate.of(2026, 12, 7), LocalDate.of(2026, 12, 13)), WeekNotice.parse(valid))
        assertEquals(WeekNotice.parse(valid), WeekNotice.parse(valid + ("google.sent_time" to "1")))
    }

    @Test
    fun `ignores anything malformed or unknown`() {
        listOf(
            valid - "kind", valid + ("kind" to "promo"), valid + ("v" to "2"), valid - "v",
            valid - "survey_end", valid + ("survey_end" to "13/12/2026"), valid + ("survey_end" to "2026-12-13T00:00"),
            valid + ("survey_start" to "2026-02-30"), valid + ("survey_end" to "2026-12-06"),
            valid + ("survey_start" to "2026-11-29"), emptyMap(),
        ).forEach { assertNull(WeekNotice.parse(it), it.toString()) }
    }

    @Test
    fun `only a week after the newest one seen is new`() {
        val notice = WeekNotice.parse(valid)!!
        assertTrue(notice.isNewerThan(null))
        assertTrue(notice.isNewerThan("2026-12-06"))
        assertFalse(notice.isNewerThan("2026-12-13"))
        assertFalse(notice.isNewerThan("2026-12-20"))
        assertTrue(notice.isNewerThan("garbage"))
    }

    @Test
    fun `jitter stays within thirty minutes`() {
        val random = Random(7)
        repeat(1_000) { assertTrue(WeekNotice.jitterMillis(random) in 0 until 30L * 60 * 1000) }
    }
}
