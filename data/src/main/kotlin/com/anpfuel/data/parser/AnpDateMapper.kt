package com.anpfuel.data.parser

import java.time.LocalDate

/**
 * Maps Excel serial dates from ANP XLSX files to [LocalDate].
 */
object AnpDateMapper {

    private val EXCEL_EPOCH = LocalDate.of(1899, 12, 30)

    /** What a day counted from 1904 lacks to be counted from 1900. */
    private const val DAYS_1904 = 1462L

    fun toLocalDate(serial: Number): LocalDate =
        EXCEL_EPOCH.plusDays(serial.toLong())

    fun toLocalDate(serial: String): LocalDate =
        toLocalDate(serial.toDouble())

    fun parseCellValue(value: String?, date1904: Boolean = false): LocalDate? {
        if (value.isNullOrBlank()) return null
        return runCatching { toLocalDate(value) }.getOrNull()?.let { if (date1904) it.plusDays(DAYS_1904) else it }
    }
}
