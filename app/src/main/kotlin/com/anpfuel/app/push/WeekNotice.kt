package com.anpfuel.app.push

import java.time.LocalDate
import java.time.format.DateTimeParseException
import java.time.temporal.ChronoUnit
import kotlin.random.Random

/** A new ANP survey week announced by the server (B-BR-NOTIF-07). */
data class WeekNotice(val start: LocalDate, val end: LocalDate) {

    /** True when this week ends after the newest week the device has seen. */
    fun isNewerThan(newestSeenEndIso: String?): Boolean {
        val seen = newestSeenEndIso?.let { parseDate(it) } ?: return true
        return end.isAfter(seen)
    }

    companion object {
        const val TOPIC = "anp_week"
        private const val VERSION = "1"
        private const val MAX_SPAN_DAYS = 13L

        /** Wait before the import so devices do not all download at once. */
        const val MAX_JITTER_MILLIS = 30L * 60 * 1000

        /** Reads a data message; anything malformed or unknown is null. */
        fun parse(data: Map<String, String>): WeekNotice? {
            if (data["kind"] != TOPIC || data["v"] != VERSION) return null
            val start = data["survey_start"]?.let(::parseDate) ?: return null
            val end = data["survey_end"]?.let(::parseDate) ?: return null
            if (end.isBefore(start) || ChronoUnit.DAYS.between(start, end) > MAX_SPAN_DAYS) return null
            return WeekNotice(start, end)
        }

        fun jitterMillis(random: Random = Random.Default): Long = random.nextLong(MAX_JITTER_MILLIS)

        private fun parseDate(value: String): LocalDate? =
            if (value.length != 10) null else try { LocalDate.parse(value) } catch (_: DateTimeParseException) { null }
    }
}
