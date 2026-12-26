package com.anpfuel.data.parser

import java.time.DateTimeException
import java.time.LocalDate

/**
 * Maps the dates of ANP XLSX files to [LocalDate]: Excel days, with or without the hour, ISO days and
 * day/month/year texts.
 */
object AnpDateMapper {

    private val EXCEL_EPOCH = LocalDate.of(1899, 12, 30)

    /** What a day counted from 1904 lacks to be counted from 1900. */
    private const val DAYS_1904 = 1462L

    fun toLocalDate(serial: Number): LocalDate =
        EXCEL_EPOCH.plusDays(serial.toLong())

    fun parseCellValue(value: String?, date1904: Boolean = false): LocalDate? {
        val text = value?.trim().orEmpty()
        SERIAL.matchEntire(text)?.let {
            return EXCEL_EPOCH.plusDays(it.groupValues[1].toLong() + if (date1904) DAYS_1904 else 0)
        }
        ISO.matchEntire(text)?.let { return dateOf(it, year = 1, month = 2, day = 3) }
        return SLASHES.matchEntire(text)?.let { dateOf(it, year = 3, month = 2, day = 1) }
    }

    /** The other reading of a date written as text. It is never the date: it only tells that a file has the month first. */
    fun monthFirst(value: String?): LocalDate? =
        SLASHES.matchEntire(value?.trim().orEmpty())?.let { dateOf(it, year = 3, month = 1, day = 2) }

    private fun dateOf(match: MatchResult, year: Int, month: Int, day: Int): LocalDate? = try {
        LocalDate.of(match.groupValues[year].toInt(), match.groupValues[month].toInt(), match.groupValues[day].toInt())
    } catch (_: DateTimeException) {
        null
    }

    private val SERIAL = Regex("""([0-9]{1,7})(?:\.[0-9]+)?""")
    private val ISO = Regex("""([0-9]{4})-([0-9]{2})-([0-9]{2})(?:[T ].*)?""")
    private val SLASHES = Regex("""([0-9]{1,2})/([0-9]{1,2})/([0-9]{4})(?: .*)?""")
}
