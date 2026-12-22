package com.anpfuel.domain.weather

import java.time.Instant
import org.junit.jupiter.api.Assertions.assertEquals
import org.junit.jupiter.api.Assertions.assertFalse
import org.junit.jupiter.api.Assertions.assertThrows
import org.junit.jupiter.api.Assertions.assertTrue
import org.junit.jupiter.api.Test

/** B-BR-NOTIF-10. */
class WeatherAlertRuleTest {

    private val now = Instant.parse("2026-12-21T15:00:00Z")

    private fun alert(
        id: String,
        severity: WeatherSeverity = WeatherSeverity.DANGER,
        starts: String = "2026-12-21T12:00:00Z",
        ends: String = "2026-12-22T12:00:00Z",
    ) = WeatherAlert(id, "Tempestade", severity, Instant.parse(starts), Instant.parse(ends), listOf("Granizo"), listOf("Ligue 199"), null)

    @Test
    fun `new alerts come worst first, then by start`() {
        val later = alert("later", starts = "2026-12-21T18:00:00Z")
        val potential = alert("potential", WeatherSeverity.POTENTIAL_DANGER)
        val great = alert("great", WeatherSeverity.GREAT_DANGER)
        val sooner = alert("sooner")

        assertEquals(
            listOf(great, sooner, later, potential),
            WeatherAlertRule.toNotify(listOf(later, potential, great, sooner), emptySet(), now),
        )
    }

    @Test
    fun `an alert already told or already over is not repeated`() {
        val ending = alert("ending", ends = "2026-12-21T15:00:00Z")
        val known = alert("known")
        val fresh = alert("fresh")

        assertEquals(listOf(fresh), WeatherAlertRule.toNotify(listOf(ending, known, fresh, fresh), setOf("known"), now))
        assertTrue(ending.isOver(now))
        assertFalse(fresh.isOver(now))
    }

    @Test
    fun `an alert needs an id, an event and an end after its start`() {
        assertThrows(IllegalArgumentException::class.java) { alert(" ") }
        assertThrows(IllegalArgumentException::class.java) { alert("x").copy(event = "") }
        assertThrows(IllegalArgumentException::class.java) { alert("x", ends = "2026-12-21T12:00:00Z") }
    }
}
